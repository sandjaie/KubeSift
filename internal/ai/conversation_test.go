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
	"slices"
	"strings"
	"testing"
	"time"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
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
	if v.ActiveRequestID != "" || v.Turns[0].Run.Pending != nil || v.Turns[0].Status != "cancelled" || !v.Turns[0].Retryable || a.threads[q.ThreadID].reserved != 0 || f.reads.Load() != 1 {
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

type pagingReader struct {
	*agentFixtureAccess
	next string
}

func (f pagingReader) Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error) {
	return inv.Snapshot{Result: inv.Result{Next: f.next, Partial: true}}, nil
}

func TestConversationExcludesEchoedHandle(t *testing.T) {
	a, s, f, q := agentFixture(t)
	token := model.ID()
	a.SetAgentAccess(pagingReader{f, token})
	var requests []string
	s.transport = transport(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		requests = append(requests, string(body))
		switch len(requests) {
		case 1:
			return sse(claudeCall), nil
		case 2:
			return sse(restartReply(claude, "Page _"+token+"_ [E1]")), nil
		default:
			return sse(claudeSuccess), nil
		}
	})
	runTurn(t, a, turnInput(a, q))
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	if len(requests) != 2 || !strings.Contains(requests[1], token) || !strings.Contains(v.Turns[0].Answer, token) {
		t.Fatal("fixture did not echo page handle")
	}
	q.Question = "What else?"
	runTurn(t, a, turnInput(a, q))
	a.workers.Wait()
	if len(requests) != 3 || strings.Contains(requests[2], token) {
		t.Fatal("replayed an old page handle")
	}
}

func TestConversationLaterStepOmitsEarlierExchange(t *testing.T) {
	a, s, _, q := agentFixture(t)
	q.Question = strings.Repeat("a", 1024)
	n := 0
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		n++
		if n == 2 {
			return sse(claudeCall), nil
		}
		return sse(agentText), nil
	})
	runTurn(t, a, turnInput(a, q))
	a.workers.Wait()
	q.Question = "Next?"
	in := turnInput(a, q)
	preview, _ := a.PrepareTurn(in)
	if preview.State.Included != 1 {
		t.Fatal("expected replay")
	}
	in.Question += strings.Repeat("a", maxRequest-len(preview.Payload.Body)-1)
	start := runTurn(t, a, in)
	a.workers.Wait()
	first, e := a.SentStep(q.ThreadID, start.ActiveRequestID, 0)
	last, err := a.SentStep(q.ThreadID, start.ActiveRequestID, 1)
	if e != nil || err != nil || first.Omitted != 0 || last.Omitted != 1 {
		t.Fatal(e, err, first.Omitted, last.Omitted)
	}
}

func TestTurnRetryActions(t *testing.T) {
	for _, tc := range []struct {
		stop, code string
		retry      bool
	}{{"refusal", "refused", false}, {"max_tokens", "limit", false}, {"rate", "rateLimit", true}} {
		t.Run(tc.code, func(t *testing.T) {
			a, s, _, q := agentFixture(t)
			s.transport = transport(func(*http.Request) (*http.Response, error) {
				if tc.stop == "rate" {
					resp := sse("")
					resp.StatusCode = 429
					return resp, nil
				}
				return sse(strings.Replace(agentText, "end_turn", tc.stop, 1)), nil
			})
			runTurn(t, a, turnInput(a, q))
			v := settled(t, a, q.ThreadID)
			if v.Failure == nil || v.Failure.Code != tc.code {
				t.Fatal(v.Failure)
			}
			in := turnInput(a, q)
			in.RetryID = v.Turns[0].RequestID
			state, _ := a.CheckTurn(in)
			if (state.Code == "ready") != tc.retry {
				t.Fatal("unexpected retry policy", state.Code)
			}
		})
	}
}

