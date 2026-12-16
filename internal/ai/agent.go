/*
Purpose: Bind a single reviewed investigation to a live cluster conversation.
Used by: KubeSift read-only investigations.
Responsibilities: Reserve a bounded run, retain local snapshots and expose exact scoped decisions.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"context"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"slices"
)

type AgentAccess interface {
	HistoryRevision(model.ConnectionRef) (string, error)
	Lifetime(ChatTarget, inv.Scope) (context.Context, error)
	ValidateSelection(context.Context, inv.Scope) error
	Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error)
}

func (a *Chats) SetAgentAccess(access AgentAccess) {
	a.access = access
	a.registry = nativeRegistry(access)
}

type Review struct {
	Capabilities Capabilities `json:"capabilities"`
	ID           string       `json:"id"`
	Payload      Payload      `json:"payload"`
	Scope        inv.Scope    `json:"scope"`
	Endpoint     Endpoint     `json:"endpoint"`
	Sharing      string       `json:"sharing"`
}
type RunView struct {
	ReadStarted          bool          `json:"readStarted,omitempty"`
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
func (a *Chats) prepareAgent(q Investigation, id string, start bool) (Review, ChatView, error) {
	in, ep := a.compatInput(q.ThreadID)
	in.Question, in.Model, in.Depth, in.Context = q.Question, q.Model, q.Depth, q.Hints
	in.AllowReads, in.Scope, in.DraftScope, in.PinnedConnection = true, &q.Scope, &q.Scope, &q.Scope.Connection
	stage := reviewTurn
	if start {
		stage = startTurn
	}
	r, v, e := a.prepareTurn(in, stage, id, q.ConfirmedEndpoint != nil && *q.ConfirmedEndpoint == ep)
	return Review{r.State.Capabilities, r.ID, r.Payload, q.Scope, r.Endpoint, r.Sharing}, v, e
}
