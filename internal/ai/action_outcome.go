/*
Purpose: Verify an individual native action and resume within the original scope.
Used by: Sift's tool loop and explicit Continue turns.
Responsibilities: Charge observation reads, cite safe evidence and restrict follow-up changes.
Important: Rechecking a receipt never executes the underlying action.
*/
package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
)

type ActionObserver interface {
	Observe(context.Context, ReviewTarget, Receipt) (Observation, error)
}

type Observation struct {
	State, Effect, Detail string
	At                    time.Time
}

type continuation struct {
	key     PlanKey
	binding memoryKey
	actions []string
	target  ReviewTarget
	receipt Receipt
	plan    PlanView
}

func (a *Chats) SetActionObserver(observer ActionObserver) {
	a.observer = observer
}

func (w *agentWorker) resumeCheck(remaining *int) error {
	c := w.resume
	if err := w.validate(); err != nil {
		return err
	}
	if err := w.update(func(t *thread, r *record, v *Turn) {
		t.excludeMemory(w.id)
		plan := c.plan
		plan.applyCounts(c.receipt)
		plan.Key = PlanKey{ThreadID: t.ThreadID, RequestID: w.id, Revision: plan.Key.Revision}
		plan.CanContinue = false
		plan.Detail, plan.EvidenceID, plan.Effect = "", "", ""
		v.Run.Plan = &plan
		r.continuation = &continuation{binding: c.binding, actions: c.actions, target: c.target, receipt: c.receipt}
		data, _ := json.Marshal(plan)
		r.planBytes = len(data)
		r.bytes += len(data) + 12288
	}); err != nil {
		return err
	}
	w.rejected = map[string]bool{c.target.actionKey(): true}
	body, err := w.observe(c.target, c.receipt, remaining, true)
	if err != nil {
		return err
	}
	w.q.observation = string(body)
	return nil
}

func (w *agentWorker) observe(t ReviewTarget, r Receipt, remaining *int, resuming bool) ([]byte, error) {
	action := t.Proposal.Action
	ref := t.Resource
	facts := wire{"action": action, "state": r.State, "kind": ref.Kind, "namespace": ref.Namespace, "name": ref.Name, "inputChanged": r.InputChanged}
	if r.State == "declined" {
		w.registry.operator = false
		facts["changesAllowed"] = false
		facts["detail"] = "The user rejected the proposal. No change was submitted for this step."
	}
	if r.State == "failed" {
		facts["detail"] = r.failureReason()
		if r.InputChanged {
			w.registry.operator = false
		}
		facts["changesAllowed"] = w.registry.canPropose()
	}
	if r.State == "declined" || r.State == "failed" {
		return json.Marshal(facts)
	}
	o := Observation{State: r.State, Effect: "unverified", Detail: "verification unavailable"}
	var err error
	if *remaining > 0 && w.a.observer != nil && r.ResultID != "" {
		*remaining--
		if err = w.update(func(_ *thread, _ *record, v *Turn) {
			v.Run.RemainingCalls = *remaining
			v.Run.Activity = append(v.Run.Activity, "Check "+action+" · "+ref.Kind)
		}); err != nil {
			return nil, err
		}
		if w.ctx.Err() != nil {
			return nil, routeChanged
		}
		observed, e := w.a.observer.Observe(w.ctx, t, r)
		if e != nil {
			err = e
		} else {
			o = observed
		}
	}
	uncertain := r.State == "unknown" || r.State == "partial"
	if uncertain {
		o.State = r.State
	}
	lost := action == "delete" && (o.Detail == "absent" || o.Detail == "replaced") && t.Scope.Selection != nil && *t.Scope.Selection == ref
	canChange := !(resuming && action == "scale") && !uncertain && !r.InputChanged && (o.State == "accepted" && o.Effect == "observed" || o.State == "rejected" || o.State == "cancelled-before-send")
	if !canChange {
		w.registry.operator = false
	}
	facts["state"], facts["effect"], facts["detail"], facts["changesAllowed"] = o.State, o.Effect, o.Detail, canChange
	// The observed value may repeat a correction made only in the local dialog.
	if r.InputChanged {
		facts["detail"] = "Checked the locally reviewed change. Ask for direction before proceeding."
	}
	var id, at string
	if !o.At.IsZero() {
		w.registry.sequence++
		id = fmt.Sprintf("E%d", w.registry.sequence)
		w.recordKind(id, ref.Kind)
		at = o.At.UTC().Format(time.RFC3339)
		facts["id"], facts["at"] = id, at
	}
	body, e := json.Marshal(facts)
	if e != nil || len(body) > 8192 || safeJSON(body, "", true) != nil {
		return nil, unsafeText
	}
	// The local citation must substantiate the counts on screen. Only the
	// redacted body above goes into provider messages.
	local := body
	if action == "scale" && r.InputChanged && id != "" {
		facts["detail"] = o.Detail
		local, e = json.Marshal(facts)
		if e != nil || len(local) > 8192 || safeJSON(local, "", true) != nil {
			return nil, unsafeText
		}
	}
	if e = w.update(func(_ *thread, rec *record, v *Turn) {
		p := v.Run.Plan
		p.setState(o.State)
		p.Detail, p.Effect, p.EvidenceID = o.Detail, o.Effect, id
		p.Steps[p.Current].Effect = o.Effect
		p.Steps[p.Current].ResultID = r.ResultID
		p.CanContinue = !lost && err == nil && r.ResultID != "" && (uncertain || o.Effect != "observed" || *remaining == 0)
		if id != "" {
			rec.evidence[id] = EvidenceView{ID: id, Source: "native · " + action, Target: p.Target, At: at, Body: string(local), Partial: o.Effect != "observed" || uncertain}
			rec.bytes += len(local) + len(p.Target) + 512
			v.Run.EvidenceIDs = append(v.Run.EvidenceIDs, id)
			v.Run.Activity = append(v.Run.Activity, action+" · "+id+" · "+o.Effect)
		}
		v.Run.Partial = v.Run.Partial || uncertain || o.Effect != "observed"
	}); e != nil {
		return nil, e
	}
	if lost {
		return nil, inv.ErrStale
	}
	if resuming && err != nil {
		return nil, missingResult
	}
	return body, nil
}