func TestOperatorJourney(t *testing.T) {
	for _, ep := range []Endpoint{claude, {"openai", providers["openai"].base, "bearer"}, {"openrouter", providers["openrouter"].base, "bearer"}} {
		t.Run(string(ep.Provider), func(t *testing.T) {
			a, _, s, c := chatFixture(t)
			change := save(c, "synthetic-test")
			change.ProfileID = c.DefaultID
			change.Draft.Endpoint = ep
			apply(t, s, change)
			reader := restartReader{&agentFixtureAccess{ctx: t.Context()}, nil}
			a.SetAgentAccess(reader)
			a.SetActionObserver(&fixtureObserver{effect: "observed", detail: "desired 2, ready 1"})
			a.EnableWorkloadReviews()
			v, e := a.New(ChatTarget{Cluster: identity.Target})
			if e != nil {
				t.Fatal(e)
			}
			q := Investigation{ThreadID: v.ThreadID, Model: "model", Question: "How do I fix this?"}
			q.Scope.Connection = model.ConnectionRef{ID: "local", Generation: 1}
			q.Scope.Namespace = "shop"
			q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "checkout", UID: "one"}
			next := `{"goal":"Restore checkout","steps":["Scale checkout","Restart checkout"],"current":1,"reason":"Count confirmed. A restart needs separate approval.","action":"restart","ref":"selected"}`
			replies := []string{restartReply(ep, "Inspect the replica count."), proposalStream(ep.Provider, scaleArgs, false),
				strings.Replace(proposalStream(ep.Provider, next, false), `"change"`, `"second"`, 1), restartReply(ep, ""), restartReply(ep, "Still unresolved [E2]")}
			var requests []string
			s.transport = transport(func(r *http.Request) (*http.Response, error) {
				body, _ := io.ReadAll(r.Body)
				requests = append(requests, string(body))
				if len(requests) > len(replies) {
					return nil, invalidCall
				}
				return sse(replies[len(requests)-1]), nil
			})
			startAgent(t, a, q)
			a.workers.Wait()
			if got := settled(t, a, q.ThreadID); got.Turns[0].Run.Plan != nil || reader.reads.Load() != 0 {
				t.Fatal("advice started work")
			}
			q.Question = "Fix checkout"
			startAgent(t, a, q)
			first := waitPlan(t, a, q.ThreadID, 1)
			if first.RemainingCalls != 7 {
				t.Fatal(first)
			}
			var writes int
			key := first.Plan.Key
			handle, e := a.BindReview(key, NativeReview{Token: "private-preview", Action: "scale", ExpiresAt: time.Now().Add(time.Minute), Revoke: func() {}})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = a.ClaimReview(key, handle); e != nil {
				t.Fatal(e)
			}
			writes++
			if e = a.RecordAction(key, Receipt{Action: "scale", ResultID: "private-result", State: "accepted"}); e != nil {
				t.Fatal(e)
			}
			second := waitPlan(t, a, q.ThreadID, 2)
			if second.RemainingCalls != 5 || len(second.Plan.Steps) != 2 || second.Plan.Steps[0].Effect != "observed" || second.Plan.Steps[1].State != "Review needed" {
				t.Fatal(second.Plan)
			}
			if e = a.DismissReview(second.Plan.Key, true); e != nil {
				t.Fatal(e)
			}
			if _, e = a.ClaimReview(second.Plan.Key, handle); e == nil {
				writes++
			}
			a.workers.Wait()
			end := settled(t, a, q.ThreadID)
			if writes != 1 || reader.reads.Load() != 1 || len(requests) != 5 || end.Problem != "" || end.Turns[1].Run.Plan.State != "Rejected" {
				t.Fatal(writes, reader.reads.Load(), end.Problem)
			}
			for i, body := range requests {
				if (i < 3) != strings.Contains(body, proposalDefinition.Description) {
					t.Errorf("request %d: unexpected proposal capability", i)
				}
				if strings.Contains(body, "private-") || strings.Contains(body, handle) || !strings.Contains(body, "propose_change") || i < 3 && !strings.Contains(body, "native confirmation") {
					t.Fatal("missing safeguards or leaked native state")
				}
			}
			if end.Turns[1].Run.Plan.Steps[0].ResultID != "private-result" {
				t.Fatal("lost original operation link")
			}
			if !strings.Contains(requests[2], "desired 2, ready 1") || !strings.Contains(requests[3], "declined") {
				t.Fatal("missing fresh evidence or decision")
			}
		})
	}
}

func TestOperatorCoverage(t *testing.T) {
	base := strings.Fields("scale restart rollback delete edit apply create helm-install helm-upgrade helm-rollback helm-uninstall")
	node := strings.Fields("cordon uncordon drain")
	selected := inv.Scope{Connection: model.ConnectionRef{ID: "test", Generation: 1}}
	selected.Selection = &kube.ResourceRef{Connection: selected.Connection, Kind: "Node", APIVersion: "v1", Name: "node", UID: "id"}
	workflow := strings.Fields("delete-project create-route edit-route delete-route start-build rebuild cancel-build install-operator approve-plan remove-subscription remove-csv")
	s := inv.Scope{Connection: model.ConnectionRef{ID: "test", Generation: 1}, Namespace: "team-a", ProjectUID: "one"}
	cluster := inv.Scope{Connection: s.Connection, ClusterWide: true}
	p := kube.ProjectCapabilities{Request: true, Delete: true, Get: true}
	w := kube.WorkflowDiscovery{BuildActions: map[string]bool{"buildconfigs/instantiate": true, "builds/clone": true}}
	for _, kind := range strings.Fields("Route BuildConfig Build Subscription PackageManifest OperatorGroup CatalogSource InstallPlan ClusterServiceVersion") {
		w.Resources = append(w.Resources, kube.APIResourceDescriptor{Kind: kind, Get: true, List: true, Create: true, Patch: true, Delete: true})
	}
	for _, tc := range []struct {
		name  string
		s     inv.Scope
		p     kube.ProjectCapabilities
		w     kube.WorkflowDiscovery
		extra []string
	}{
		{"selected node", selected, p, w, node[:2]},
		{"cluster", cluster, p, w, append(node, "request-project")}, {"project", s, p, w, workflow}, {"absent", s, kube.ProjectCapabilities{}, kube.WorkflowDiscovery{}, nil},
		{"restricted", s, p, kube.WorkflowDiscovery{Resources: []kube.APIResourceDescriptor{{Kind: "Build", Get: true, Patch: true}}}, []string{"delete-project", "cancel-build"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := nativeRegistry(&agentFixtureAccess{})
			reg.operator = true
			reg.actions = availableActions(tc.s, OpenShiftActions(tc.s, tc.p, tc.w))
			var schema struct {
				Properties struct{ Action struct{ Enum []string } }
			}
			if err := json.Unmarshal(proposalFor(reg.fresh().actionNames()).Schema, &schema); err != nil {
				t.Fatal(err)
			}
			advertised := schema.Properties.Action.Enum
			expected := append(slices.Clone(base), tc.extra...)
			if tc.s.Namespace == "" && !tc.s.ClusterWide {
				expected = slices.DeleteFunc(expected, func(name string) bool { return strings.HasPrefix(name, "helm-") })
			}
			slices.Sort(expected)
			slices.Sort(advertised)
			if !slices.Equal(advertised, expected) {
				t.Fatalf("advertised %v can review and observe %v", advertised, expected)
			}
			for _, action := range workflow {
				if slices.Contains(advertised, action) && !(Proposal{Action: action}).OpenShift() {
					t.Fatalf("unbound workflow %s", action)
				}
			}
		})
	}
}
