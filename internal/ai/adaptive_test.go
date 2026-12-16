/*
Purpose: Exercise model-directed follow-ups against deterministic evidence.
Used by: Investigation regression tests.
Responsibilities: Keep investigation strategy in the synthetic provider and check partial answers and batch limits.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"context"
	"encoding/json"
	"fmt"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
	"io"
	"net/http"
	"strings"
	"testing"
)

type rolloutFixture struct {
	*agentFixtureAccess
	reason string
	follow string
}

func (f *rolloutFixture) Read(ctx context.Context, run *inv.Run, read inv.Read) (inv.Snapshot, error) {
	var s inv.Snapshot
	if f.reads.Add(1) == 1 {
		return s, json.Unmarshal([]byte(fmt.Sprintf(`{"evidence":"E1","items":[{"reason":%q}]}`, f.reason)), &s.Result)
	}
	f.follow = read.Action + " " + read.Section
	s.Result = inv.Result{ID: "E2", Gap: "missing", Partial: true}
	return s, nil
}
func toolResponse(id, name, args string) string {
	encoded, _ := json.Marshal(args)
	return strings.NewReplacer("first", id, "discover", name, `"partial_json":"{}"`, `"partial_json":`+string(encoded)).Replace(claudeCall)
}
func TestAdaptiveReads(t *testing.T) {
	for _, tc := range []struct{ reason, follow string }{{"OOMKilled", "metrics "}, {"Unschedulable", "inspect events"}} {
		a, s, f, q := agentFixture(t)
		r := &rolloutFixture{agentFixtureAccess: f, reason: tc.reason}
		a.SetAgentAccess(r)
		q.Question = "Why is the rollout stuck?"
		q.Scope.Selection = &kube.ResourceRef{APIVersion: "v1", Kind: "Pod", Name: "app", Namespace: "shop", UID: "one", Connection: q.Scope.Connection}
		n := 0
		s.transport = transport(func(req *http.Request) (*http.Response, error) {
			n++
			b, _ := io.ReadAll(req.Body)
			switch n {
			case 1:
				return sse(toolResponse("a", "inspect", `{"ref":"selected","section":"overview"}`)), nil
			case 2:
				if strings.Contains(string(b), "OOMKilled") {
					return sse(toolResponse("b", "metrics", `{"ref":"selected","preset":"current"}`)), nil
				}
				return sse(toolResponse("c", "inspect", `{"ref":"selected","section":"events"}`)), nil
			default:
				if !strings.Contains(string(b), "missing") {
					t.Error("lost gap")
				}
				return sse(agentText), nil
			}
		})
		startAgent(t, a, q)
		a.workers.Wait()
		v := settled(t, a, q.ThreadID)
		if r.follow != tc.follow || n != 3 || !v.Turns[0].Run.Partial || v.Turns[0].Run.Unverified {
			t.Fatal(v, r.follow)
		}
	}
}
func TestOversizedBatch(t *testing.T) {
	a, s, f, q := agentFixture(t)
	n := 0
	s.transport = transport(func(req *http.Request) (*http.Response, error) {
		n++
		body, _ := io.ReadAll(req.Body)
		if n == 9 {
			if !strings.Contains(string(body), `"tool_choice":{"type":"none"}`) || strings.Contains(string(body), `"second"`) || !strings.Contains(string(body), "E1") {
				t.Error("expected only prior evidence and a final answer without tools")
			}
			return sse(agentText), nil
		}
		if n < 8 {
			return sse(strings.Replace(claudeCall, "first", fmt.Sprint(n), 1)), nil
		}
		start := strings.Index(claudeCall, `data: {"type":"content_block_start"`)
		end := strings.Index(claudeCall, `data: {"type":"message_delta"`)
		return sse(claudeCall[:end] + strings.NewReplacer(`"index":0`, `"index":1`, "first", "second").Replace(claudeCall[start:end]) + claudeCall[end:]), nil
	})
	startAgent(t, a, q)
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	if n != 9 || f.reads.Load() != 7 || v.Problem != "" || v.Capabilities.Multiple != "supported" || !v.Turns[0].Run.Partial || !strings.Contains(v.Turns[0].Answer, "[E1]") {
		t.Fatal(v)
	}
}

func TestOversizedFirstBatch(t *testing.T) {
	a, s, f, q := agentFixture(t)
	start := strings.Index(claudeCall, `data: {"type":"content_block_start"`)
	end := strings.Index(claudeCall, `data: {"type":"message_delta"`)
	var raw strings.Builder
	raw.WriteString(claudeCall[:start])
	for i := 0; i < 9; i++ {
		raw.WriteString(strings.NewReplacer(`"index":0`, fmt.Sprintf(`"index":%d`, i), "first", fmt.Sprint(i)).Replace(claudeCall[start:end]))
	}
	raw.WriteString(claudeCall[end:])
	n := 0
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		n++
		return sse(raw.String()), nil
	})
	startAgent(t, a, q)
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	if n != 1 || f.reads.Load() != 0 || v.Problem != agentLimit.Error() {
		t.Fatal(n, f.reads.Load(), v.Problem)
	}
}
