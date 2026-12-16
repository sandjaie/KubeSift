/*
Purpose: Exercise safe setup and recovery paths.
Used by: KubeSift Ask AI.
Responsibilities: Compare readiness, preview and dispatch without credential or network access.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReadinessMatrix(t *testing.T) {
	a, s, f, q := agentFixture(t)
	in := turnInput(a, q)
	gate := waitVault{s.vault, make(chan struct{}, 1), make(chan struct{})}
	s.vault = gate
	defer close(gate.release)
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls.Add(1); return sse(agentText), nil })
	check := func(in TurnInput, want string) {
		t.Helper()
		state, e := a.CheckTurn(in)
		r, _ := a.PrepareTurn(in)
		if e != nil || state.Code != want || r.State.Code != want {
			t.Fatal(want, state, r.State, e)
		}
		if want == "otherWorkspace" && !slices.Contains(state.Actions, "returnToChat") {
			t.Fatal("action")
		}
		if want != "ready" {
			x, e := a.StartTurn(in, r.ID, true)
			if e != nil || x.State.Code != want || x.View.ActiveRequestID != "" || r.ID != "" || r.Payload.Body != "" {
				t.Fatal(want, x.State, e)
			}
		}
	}
	check(in, "ready")
	other := in
	other.Workspace.Cluster.SourceID = "b"
	check(other, "otherWorkspace")
	missing := in
	missing.Scope = nil
	check(missing, "missingScope")
	draft := in
	old := *in.Scope
	old.Namespace = "old"
	draft.DraftScope = &old
	check(draft, "draftScopeChanged")
	offline := in
	offline.PinnedConnection = nil
	check(offline, "disconnected")
	text := TurnInput{ThreadID: in.ThreadID, Version: in.Version, Workspace: in.Workspace, Question: "explain", Model: "override"}
	check(text, "ready")
	text.Workspace = other.Workspace
	check(text, "ready")
	text.Model = ""
	check(text, "missingModel")
	b := a.threads[in.ThreadID].bound
	a.caps.observe(b, in.Model, 0, noTools)
	check(in, "noTools")
	in.Model = "another"
	check(in, "ready")
	g, _ := a.Open(ChatTarget{General: true})
	in.ThreadID = g.ThreadID
	in.Version = g.Version
	in.Workspace = g.Target
	check(in, "missingScope")
	if len(gate.entered) != 0 || f.checks.Load() != 0 || f.reads.Load() != 0 || calls.Load() != 0 {
		t.Fatal("readiness I/O")
	}
}

type unavailableVault struct {
	Vault
	puts, gets int
	failure    error
}

func (v *unavailableVault) Put(string, Credential) error      { v.puts++; return v.failure }
func (v *unavailableVault) Get(id string) (Credential, error) { v.gets++; return v.Vault.Get(id) }
func TestMissingDefaultKeychain(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failure  error
		guidance string
	}{
		{"missing", noDefaultKeychain, "Keychain Access"},
		{"locked", lockedKeychain, "Unlock"},
		{"cancelled", cancelledSave, "cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, v, c := fixture(t)
			c = apply(t, s, save(c, "prior-fixture"))
			vault := &unavailableVault{Vault: v, failure: tc.failure}
			s.vault = vault
			x := save(c, "new-fixture")
			x.ProfileID = c.DefaultID
			if _, e := s.Apply(x, guard); e != tc.failure || !strings.Contains(e.Error(), tc.guidance) {
				t.Fatal(e)
			}
			current, e := s.Snapshot()
			if e != nil || current.Revision != c.Revision || vault.puts != 1 || vault.gets != 0 || len(current.Warnings) > 0 || len(v.items) != 1 {
				t.Fatal("unexpected retry or change")
			}
			s.vault = v
			apply(t, s, x)
		})
	}
}

func TestReadinessMatrixDisabledAndMissingKey(t *testing.T) {
	a, g, s, c := chatFixture(t)
	target := ChatTarget{Cluster: identity.Target}
	apply(t, s, Change{ExpectedRevision: c.Revision, SourceRevision: SourceRevision([]Identity{identity}), Action: "assign", Target: identity.Target, Mode: "disabled"})
	if x, _ := a.CheckChatTarget(target); x.Code != "disabled" {
		t.Fatal(x)
	}
	clear(s.vault.(*fakeVault).items)
	q := TurnInput{Workspace: g.Target, ThreadID: g.ThreadID, Version: g.Version, Question: "explain", Model: g.Model}
	runTurn(t, a, q)
	v := settled(t, a, q.ThreadID)
	if v.Failure == nil || v.Failure.Code != "missingCredential" || len(v.Turns) != 0 {
		t.Fatal("missing key", v.Failure)
	}
}

func TestAssignmentReviewBeforeThread(t *testing.T) {
	a, _, s, c := chatFixture(t)
	apply(t, s, Change{ExpectedRevision: c.Revision, SourceRevision: SourceRevision([]Identity{identity}), Action: "assign", Target: identity.Target, Mode: "disabled"})
	changed := identity
	changed.Fingerprint = "replaced"
	a.guard = func(f func([]Identity) error) error { return f([]Identity{changed}) }
	state, e := a.CheckChatTarget(ChatTarget{Cluster: changed.Target})
	if e != nil || state.Code != "assignmentReview" || !slices.Contains(state.Actions, "manage") || !strings.Contains(state.Message, "assignment") {
		t.Fatal(state, e)
	}
}
