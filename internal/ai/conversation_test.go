/*
Purpose: Check Sift conversations across interchangeable transports and read sources.
Used by: KubeSift Ask AI.
Responsibilities: Verify fresh citations, request isolation and cancellation during reader I/O.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

type restartReader struct {
	*agentFixtureAccess
	entered chan struct{}
}

func (f restartReader) Read(ctx context.Context, _ *inv.Run, r inv.Read) (inv.Snapshot, error) {
	n := f.reads.Add(1)
	if f.entered != nil {
		close(f.entered)
		<-ctx.Done()
		return inv.Snapshot{}, ctx.Err()
	}
	reason := "OOMKilled"
	if n > 1 {
		reason = "Running"
	}
	s := inv.Snapshot{Target: r.Target.Namespace + "/" + r.Target.Name, Local: "snapshot-only"}
	err := json.Unmarshal([]byte(fmt.Sprintf(`{"items":[{"reason":%q}]}`, reason)), &s.Result)
	s.Result.At = time.Now().UTC()
	return s, err
}

func restartReply(ep Endpoint, answer string) string {
	const args = `{"ref":"selected","section":"overview"}`
	if ep.Provider == "claude" {
		if answer == "" {
			return toolResponse("first", "inspect", args)
		}
		return strings.Replace(agentText, "Observed π [E1]", answer, 1)
	}
	delta := fmt.Sprintf(`{"content":%q}`, answer)
	reason := "stop"
	if answer == "" {
		delta = fmt.Sprintf(`{"tool_calls":[{"index":0,"id":"first","type":"function","function":{"name":"inspect","arguments":%q}}]}`, args)
		reason = "tool_calls"
	}
	return "data: " + fmt.Sprintf(`{"choices":[{"index":0,"delta":%s,"finish_reason":%q}]}`, delta, reason) + "\n\ndata: [DONE]\n\n"
}

func TestUnifiedConversation(t *testing.T) {
	for _, ep := range []Endpoint{claude, {"openai", providers["openai"].base, "bearer"}, {"openrouter", providers["openrouter"].base, "bearer"}, {"openai", "https://gateway.invalid/team", "bearer"}} {
		for _, source := range []string{"native", "simulated"} {
			t.Run(ep.BaseURL+"/"+source, func(t *testing.T) {
				a, _, s, c := chatFixture(t)
				x := save(c, "synthetic-test")
				x.ProfileID = c.DefaultID
				x.Draft.Endpoint = ep
				apply(t, s, x)
				reader := restartReader{&agentFixtureAccess{ctx: t.Context()}, nil}
				a.SetAgentAccess(reader)
				if source != "native" {
					a.registry = newRegistry(source, reader)
				}
				v, e := a.New(ChatTarget{Cluster: identity.Target})
				if e != nil {
					t.Fatal(e)
				}
				q := Investigation{ThreadID: v.ThreadID, Model: "model"}
				q.Scope.Connection.ID = "local"
				q.Scope.Connection.Generation = 1
				q.Scope.Namespace = "shop"
				q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, Namespace: "shop", Kind: "Pod", APIVersion: "v1", Name: "app", UID: "one"}
				var bodies []string
				responses := []string{"Repeated failures.", "", "OOMKilled [E1]", "Check the memory limit.", "Which billing workload?", "", "Running [E1]", "New conversation."}
				s.transport = transport(func(req *http.Request) (*http.Response, error) {
					b, _ := io.ReadAll(req.Body)
					i := len(bodies)
					bodies = append(bodies, string(b))
					if i >= len(responses) {
						t.Error("extra submission")
						return nil, invalidCall
					}
					return sse(restartReply(ep, responses[i])), nil
				})
				ask := func(question string, reads int32, steps int) Turn {
					t.Helper()
					q.Question = question
					in := turnInput(a, q)
					if state, e := a.CheckTurn(in); e != nil || state.Code != "ready" {
						t.Fatal(e, state)
					}
					runTurn(t, a, in)
					a.workers.Wait()
					v := settled(t, a, q.ThreadID)
					if len(v.Turns) == 0 || v.Problem != "" {
						t.Fatal(v.Problem)
					}
					turn := v.Turns[len(v.Turns)-1]
					if turn.Status != "complete" || turn.Run.Steps != steps || turn.Run.ReadStarted != (steps > 1) || reader.reads.Load() != reads {
						t.Fatal(turn.Status, turn.Run)
					}
					for i := 0; i < steps; i++ {
						p, e := a.SentStep(q.ThreadID, turn.RequestID, i)
						if e != nil || p.Body != bodies[len(bodies)-steps+i] || strings.Count(p.Body, question) != 1 || strings.Contains(p.Body, "snapshot-only") || strings.Contains(p.Body, "Sift Investigator") {
							t.Fatal("sent step mismatch", e)
						}
					}
					return turn
				}
				ask("What does CrashLoopBackOff mean?", 0, 1)
				old := ask("Why is this one restarting?", 1, 2)
				ask("How do I fix it?", 1, 1)
				if !strings.Contains(bodies[3], "OOMKilled") || strings.Count(bodies[3], "[E1]") != strings.Count(bodies[0], "[E1]") || strings.Contains(bodies[3], "tool_result") {
					t.Fatal("lost context or replayed citation")
				}
				ask("Is it happening in billing too?", 1, 1)
				fresh := ask("Check this Pod again.", 2, 2)
				for _, item := range []struct {
					turn   Turn
					reason string
				}{{old, "OOMKilled"}, {fresh, "Running"}} {
					snap, e := a.Evidence(q.ThreadID, item.turn.RequestID, "E1")
					if e != nil || !strings.Contains(snap.Body, item.reason) || !strings.Contains(snap.Source, source) {
						t.Fatal("wrong snapshot", e)
					}
				}
				other, e := a.New(v.Target)
				if e != nil {
					t.Fatal(e)
				}
				q.ThreadID = other.ThreadID
				ask("Start over.", 2, 1)
				if strings.Contains(bodies[7], "OOMKilled") || strings.Contains(bodies[7], "billing") {
					t.Fatal("cross-thread replay")
				}
				if _, e := a.Evidence(q.ThreadID, old.RequestID, "E1"); e == nil {
					t.Fatal("foreign evidence")
				}
			})
		}
	}
}

func TestTurnBudgetAndStop(t *testing.T) {
	a, s, f, q := agentFixture(t)
	reader := restartReader{f, make(chan struct{})}
	a.SetAgentAccess(reader)
	in := turnInput(a, q)
	in.Question = strings.Repeat("a", maxRequest-512)
	if state, _ := a.CheckTurn(in); state.Code == "ready" {
		t.Fatal("overflow")
	}
	s.transport = transport(func(*http.Request) (*http.Response, error) { return sse(claudeCall), nil })
	v := runTurn(t, a, turnInput(a, q))
	select {
	case <-reader.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no read")
	}
	if e := a.Stop(q.ThreadID, v.ActiveRequestID); e != nil {
		t.Fatal(e)
	}
	a.workers.Wait()
	v = settled(t, a, q.ThreadID)
	if v.ActiveRequestID != "" || v.Turns[0].Run.Pending != nil || v.Turns[0].Status != "cancelled" || a.threads[q.ThreadID].reserved != 0 || f.reads.Load() != 1 {
		t.Fatal("late completion")
	}
}

func TestTurnBudgetAndStopAfterEvidence(t *testing.T) {
	a, s, f, q := agentFixture(t)
	in := turnInput(a, q)
	preview, e := a.PrepareTurn(in)
	if e != nil || preview.ID == "" {
		t.Fatal(e)
	}
	in.Question += strings.Repeat("a", maxRequest-len(preview.Payload.Body)-1)
	var sent int
	s.transport = transport(func(req *http.Request) (*http.Response, error) {
		sent++
		if sent > 1 {
			t.Error("submitted over budget")
		}
		return sse(claudeCall), nil
	})
	runTurn(t, a, in)
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	if sent != 1 || f.reads.Load() != 1 || len(v.Turns) != 1 || v.Turns[0].Status == "complete" || v.Turns[0].Run.Steps != 1 || v.Problem == "" {
		t.Fatal("unexpected overflow outcome", sent, f.reads.Load(), v.Problem)
	}
}

func TestTurnFailureIsSafeInActivity(t *testing.T) {
	a, s, f, q := agentFixture(t)
	a.SetAgentAccess(failedReader{f})
	s.transport = transport(func(*http.Request) (*http.Response, error) { return sse(claudeCall), nil })
	runTurn(t, a, turnInput(a, q))
	v := settled(t, a, q.ThreadID)
	if v.Failure == nil || v.Problem != v.Turns[0].Run.StopReason {
		t.Fatal("inconsistent failure", v.Problem, v.Turns[0].Run.StopReason)
	}
}
