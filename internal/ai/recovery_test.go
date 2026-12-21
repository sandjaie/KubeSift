/*
Purpose: Reproduce failed walkthrough turns against a controlled provider.
Used by: Sift investigation tests.
Responsibilities: Verify atomic rejection, bounded correction and explicit review after replanning.
Important: No provider credentials, cluster requests or real changes.
*/
package ai

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func readBatch(calls ...string) string {
	var b strings.Builder
	start := strings.Index(claudeCall, "data: {\"type\":\"content_block_start\"")
	tail := "data: {\"type\":\"message_delta\""
	b.WriteString(claudeCall[:start])
	for i, call := range calls {
		b.WriteString(strings.ReplaceAll(call[start:strings.Index(call, tail)], `"index":0`, fmt.Sprintf(`"index":%d`, i)))
	}
	b.WriteString(claudeCall[strings.Index(claudeCall, tail):])
	return b.String()
}

func TestCorrectRejectedReadBatch(t *testing.T) {
	for _, tt := range []struct{ name, first, hint string }{
		{"mixed arguments", readBatch(claudeCall, toolResponse("bad", "inspect", `{"ref":"selected","name":"do-not-replay"}`)), "invalid read"},
		{"literal collection", toolResponse("bad", "list", `{"resource":"pods"}`), "resource token"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, s, f, q := agentFixture(t)
			n := 0
			s.transport = transport(func(r *http.Request) (*http.Response, error) {
				n++
				data, _ := io.ReadAll(r.Body)
				switch n {
				case 1:
					return sse(tt.first), nil
				case 2:
					if f.reads.Load() != 0 || strings.Contains(string(data), "do-not-replay") || !strings.Contains(string(data), tt.hint) || strings.Contains(string(data), `"tool_use_id":"first"`) {
						t.Error("correction ran or replayed a rejected call, or lacked guidance")
					}
					return sse(toolResponse("retry", "discover", `{"group":"","version":"v1"}`)), nil
				default:
					return sse(agentText), nil
				}
			})
			startAgent(t, a, q)
			a.workers.Wait()
			v := settled(t, a, q.ThreadID)
			run := v.Turns[0].Run
			if n != 3 || f.reads.Load() != 1 || run.RemainingCalls != 6 || run.Partial || v.Problem != "" || !strings.Contains(strings.Join(run.Activity, " "), "correction") {
				t.Fatal(n, f.reads.Load(), run.Activity, v.Problem)
			}
		})
	}
}

func TestCorrectionBeforeNativeReviewOnly(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		bad := proposalStream("claude", `{"action":"scale","ref":"selected","replicas":3}`, mixed)
		valid := strings.ReplaceAll(proposalStream("claude", scaleArgs, false), `"id":"change"`, `"id":"fixed"`)
		a, q := operatorFixture(t, bad, valid, bad, valid)
		r := waitPlan(t, a, q.ThreadID, 1)
		if r.ReadStarted || r.Steps != 2 || len(r.EvidenceIDs) > 0 {
			t.Fatal(r)
		}
		if err := a.DismissReview(r.Plan.Key, true); err != nil {
			t.Fatal(err)
		}
		v := settled(t, a, q.ThreadID)
		if v.Turns[0].Run.Steps != 3 || v.Problem == "" {
			t.Fatal("unexpected correction after native decision", v.Problem)
		}
	}
}

func TestSmallerBatchWithinRemainingBudget(t *testing.T) {
	a, s, f, q := agentFixture(t)
	n := 0
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		n++
		data, _ := io.ReadAll(r.Body)
		if n <= 6 {
			return sse(toolResponse(fmt.Sprint(n), "discover", "{}")), nil
		}
		if n == 7 {
			return sse(readBatch(claudeCall, toolResponse("big2", "discover", "{}"), toolResponse("big3", "discover", "{}"))), nil
		}
		if n == 8 {
			if !strings.Contains(string(data), "smaller batch") || strings.Contains(string(data), "big2") || !strings.Contains(string(data), `remainingCalls\":1`) {
				t.Error("no bounded replan")
			}
			return sse(toolResponse("small", "discover", `{"group":"apps","version":"v1"}`)), nil
		}
		return sse(agentText), nil
	})
	startAgent(t, a, q)
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	r := v.Turns[0].Run
	if v.Problem != "" || n != 9 || f.reads.Load() != 7 || r.RemainingCalls != 0 || r.RemainingSubmissions != 0 || !r.Partial {
		t.Fatal(n, f.reads.Load(), v.Problem, r.Activity)
	}
}

