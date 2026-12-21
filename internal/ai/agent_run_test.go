/*
Purpose: Verify correlated tools and evidence isolation.
Used by: Investigation regression tests.
Responsibilities: Exercise loop budgets, ordinary replay, Stop and deletion.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"context"
	"fmt"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func startAgent(t *testing.T, a *Chats, q Investigation) string {
	v, e := a.ReviewInvestigation(q)
	if e != nil {
		t.Fatal(e)
	}
	x, e := a.StartInvestigation(q, v.ID)
	if e != nil {
		t.Fatal(e)
	}
	return x.ActiveRequestID
}
func TestAgentLoop(t *testing.T) {
	a, s, f, q := agentFixture(t)
	var calls atomic.Int32
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return sse(claudeCall), nil
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "private") || !strings.Contains(string(b), "E1") {
			t.Error("disclosure or missing evidence")
		}
		return sse(agentText), nil
	})
	id := startAgent(t, a, q)
	v := settled(t, a, q.ThreadID)
	if f.reads.Load() != 1 || calls.Load() != 2 || len(v.Turns) != 1 || v.Turns[0].Status != "complete" || v.Turns[0].Run.Unverified {
		t.Fatal(v)
	}
	if x, e := a.Evidence(q.ThreadID, id, "E1"); e != nil || x.Target != "private" {
		t.Fatal(e)
	}
	if _, e := a.Evidence(q.ThreadID, id, "E2"); e == nil {
		t.Fatal("forged")
	}
	if _, e := a.SentStep(q.ThreadID, id, 1); e != nil {
		t.Fatal(e)
	}
	x, _ := a.Preview(Submission{ThreadID: q.ThreadID, Question: "next", Model: q.Model})
	if strings.Contains(x.Body, "Observed") {
		t.Fatal("replay")
	}
	if _, e := a.Preview(Submission{ThreadID: q.ThreadID, RetryID: id}); e == nil {
		t.Fatal("retry")
	}
	a.Delete(q.ThreadID)
	if _, e := a.Evidence(q.ThreadID, id, "E1"); e == nil {
		t.Fatal("deleted")
	}
}
func TestAgentIsolation(t *testing.T) {
	a, s, _, q := agentFixture(t)
	entered := make(chan struct{})
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		return sse(agentText), nil
	})
	id := startAgent(t, a, q)
	<-entered
	a.Stop(q.ThreadID, id)
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	if v.Turns[0].Answer != "" || v.Turns[0].Status != "cancelled" {
		t.Fatal(v)
	}
}
func TestAgentLimits(t *testing.T) {
	a, s, f, q := agentFixture(t)
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		i := calls.Add(1)
		return sse(strings.Replace(claudeCall, "first", fmt.Sprint(i), 1)), nil
	})
	startAgent(t, a, q)
	v := settled(t, a, q.ThreadID)
	if f.reads.Load() != 8 || calls.Load() != 9 || v.Problem == "" {
		t.Fatal(v)
	}
	a.mu.Lock()
	a.used = sessionLimit
	a.mu.Unlock()
	if _, e := a.ReviewInvestigation(q); e != capacity {
		t.Fatal(e)
	}
}

func TestAgentDecisionLifetime(t *testing.T) {
	a, _, _, q := agentFixture(t)
	a.mu.Lock()
	th := a.threads[q.ThreadID]
	base := a.used
	ctx, cancel := context.WithCancel(context.Background())
	th.cancel = cancel
	th.ActiveRequestID = "request"
	th.reserved = agentBudget
	th.charge += agentBudget
	a.used += agentBudget
	w := agentWorker{run: inv.NewRun(q.Scope), ctx: ctx, a: a, id: "request", q: q, b: th.bound}
	a.mu.Unlock()
	ch := make(chan bool, 1)
	if e := w.update(func(t *thread, _ *record, v *Turn) { t.decision = ch; v.Run.Pending = &inv.Decision{ID: "pending"} }); e != nil {
		t.Fatal(e)
	}
	v, _ := a.View(q.ThreadID)
	v.Turns[0].Run.Pending.ID = "modified"
	if a.DecideRead(q.ThreadID, "request", "modified", true) == nil || a.DecideRead(q.ThreadID, "request", "pending", false) != nil || <-ch || a.DecideRead(q.ThreadID, "request", "pending", true) == nil {
		t.Fatal("decision replay")
	}
	if current, _ := a.View(q.ThreadID); current.Turns[0].Run.ReadStarted {
		t.Fatal("decline counted as dispatch")
	}
	if e := w.update(func(t *thread, _ *record, v *Turn) { t.decision = ch; v.Run.Pending = &inv.Decision{ID: "second"} }); e != nil {
		t.Fatal(e)
	}
	a.Stop(q.ThreadID, "request")
	used := a.used
	a.Stop(q.ThreadID, "request")
	if ctx.Err() == nil || used != a.used || a.used <= base || a.used >= base+agentBudget || a.DecideRead(q.ThreadID, "request", "second", true) == nil {
		t.Fatal("stale decision or reservation")
	}
	a.Delete(q.ThreadID)
	if a.used != base-(maxRequest+320) {
		t.Fatal("release", base, a.used)
	}
}

func TestSiftFindingMalformedRead(t *testing.T) {
	for _, mode := range []string{"correct", "repeat", "mutation", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			a, s, f, q := agentFixture(t)
			var n atomic.Int32
			s.transport = transport(func(r *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(r.Body)
				i := n.Add(1)
				if i > 1 && (strings.Contains(string(raw), "rejected-value") || i == 2 && !strings.Contains(string(raw), "invalid read")) {
					t.Error("missing correction or raw invalid call replayed")
				}
				if mode == "correct" && i > 1 {
					if i == 2 {
						return sse(strings.Replace(claudeCall, "first", "fixed", 1)), nil
					}
					return sse(agentText), nil
				}
				name := "inspect"
				if mode == "mutation" {
					name = "propose_change"
				} else if mode == "unknown" {
					name = "unknown"
				}
				return sse(strings.ReplaceAll(proposalStream("claude", `{"ref":"selected","name":"rejected-value"}`, false), "propose_change", name)), nil
			})
			startAgent(t, a, q)
			v := settled(t, a, q.ThreadID)
			if mode == "correct" {
				if n.Load() != 3 || f.reads.Load() != 1 || v.Problem != "" || v.Turns[0].Run.RemainingCalls != 6 {
					t.Fatal(n.Load(), f.reads.Load(), v.Problem)
				}
			} else {
				want := int32(1)
				if mode == "repeat" {
					want = 2
				}
				if n.Load() != want || f.reads.Load() != 0 || v.Problem == "" {
					t.Fatal(n.Load(), f.reads.Load(), v.Problem)
				}
			}
		})
	}
}
