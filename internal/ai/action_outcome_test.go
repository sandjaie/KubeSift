/*
Purpose: Verify fresh observation and bounded continuation after a native decision.
Used by: Sift regression tests.
Responsibilities: Count provider requests and observations and preserve uncertainty across turns.
Important: Only synthetic receipts and local model fixtures are used.
*/
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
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

type discoveryObserver struct {
	*fixtureObserver
	expired atomic.Bool
}

func (o *discoveryObserver) PlatformActions(inv.Scope) []string {
	if o.expired.Load() {
		return nil
	}
	return []string{"delete-project", "delete-route"}
}

func TestOperatorContinue(t *testing.T) {
	for _, state := range []string{"unknown", "partial", "expired", "accepted", "rejected", "replaced", "corrected", "uncited", "failed", "pending"} {
		t.Run(state, func(t *testing.T) {
			a, s, _, q := agentFixture(t)
			a.registry.operator = true
			o := &fixtureObserver{effect: "observed", detail: "desired count observed", expire: state == "expired"}
			platform := &discoveryObserver{fixtureObserver: o}
			if state == "unknown" {
				a.SetActionObserver(platform)
				q.Scope.ProjectUID = "original-project"
			} else {
				a.SetActionObserver(o)
			}
			q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "checkout", UID: "original"}
			const priorGoal = "Check [E1] 0123456789abcdef0123456789abcdef"
			args := strings.Replace(scaleArgs, "Restore checkout", priorGoal, 1)
			if state == "pending" {
				o.effect = "pending"
				o.detail = "desired 2, ready 1"
			}
			if state == "corrected" {
				o.detail = "desired 173, current 173, ready 1 of 173"
			}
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
				if n > 2 && strings.Contains(string(raw), priorGoal) {
					t.Error("Continue replayed a model-authored goal with stale references")
				}
				if state == "corrected" {
					if strings.Contains(string(raw), "desired 173") || strings.Contains(string(raw), "of 173") {
						t.Error("provider received the locally corrected count")
					}
					if !strings.Contains(string(raw), "inputChanged") || !strings.Contains(string(raw), "observed") {
						t.Error("missing safe correction evidence")
					}
				}
				if state == "replaced" {
					t.Error("provider request after UID loss")
				}
				if n > 2 && (strings.Contains(string(raw), "propose_change") || strings.Contains(string(raw), "propose_scale") || !strings.Contains(string(raw), "observed")) {
					t.Error("unsafe continuation")
				}
				if state == "uncited" || n > 2 {
					return sse(strings.Replace(agentText, " [E1]", "", 1)), nil
				}
				if state == "failed" && !strings.Contains(string(raw), "already in progress") {
					t.Error("missing sanitized failure reason")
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
				if state == "replaced" || state == "corrected" || state == "uncited" || state == "pending" {
					outcome = "accepted"
				}
				receipt := Receipt{Action: p.Action, State: outcome, ResultID: "private", InputChanged: state == "corrected"}
				if state == "failed" {
					receipt.ResultID, receipt.FailureCode = "", "busy"
				}
				if state == "corrected" {
					receipt.Scale = &ScaleCounts{Before: 1, Requested: 173}
				}
				if e = a.RecordAction(p.Key, receipt); e != nil {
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
			if state == "failed" {
				if !strings.Contains(run.Plan.Detail, "already in progress") || run.Plan.Submitted || o.reads.Load() != 0 {
					t.Error("failed claim looked like a submitted change", run.Plan)
				}
				return
			}
			if state == "uncited" || state == "accepted" {
				if run.Unverified || !strings.Contains(v.Turns[0].Answer, "Kubernetes accepted") || !strings.Contains(v.Turns[0].Answer, "[E1]") {
					t.Error("native summary must cite the observed result even when the provider did not")
				}
				return
			}
			if run.RemainingCalls != 6 || run.Plan.Effect != o.effect || o.reads.Load() != 1 {
				t.Fatal("verification", run, v.Problem)
			}
			if state == "replaced" {
				if calls.Load() != 1 || run.Plan.Detail != "replaced" || run.Plan.CanContinue {
					t.Fatal("identity loss")
				}
				return
			}
			if state == "corrected" {
				ev, err := a.Evidence(q.ThreadID, id, run.Plan.EvidenceID)
				if err != nil || !strings.Contains(ev.Body, "desired 173") || !strings.Contains(ev.Body, "ready 1 of 173") {
					t.Error("local citation lost the actual counts", ev, err)
				}
				if calls.Load() != 2 || !strings.Contains(run.Plan.Detail, "desired 173") || !strings.Contains(run.Plan.Steps[0].Summary, "from 1 to 173") {
					t.Fatal("missing local observation")
				}
				return
			}
			if state == "pending" {
				if !strings.Contains(v.Turns[0].Answer, "not caught up") || !run.Partial {
					t.Fatal(v.Turns[0])
				}
				o.effect = "observed"
				o.detail = "desired 2, ready 2"
			}
			if !run.Plan.CanContinue {
				t.Fatal("missing Continue")
			}
			in := TurnInput{ThreadID: q.ThreadID, Model: q.Model, Workspace: v.Target, Version: v.Version, AllowReads: true, Scope: &q.Scope, PinnedConnection: &q.Scope.Connection, ContinueFrom: id}
			if state == "unknown" {
				platform.expired.Store(true)
				other := in
				otherScope := *in.Scope
				otherScope.ProjectUID = "replacement"
				other.Scope = &otherScope
				if v, _ := a.PrepareTurn(other); v.ID != "" {
					t.Fatal("continued on a different Project")
				}
				other = in
				other.Model = "other"
				if v, _ := a.PrepareTurn(other); v.ID != "" {
					t.Fatal("continued on a different model")
				}
				other = in
				otherScope = *in.Scope
				otherScope.Connection.Generation++
				other.Scope = &otherScope
				other.PinnedConnection = &otherScope.Connection
				if v, _ := a.PrepareTurn(other); v.ID != "" {
					t.Fatal("continued on a different generation")
				}
			}
			preview, _ := a.PrepareTurn(in)
			if strings.Contains(preview.Payload.Body, "propose_scale") || strings.Contains(preview.Payload.Body, "propose_change") {
				t.Fatal("read-only Continue preview offered a change")
			}
			if preview.ID == "" {
				t.Fatal(preview.State)
			}
			start, _ := a.StartTurn(in, preview.ID, false)
			if start.State.Code != "ready" {
				t.Fatal(start.State)
			}
			last := settled(t, a, q.ThreadID)
			if state == "pending" && (last.Turns[1].Run.Plan.CanContinue || !strings.Contains(last.Turns[1].Answer, "desired 2, ready 2") || last.Turns[1].Run.Unverified) {
				t.Fatal(last.Turns[1])
			}
			if !o.expire && !last.Turns[1].Run.Unverified && !strings.Contains(last.Turns[1].Answer, "[E1]") {
				t.Error("uncited Continue answer was trusted")
			}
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

func TestSiftConfigurationWire(t *testing.T) {
	for _, secret := range []bool{false, true} {
		a, s, _, q := agentFixture(t)
		t.Cleanup(a.Close)
		a.registry.operator = true
		a.SetActionObserver(&fixtureObserver{effect: "observed", detail: "reviewed configuration observed"})
		kind := "ConfigMap"
		if secret {
			kind = "Secret"
		}
		q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "v1", Kind: kind, Namespace: "shop", Name: "checkout", UID: "original"}
		const privateMarker = "private-local-only"
		args := strings.Replace(scaleArgs, `"scale","ref":"selected","replicas":2`, `"edit","ref":"selected","changes":[{"path":"/data/key","json":"123"}]`, 1)
		var calls atomic.Int32
		s.transport = transport(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			if strings.Contains(string(raw), privateMarker) {
				t.Error("local values reached model")
			}
			if calls.Add(1) == 1 {
				return sse(proposalStream("claude", args, false)), nil
			}
			if secret {
				t.Error("replayed forbidden Secret input")
			}
			if !strings.Contains(string(raw), "inputChanged") {
				t.Error("correction omitted")
			}
			return sse(agentText), nil
		})
		startAgent(t, a, q)
		if secret {
			settled(t, a, q.ThreadID)
			continue
		}
		k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
		if err := a.BindDraft(k, privateMarker, [32]byte{1}); err != nil {
			t.Fatal(err)
		}
		review := testReview(&atomic.Int32{})
		review.Action, review.DraftID = "edit", "old"
		if _, err := a.BindReview(k, review); err == nil {
			t.Error("wrong draft accepted")
		}
		review.DraftID = privateMarker
		h, err := a.BindReview(k, review)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.ClaimReview(k, h); err != nil {
			t.Fatal(err)
		}
		if err = a.RecordAction(k, Receipt{Action: "edit", ResultID: privateMarker, State: "accepted", InputChanged: true}); err != nil {
			t.Fatal(err)
		}
		v := settled(t, a, q.ThreadID)
		if calls.Load() != 2 {
			t.Fatal(calls.Load(), v.Problem)
		}
	}
}

func TestContinueSuppressesNamedCreate(t *testing.T) {
	a, s, _, q := agentFixture(t)
	t.Cleanup(a.Close)
	a.registry.operator = true
	o := &fixtureObserver{effect: "unverified"}
	a.SetActionObserver(o)
	args := strings.Replace(scaleArgs, `"scale","ref":"selected","replicas":2`, `"create","ref":"new","apiVersion":"v1","kind":"ConfigMap","namespace":"shop","name":"demo"`, 1)
	var calls atomic.Int32
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		switch calls.Add(1) {
		case 1, 3:
			return sse(proposalStream("claude", args, false)), nil
		default:
			return sse(agentText), nil
		}
	})
	id := startAgent(t, a, q)
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	if e := a.BindDraft(k, "draft", [32]byte{}); e != nil {
		t.Fatal(e)
	}
	review := testReview(&atomic.Int32{})
	review.Action, review.DraftID = "create", "draft"
	h, e := a.BindReview(k, review)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.ClaimReview(k, h); e != nil {
		t.Fatal(e)
	}
	if e = a.RecordAction(k, Receipt{Action: "create", ResultID: "created", State: "accepted"}); e != nil {
		t.Fatal(e)
	}
	v := settled(t, a, q.ThreadID)
	o.effect = "observed"
	in := TurnInput{ThreadID: q.ThreadID, Model: q.Model, Workspace: v.Target, Version: v.Version, AllowReads: true, Scope: &q.Scope, PinnedConnection: &q.Scope.Connection, ContinueFrom: id}
	preview, e := a.PrepareTurn(in)
	if e != nil || preview.ID == "" {
		t.Fatal(preview.State, e)
	}
	if _, e = a.StartTurn(in, preview.ID, false); e != nil {
		t.Fatal(e)
	}
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		v, _ = a.View(q.ThreadID)
		if v.ActiveRequestID == "" {
			break
		}
		if len(v.Turns) > 1 && v.Turns[1].Run.Plan != nil && v.Turns[1].Run.Plan.CanReview {
			t.Fatal("duplicate create offered")
		}
		time.Sleep(time.Millisecond)
	}
	if calls.Load() != 4 || v.ActiveRequestID != "" {
		t.Fatal("did not complete continuation", v.Problem, calls.Load())
	}
}

