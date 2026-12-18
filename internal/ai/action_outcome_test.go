/*
Purpose: Verify fresh observation and bounded continuation after a native decision.
Used by: Sift regression tests.
Responsibilities: Count provider requests and observations and preserve uncertainty across turns.
Important: Only synthetic receipts and local model fixtures are used.
*/
package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/kube"
)

type fixtureObserver struct {
	reads          atomic.Int32
	effect, detail string
	expire         bool
}

func (o *fixtureObserver) Observe(ctx context.Context, target ReviewTarget, r Receipt) (Observation, error) {
	if o.reads.Add(1) > 1 && o.expire {
		return Observation{}, errors.New("private")
	}
	return Observation{State: r.State, Effect: o.effect, Detail: o.detail, At: time.Unix(1800000000, 0)}, nil
}

func TestOperatorContinue(t *testing.T) {
	for _, state := range []string{"unknown", "partial", "expired", "accepted", "rejected", "replaced"} {
		t.Run(state, func(t *testing.T) {
			a, s, _, q := agentFixture(t)
			a.registry.operator = true
			o := &fixtureObserver{effect: "observed", detail: "desired count observed", expire: state == "expired"}
			a.SetActionObserver(o)
			q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "checkout", UID: "original"}
			args := scaleArgs
			if state == "replaced" {
				args = strings.Replace(args, `"scale","ref":"selected","replicas":2`, `"delete","ref":"selected"`, 1)
				o.detail = "replaced"
			}
			var calls atomic.Int32
			s.transport = transport(func(r *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(r.Body)
				n := calls.Add(1)
				if strings.Contains(string(raw), "private") || strings.Contains(string(raw), "local-only") {
					t.Error("leaked native data")
				}
				if n == 1 {
					return sse(proposalStream("claude", args, false)), nil
				}
				if state == "replaced" {
					t.Error("provider request after UID loss")
				}
				if n > 2 && (strings.Contains(string(raw), "propose_change") || !strings.Contains(string(raw), "observed")) {
					t.Error("unsafe continuation")
				}
				return sse(agentText), nil
			})
			id := startAgent(t, a, q)
			p := waitPlan(t, a, q.ThreadID, 1).Plan
			var writes int
			if state == "rejected" {
				if e := a.DismissReview(p.Key, true); e != nil {
					t.Fatal(e)
				}
			} else {
				review := testReview(&atomic.Int32{})
				review.Action = p.Action
				h, e := a.BindReview(p.Key, review)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = a.ClaimReview(p.Key, h); e != nil {
					t.Fatal(e)
				}
				writes++
				outcome := state
				if state == "expired" {
					outcome = "unknown"
				}
				if state == "replaced" {
					outcome = "accepted"
				}
				if e = a.RecordAction(p.Key, Receipt{Action: p.Action, State: outcome, ResultID: "private"}); e != nil {
					t.Fatal(e)
				}
			}
			v := settled(t, a, q.ThreadID)
			run := v.Turns[0].Run
			if state == "rejected" {
				if run.Plan.CanContinue || o.reads.Load() != 0 {
					t.Fatal("continued rejected step")
				}
				return
			}
			if run.RemainingCalls != 6 || run.Plan.Effect != "observed" || o.reads.Load() != 1 {
				t.Fatal("verification", run, v.Problem)
			}
			if state == "replaced" {
				if calls.Load() != 1 || run.Plan.Detail != "replaced" || run.Plan.CanContinue {
					t.Fatal("identity loss")
				}
				return
			}
			if state == "accepted" {
				return
			}
			if !run.Plan.CanContinue {
				t.Fatal("missing Continue")
			}
			in := TurnInput{ThreadID: q.ThreadID, Model: q.Model, Workspace: v.Target, Version: v.Version, AllowReads: true, Scope: &q.Scope, PinnedConnection: &q.Scope.Connection, ContinueFrom: id}
			preview, _ := a.PrepareTurn(in)
			if preview.ID == "" {
				t.Fatal(preview.State)
			}
			start, _ := a.StartTurn(in, preview.ID, false)
			if start.State.Code != "ready" {
				t.Fatal(start.State)
			}
			last := settled(t, a, q.ThreadID)
			want := int32(3)
			if o.expire {
				want = 2
			}
			if calls.Load() != want || writes != 1 || o.reads.Load() != 2 || len(last.Turns) != 2 {
				t.Fatal("resume", calls.Load(), o.reads.Load(), last.Problem)
			}
		})
	}
	for depth, limit := range map[string]int{"quick": 8, "standard": 25, "deep": 60} {
		t.Run(depth, func(t *testing.T) {
			a, s, f, q := agentFixture(t)
			q.Depth = depth
			var calls atomic.Int32
			s.transport = transport(func(*http.Request) (*http.Response, error) {
				n := calls.Add(1)
				if int(n) > limit {
					return sse(agentText), nil
				}
				return sse(strings.Replace(claudeCall, "first", fmt.Sprint(n), 1)), nil
			})
			startAgent(t, a, q)
			a.workers.Wait()
			v, _ := a.View(q.ThreadID)
			if v.Turns[0].Run.RemainingCalls != 0 || int(calls.Load()) != limit+1 || int(f.reads.Load()) != limit {
				t.Fatal(depth, calls.Load(), f.reads.Load(), v.Problem)
			}
		})
	}
}

