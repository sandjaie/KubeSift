/*
Purpose: Bind a single reviewed investigation to a live cluster conversation.
Used by: KubeSift read-only investigations.
Responsibilities: Reserve a bounded run, retain local snapshots and expose exact scoped decisions.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"slices"
	"time"
)

type AgentAccess interface {
	HistoryRevision(model.ConnectionRef) (string, error)
	Lifetime(ChatTarget, inv.Scope) (context.Context, error)
	ValidateSelection(context.Context, inv.Scope) error
	Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error)
}

func (a *Chats) SetAgentAccess(access AgentAccess) { a.access = access }

type Review struct {
	Capabilities Capabilities `json:"capabilities"`
	ID           string       `json:"id"`
	Payload      Payload      `json:"payload"`
	Scope        inv.Scope    `json:"scope"`
	Endpoint     Endpoint     `json:"endpoint"`
	Sharing      string       `json:"sharing"`
}
type RunView struct {
	Depth                string        `json:"depth"`
	RemainingCalls       int           `json:"remainingCalls"`
	RemainingSubmissions int           `json:"remainingSubmissions"`
	Deadline             string        `json:"deadline"`
	StopReason           string        `json:"stopReason"`
	ScopeLabel           string        `json:"scopeLabel"`
	Activity             []string      `json:"activity"`
	Pending              *inv.Decision `json:"pending"`
	EvidenceIDs          []string      `json:"evidenceIDs"`
	Steps                int           `json:"steps"`
	Partial              bool          `json:"partial"`
	Unverified           bool          `json:"unverified"`
}

func (r *RunView) copy() *RunView {
	if r == nil {
		return nil
	}
	v := *r
	v.Activity = slices.Clone(r.Activity)
	v.EvidenceIDs = slices.Clone(r.EvidenceIDs)
	if r.Pending != nil {
		d := *r.Pending
		v.Pending = &d
	}
	return &v
}

type EvidenceView struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Target  string `json:"target"`
	At      string `json:"at"`
	Partial bool   `json:"partial"`
	Body    string `json:"body"`
	Local   string `json:"local"`
}
type record struct {
	steps    []Payload
	evidence map[string]EvidenceView
	bytes    int
}

func (a *Chats) Evidence(id, req, eid string) (EvidenceView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.threads[id]; t != nil {
		if r := t.records[req]; r != nil {
			if v, ok := r.evidence[eid]; ok {
				return v, nil
			}
		}
	}
	return EvidenceView{}, reviewAgain
}
func (a *Chats) SentStep(id, req string, index int) (Payload, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.threads[id]; t != nil {
		if r := t.records[req]; r != nil && index >= 0 && index < len(r.steps) {
			return r.steps[index], nil
		}
	}
	return Payload{}, reviewAgain
}
func (a *Chats) DecideRead(id, req, decision string, allow bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.threads[id]
	if t == nil || t.ActiveRequestID != req || t.decision == nil {
		return reviewAgain
	}
	r := t.Turns[len(t.Turns)-1].Run
	if r.Pending == nil || r.Pending.ID != decision {
		return reviewAgain
	}
	t.decision <- allow
	t.decision = nil
	r.Pending = nil
	return nil
}

// Reserve the Quick transcript, inventory pages and local snapshots up front.
const agentBudget = 3 << 20

func (a *Chats) ReviewInvestigation(q Investigation) (Review, error) {
	v, _, e := a.prepareAgent(q, "", false)
	return v, e
}
func (a *Chats) StartInvestigation(q Investigation, id string) (ChatView, error) {
	_, v, e := a.prepareAgent(q, id, true)
	return v, e
}
func (a *Chats) prepareAgent(q Investigation, id string, start bool) (review Review, v ChatView, err error) {
	l := depthLimits(q.Depth)
	if l.calls == 0 || a.access == nil || q.Scope.Validate() != nil {
		return review, v, inv.ErrInvalid
	}
	if p := q.Scope.Selection; p != nil {
		x := *p
		q.Scope.Selection = &x
	}
	prior, e := a.View(q.ThreadID)
	if e != nil || prior.Target.General {
		return review, v, routeChanged
	}
	life, e := a.access.Lifetime(prior.Target, q.Scope)
	if e != nil || life == nil || life.Err() != nil {
		return review, v, routeChanged
	}
	history, e := a.access.HistoryRevision(q.Scope.Connection)
	if e != nil {
		return review, v, routeChanged
	}
	err = a.withRoutes(context.Background(), func(c Config, ids []Identity) error {
		t := a.threads[q.ThreadID]
		if t == nil || t.ActiveRequestID != "" || t.Status == "blocked" || t.Target != prior.Target || life.Err() != nil {
			return routeChanged
		}
		b, e := t.bound.recheck(c, ids)
		if e != nil {
			return e
		}
		if len(t.Turns) >= 256 || a.used+l.reserve > sessionLimit {
			return capacity
		}
		caps := a.caps.lookup(b, q.Model)
		if caps.Streaming == "unsupported" {
			return noStream
		}
		if caps.Tools == "unsupported" {
			return noTools
		}
		q.reviewedAt = time.Now().UTC().Truncate(time.Second)
		if start {
			q.reviewedAt = t.expires.Add(-5 * time.Minute)
		}
		registry := nativeRegistry(a.access)
		p, e := agentRequest(b, q, registry, nil, l.calls)
		if e != nil {
			return e
		}
		data, e := json.Marshal([]any{q.ThreadID, t.Version, b.target(), b.route, b.endpoint, q.Scope, q.Depth, q.Hints, history, registry.routes(), p.body})
		if e != nil {
			return reviewAgain
		}
		digest := sha256.Sum256(data)
		if !start {
			t.digest = digest
			t.review = model.ID()
			t.expires = q.reviewedAt.Add(5 * time.Minute)
			review = Review{Capabilities: caps, ID: t.review, Payload: Payload{t.review, string(p.body), 0, q.Model, p.url}, Scope: q.Scope, Endpoint: b.endpoint, Sharing: "Names and namespaces can identify infrastructure. Discovery, identity, creation and start times, CPU and memory limits, ports, autoscaling targets, endpoint readiness, status codes, conditions, counts, relationships, event codes, captured Helm status, log availability and metrics may be sent. Log text stays local."}
			return nil
		}
		if id == "" || id != t.review || t.digest != digest || time.Now().After(t.expires) {
			return reviewAgain
		}
		if b.endpoint.BaseURL != providers[b.endpoint.Provider].base && (q.ConfirmedEndpoint == nil || *q.ConfirmedEndpoint != b.endpoint) {
			return errors.New("Confirm the gateway and authentication method.")
		}
		t.bound = b
		t.Route = b.route
		t.Target = b.target()
		t.review = ""
		t.Problem = ""
		t.Omitted = 0
		t.ActiveRequestID = model.ID()
		t.reserved = l.reserve
		t.charge += l.reserve
		a.used += l.reserve
		ctx, cancel := context.WithTimeout(life, l.duration)
		deadline, _ := ctx.Deadline()
		t.cancel = cancel
		t.event(t.ActiveRequestID)
		v = t.view()
		a.workers.Add(1)
		w := agentWorker{registry: registry, a: a, ctx: ctx, q: q, b: b, id: t.ActiveRequestID, run: inv.NewRunUntil(q.Scope, deadline, q.Hints.Container)}
		w.run.HistoryRevision = history
		w.run.HistoryWindow, w.run.HistoryEnd = q.Hints.Window, q.reviewedAt
		go w.execute(p)
		return nil
	})
	return
}
