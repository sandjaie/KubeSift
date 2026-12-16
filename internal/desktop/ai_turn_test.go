/*
Purpose: Check the native chat bridge.
Used by: KubeSift Ask AI.
Responsibilities: Keep unsupported targets and live scopes out of dispatch.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package desktop

import (
	"github.com/sandjaie/KubeSift/internal/ai"
	"testing"
)

func TestTurnBridge(t *testing.T) {
	s, target, _ := chatDesktop(t)
	workspace := ai.ChatTarget{Cluster: target}
	state, e := s.CheckChatTarget(workspace)
	if e != nil || state.Code != "ready" {
		t.Fatal(state, e)
	}
	v, e := s.OpenChat(workspace)
	if e != nil {
		t.Fatal(e)
	}
	q := ai.TurnInput{ThreadID: v.ThreadID, Version: v.Version, Workspace: workspace, Model: v.Model, Question: "what is a pod?"}
	if x, e := s.CheckTurn(q); e != nil || x.Code != "ready" {
		t.Fatal(x, e)
	}
	q.AllowReads = true
	r, e := s.PrepareTurn(q)
	if e != nil || r.ID != "" || r.State.Code != "missingScope" {
		t.Fatal(r.State, e)
	}
	if x, e := s.StartTurn(q, "bad", true); e != nil || x.State.Code != "missingScope" {
		t.Fatal(x.State, e)
	}
	workspace.Cluster.SnapshotID = "stale"
	if state, _ = s.CheckChatTarget(workspace); state.Code != "staleRoute" {
		t.Fatal(state)
	}
}
