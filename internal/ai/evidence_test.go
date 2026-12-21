/*
Purpose: Check source identity in Sift answers and repeated inspections.
Used by: The controlled investigation suite.
Responsibilities: Distinguish reused evidence, independent observations and mismatched citations.
Important: These tests do not infer traffic health from an object name.
*/
package ai

import (
	"io"
	"net/http"
	"strings"
	"testing"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

func TestWalkthroughCitationKinds(t *testing.T) {
	kinds := map[string]string{"E1": "Service", "E2": "Deployment", "E3": "Endpoints", "E4": "Pod"}
	for _, tc := range []struct {
		answer   string
		conflict bool
	}{
		{"An Endpoints object exists [E1].", true},
		{"An Endpoints object exists. [E1]", true},
		{"Endpoints `web.frontend` exists [E1].", true},
		{"Deployment scaled to two [E2].", false},
		{"Service observed [E2].", true},
		{"Pod unstable. Service observed. [E1]", false},
		{"Service observed. Pod unstable [E1].", true},
		{"Service [E1]. An Endpoints object exists [E1].", true},
		{"- Service [E1]\n- Endpoints [E3]", false},
		{"An Endpoints object exists [E1] [E3].", false},
		{"Two Pods [E4] are ready.", false},
		{"Service [E1]. Two Pods [E3].", true},
		{"The backend is ready [E4].", false},
		{"Service [E1]. Pod [E4].", false},
	} {
		if citationConflict(tc.answer, kinds) != tc.conflict {
			t.Error(tc.answer)
		}
	}
}

func TestReusePinnedOverview(t *testing.T) {
	a, s, f, q := agentFixture(t)
	q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, Namespace: "shop", Kind: "Service", APIVersion: "v1", Name: "web", UID: "uid"}
	n := 0
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		n++
		data, _ := io.ReadAll(r.Body)
		switch n {
		case 1:
			return sse(readBatch(toolResponse("one", "inspect", `{"ref":"selected"}`), toolResponse("two", "inspect", `{"ref":"selected","section":"overview"}`))), nil
		case 2:
			if !strings.Contains(string(data), "reused") || strings.Contains(string(data), "E2") {
				t.Error("expected reuse of the first record")
			}
			return sse(toolResponse("events", "inspect", `{"ref":"selected","section":"events"}`)), nil
		default:
			return sse(agentText), nil
		}
	})
	startAgent(t, a, q)
	a.workers.Wait()
	v := settled(t, a, q.ThreadID)
	r := v.Turns[0].Run
	if n != 3 || v.Problem != "" || f.reads.Load() != 2 || strings.Join(r.EvidenceIDs, ",") != "E1,E2" || r.RemainingCalls != 5 || !strings.Contains(strings.Join(r.Activity, " "), "Reused E1") {
		t.Fatal(r.Activity, v.Problem, n)
	}
}

func TestInspectionBoundaries(t *testing.T) {
	w := agentWorker{registry: nativeRegistry(&agentFixtureAccess{})}
	pod := inv.Read{Action: "inspect", Target: kube.ResourceRef{UID: "one", Kind: "Pod", Namespace: "shop", Name: "web", APIVersion: "v1"}, Section: "overview"}
	ok := inv.Result{ID: "E1"}
	w.remember(pod, inv.Result{ID: "E2", Partial: true}, false)
	w.remember(pod, inv.Result{ID: "E3", Gap: "missing"}, false)
	w.remember(pod, ok, true)
	unpinned := pod
	unpinned.Target.UID = ""
	w.remember(unpinned, ok, false)
	events := pod
	events.Section = "events"
	w.remember(events, ok, false)
	if len(w.inspections) != 0 || w.reusable(pod, true) {
		t.Fatal("approved once, unpinned, partial or time-sensitive observation reused")
	}
	w.remember(pod, ok, false)
	key := inspection{pod.Target, pod.Section}
	replacement := key
	replacement.target.UID = "another"
	if w.inspections[key] != "E1" || w.inspections[replacement] != "" {
		t.Fatal("reuse must match the full pinned identity")
	}
	slice := pod
	slice.Target.Kind = "EndpointSlice"
	slice.Target.UID = "slice"
	w.remember(slice, inv.Result{ID: "E4"}, false)
	w.remember(inv.Read{Action: "list", Target: kube.ResourceRef{Kind: "Pod"}}, inv.Result{ID: "E5"}, false)
	if len(w.inspections) != 1 || w.inspections[key] != "E1" {
		t.Fatal("stale Pod identity comparison")
	}
	service := pod
	service.Target.Kind = "Service"
	service.Target.UID = "web"
	w.remember(service, inv.Result{ID: "E6"}, false)
	if w.inspections[key] != "" {
		t.Fatal("stale Service selector comparison")
	}
}