func TestOperatorContinueDeadline(t *testing.T) {
	a, s, _, q := agentFixture(t)
	a.registry.operator = true
	q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "checkout", UID: "original"}
	expire := make(chan struct{})
	a.turnContext = func(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		if d != 2*time.Minute {
			t.Fatal("Quick deadline", d)
		}
		timer, stop := context.WithTimeout(parent, d)
		ctx, cancel := context.WithCancelCause(timer)
		go func() {
			select {
			case <-expire:
				cancel(context.DeadlineExceeded)
			case <-ctx.Done():
			}
		}()
		return ctx, func() { cancel(context.Canceled); stop() }
	}
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return sse(proposalStream("claude", scaleArgs, false)), nil
	})
	startAgent(t, a, q)
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	var revoked atomic.Int32
	h, e := a.BindReview(k, testReview(&revoked))
	if e != nil {
		t.Fatal(e)
	}
	close(expire)
	a.workers.Wait()
	if _, e := a.ClaimReview(k, h); e == nil || calls.Load() != 1 || revoked.Load() != 1 {
		t.Fatal("late dispatch")
	}
}

func TestOperatorContinueAfterSubmissionTimeout(t *testing.T) {
	a, q := operatorFixture(t, proposalStream("claude", scaleArgs, false))
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	h, e := a.BindReview(k, testReview(&atomic.Int32{}))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.ClaimReview(k, h); e != nil {
		t.Fatal(e)
	}
	a.mu.Lock()
	a.finishLocked(a.threads[q.ThreadID], k.RequestID, chatTimeout, true)
	a.mu.Unlock()
	a.workers.Wait()
	before, _ := a.View(q.ThreadID)
	if strings.Contains(before.Problem, "retry") || !strings.Contains(before.Problem, "Operation results") || !before.Turns[0].Run.Plan.Submitted {
		t.Errorf("unsafe timeout advice %q", before.Problem)
	}
	result := Receipt{Action: "scale", State: "accepted", ResultID: "retained"}
	if e = a.RecordAction(k, result); e != nil {
		t.Fatal("lost submitted result", e)
	}
	after, _ := a.View(q.ThreadID)
	if before.Version != after.Version || !after.Turns[0].Run.Plan.CanContinue || after.ActiveRequestID != "" {
		t.Fatal("late event or missing Continue")
	}
	if e = a.RecordAction(k, result); e == nil {
		t.Fatal("replaced receipt")
	}
}
