/*
Purpose: Keep one actionable plan step in the originating conversation.
Used by: The Sift worker and native operation dialogs.
Responsibilities: Bind a native preview to one step, consume it once and revoke unused previews.
Important: Only the plan view crosses the chat bridge. Never invoke native callbacks under the chat lock.
*/
package ai

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/operation"
)

type PlanKey struct {
	ThreadID  string `json:"threadID"`
	RequestID string `json:"requestID"`
	StepID    string `json:"stepID"`
	Revision  int    `json:"revision"`
}

type PlanStep struct {
	ResultID string `json:"resultID,omitempty"` // Local Operation results only.
	Summary  string `json:"summary"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Effect   string `json:"effect"`
}

type PlanView struct {
	Submitted   bool       `json:"submitted"`
	Detail      string     `json:"detail"`
	EvidenceID  string     `json:"evidenceID"`
	Key         PlanKey    `json:"key"`
	Goal        string     `json:"goal"`
	Outline     []string   `json:"outline,omitempty"`
	Steps       []PlanStep `json:"steps"`
	Current     int        `json:"current"`
	Target      string     `json:"target"`
	Action      string     `json:"action"`
	Reason      string     `json:"reason"`
	State       string     `json:"state"`
	Effect      string     `json:"effect"`
	CanReview   bool       `json:"canReview"`
	CanReject   bool       `json:"canReject"`
	CanContinue bool       `json:"canContinue"`
}

func (p *PlanView) setState(state string) {
	p.State = state
	p.Steps[p.Current].State = state
	p.CanReview = state == "Review needed" || state == "Paused"
	p.CanReject = p.CanReview
}

type ReviewTarget struct {
	Plural, DraftID string
	Suggested       [32]byte
	Proposal        Proposal
	Scope           inv.Scope
	Resource        kube.ResourceRef
}

type HelmCheck struct {
	Driver, Revision string
	KeepHistory      bool
}
type NativeReview struct {
	Preflight     func() error
	Helm          HelmCheck
	Comparison    ConfigurationCheck
	DraftID       string
	Template      [32]byte
	PreviewID     string
	Action, Token string
	ExpiresAt     time.Time
	Revoke        func()
	InputChanged  bool
}

type ConfigurationCheck struct {
	Fields, Ownership [32]byte
	ExpiresAt         time.Time
}

type Receipt struct {
	// The local review can override the proposed count. Never serialize this to a provider.
	Scale                   *ScaleCounts `json:"-"`
	Helm                    HelmCheck
	Comparison              ConfigurationCheck
	Template                [32]byte
	Action, ResultID, State string
	FailureCode             string
	InputChanged            bool
}

type ScaleCounts struct{ Before, Requested int32 }

func (p *PlanView) applyCounts(r Receipt) {
	if p.Action == "scale" && r.Scale != nil {
		p.Steps[p.Current].Summary = fmt.Sprintf("Scale %s from %d to %d replicas", p.Target, r.Scale.Before, r.Scale.Requested)
	}
}

func (r Receipt) failureReason() string {
	switch r.FailureCode {
	case "busy":
		return "Not submitted. Another operation is already in progress or the execution limit was reached."
	case "expired", "invalid_token":
		return "Not submitted. The review expired or is unavailable."
	case "acknowledgement":
		return "Not submitted. The required confirmation did not match."
	case "cancelled":
		return "Not submitted. The operation service closed."
	}
	return "Not submitted. The native review could not be confirmed."
}

type decision struct {
	previewID string
	worker    *agentWorker
	target    ReviewTarget
	ready     chan Receipt
	handle    string
	review    NativeReview
	expiry    *time.Timer
	claimed   bool
}

func (d *decision) detach() func() {
	if d.expiry != nil {
		d.expiry.Stop()
		d.expiry = nil
	}
	revoke := d.review.Revoke
	d.handle, d.review = "", NativeReview{}
	return revoke
}

func (a *Chats) pendingLocked(k PlanKey) (*decision, *PlanView) {
	t := a.threads[k.ThreadID]
	if t == nil || k.RequestID == "" || t.ActiveRequestID != k.RequestID {
		return nil, nil
	}
	r := t.records[k.RequestID]
	if r == nil || r.pending == nil || r.pending.worker.ctx.Err() != nil {
		return nil, nil
	}
	p := t.Turns[len(t.Turns)-1].Run.Plan
	if p == nil || p.Key != k {
		return nil, nil
	}
	return r.pending, p
}

// Check potentially blocking identity reads outside the lock, then recheck
// the route, lifetime and decision together at the point of use.
func (a *Chats) withReview(k PlanKey, fn func(*decision, *PlanView) error) error {
	a.mu.Lock()
	d, _ := a.pendingLocked(k)
	a.mu.Unlock()
	if d == nil {
		return reviewAgain
	}
	if err := d.worker.validate(); err != nil {
		return err
	}
	var result error
	err := d.worker.update(func(_ *thread, _ *record, _ *Turn) {
		current, p := a.pendingLocked(k)
		if current != d || d.claimed || !p.CanReview {
			result = reviewAgain
			return
		}
		result = fn(d, p)
	})
	if err != nil {
		return err
	}
	return result
}

func (a *Chats) ReviewTarget(k PlanKey) (ReviewTarget, error) {
	var target ReviewTarget
	err := a.withReview(k, func(d *decision, _ *PlanView) error {
		target = d.target
		target.Scope = cloneScope(target.Scope)
		target.Proposal.Changes = slices.Clone(target.Proposal.Changes)
		target.Proposal.Steps = slices.Clone(target.Proposal.Steps)
		if v := target.Proposal.Replicas; v != nil {
			x := *v
			target.Proposal.Replicas = &x
		}
		if v := target.Proposal.Revision; v != nil {
			x := *v
			target.Proposal.Revision = &x
		}
		return nil
	})
	return target, err
}

func (a *Chats) BindDraft(k PlanKey, id string, digest [32]byte) error {
	return a.withReview(k, func(d *decision, _ *PlanView) error {
		if !d.target.Proposal.Configuration() || id == "" || d.handle != "" {
			return reviewAgain
		}
		d.previewID = ""
		d.target.DraftID, d.target.Suggested = id, digest
		return nil
	})
}

func (a *Chats) BindReview(k PlanKey, r NativeReview) (string, error) {
	var handle string
	var old func()
	err := a.withReview(k, func(d *decision, p *PlanView) error {
		if d.target.Proposal.Configuration() && (r.DraftID == "" || d.target.DraftID != r.DraftID) {
			return reviewAgain
		}
		if d.previewID != r.PreviewID || r.Token == "" || r.Action != p.Action || r.Revoke == nil || !time.Now().Before(r.ExpiresAt) {
			return reviewAgain
		}
		old = d.detach()
		d.previewID = ""
		handle = model.ID()
		d.handle, d.review = handle, r
		d.expiry = time.AfterFunc(time.Until(r.ExpiresAt), func() {
			a.dismiss(k, false, handle)
		})
		return nil
	})
	if old != nil {
		old()
	}
	if err != nil && r.Revoke != nil {
		r.Revoke()
	}
	return handle, err
}

func (a *Chats) ClaimReview(k PlanKey, handle string) (NativeReview, error) {
	var claimed NativeReview
	err := a.withReview(k, func(d *decision, p *PlanView) error {
		if handle == "" || handle != d.handle || !time.Now().Before(d.review.ExpiresAt) {
			return reviewAgain
		}
		claimed = d.review
		d.claimed = true
		d.detach()
		t := a.threads[k.ThreadID]
		rec := t.records[k.RequestID]
		rec.continuation = &continuation{key: k, target: d.target, binding: t.memory.key, actions: slices.Clone(d.worker.registry.actionNames())}
		rec.bytes += 12288
		p.Submitted = true
		p.setState("Submitting")
		return nil
	})
	return claimed, err
}

func (a *Chats) DismissReview(k PlanKey, reject bool) error {
	return a.dismiss(k, reject, "")
}

func (a *Chats) dismiss(k PlanKey, reject bool, expired string) error {
	a.mu.Lock()
	d, p := a.pendingLocked(k)
	if d == nil || d.claimed || !p.CanReview || expired != "" && d.handle != expired {
		a.mu.Unlock()
		return reviewAgain
	}
	revoke := d.detach()
	if reject {
		p.setState("Rejected")
		d.ready <- Receipt{Action: p.Action, State: "declined"}
	} else {
		p.Key.StepID = model.ID()
		p.setState("Paused")
	}
	ev := a.threads[k.ThreadID].event(k.RequestID)
	a.mu.Unlock()
	if revoke != nil {
		revoke()
	}
	a.emit(ev)
	return nil
}

func (a *Chats) RecordAction(k PlanKey, r Receipt) error {
	a.mu.Lock()
	t := a.threads[k.ThreadID]
	if t == nil || t.records[k.RequestID] == nil {
		a.mu.Unlock()
		return reviewAgain
	}
	c := t.records[k.RequestID].continuation
	if c == nil || k.StepID == "" || c.key != k || c.receipt.Action != "" || c.target.Proposal.Action != r.Action {
		a.mu.Unlock()
		return reviewAgain
	}
	// A submission can outlive its turn. Preserve its private result link
	// for explicit Continue without publishing any late chat activity.
	c.receipt = r
	d, p := a.pendingLocked(k)
	if d == nil {
		a.mu.Unlock()
		return nil
	}
	p.applyCounts(r)
	p.setState(r.State)
	p.Steps[p.Current].ResultID = r.ResultID
	if r.State == "failed" {
		p.Submitted = slices.ContainsFunc(p.Steps, func(s PlanStep) bool { return s.ResultID != "" })
		p.Detail = r.failureReason()
		p.Steps[p.Current].Reason = p.Detail
	}
	d.ready <- r
	ev := a.threads[k.ThreadID].event(k.RequestID)
	a.mu.Unlock()
	a.emit(ev)
	return nil
}

// ActionResultID resolves a late native receipt only for its original step.
func (a *Chats) ActionResultID(k PlanKey) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.threads[k.ThreadID]
	if t == nil || k.StepID == "" || t.records[k.RequestID] == nil {
		return ""
	}
	c := t.records[k.RequestID].continuation
	if c == nil || c.key != k {
		return ""
	}
	return c.receipt.ResultID
}

func newPlan(k PlanKey, prior *PlanView, target ReviewTarget) *PlanView {
	q, ref := target.Proposal, target.Resource
	v := &PlanView{Key: k, Goal: q.Goal, Action: q.Action, Reason: q.Reason, Target: ref.Kind + " " + strings.TrimPrefix(ref.Namespace+"/"+ref.Name, "/")}
	// A model step can describe a read or a later check. Only the
	// locally identified scale gets a decision, receipt and observation.
	if q.Action == "scale" && q.Replicas != nil {
		if len(q.Steps) > 1 {
			v.Outline = slices.Clone(q.Steps)
		}
		v.Goal = "Scale workload"
		q.Steps = []string{fmt.Sprintf("Scale %s to %d replicas", v.Target, *q.Replicas)}
		q.Current = 0
	}
	if prior != nil {
		v.Submitted = prior.Submitted
		v.Key.Revision = prior.Key.Revision + 1
		for _, step := range prior.Steps {
			if step.State == "Planned" {
				if slices.Contains(q.Steps[q.Current:], step.Summary) {
					continue
				}
				step.State, step.Reason = "Skipped", q.Reason
			}
			v.Steps = append(v.Steps, step)
		}
	}
	for i, summary := range q.Steps {
		if i < q.Current && (slices.ContainsFunc(v.Steps, func(s PlanStep) bool { return s.Summary == summary }) || prior != nil && slices.Contains(prior.Outline, summary)) {
			continue
		}
		step := PlanStep{Summary: summary, State: "Planned"}
		if i < q.Current {
			step.State, step.Reason = "Skipped", q.Reason
		}
		if i == q.Current {
			v.Current = len(v.Steps)
			step.Reason = q.Reason
		}
		v.Steps = append(v.Steps, step)
	}
	v.setState("Review needed")
	return v
}

func (t ReviewTarget) actionKey() string {
	r := t.Resource
	if t.Proposal.OpenShift() && r.UID == "" {
		return t.Proposal.Action + "/" + r.Namespace + "/" + r.Name
	}
	if t.Proposal.HelmAction() != "" {
		return t.Proposal.Action + "/" + r.Namespace + "/" + r.Name
	}
	if t.Proposal.Action == "create" {
		return "create/" + r.APIVersion + "/" + r.Kind + "/" + r.Namespace + "/" + r.Name
	}
	return t.Proposal.Action + "/" + r.UID
}

func (w *agentWorker) propose(q Proposal, remaining *int) ([]byte, error) {
	ref, err := w.run.ActionRef(q.Ref)
	if q.OpenShift() {
		ref, err = q.openShiftRef(w.q.Scope, ref, err)
	}
	if q.HelmAction() != "" {
		s := w.q.Scope
		if !s.ClusterWide && s.Namespace != q.Namespace {
			return []byte(`{"state":"outside scope"}`), nil
		}
		ref = kube.ResourceRef{Connection: s.Connection, Namespace: q.Namespace, Kind: "HelmRelease", Name: q.Name}
		err = nil
	}
	if q.Action == "create" {
		s := w.q.Scope
		if !s.ClusterWide && (s.Namespace == "" || s.Namespace != q.Namespace) {
			return []byte(`{"state":"outside scope"}`), nil
		}
		ref = kube.ResourceRef{Connection: s.Connection, Namespace: q.Namespace, Kind: q.Kind, APIVersion: q.APIVersion, Name: q.Name}
		err = nil
	}
	if err != nil {
		return []byte(`{"state":"outside scope or expired reference"}`), nil
	}
	if ref.Kind == "Secret" && len(q.Changes) > 0 {
		return nil, invalidCall
	}
	target := ReviewTarget{Plural: w.run.ActionPlural(q.Ref), Proposal: q, Scope: w.q.Scope, Resource: ref}
	if !q.OpenShift() && q.HelmAction() == "" && !q.Configuration() && !target.AllowsNode() && !operation.SupportsWorkloadAction(q.Action, ref) {
		return []byte(`{"state":"unsupported action for this target or scope"}`), nil
	}
	key := target.actionKey()
	if w.rejected[key] {
		return []byte(`{"state":"already rejected"}`), nil
	}
	d := &decision{worker: w, target: target, ready: make(chan Receipt, 1)}
	k := PlanKey{ThreadID: w.q.ThreadID, RequestID: w.id, StepID: model.ID(), Revision: 1}
	if err := w.update(func(t *thread, r *record, v *Turn) {
		t.excludeMemory(w.id)
		plan := newPlan(k, v.Run.Plan, target)
		r.continuation = nil
		r.pending = d
		v.Run.Plan = plan
		data, _ := json.Marshal(plan)
		r.bytes += len(data) - r.planBytes + 512
		r.planBytes = len(data)
	}); err != nil {
		return nil, err
	}
	defer func() {
		w.a.mu.Lock()
		revoke := d.detach()
		if t := w.a.threads[w.q.ThreadID]; t != nil {
			if r := t.records[w.id]; r != nil && r.pending == d {
				r.pending = nil
			}
		}
		w.a.mu.Unlock()
		if revoke != nil {
			revoke()
		}
	}()
	select {
	case <-w.ctx.Done():
		return nil, routeChanged
	case result := <-d.ready:
		if w.rejected == nil {
			w.rejected = map[string]bool{}
		}
		w.rejected[key] = true
		return w.observe(target, result, remaining, false)
	}
}

// BeginPreview invalidates earlier preparations even when their dry runs
// finish out of order. Only the matching completion may attach a token.
func (a *Chats) BeginPreview(k PlanKey) (string, error) {
	a.mu.Lock()
	d, p := a.pendingLocked(k)
	if d == nil || !p.CanReview || d.claimed {
		a.mu.Unlock()
		return "", reviewAgain
	}
	revoke := d.detach()
	id := model.ID()
	d.previewID = id
	a.mu.Unlock()
	if revoke != nil {
		revoke()
	}
	return id, nil
}

func (a *Chats) RevokePreview(k PlanKey, handle string) {
	a.mu.Lock()
	d, _ := a.pendingLocked(k)
	var revoke func()
	if d != nil && handle != "" && d.handle == handle {
		revoke = d.detach()
	}
	a.mu.Unlock()
	if revoke != nil {
		revoke()
	}
}

// EnableWorkloadReviews is called during native chat setup only.
func (a *Chats) EnableWorkloadReviews() {
	if a.observer != nil && a.registry != nil {
		a.registry.operator = true
	}
}

// AllowsNode reserves cross-namespace drain inventory for an approved cluster scope.
func (t ReviewTarget) AllowsNode() bool {
	r, s := t.Resource, t.Scope
	if !t.Proposal.Node() || r.Connection != s.Connection || r.Kind != "Node" || r.APIVersion != "v1" || r.Namespace != "" || r.UID == "" {
		return false
	}
	return s.ClusterWide || t.Proposal.Action != "drain" && s.Selection != nil && *s.Selection == r
}

// HelmToken borrows the native token for one local read or consumes the
// handle before transferring its chart back into the editor.
func (a *Chats) HelmToken(k PlanKey, handle string, revise bool) (string, error) {
	var token string
	err := a.withReview(k, func(d *decision, _ *PlanView) error {
		if handle == "" || d.handle != handle || d.target.Proposal.HelmAction() == "" || !time.Now().Before(d.review.ExpiresAt) {
			return reviewAgain
		}
		token = d.review.Token
		if revise {
			d.detach()
		}
		return nil
	})
	return token, err
}
