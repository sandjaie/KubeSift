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

type RunView struct {
	Excerpt              *ExcerptPreview `json:"excerpt,omitempty"`
	Plan                 *PlanView       `json:"plan,omitempty"`
	ReadStarted          bool            `json:"readStarted,omitempty"`
	Depth                string          `json:"depth"`
	RemainingCalls       int             `json:"remainingCalls"`
	RemainingSubmissions int             `json:"remainingSubmissions"`
	Deadline             string          `json:"deadline"`
	StopReason           string          `json:"stopReason"`
	ScopeLabel           string          `json:"scopeLabel"`
	Activity             []string        `json:"activity"`
	Pending              *inv.Decision   `json:"pending"`
	EvidenceIDs          []string        `json:"evidenceIDs"`
	Steps                int             `json:"steps"`
	Partial              bool            `json:"partial"`
	Unverified           bool            `json:"unverified"`
}

func (r *RunView) copy() *RunView {
	if r == nil {
		return nil
	}
	v := *r
	if r.Excerpt != nil {
		p := *r.Excerpt
		p.EventItems = slices.Clone(p.EventItems)
		v.Excerpt = &p
	}
	if r.Plan != nil {
		plan := *r.Plan
		plan.Steps = slices.Clone(r.Plan.Steps)
		plan.Outline = slices.Clone(r.Plan.Outline)
		v.Plan = &plan
	}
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
	excerpt      *excerptDecision
	sources      map[string]excerptSource
	continuation *continuation
	pending      *decision
	planBytes    int
	steps        []Payload
	evidence     map[string]EvidenceView
	bytes        int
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
