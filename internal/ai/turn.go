/*
Purpose: Prepare and reserve one pinned conversation turn.
Used by: KubeSift Ask AI.
Responsibilities: Bind exact requests and consent to local identity before dispatch.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"reflect"
	"slices"
	"strings"
	"time"
)

type TurnInput struct {
	ContinueFrom     string               `json:"continueFrom,omitempty"`
	ThreadID         string               `json:"threadID"`
	Model            string               `json:"model"`
	Question         string               `json:"question"`
	RetryID          string               `json:"retryID"`
	Depth            string               `json:"depth"`
	Version          uint64               `json:"version"`
	Workspace        ChatTarget           `json:"workspace"`
	PinnedConnection *model.ConnectionRef `json:"pinnedConnection"`
	AllowReads       bool                 `json:"allowReads"`
	ExcludeEarlier   bool                 `json:"excludeEarlier"`
	Scope            *inv.Scope           `json:"scope"`
	DraftScope       *inv.Scope           `json:"draftScope"`
	Hints            Hints                `json:"hints"`
	Context          ContextHints         `json:"context"`
}

type TurnState struct {
	Code           string       `json:"code"`
	Message        string       `json:"message"`
	Actions        []string     `json:"actions"`
	Capabilities   Capabilities `json:"capabilities"`
	Included       int          `json:"included"`
	Omitted        int          `json:"omitted"`
	OmissionReason string       `json:"omissionReason"`
}

type TurnReview struct {
	State        TurnState `json:"state"`
	ID           string    `json:"id"`
	Payload      Payload   `json:"payload"`
	Endpoint     Endpoint  `json:"endpoint"`
	Sharing      string    `json:"sharing"`
	NeedsGateway bool      `json:"needsGateway"`
}

type TurnStart struct {
	State TurnState `json:"state"`
	View  ChatView  `json:"view"`
}

type turnStage int

const (
	checkTurn turnStage = iota
	reviewTurn
	startTurn
)

var busy = errors.New("Wait for the current reply or stop it.")
var wrongWorkspace = errors.New("Return to the cluster for this chat or start a new chat here.")
var scopeChanged = errors.New("The scope changed. Review the draft before sending.")
var disconnected = errors.New("Reconnect this cluster to allow reads.")
var confirmRequired = errors.New("Confirm this gateway and authentication method.")

const sharing = "Names and namespaces can identify infrastructure. Discovery, identity, creation and start times, CPU and memory limits, ports, autoscaling targets, endpoint readiness, status codes, conditions, counts, relationships, event codes, captured Helm status, log availability and metrics may be sent. Log and event text stay local unless you approve an excerpt."

func (a *Chats) PrepareTurn(q TurnInput) (TurnReview, error) {
	r, _, e := a.prepareTurn(q, reviewTurn, "", false)
	if e != nil {
		return TurnReview{State: turnFailure(e, r.State.Capabilities)}, nil
	}
	return r, nil
}
func (a *Chats) StartTurn(q TurnInput, id string, confirm bool) (TurnStart, error) {
	r, v, e := a.prepareTurn(q, startTurn, id, confirm)
	if e != nil {
		return TurnStart{State: turnFailure(e, r.State.Capabilities)}, nil
	}
	return TurnStart{r.State, v}, nil
}
func cloneScope(s inv.Scope) inv.Scope {
	if s.Selection != nil {
		x := *s.Selection
		s.Selection = &x
	}
	return s
}
func (a *Chats) prepareTurn(q TurnInput, stage turnStage, id string, confirm bool) (r TurnReview, v ChatView, err error) {
	prior, e := a.View(q.ThreadID)
	if e != nil || prior.Status == "blocked" {
		return r, v, routeChanged
	}
	if q.AllowReads && !prior.Target.General && (q.Workspace.General || q.Workspace.Cluster.Context != prior.Target.Cluster.Context || q.Workspace.Cluster.SourceID != prior.Target.Cluster.SourceID) {
		return r, v, wrongWorkspace
	}
	life := context.Background()
	l := depthLimits("")
	var history, routes string
	var registry *toolRegistry
	var scope inv.Scope
	if q.AllowReads {
		if prior.Target.General || q.Scope == nil || q.Scope.Validate() != nil {
			return r, v, inv.ErrInvalid
		}
		if q.DraftScope != nil && !reflect.DeepEqual(q.Scope, q.DraftScope) {
			return r, v, scopeChanged
		}
		scope = cloneScope(*q.Scope)
		q.Scope = &scope
		if a.access == nil || q.PinnedConnection == nil || *q.PinnedConnection != scope.Connection {
			return r, v, disconnected
		}
		life, e = a.access.Lifetime(prior.Target, scope)
		if e != nil || life == nil || life.Err() != nil {
			return r, v, disconnected
		}
		history, e = a.access.HistoryRevision(scope.Connection)
		if e != nil {
			return r, v, routeChanged
		}
		l = depthLimits(q.Depth)
		if l.calls == 0 {
			return r, v, inv.ErrInvalid
		}
		registry = a.registry.fresh()
		if platform, ok := a.observer.(interface{ PlatformActions(inv.Scope) []string }); ok && registry.canPropose() {
			registry.actions = availableActions(scope, platform.PlatformActions(scope))
		}
		routes = registry.routes() + "|" + history
	} else if q.Scope != nil || q.DraftScope != nil || q.Context != (ContextHints{}) || q.PinnedConnection != nil {
		return r, v, inv.ErrInvalid
	}
	err = a.withRoutes(context.Background(), func(c Config, ids []Identity) error {
		t := a.threads[q.ThreadID]
		if t == nil || t.Status == "blocked" || life.Err() != nil || t.Target != prior.Target {
			return routeChanged
		}
		if t.ActiveRequestID != "" {
			return busy
		}
		if t.Version != q.Version {
			return reviewAgain
		}
		b, e := t.bound.recheck(c, ids)
		if e != nil {
			return e
		}
		var resume *continuation
		if q.ContinueFrom != "" {
			if !q.AllowReads || q.RetryID != "" || len(t.Turns) == 0 || a.observer == nil {
				return reviewAgain
			}
			last := t.Turns[len(t.Turns)-1]
			rec := t.records[q.ContinueFrom]
			if last.RequestID != q.ContinueFrom || last.Run == nil || last.Run.Plan == nil || !last.Run.Plan.CanContinue || rec == nil || rec.continuation == nil {
				return reviewAgain
			}
			c := *rec.continuation
			if c.receipt.ResultID == "" {
				return missingResult
			}
			// Discovery can expire while the native operation runs. Validate the
			// original route binding, then offer only actions still available in both sets.
			original := registry.fresh()
			original.actions = c.actions
			if c.binding != memoryKeyFor(b, q.Model, q.Scope, original.routes()+"|"+history) {
				return scopeChanged
			}
			registry.actions = slices.DeleteFunc(slices.Clone(registry.actionNames()), func(action string) bool { return !slices.Contains(c.actions, action) })
			routes = registry.routes() + "|" + history
			c.plan = *last.Run.copy().Plan
			resume = &c
			q.Question = "Check the previous native result with fresh evidence. Do not repeat the change."
			q.ExcludeEarlier = true
			if c.receipt.Action == "scale" || c.receipt.State == "unknown" || c.receipt.State == "partial" || c.receipt.InputChanged {
				registry.operator = false
			}
		}
		if q.RetryID != "" {
			if len(t.Turns) == 0 {
				return reviewAgain
			}
			last := t.Turns[len(t.Turns)-1]
			if last.RequestID != q.RetryID || !last.Retryable || last.Investigation != q.AllowReads || q.Question != "" && q.Question != last.Question || memoryKeyFor(b, last.Model, q.Scope, routes) != t.memory.key {
				return reviewAgain
			}
			q.Question, q.Model = last.Question, last.Model
		}
		caps := a.caps.lookup(b, q.Model)
		r.State.Capabilities = caps
		if !modelOK(q.Model) {
			return missingModel
		}
		if caps.Streaming == "unsupported" {
			return noStream
		}
		if q.AllowReads && caps.Tools == "unsupported" {
			return noTools
		}
		if strings.TrimSpace(q.Question) == "" {
			return emptyQuestion
		}
		if len(q.Question) > maxRequest {
			return requestLimit
		}
		if e = checkText(q.Question); e != nil {
			return e
		}
		if checkText(q.Model) != nil {
			return unsafeText
		}
		now := time.Now().UTC().Truncate(time.Second)
		if stage == startTurn {
			if id == "" || t.review != id || time.Now().After(t.expires) {
				return reviewAgain
			}
			now = t.expires.Add(-5 * time.Minute)
		}
		key := memoryKeyFor(b, q.Model, q.Scope, routes)
		w := t.replay(key, q.ExcludeEarlier)
		agent := Investigation{ThreadID: q.ThreadID, Question: q.Question, Model: q.Model, Scope: scope, Depth: l.depth, Hints: q.Context, reviewedAt: now}
		if !q.AllowReads && (q.Workspace != b.target() || q.Hints.Target != b.target()) {
			q.Hints = Hints{}
		}
		round := modelRound{Model: q.Model, System: guidance(b, q.Question, q.Hints), Messages: []message{{"user", q.Question}}, Mode: roundText}
		r.Sharing = "Only checked messages and navigation hints are shared. No cluster reads."
		if q.AllowReads {
			round, e = liveRound(agent, registry, nil, l.calls)
			if e != nil {
				return e
			}
			r.Sharing = sharing
			if resume != nil {
				r.Sharing += " Continue checks the retained result first and includes a fresh status observation."
			}
		}
		adapter, e := adapterFor(b.endpoint.Provider)
		if e != nil {
			return e
		}
		p, w, e := fitRound(adapter, b.endpoint, round, w)
		if e != nil {
			return e
		}
		cost := l.reserve
		if !q.AllowReads {
			cost = len(q.Question) + len(q.Model) + len(p.body) + len(p.url) + maxReply + 256
		}
		if len(t.Turns) >= 256 || a.used+cost > sessionLimit {
			return capacity
		}
		r.State = TurnState{Code: "ready", Capabilities: caps, Included: len(w.Pairs), Omitted: w.Omitted, OmissionReason: w.Reason}
		r.Endpoint = b.endpoint
		r.NeedsGateway = b.endpoint.BaseURL != providers[b.endpoint.Provider].base && !t.confirmed[q.AllowReads]
		if stage == checkTurn {
			return nil
		}
		data, e := json.Marshal([]any{q, key, b.target(), p.url, p.body, w.Omitted, r.NeedsGateway})
		if e != nil {
			return reviewAgain
		}
		digest := sha256.Sum256(data)
		if stage == reviewTurn {
			t.review = model.ID()
			t.expires = now.Add(5 * time.Minute)
			t.digest = digest
			r.ID = t.review
			r.Payload = Payload{r.ID, string(p.body), p.omitted, q.Model, p.url}
			return nil
		}
		if digest != t.digest {
			return reviewAgain
		}
		if r.NeedsGateway && !confirm {
			return confirmRequired
		}
		if r.NeedsGateway {
			if t.confirmed == nil {
				t.confirmed = map[bool]bool{}
			}
			t.confirmed[q.AllowReads] = true
		}
		t.bound, t.Route, t.Target = b, b.route, b.target()
		t.review = ""
		t.Problem = ""
		t.Failure = nil
		t.Omitted = w.Omitted
		t.ActiveRequestID = model.ID()
		t.acceptMemory(key, t.ActiveRequestID, q.ExcludeEarlier)
		t.reserved = cost
		t.charge += cost
		a.used += cost
		var ctx context.Context
		var cancel context.CancelFunc
		var clock *reviewClock
		switch {
		case a.turnContext != nil:
			ctx, cancel = a.turnContext(life, l.duration)
		case q.AllowReads:
			ctx, clock, cancel = newReviewClock(life, l.duration)
		default:
			ctx, cancel = context.WithTimeout(life, l.duration)
		}
		t.cancel = cancel
		t.event(t.ActiveRequestID)
		v = t.view()
		if resume != nil {
			t.Turns[len(t.Turns)-1].Run.Plan.CanContinue = false
		}
		worker := agentWorker{clock: clock, resume: resume, a: a, registry: registry, ctx: ctx, b: b, q: agent, id: t.ActiveRequestID, window: w, reviewID: id}
		if q.AllowReads {
			deadline, _ := ctx.Deadline()
			worker.run = inv.NewRunUntil(scope, deadline, q.Context.Container)
			worker.run.HistoryRevision = history
			worker.run.HistoryWindow, worker.run.HistoryEnd = q.Context.Window, now
		}
		a.workers.Add(1)
		go worker.execute(p)
		return nil
	})
	return
}

var missingResult = errors.New("The original result is unavailable. Check Results before requesting another change.")
var missingModel = errors.New("Choose a model.")
var emptyQuestion = errors.New("Enter a question.")
