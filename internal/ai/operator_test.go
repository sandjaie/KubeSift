/*
Purpose: Exercise the boundary between a model proposal and one native review.
Used by: Sift conversation tests.
Responsibilities: Race Stop and claims and check isolation across turns and layouts.
Important: Use only controlled provider replies and fake review tokens.
*/
package ai

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/kube"
)

func operatorFixture(t *testing.T, replies ...string) (*Chats, Investigation) {
	t.Helper()
	a, s, _, q := agentFixture(t)
	t.Cleanup(a.Close)
	a.registry.operator = true
	q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "checkout", UID: "original"}
	var seq atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		i := int(seq.Add(1)) - 1
		if i >= len(replies) {
			return sse(agentText), nil
		}
		return sse(replies[i]), nil
	})
	startAgent(t, a, q)
	return a, q
}

func waitPlan(t *testing.T, a *Chats, id string, revision int) *RunView {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		v, _ := a.View(id)
		if len(v.Turns) > 0 {
			r := v.Turns[len(v.Turns)-1].Run
			if r != nil && r.Plan != nil && r.Plan.Key.Revision == revision && r.Plan.CanReview {
				return r
			}
		}
		if v.ActiveRequestID == "" {
			t.Fatal("turn ended before review", v.Problem)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for review")
	return nil
}

func testReview(revoked *atomic.Int32) NativeReview {
	return NativeReview{Action: "scale", Token: "local-only", ExpiresAt: time.Now().Add(time.Minute), Revoke: func() { revoked.Add(1) }}
}

func TestOperatorClaimRace(t *testing.T) {
	for _, stop := range []bool{false, true} {
		a, q := operatorFixture(t, proposalStream("claude", scaleArgs, false))
		key := waitPlan(t, a, q.ThreadID, 1).Plan.Key
		var revoked, claimed atomic.Int32
		h, e := a.BindReview(key, testReview(&revoked))
		if e != nil || h == "" || h == "local-only" {
			t.Fatal("handle", e)
		}
		other := key
		other.Revision++
		if _, e := a.ClaimReview(other, h); e == nil {
			t.Fatal("wrong revision")
		}
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if r, e := a.ClaimReview(key, h); e == nil {
					if revoked.Load() != 0 || r.Token != "local-only" {
						t.Error("invalid claim")
					}
					claimed.Add(1)
				}
			})
		}
		if stop {
			wg.Go(func() { a.Stop(key.ThreadID, key.RequestID) })
		}
		wg.Wait()
		a.Stop(key.ThreadID, key.RequestID)
		a.workers.Wait()
		if claimed.Load()+revoked.Load() != 1 || !stop && claimed.Load() != 1 {
			t.Fatal(claimed.Load(), revoked.Load())
		}
		var late atomic.Int32
		if _, e := a.BindReview(key, testReview(&late)); e == nil || late.Load() != 1 {
			t.Fatal("late preview")
		}
	}
}

func TestOperatorIsolation(t *testing.T) {
	first := proposalStream("claude", scaleArgs, false)
	next := strings.Replace(proposalStream("claude", strings.Replace(scaleArgs, `"scale","ref":"selected","replicas":2`, `"restart","ref":"selected"`, 1), false), `"change"`, `"next"`, 1)
	a, q := operatorFixture(t, first, next)
	before := waitPlan(t, a, q.ThreadID, 1)
	key := before.Plan.Key
	before.Plan.Steps[0].Summary = "tampered"
	other, e := a.New(ChatTarget{Cluster: identity.Target})
	if e != nil || len(other.Turns) != 0 {
		t.Fatal("other thread", e)
	}
	wrong := key
	wrong.ThreadID = other.ThreadID
	if _, e := a.ReviewTarget(wrong); e == nil {
		t.Fatal("wrong thread")
	}
	var revoked atomic.Int32
	h, e := a.BindReview(key, testReview(&revoked))
	if e != nil {
		t.Fatal(e)
	}
	v, _ := a.View(q.ThreadID)
	raw, _ := json.Marshal(v)
	for _, value := range []string{"tampered", "local-only", h, `"replicas":2`} {
		if strings.Contains(string(raw), value) {
			t.Fatal("private state or mutable view")
		}
	}
	if _, e := a.ClaimReview(key, h); e != nil {
		t.Fatal(e)
	}
	if e := a.RecordAction(key, Receipt{Action: "scale", State: "failed"}); e != nil {
		t.Fatal(e)
	}
	after := waitPlan(t, a, q.ThreadID, 2)
	if after.RemainingCalls != before.RemainingCalls-1 || after.Plan.Key.StepID == key.StepID {
		t.Fatal("revision renewed budget or ID")
	}
	if e := a.DismissReview(after.Plan.Key, true); e != nil {
		t.Fatal(e)
	}
	settled(t, a, q.ThreadID)
	a.mu.Lock()
	defer a.mu.Unlock()
	thread := a.threads[q.ThreadID]
	if len(thread.replay(thread.memory.key, false).Pairs) != 0 {
		t.Fatal("approval was replayed")
	}
}