func TestSiftHelmProjection(t *testing.T) {
	a, s, _, q := agentFixture(t)
	t.Cleanup(a.Close)
	a.registry.operator = true
	a.SetActionObserver(&fixtureObserver{effect: "observed", detail: "release revision 2 deployed"})
	const args = `{"goal":"Upgrade the Helm release","steps":["Upgrade web"],"reason":"Requested change","current":0,"action":"helm-upgrade","ref":"release","namespace":"shop","name":"web"}`
	var calls, fetchedModelURLs atomic.Int32
	var handle atomic.Value
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() == "example.invalid" {
			fetchedModelURLs.Add(1)
		}
		data, _ := io.ReadAll(r.Body)
		for _, secret := range []string{"local-only", "private-values", "private-hook", "private-credential", "private-id", fmt.Sprint(handle.Load())} {
			if secret != "<nil>" && strings.Contains(string(data), secret) {
				t.Error("local Helm data in request")
			}
		}
		if calls.Add(1) == 1 {
			return sse(proposalStream("claude", args, false)), nil
		}
		return sse(agentText), nil
	})
	startAgent(t, a, q)
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	rev := testReview(&atomic.Int32{})
	rev.Action = "helm-upgrade"
	h, err := a.BindReview(k, rev)
	if err != nil {
		t.Fatal(err)
	}
	handle.Store(h)
	if _, err = a.ClaimReview(k, h); err != nil {
		t.Fatal(err)
	}
	if err = a.RecordAction(k, Receipt{Action: rev.Action, ResultID: "private-id", State: "accepted", Helm: HelmCheck{Driver: "private-credential", Revision: "private-values"}, FailureCode: "private-hook"}); err != nil {
		t.Fatal(err)
	}
	settled(t, a, q.ThreadID)
	if calls.Load() != 2 || fetchedModelURLs.Load() != 0 {
		t.Fatalf("unexpected provider calls %d", calls.Load())
	}
}

