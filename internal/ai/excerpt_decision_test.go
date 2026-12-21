/*
Purpose: Check independent diagnostic consent across provider protocols.
Used by: Sift conversation tests.
Responsibilities: Exercise approval, refusal, stale decisions, retransmission and memory isolation.
Important: Only synthetic event data and local response streams are used.
*/
package ai

import (
	"context"
	"encoding/json"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type diagnosticReader struct{ *agentFixtureAccess }

func (f diagnosticReader) Read(_ context.Context, _ *inv.Run, read inv.Read) (inv.Snapshot, error) {
	f.reads.Add(1)
	s := inv.Snapshot{Target: "shop/app"}
	s.Result.At = time.Now()
	s.AddEvent(kube.ResourceEvent{UID: "one", Message: "local-only\nshared-marker\nBearer hidden-marker"})
	return s, nil
}
func TestExcerptConsent(t *testing.T) {
	for _, ep := range []Endpoint{claude, {"openai", providers["openai"].base, "bearer"}, {"openrouter", providers["openrouter"].base, "bearer"}} {
		for _, mode := range []string{"share", "decline", "stop", "source", "model", "target", "route"} {
			t.Run(string(ep.Provider)+"/"+mode, func(t *testing.T) {
				a, _, s, c := chatFixture(t)
				t.Cleanup(a.Close)
				x := save(c, "synthetic-test")
				x.ProfileID = c.DefaultID
				x.Draft.Endpoint = ep
				apply(t, s, x)
				f := diagnosticReader{&agentFixtureAccess{ctx: t.Context()}}
				a.SetAgentAccess(f)
				v, e := a.New(ChatTarget{Cluster: identity.Target})
				if e != nil {
					t.Fatal(e)
				}
				q := Investigation{ThreadID: v.ThreadID, Model: "model", Question: "Read events"}
				q.Scope.Connection.ID = "local"
				q.Scope.Connection.Generation = 1
				q.Scope.Namespace = "shop"
				q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, Namespace: "shop", Kind: "Pod", APIVersion: "v1", Name: "app", UID: "one"}
				call := func(id, name, args string) string {
					return strings.NewReplacer(`"change"`, `"`+id+`"`, "propose_change", name).Replace(proposalStream(ep.Provider, args, false))
				}
				const args = `{"evidence":"E1","item":1,"first":1,"last":3}`
				var calls atomic.Int32
				const approved = "shared-marker\n[redacted]"
				s.transport = transport(func(r *http.Request) (*http.Response, error) {
					raw, _ := io.ReadAll(r.Body)
					n := calls.Add(1)
					wire := string(raw)
					if strings.Contains(wire, "local-only") || strings.Contains(wire, "hidden-marker") || strings.Contains(wire, "shared-marker") != (mode == "share" && (n == 3 || n == 4)) {
						t.Errorf("unexpected disclosure on round %d", n)
					}
					if mode == "share" && (n == 3 || n == 4) {
						encoded, _ := json.Marshal(approved)
						if !strings.Contains(strings.ReplaceAll(wire, `\\`, `\`), string(encoded[1:len(encoded)-1])) {
							t.Error("text changed")
						}
					}
					switch n {
					case 1:
						return sse(call("events", "inspect", `{"ref":"selected","section":"events"}`)), nil
					case 2:
						return sse(call("excerpt", "request_excerpt", args)), nil
					case 3:
						if mode == "decline" {
							return sse(call("again", "request_excerpt", strings.Replace(args, `"last":3`, `"last":7`, 1))), nil
						}
						return sse(call("check", "inspect", `{"ref":"selected","section":"overview"}`)), nil
					case 4:
						return sse(restartReply(ep, "shared-marker [E1]")), nil
					default:
						return sse(restartReply(ep, "Done")), nil
					}
				})
				id := startAgent(t, a, q)
				var p ExcerptPreview
				for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
					view, _ := a.View(q.ThreadID)
					if len(view.Turns) > 0 && view.Turns[0].Run.Excerpt != nil {
						p = *view.Turns[0].Run.Excerpt
						break
					}
					if view.ActiveRequestID == "" {
						t.Fatal("no review", view.Problem)
					}
					time.Sleep(time.Millisecond)
				}
				if p.ID == "" || calls.Load() != 2 {
					t.Fatal("no independent preview")
				}
				updated, e := a.PreviewExcerpt(q.ThreadID, id, "E1", 1, 2, 3)
				if e != nil || updated.Text != approved || a.DecideExcerpt(q.ThreadID, id, p.ID, true) == nil {
					t.Fatal("old selection accepted or text mismatch", e)
				}
				if mode == "decline" {
					a.mu.Lock()
					a.threads[q.ThreadID].memory.ids["prior"] = true
					a.mu.Unlock()
				}
				if mode == "stop" {
					a.Stop(q.ThreadID, id)
				} else if mode != "share" && mode != "decline" {
					a.mu.Lock()
					rec := a.threads[q.ThreadID].records[id]
					w := rec.excerpt.worker
					switch mode {
					case "source":
						delete(rec.sources, "E1")
					case "target":
						w.q.Scope.Namespace = "another"
					case "model":
						w.q.Model = "different"
					case "route":
						rec.steps[0].Destination = "https://different.invalid"
					}
					a.mu.Unlock()
				}
				err := a.DecideExcerpt(q.ThreadID, id, updated.ID, mode != "decline")
				if mode != "share" && mode != "decline" {
					if err == nil || calls.Load() != 2 {
						t.Error("stale decision submitted")
					}
					a.Stop(q.ThreadID, id)
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				done := settled(t, a, q.ThreadID)
				if mode == "decline" {
					a.mu.Lock()
					th := a.threads[q.ThreadID]
					if !th.memory.ids["prior"] || th.memory.ids[id] {
						t.Error("unexpected decline boundary")
					}
					// A subsequent Allow once or proposal uses this same turn ID.
					th.excludeMemory(id)
					if th.memory.ids["prior"] {
						t.Error("later grant failed to retire prior segment")
					}
					a.mu.Unlock()
				}
				if calls.Load() != 4 || done.Turns[0].Run.Plan != nil || done.Turns[0].Run.Excerpt != nil {
					t.Fatal("unexpected action or repeat", done.Problem, calls.Load())
				}
				q.Question = "What next?"
				startAgent(t, a, q)
				settled(t, a, q.ThreadID)
				if calls.Load() != 5 {
					t.Fatal("follow up unavailable")
				}
			})
		}
	}
}

func TestSiftFindingPendingExcerptMemory(t *testing.T) {
	a, _, _, q := agentFixture(t)
	a.mu.Lock()
	th := a.threads[q.ThreadID]
	th.memory.ids = map[string]bool{"prior": true, "current": true}
	th.ActiveRequestID = "current"
	ctx, cancel := context.WithCancel(t.Context())
	th.cancel = cancel
	th.reserved = agentBudget
	w := agentWorker{run: inv.NewRun(q.Scope), ctx: ctx, a: a, id: "current", q: q, b: th.bound}
	a.mu.Unlock()
	defer cancel()
	if _, err := w.requestExcerpt(excerptRequest{evidence: "missing"}, "c"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !th.memory.ids["prior"] {
		t.Fatal("unshared excerpt erased prior history")
	}
}

type eventPair struct{ *agentFixtureAccess }

func (f eventPair) Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error) {
	s := inv.Snapshot{Target: "shop/app"}
	s.AddEvent(kube.ResourceEvent{UID: "one", Message: "Error: ImagePullBackOff"})
	s.AddEvent(kube.ResourceEvent{UID: "two", Message: "Back-off pulling image registry.invalid/test"})
	s.AddEvent(kube.ResourceEvent{UID: "three", Message: "-----BEGIN PRIVATE KEY-----"})
	return s, nil
}

func TestChooseAnotherEvent(t *testing.T) {
	t.Run("recover", func(t *testing.T) { checkChangedEvent(t, false) })
	t.Run("decline", func(t *testing.T) { checkChangedEvent(t, true) })
}

func checkChangedEvent(t *testing.T, decline bool) {
	a, s, f, q := agentFixture(t)
	t.Cleanup(a.Close)
	a.SetAgentAccess(eventPair{f})
	q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, Namespace: "shop", Kind: "Pod", APIVersion: "v1", Name: "app", UID: "one"}
	var n atomic.Int32
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		i := n.Add(1)
		if strings.Contains(string(raw), "Error: ImagePullBackOff") || strings.Contains(string(raw), "registry.invalid") != (i == 3 && !decline) {
			t.Error("unexpected disclosure", i)
		}
		switch i {
		case 1:
			return sse(toolResponse("a", "inspect", `{"ref":"selected","section":"events"}`)), nil
		case 2:
			return sse(toolResponse("b", "request_excerpt", `{"evidence":"E1","item":1,"first":1,"last":20}`)), nil
		default:
			return sse(agentText), nil
		}
	})
	id := startAgent(t, a, q)
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		v, _ := a.View(q.ThreadID)
		if len(v.Turns) == 0 || v.Turns[0].Run.Excerpt == nil {
			time.Sleep(time.Millisecond)
			continue
		}
		old := v.Turns[0].Run.Excerpt
		if old.Truncated || old.Last != 1 || len(old.EventItems) != 2 || old.EventItems[0] != 1 || old.EventItems[1] != 2 {
			t.Fatal("unexpected line range or selectable events", old.Truncated, old.Last, old.EventItems)
		}
		if _, err := a.PreviewExcerpt(q.ThreadID, id, "E2", 2, 1, 1); err == nil {
			t.Fatal("crossed evidence")
		}
		if _, err := a.PreviewExcerpt(q.ThreadID, id, "E1", 2, 2, 20); err == nil {
			t.Fatal("unexpected preview for a missing line")
		}
		after, _ := a.View(q.ThreadID)
		failed := after.Turns[0].Run.Excerpt
		if a.DecideExcerpt(q.ThreadID, id, old.ID, true) == nil || a.DecideExcerpt(q.ThreadID, id, failed.ID, true) == nil || failed.Text != "" {
			t.Fatal("failed replacement exposed or permitted sharing the previous excerpt")
		}
		if !failed.Unavailable || failed.ID == "" || failed.Item != 2 {
			t.Fatal("missing decline-only state")
		}
		if decline {
			if err := a.DecideExcerpt(q.ThreadID, id, failed.ID, false); err != nil {
				t.Fatal(err)
			}
		} else {
			next, err := a.PreviewExcerpt(q.ThreadID, id, "E1", 2, 1, 1)
			if err != nil || next.Item != 2 || !strings.Contains(next.Text, "registry.invalid") || a.DecideExcerpt(q.ThreadID, id, old.ID, true) == nil {
				t.Fatal("event replacement", err)
			}
			if err = a.DecideExcerpt(q.ThreadID, id, next.ID, true); err != nil {
				t.Fatal(err)
			}
		}
		done := settled(t, a, q.ThreadID)
		if n.Load() != 3 || done.Problem != "" {
			t.Fatal(n.Load(), done.Problem)
		}
		return
	}
	t.Fatal("review unavailable")
}