func TestTrafficEvidence(t *testing.T) {
	var network networkEvidence
	network.record("Service", inv.Result{ID: "E3"})
	network.record("EndpointSlice", inv.Result{ID: "E8"})
	for _, s := range []string{"The current traffic chain is intact and healthy at the moment I checked.", "The path is healthy right now, so I cannot confirm a failure.", "HTTP requests are succeeding.", "Traffic is being routed to healthy backends."} {
		if !network.overclaim(s) {
			t.Error(s)
		}
	}
	for _, s := range []string{"I cannot say the path is healthy.", "The endpoints are ready.", "Routing is configured. Traffic is unverified."} {
		if network.overclaim(s) {
			t.Error(s)
		}
	}
}
func TestTrafficCorrection(t *testing.T) {
	for _, repaired := range []bool{false, true} {
		a, s, _, q := agentFixture(t)
		q.Scope.Selection = &kube.ResourceRef{Connection: q.Scope.Connection, Namespace: "shop", Kind: "Ingress", APIVersion: "networking.k8s.io/v1", Name: "storefront", UID: "uid"}
		n := 0
		s.transport = transport(func(r *http.Request) (*http.Response, error) {
			n++
			raw, _ := io.ReadAll(r.Body)
			if n == 1 {
				return sse(toolResponse("inspect", "inspect", `{"ref":"selected"}`)), nil
			}
			answer := "The path is healthy"
			if n == 3 {
				if !strings.Contains(string(raw), "HTTP reachability") || strings.Contains(string(raw), answer) {
					t.Error("unsafe or missing correction")
				}
				if repaired {
					answer = "Ingress observed"
				}
			}
			return sse(strings.Replace(agentText, "Observed π", answer, 1)), nil
		})
		startAgent(t, a, q)
		a.workers.Wait()
		v := settled(t, a, q.ThreadID)
		turn := v.Turns[0]
		if n != 3 || strings.Contains(turn.Answer, "path is healthy") || !repaired && !strings.Contains(turn.Answer, "HTTP reachability") || turn.Run.Unverified == repaired {
			t.Error(n, turn.Answer, turn.Run, v.Problem)
		}
	}
}

func TestTrafficClaimWithLimitedEvidence(t *testing.T) {
	for _, tc := range []struct{ action, kind, gap string }{
		{"list", "Service", ""}, {"list", "EndpointSlice", ""}, {"inspect", "Service", "forbidden"}, {"inspect", "Ingress", "truncated"},
	} {
		w := agentWorker{registry: nativeRegistry(&agentFixtureAccess{})}
		r := inv.Read{Action: tc.action, Target: kube.ResourceRef{Kind: tc.kind}}
		w.remember(r, inv.Result{ID: "E1", Gap: tc.gap, Partial: tc.gap != ""}, false)
		if !w.network.overclaim("The traffic chain is intact and healthy [E1].") || strings.Contains(w.network.note(), "[E1]") {
			t.Error(tc, w.network)
		}
	}
}