func TestOperatorClaimRaceDismiss(t *testing.T) {
	a, q := operatorFixture(t, proposalStream("claude", scaleArgs, false))
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	var revoked atomic.Int32
	h, e := a.BindReview(k, testReview(&revoked))
	if e != nil {
		t.Fatal(e)
	}
	if e := a.DismissReview(k, false); e != nil || revoked.Load() != 1 {
		t.Fatal("cancel", e)
	}
	if _, e := a.ClaimReview(k, h); e == nil {
		t.Fatal("revoked handle")
	}
	next := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	if next == k {
		t.Fatal("stale preview can reattach")
	}
	if _, e := a.BindReview(next, testReview(&revoked)); e != nil {
		t.Fatal(e)
	}
	a.Delete(q.ThreadID)
	a.workers.Wait()
	if revoked.Load() != 2 {
		t.Fatal("unclaimed review leaked")
	}
}

func TestOperatorClaimRaceReplacement(t *testing.T) {
	a, q := operatorFixture(t, proposalStream("claude", scaleArgs, false))
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	var revoked atomic.Int32
	first, e := a.BeginPreview(k)
	if e != nil {
		t.Fatal(e)
	}
	second, e := a.BeginPreview(k)
	if e != nil {
		t.Fatal(e)
	}
	old := testReview(&revoked)
	old.PreviewID = first
	if _, e := a.BindReview(k, old); e == nil || revoked.Load() != 1 {
		t.Fatal("late preparation")
	}
	current := testReview(&revoked)
	current.PreviewID = second
	h, e := a.BindReview(k, current)
	if e != nil {
		t.Fatal(e)
	}
	a.RevokePreview(k, h)
	if _, e := a.ClaimReview(k, h); e == nil || revoked.Load() != 2 {
		t.Fatal("revoked after edit")
	}
}

func TestOperatorExpiryAndStopAfterDispatch(t *testing.T) {
	a, q := operatorFixture(t, proposalStream("claude", scaleArgs, false))
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	var revoked atomic.Int32
	review := testReview(&revoked)
	review.ExpiresAt = time.Now().Add(250 * time.Millisecond)
	old, err := a.BindReview(k, review)
	if err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(5 * time.Second); revoked.Load() == 0 && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
	}
	if revoked.Load() != 1 {
		t.Fatal("expired preview was not revoked")
	}
	paused := waitPlan(t, a, q.ThreadID, 1).Plan
	if paused.State != "Paused" || paused.Key == k {
		t.Fatal("expired preview did not rotate the step")
	}
	if _, err = a.ClaimReview(k, old); err == nil {
		t.Fatal("claimed expired review")
	}
	k = paused.Key
	current, err := a.BindReview(k, testReview(&revoked))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.ClaimReview(k, current); err != nil {
		t.Fatal(err)
	}
	if err = a.Stop(k.ThreadID, k.RequestID); err != nil {
		t.Fatal(err)
	}
	a.workers.Wait()
	stopped, _ := a.View(k.ThreadID)
	if err = a.RecordAction(k, Receipt{Action: "scale", ResultID: "after-stop", State: "accepted"}); err != nil {
		t.Fatal(err)
	}
	latest, _ := a.View(k.ThreadID)
	wrong := k
	wrong.StepID = "another"
	if a.ActionResultID(k) != "after-stop" || a.ActionResultID(wrong) != "" {
		t.Fatal("lost or misbound delayed receipt")
	}
	turn := latest.Turns[0]
	if revoked.Load() != 1 || stopped.Version != latest.Version || turn.Retryable || turn.Run.Plan.CanContinue || turn.Run.Plan.State != "Check Results" || turn.Run.Steps != 1 {
		t.Fatal("Stop revoked a claimed submission or allowed a late chat event", turn.Run)
	}
}

func TestSiftHelmHandle(t *testing.T) {
	const args = `{"goal":"Restore web","steps":["Upgrade web"],"reason":"Requested change","current":0,"action":"helm-upgrade","ref":"release","namespace":"shop","name":"web"}`
	if _, err := parseProposal(modelCall{Name: proposalName, ID: "id", Arguments: []byte(strings.TrimSuffix(args, "}") + `,"source":"https://example.invalid"}`)}); err == nil {
		t.Fatal("model source accepted")
	}
	a, q := operatorFixture(t, proposalStream("claude", args, false))
	k := waitPlan(t, a, q.ThreadID, 1).Plan.Key
	var revoked atomic.Int32
	review := testReview(&revoked)
	review.Action = "helm-upgrade"
	h, err := a.BindReview(k, review)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if token, e := a.HelmToken(k, h, false); e != nil || token != review.Token {
			t.Fatal(e)
		}
	}
	if _, err = a.HelmToken(k, h, true); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ClaimReview(k, h); err == nil {
		t.Fatal("revised review confirmed")
	}
}
