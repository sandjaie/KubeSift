/*
Purpose: Test investigation review and lifecycle using local fakes.
Used by: Investigation regression tests.
Responsibilities: Prevent stale routes and double starts from issuing work.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"context"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"net/http"
	"sync/atomic"
	"testing"
)

type agentFixtureAccess struct {
	revision      atomic.Int32
	changeOnRead  bool
	ctx           context.Context
	reads, checks atomic.Int32
	stale         bool
}

func (f *agentFixtureAccess) Lifetime(t ChatTarget, s inv.Scope) (context.Context, error) {
	return f.ctx, nil
}
func (f *agentFixtureAccess) ValidateSelection(ctx context.Context, s inv.Scope) error {
	f.checks.Add(1)
	if f.stale {
		return inv.ErrStale
	}
	return nil
}
func (f *agentFixtureAccess) Read(ctx context.Context, a *inv.Run, r inv.Read) (inv.Snapshot, error) {
	f.reads.Add(1)
	if f.changeOnRead {
		f.revision.Store(1)
	}
	return inv.Snapshot{Target: "private", Result: inv.Result{ID: "E1", Source: r.Action}}, nil
}
func agentFixture(t *testing.T) (*Chats, *Service, *agentFixtureAccess, Investigation) {
	a, _, s, _ := chatFixture(t)
	f := &agentFixtureAccess{ctx: context.Background()}
	a.SetAgentAccess(f)
	v, e := a.Open(ChatTarget{Cluster: identity.Target})
	if e != nil {
		t.Fatal(e)
	}
	q := Investigation{ThreadID: v.ThreadID, Model: "model", Question: "investigate", Scope: inv.Scope{Connection: model.ConnectionRef{ID: "local", Generation: 1}, Namespace: "shop"}}
	return a, s, f, q
}
func TestAgentReview(t *testing.T) {
	a, s, f, q := agentFixture(t)
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls.Add(1); return sse(agentText), nil })
	v, e := a.ReviewInvestigation(q)
	if e != nil || f.checks.Load() != 0 || calls.Load() != 0 {
		t.Fatal(e)
	}
	changed := q
	changed.Scope.Connection.Generation++
	if _, e = a.StartInvestigation(changed, v.ID); e == nil {
		t.Fatal("changed")
	}
	f.stale = true
	if _, e = a.StartInvestigation(q, v.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = a.StartInvestigation(q, v.ID); e == nil {
		t.Fatal("double start")
	}
	settled(t, a, q.ThreadID)
	if calls.Load() != 0 || f.reads.Load() != 0 {
		t.Fatal("stale dispatch")
	}
}

func (f *agentFixtureAccess) HistoryRevision(model.ConnectionRef) (string, error) {
	if f.revision.Load() == 0 {
		return "", nil
	}
	return "other", nil
}
func TestAgentHistoryRevision(t *testing.T) {
	a, s, f, q := agentFixture(t)
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		f.revision.Store(0)
		return sse(claudeCall), nil
	})
	v, e := a.ReviewInvestigation(q)
	if e != nil {
		t.Fatal(e)
	}
	f.revision.Store(1)
	if _, e = a.StartInvestigation(q, v.ID); e == nil {
		t.Fatal("accepted newly configured history")
	}
	startAgent(t, a, q)
	x := settled(t, a, q.ThreadID)
	if calls.Load() != 1 || f.reads.Load() != 0 || x.Problem == "" {
		t.Fatal("source changed during stream", x)
	}
}

func TestAgentHistoryChangeAfterRead(t *testing.T) {
	a, s, f, q := agentFixture(t)
	f.changeOnRead = true
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return sse(claudeCall), nil
		}
		return sse(agentText), nil
	})
	startAgent(t, a, q)
	x := settled(t, a, q.ThreadID)
	if calls.Load() != 1 || f.reads.Load() != 1 || x.Problem == "" {
		t.Fatal("submitted evidence after history changed", x)
	}
}
