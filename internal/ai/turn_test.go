/*
Purpose: Verify one native conversation entry point.
Used by: KubeSift Ask AI.
Responsibilities: Exercise review integrity, lifetimes, read activity and single dispatch.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"context"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func turnInput(a *Chats, q Investigation) TurnInput {
	v, _ := a.View(q.ThreadID)
	return TurnInput{ThreadID: v.ThreadID, Version: v.Version, Workspace: v.Target, Model: q.Model, Question: q.Question, Scope: &q.Scope, DraftScope: &q.Scope, PinnedConnection: &q.Scope.Connection, AllowReads: true}
}
func runTurn(t *testing.T, a *Chats, q TurnInput) ChatView {
	t.Helper()
	r, e := a.PrepareTurn(q)
	if e != nil || r.ID == "" {
		t.Fatal(e, r.State)
	}
	start, e := a.StartTurn(q, r.ID, r.NeedsGateway)
	if e != nil || start.View.ActiveRequestID == "" {
		t.Fatal(e, start.State)
	}
	return start.View
}
func TestTurnPrepare(t *testing.T) {
	a, _, f, q := agentFixture(t)
	in := turnInput(a, q)
	r, e := a.PrepareTurn(in)
	if e != nil || r.ID == "" || f.checks.Load() != 0 {
		t.Fatal(e)
	}
	changed := in
	changed.ExcludeEarlier = true
	if x, _ := a.StartTurn(changed, r.ID, false); x.View.ActiveRequestID != "" {
		t.Fatal("tampered")
	}
	a.threads[q.ThreadID].expires = time.Now().Add(-time.Second)
	if x, _ := a.StartTurn(in, r.ID, false); x.View.ActiveRequestID != "" {
		t.Fatal("expired")
	}
}
func TestTurnDispatch(t *testing.T) {
	a, s, f, q := agentFixture(t)
	in := turnInput(a, q)
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls.Add(1); return sse(claudeSuccess), nil })
	r, _ := a.PrepareTurn(in)
	done := make(chan bool, 2)
	for range 2 {
		go func() { x, _ := a.StartTurn(in, r.ID, false); done <- x.View.ActiveRequestID != "" }()
	}
	if (<-done) == (<-done) {
		t.Fatal("single use")
	}
	v := settled(t, a, in.ThreadID)
	if len(v.Turns) != 1 || calls.Load() != 1 || f.reads.Load() != 0 || f.checks.Load() == 0 || v.Turns[0].Run.ReadStarted || v.Turns[0].Run.Unverified {
		t.Fatal("direct", v)
	}
}
func TestTurnLifetime(t *testing.T) {
	a, s, f, q := agentFixture(t)
	f.stale = true
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		t.Error("sent after identity loss")
		return sse(agentText), nil
	})
	runTurn(t, a, turnInput(a, q))
	v := settled(t, a, q.ThreadID)
	if v.Problem == "" || len(v.Turns) != 0 {
		t.Fatal("stale")
	}
}

type failedReader struct{ *agentFixtureAccess }

func (f failedReader) Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error) {
	return inv.Snapshot{}, inv.ErrStale
}
func TestTurnReadStarted(t *testing.T) {
	for _, fail := range []bool{false, true} {
		a, s, f, q := agentFixture(t)
		if fail {
			a.SetAgentAccess(failedReader{f})
		}
		n := 0
		s.transport = transport(func(*http.Request) (*http.Response, error) {
			n++
			if n == 1 {
				return sse(claudeCall), nil
			}
			return sse(agentText), nil
		})
		runTurn(t, a, turnInput(a, q))
		v := settled(t, a, q.ThreadID)
		if len(v.Turns) != 1 || !v.Turns[0].Run.ReadStarted {
			t.Fatal("dispatch flag", v)
		}
	}
}

func TestTurnLifetimeDuringLookup(t *testing.T) {
	a, s, f, q := agentFixture(t)
	gate := waitVault{s.vault, make(chan struct{}, 1), make(chan struct{})}
	s.vault = gate
	life, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.ctx = life
	s.transport = transport(func(*http.Request) (*http.Response, error) { t.Error("stale submission"); return sse(agentText), nil })
	runTurn(t, a, turnInput(a, q))
	<-gate.entered
	cancel()
	v := settled(t, a, q.ThreadID)
	close(gate.release)
	if len(v.Turns) > 0 || v.Problem == "" {
		t.Fatal("retained stale request")
	}
}
func TestTurnPrepareGateway(t *testing.T) {
	a, _, s, c := chatFixture(t)
	x := save(c, "synthetic-gateway")
	x.ProfileID = c.DefaultID
	x.Draft.Endpoint = Endpoint{"claude", "https://gateway.invalid/team", "bearer"}
	apply(t, s, x)
	f := &agentFixtureAccess{ctx: t.Context()}
	a.SetAgentAccess(f)
	v, e := a.Open(ChatTarget{Cluster: identity.Target})
	if e != nil {
		t.Fatal(e)
	}
	q := TurnInput{ThreadID: v.ThreadID, Version: v.Version, Workspace: v.Target, Question: "why?", Model: "m"}
	r, e := a.PrepareTurn(q)
	if e != nil || !r.NeedsGateway {
		t.Fatal("consent required")
	}
	if start, _ := a.StartTurn(q, r.ID, false); start.View.ActiveRequestID != "" {
		t.Fatal("no consent")
	}
	s.transport = transport(func(*http.Request) (*http.Response, error) { return sse(claudeSuccess), nil })
	runTurn(t, a, q)
	q.Version = settled(t, a, q.ThreadID).Version
	if r, e = a.PrepareTurn(q); e != nil || r.NeedsGateway {
		t.Fatal("repeated consent")
	}
	_, _, _, fixture := agentFixture(t)
	q.AllowReads = true
	q.Scope = &fixture.Scope
	q.PinnedConnection = &q.Scope.Connection
	q.DraftScope = q.Scope
	if r, e = a.PrepareTurn(q); e != nil || !r.NeedsGateway {
		t.Fatal("borrowed text consent", e)
	}
}