// The native decision is authoritative. A provider may describe an accepted
// operation as awaiting confirmation or mistake a user rejection for an error.
func (p *PlanView) scaleAnswer() string {
	if p == nil || p.Action != "scale" {
		return ""
	}
	var text string
	switch p.State {
	case "Rejected":
		return "You rejected the scale proposal for " + p.Target + ". No scale was submitted for this step."
	case "failed":
		return p.Detail
	case "cancelled-before-send":
		text = "The scale was cancelled before submission."
	case "rejected":
		text = "The scale did not go through. Check Operation results for the reason."
	case "stale":
		text = "The reviewed workload changed. Refresh the target and prepare a new review before scaling."
	case "unknown", "partial":
		text = "The scale outcome is uncertain. Check Operation results and the current workload before considering another change."
	case "accepted":
		text = "Kubernetes accepted the scale request for " + p.Target + ". "
		switch p.Effect {
		case "observed":
			text += "The observed replica counts match the requested count."
		case "pending":
			text += "The controller or replica counts have not caught up yet."
		case "contradicted":
			text += "The latest desired count differs from the requested count."
		default:
			text += "Readiness could not be verified."
		}
	default:
		return ""
	}
	if p.EvidenceID != "" {
		text += "\n\nWorkload snapshot · " + p.Detail + " [" + p.EvidenceID + "]"
	}
	return text
}

// Keep subsequent reads separate from the receipt. Include only projected
// counts, never arbitrary provider prose, logs or unapproved event text.
func scaleReadSummary(read inv.Read, result inv.Result) string {
	label := strings.TrimSpace(read.Action + " " + read.Target.Kind + " " + read.Section)
	if read.Target.Name != "" {
		label += " · " + strings.TrimPrefix(read.Target.Namespace+"/"+read.Target.Name, "/")
	}
	if !result.At.IsZero() {
		label += " · " + result.At.UTC().Format(time.RFC3339)
	}
	if result.Partial || result.Gap != "" {
		label += " · incomplete"
	} else if read.Action == "inspect" && read.Section == "overview" && len(result.Items) > 0 {
		for _, key := range []string{"desired", "updated", "ready", "available"} {
			if count, ok := result.Items[0][key].(int32); ok {
				label += fmt.Sprintf(" · %s %d", key, count)
			}
		}
	}
	return label + " [" + result.ID + "]"
}
