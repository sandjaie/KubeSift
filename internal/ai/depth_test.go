/*
Purpose: Check reviewed context and depth in real serial loops.
Used by: Investigation regression tests.
Responsibilities: Exercise call and submission limits, pinned selections and elapsed time with controlled responses.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"encoding/json"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/kube"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestDepthContext(t *testing.T) {
	a, s, _, q := agentFixture(t)
	q.Depth = "other"
	if _, e := a.ReviewInvestigation(q); e == nil {
		t.Fatal("unknown depth")
	}
	q.Depth = "standard"
	q.Hints = ContextHints{View: "Logs", Window: "1h", Container: "private"}
	if _, e := a.ReviewInvestigation(q); e == nil {
		t.Fatal("no selection")
	}
	q.Scope.Selection = &kube.ResourceRef{APIVersion: "v1", Kind: "Pod", Name: "app", Namespace: "shop", UID: "private", Connection: q.Scope.Connection}
	x, e := a.ReviewInvestigation(q)
	if e != nil || strings.Contains(x.Payload.Body, "private") || !strings.Contains(x.Payload.Body, "selected-container") || !strings.Contains(x.Payload.Body, "windowStart") {
		t.Fatal(e, x.Payload.Body)
	}
	changed := q
	changed.Depth = "deep"
	if _, e = a.StartInvestigation(changed, x.ID); e == nil {
		t.Fatal("changed depth")
	}
	changed = q
	changed.Hints.Container = "another"
	if _, e = a.StartInvestigation(changed, x.ID); e == nil {
		t.Fatal("changed container")
	}
	s.transport = transport(func(*http.Request) (*http.Response, error) { return sse(agentText), nil })
	if _, e = a.StartInvestigation(q, x.ID); e != nil {
		t.Fatal(e)
	}
	v := settled(t, a, q.ThreadID)
	if v.Turns[0].Run.RemainingCalls != 25 {
		t.Fatal(v)
	}
	for _, bad := range []ContextHints{{View: "private"}, {Window: "30d"}, {Platform: "OpenShift"}, {Container: "../other"}} {
		q.Hints = bad
		if _, e = a.ReviewInvestigation(q); e == nil {
			t.Fatal(bad)
		}
	}
}
func TestDepthLimits(t *testing.T) {
	for _, tc := range []struct {
		depth          string
		calls, minutes int
	}{{"quick", 8, 2}, {"standard", 25, 5}, {"deep", 60, 10}} {
		for _, more := range []bool{false, true} {
			t.Run(fmt.Sprint(tc.depth, more), func(t *testing.T) {
				a, s, f, q := agentFixture(t)
				q.Depth = tc.depth
				n := 0
				s.transport = transport(func(req *http.Request) (*http.Response, error) {
					body, _ := io.ReadAll(req.Body)
					var request struct {
						System     string
						ToolChoice *struct{ Type string } `json:"tool_choice"`
					}
					if json.Unmarshal(body, &request) != nil || !strings.Contains(request.System, fmt.Sprintf(`"remainingCalls":%d`, tc.calls-n)) {
						t.Error("missing remaining allowance at step", n)
					}
					if (n == tc.calls) != (request.ToolChoice != nil && request.ToolChoice.Type == "none") {
						t.Error("expected tool use disabled only at the final step", n)
					}
					n++
					if n == tc.calls+1 && !more {
						return sse(agentText), nil
					}
					return sse(strings.Replace(claudeCall, "first", fmt.Sprint(n), 1)), nil
				})
				startAgent(t, a, q)
				a.workers.Wait()
				v := settled(t, a, q.ThreadID)
				r := v.Turns[0].Run
				if r.Depth != q.Depth || r.RemainingCalls != 0 || r.RemainingSubmissions != 0 || n != tc.calls+1 || int(f.reads.Load()) != tc.calls || r.Partial != more || r.StopReason == "" {
					t.Fatal(v.Problem, r)
				}
			})
		}
		t.Run(tc.depth+"Timeout", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, s, _, q := agentFixture(t)
				q.Depth = tc.depth
				s.chatTotal = time.Hour
				s.chatIdle = time.Hour
				s.transport = transport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
				before := time.Now()
				startAgent(t, a, q)
				a.workers.Wait()
				v := settled(t, a, q.ThreadID)
				if time.Since(before) != time.Duration(tc.minutes)*time.Minute || !v.Turns[0].Run.Partial || v.Turns[0].Run.StopReason != chatTimeout.Error() {
					t.Fatal(time.Since(before), v)
				}
			})
		})
	}
}
func TestDepthByteLimitAndDeletion(t *testing.T) {
	a, s, _, q := agentFixture(t)
	q.Question = strings.Repeat("a", maxRequest-512)
	if _, e := a.ReviewInvestigation(q); e == nil || !strings.Contains(e.Error(), "64 KiB") {
		t.Fatal(e)
	}
	q.Question = "why"
	entered, release := make(chan struct{}), make(chan struct{})
	s.transport = transport(func(req *http.Request) (*http.Response, error) { close(entered); <-release; return sse(agentText), nil })
	id := startAgent(t, a, q)
	<-entered
	a.Delete(q.ThreadID)
	close(release)
	a.workers.Wait()
	if _, e := a.SentStep(q.ThreadID, id, 0); e == nil {
		t.Fatal("deleted response restored")
	}
}
