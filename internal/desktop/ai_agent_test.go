/*
Purpose: Check desktop connection isolation without starting real cluster reads.
Used by: Investigation regression tests.
Responsibilities: Reject same-name contexts on different sources and stale generations.
Important: Keep private data local and use explicit targets.
*/
package desktop

import (
	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/explorer"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"testing"
)

func TestAgentDesktop(t *testing.T) {
	s, target, _ := chatDesktop(t)
	ct := ai.ChatTarget{Cluster: target}
	ref := model.ConnectionRef{ID: "fixture", Generation: 1}
	scope := inv.Scope{Connection: ref, Namespace: "shop"}
	v := explorer.ConnectionView{Ref: &ref, SourceID: target.SourceID, Context: target.Context, State: "connected", Namespace: "other"}
	if !agentMatches(ct, scope, v) {
		t.Fatal("tab switched")
	}
	for _, state := range []string{"stale", "not_connected", "review_required", "connecting"} {
		bad := v
		bad.State = state
		if agentMatches(ct, scope, bad) {
			t.Fatal(state)
		}
	}
	bad := v
	bad.SourceID = "other"
	if agentMatches(ct, scope, bad) {
		t.Fatal("same context label")
	}
	bad = v
	other := ref
	other.Generation++
	bad.Ref = &other
	if agentMatches(ct, scope, bad) {
		t.Fatal("other generation")
	}
	x, e := s.OpenChat(ct)
	if e != nil {
		t.Fatal(e)
	}
	q := ai.Investigation{ThreadID: x.ThreadID, Question: "why?", Model: x.Model, Scope: scope}
	if _, e = s.ReviewInvestigation(q); e == nil {
		t.Fatal("unbound review")
	}
	s.DeleteChat(x.ThreadID)
	if _, e = s.StartInvestigation(q, "old"); e == nil {
		t.Fatal("stale start")
	}
	if s.DecideRead(x.ThreadID, "run", "decision", true) == nil {
		t.Fatal("deleted decision")
	}
}