func TestScaleWalkthrough(t *testing.T) {
	// Reproduce an incorrect current index and the exact rejection language seen during the walkthrough.
	const plan = `{"action":"scale","ref":"selected","replicas":2,"goal":"Restore capacity","steps":["Inspect workload","Set replicas","Verify readiness"],"current":0,"reason":"Restore the original count"}`
	reply := strings.Replace(agentText, "Observed π [E1]", "The environment declined this change. Confirm again.", 1)
	a, q := operatorFixture(t, proposalStream("claude", plan, false), reply)
	r := waitPlan(t, a, q.ThreadID, 1)
	if len(r.Plan.Steps) != 1 || !strings.Contains(r.Plan.Steps[r.Plan.Current].Summary, "2 replicas") {
		t.Errorf("wrong active scale step: %+v", r.Plan)
	}
	if err := a.DismissReview(r.Plan.Key, true); err != nil {
		t.Fatal(err)
	}
	v := settled(t, a, q.ThreadID)
	if text := v.Turns[0].Answer; !strings.Contains(text, "You rejected") || strings.Contains(text, "environment") || v.Turns[0].Run.Plan.State != "Rejected" {
		t.Fatal(text)
	}
}

func TestScalePlanCorrection(t *testing.T) {
	bad := proposalStream("claude", `{"action":"scale","ref":"selected","replicas":2}`, false)
	for _, repaired := range []bool{false, true} {
		args := `{"ref":"selected","replicas":2}`
		if !repaired {
			args = `{"ref":"selected","replicas":"do-not-replay"}`
		}
		second := strings.ReplaceAll(proposalStream("claude", args, false), "propose_change", "propose_scale")
		a, q := operatorFixture(t, bad, second, agentText)
		if repaired {
			r := waitPlan(t, a, q.ThreadID, 1)
			if r.Steps != 2 || r.Plan.Action != "scale" || r.ReadStarted || r.Plan.Submitted {
				t.Fatal(r)
			}
			if err := a.DismissReview(r.Plan.Key, true); err != nil {
				t.Fatal(err)
			}
		}
		v := settled(t, a, q.ThreadID)
		run := v.Turns[0].Run
		if !repaired && (run.Steps != 2 || run.Plan != nil || !strings.Contains(v.Problem, "replica") || strings.Contains(v.Problem, "do-not-replay")) {
			t.Fatal(run, v.Problem)
		}
	}
}

func TestUnresolvedScaleCorrection(t *testing.T) {
	const foreign = "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name, tool, args  string
		selection, repair bool
	}{
		{"unknown reference", scaleName, `{"ref":"` + foreign + `","replicas":2}`, true, true},
		{"unknown reference twice", proposalName, strings.Replace(scaleArgs, "selected", foreign, 1), true, false},
		{"no selection", scaleName, `{"ref":"selected","replicas":2}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, s, f, q := agentFixture(t)
			t.Cleanup(a.Close)
			a.registry.operator = true
			if tc.selection {
				q.Scope.Selection = checkoutRef(q.Scope)
			}
			n := 0
			s.transport = transport(func(r *http.Request) (*http.Response, error) {
				n++
				data, _ := io.ReadAll(r.Body)
				if strings.Contains(string(data), foreign) || strings.Contains(string(data), "bad-call") {
					t.Error("replayed invalid reference or call")
				}
				switch n {
				case 1:
					return sse(toolResponse("bad-call", tc.tool, tc.args)), nil
				case 2:
					if !strings.Contains(string(data), string(badScaleTarget)) {
						t.Error("missing reference guidance")
					}
					if tc.repair {
						return sse(toolResponse("corrected", scaleName, `{"ref":"selected","replicas":2}`)), nil
					}
					return sse(toolResponse("still-invalid", tc.tool, tc.args)), nil
				default:
					return sse(agentText), nil
				}
			})
			startAgent(t, a, q)
			if tc.repair {
				p := waitPlan(t, a, q.ThreadID, 1).Plan
				if p.Submitted || p.Target != "Deployment shop/checkout" {
					t.Fatal(p)
				}
				if e := a.DismissReview(p.Key, true); e != nil {
					t.Fatal(e)
				}
			}
			a.workers.Wait()
			v := settled(t, a, q.ThreadID)
			run := v.Turns[0].Run
			if f.reads.Load() != 0 || strings.Count(strings.Join(run.Activity, " "), "Requested correction") != 1 {
				t.Fatal(run)
			}
			if tc.repair {
				if n != 3 || run.Plan.State != "Rejected" {
					t.Fatal(n, run.Plan)
				}
			} else if n != 2 || run.Plan != nil || !strings.Contains(v.Problem, string(badScaleTarget)) || strings.Contains(v.Problem, foreign) {
				t.Fatal(n, run.Plan, v.Problem)
			}
		})
	}
}