func TestActionCitationAfterRead(t *testing.T) {
	a, s, _, q := agentFixture(t)
	t.Cleanup(a.Close)
	a.registry.operator = true
	a.SetActionObserver(&fixtureObserver{effect: "observed", detail: "desired count observed"})
	q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "checkout", UID: "original"}
	var n atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		switch n.Add(1) {
		case 1:
			return sse(toolResponse("inspect1", "inspect", `{"ref":"selected"}`)), nil
		case 2:
			return sse(proposalStream("claude", scaleArgs, false)), nil
		default:
			return sse(strings.Replace(agentText, "Observed π [E1]", "Deployment scaled to two replicas [E2]", 1)), nil
		}
	})
	startAgent(t, a, q)
	p := waitPlan(t, a, q.ThreadID, 1).Plan
	h, err := a.BindReview(p.Key, testReview(&atomic.Int32{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.ClaimReview(p.Key, h); err != nil {
		t.Fatal(err)
	}
	if err = a.RecordAction(p.Key, Receipt{Action: "scale", State: "accepted", ResultID: "private"}); err != nil {
		t.Fatal(err)
	}
	v := settled(t, a, q.ThreadID)
	r := v.Turns[0].Run
	if r.Unverified || r.Plan.EvidenceID != "E2" || n.Load() != 3 || v.Problem != "" {
		t.Fatal("current action evidence must support the Deployment citation", r.Unverified, r.Activity, v.Problem)
	}
}

type scaleReadFixture struct{ *agentFixtureAccess }

func (f scaleReadFixture) Read(_ context.Context, _ *inv.Run, _ inv.Read) (inv.Snapshot, error) {
	f.reads.Add(1)
	var snap inv.Snapshot
	err := json.Unmarshal([]byte(`{"items":[{"kind":"Deployment"}]}`), &snap.Result)
	snap.Result.Items[0]["ready"] = int32(2)
	snap.Result.At = time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	return snap, err
}

func TestScaleDecisionAndLaterEvidence(t *testing.T) {
	for _, tc := range []struct {
		state, want string
		read        bool
	}{
		{"stale", "Refresh", false}, {"rejected", "did not go through", false}, {"decline", "You rejected", true}, {"accepted", "not caught up", true},
	} {
		t.Run(tc.state, func(t *testing.T) {
			a, s, f, q := agentFixture(t)
			t.Cleanup(a.Close)
			a.SetAgentAccess(scaleReadFixture{f})
			a.registry.operator = true
			a.SetActionObserver(&fixtureObserver{effect: "pending", detail: "desired 2, ready 1"})
			q.Scope.Selection = checkoutRef(q.Scope)
			n := 0
			s.transport = transport(func(*http.Request) (*http.Response, error) {
				n++
				if n == 1 {
					return sse(proposalStream("claude", scaleArgs, false)), nil
				}
				if n == 2 && tc.read {
					return sse(toolResponse("later", "inspect", `{"ref":"selected","section":"overview"}`)), nil
				}
				return sse(strings.Replace(agentText, "Observed π", "Kubernetes accepted this. Confirm again", 1)), nil
			})
			startAgent(t, a, q)
			k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
			if tc.state == "decline" {
				if err := a.DismissReview(k, true); err != nil {
					t.Fatal(err)
				}
			} else {
				h, e := a.BindReview(k, testReview(&atomic.Int32{}))
				if e != nil {
					t.Fatal(e)
				}
				if _, e = a.ClaimReview(k, h); e != nil {
					t.Fatal(e)
				}
				if e = a.RecordAction(k, Receipt{Action: "scale", State: tc.state, ResultID: "operation"}); e != nil {
					t.Fatal(e)
				}
			}
			a.workers.Wait()
			turn := settled(t, a, q.ThreadID).Turns[0]
			if !strings.Contains(turn.Answer, tc.want) || strings.Contains(turn.Answer, "Confirm again") || turn.Run.Unverified {
				t.Error(turn.Answer, turn.Run)
			}
			if tc.read {
				if f.reads.Load() != 1 || !strings.Contains(turn.Answer, "ready 2") || !strings.Contains(turn.Answer, "2026-12-21T14:00:00Z") || !strings.Contains(turn.Answer, "["+turn.Run.EvidenceIDs[len(turn.Run.EvidenceIDs)-1]+"]") {
					t.Error("lost follow-up evidence", turn.Answer)
				}
			}
		})
	}
}
