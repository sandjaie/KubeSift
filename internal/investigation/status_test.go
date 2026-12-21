/*
Purpose: Exercise status evidence against synthetic Kubernetes objects.
Used by: Investigation regression tests.
Responsibilities: Verify timestamps, projected quantities, backend identity, readiness counts and privacy.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"context"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/kube"
	networking "k8s.io/api/networking/v1"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStatusEvidence(t *testing.T) {
	for _, tc := range []struct{ kind, version, plural, body, want string }{
		{"ServiceMonitor", "monitoring.coreos.com/v1", "servicemonitors", `"spec":{"endpoints":[{"path":"private"}]}`, "scrape status unverified"},
		{"Ingress", "networking.k8s.io/v1", "ingresses", `"spec":{}`, "unavailable backend"},
		{"Pod", "v1", "pods", `"spec":{"containers":[{"name":"sidecar"},{"name":"private","resources":{"requests":{"cpu":"100m"},"limits":{"memory":"64Mi"}}}]},"status":{"startTime":"2026-01-01T01:00:00Z","containerStatuses":[{"name":"private","restartCount":4,"state":{"running":{"startedAt":"2026-01-02T01:00:00Z"}}}]}`, "100m 64Mi 2026-01-01 2026-01-02 \"restarts\":4"},
		{"Deployment", "apps/v1", "deployments", `"spec":{"replicas":3},"status":{"updatedReplicas":2,"conditions":[{"type":"Progressing","status":"True","lastUpdateTime":"2026-01-02T01:00:00Z","message":"private"}]}`, "2026-01-02 \"updated\":2"},
		{"HorizontalPodAutoscaler", "autoscaling/v2", "horizontalpodautoscalers", `"spec":{"maxReplicas":8,"metrics":[{"type":"Resource","resource":{"name":"cpu","target":{"type":"Utilization","averageUtilization":60}}}]},"status":{"currentMetrics":[{"type":"Resource","resource":{"name":"cpu","current":{"averageUtilization":88}}}]}`, "cpu 60 88"},
		{"Ingress", "networking.k8s.io/v1", "ingresses", `"spec":{"rules":[{"host":"private","http":{"paths":[{"path":"/private","backend":{"service":{"name":"api","port":{"number":8080}}}}]}}]}`, "api 8080 relatedKind"},
		{"Service", "v1", "services", `"spec":{"clusterIP":"private","ports":[{"port":80,"targetPort":8080}]}`, "80 8080"},
		{"EndpointSlice", "discovery.k8s.io/v1", "endpointslices", `"addressType":"IPv4","endpoints":[{"addresses":["private"],"conditions":{"ready":true}},{"conditions":{"ready":false}},{}]`, "\"readyEndpoints\":1 \"unknownReadiness\":1 \"endpoints\":3"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			prefix := "/apis/" + tc.version
			if tc.version == "v1" {
				prefix = "/api/v1"
			}
			k, c := workloadServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api":
					fmt.Fprint(w, `{"kind":"APIVersions","versions":["v1"]}`)
				case "/apis":
					group, version, ok := strings.Cut(tc.version, "/")
					if !ok {
						fmt.Fprint(w, `{"kind":"APIGroupList","groups":[]}`)
						return
					}
					fmt.Fprintf(w, `{"kind":"APIGroupList","groups":[{"name":%q,"versions":[{"groupVersion":%q,"version":%q}],"preferredVersion":{"groupVersion":%q,"version":%q}}]}`, group, tc.version, version, tc.version, version)
				case prefix:
					fmt.Fprintf(w, `{"kind":"APIResourceList","groupVersion":%q,"resources":[{"name":%q,"kind":%q,"namespaced":true,"verbs":["get","list"]}]}`, tc.version, tc.plural, tc.kind)
				case prefix + "/namespaces/shop/" + tc.plural + "/sample":
					fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,"metadata":{"name":"sample","uid":"one","namespace":"shop","resourceVersion":"7","annotations":{"private":"private"}},%s}`, tc.version, tc.kind, tc.body)
				default:
					t.Error(r.URL.Path)
					w.WriteHeader(404)
				}
			})
			ref := kube.ResourceRef{Connection: c, Name: "sample", Namespace: "shop", UID: "one", APIVersion: tc.version, Kind: tc.kind}
			a := NewRun(Scope{Connection: c, Namespace: "shop", Selection: &ref})
			b := NewReader(k, nil)
			if _, e := k.ReadAPIGroups(context.Background(), c, true); e != nil {
				t.Fatal(e)
			}
			s := readFixture(t, b, a, Read{Action: "inspect", Ref: "selected", Section: "overview"})
			if tc.kind == "Pod" {
				pinned := NewRunUntil(a.Scope, time.Now().Add(time.Minute), "private")
				snapshot := readFixture(t, b, pinned, Read{Action: "inspect", Ref: "selected", Section: "overview"})
				matched, others := 0, 0
				for _, row := range snapshot.Result.Items {
					if row["container"] == "selected-container" && row["limit.memory"] == "64Mi" && row["restarts"] != nil {
						matched++
					} else if row["container"] != nil {
						others++
					}
				}
				if matched != 1 || others != 1 {
					t.Fatal("lost selected container", snapshot.Result)
				}
				h := readFixture(t, b, pinned, Read{Action: "metrics", Ref: "selected-container", Preset: "1h"})
				if !h.Result.Partial || h.Result.Gap == "" {
					t.Fatal("missing history", h)
				}
			}
			data, _ := Project(s)
			for _, v := range strings.Fields(tc.want) {
				if !strings.Contains(string(data), v) {
					t.Fatalf("missing %s from %s", v, data)
				}
			}
		})
	}
}

func TestUnavailableRouteBackend(t *testing.T) {
	a := NewRun(Scope{Connection: conn, Namespace: "shop"})
	p := kube.ResourceRef{Connection: conn, APIVersion: "route.openshift.io/v1", Kind: "Route", Namespace: "shop", Name: "web", UID: "one"}
	s := Snapshot{}
	if err := a.projectWorkflow(&s, kube.WorkflowItem{Resource: p, Fields: "{}"}, "routes"); err != nil || s.Result.Gap != "unavailable backend" {
		t.Fatal(err, s.Result)
	}
}

func TestReviewedHistoryTime(t *testing.T) {
	a := NewRun(Scope{Connection: conn, Namespace: "shop"})
	then := time.Date(2026, 12, 15, 10, 0, 17, 0, time.UTC)
	a.HistoryWindow, a.HistoryEnd = "1h", then
	later := then.Add(7 * time.Minute)
	if !a.historyTime("1h", later).Equal(then) || !a.historyTime("6h", later).Equal(later) {
		t.Fatal("history moved or wrong preset")
	}
}
func TestUnapprovedBackendPorts(t *testing.T) {
	for _, port := range []networking.ServiceBackendPort{{Number: 8080}, {Name: "private"}} {
		a := NewRun(Scope{Connection: conn, Namespace: "shop"})
		var s Snapshot
		a.backend(&s, kube.ResourceRef{Connection: conn, Namespace: "other"}, networking.IngressBackend{Service: &networking.IngressServiceBackend{Name: "private", Port: port}})
		i := s.Result.Items[0]
		if len(i) != 2 || i["relatedKind"] != "Service" || i["ref"] == nil {
			t.Error("unexpected backend detail", i)
		}
	}
}

func TestSiftFindingNetworkEvidence(t *testing.T) {
	svc := kube.ResourceRef{Kind: "Service", Name: "store", UID: "svc", Namespace: "shop", APIVersion: "v1"}
	run := NewRun(Scope{Namespace: "shop", Selection: &svc})
	project := func(ref kube.ResourceRef, raw string, want ...string) {
		t.Helper()
		s := Snapshot{}
		if err := run.serviceStatus(&s, ref, raw); err != nil {
			t.Fatal(err)
		}
		b, _ := Project(s)
		if strings.Contains(string(b), "private") {
			t.Fatal("leaked metadata")
		}
		for _, field := range want {
			if !strings.Contains(string(b), field) {
				t.Errorf("missing %s in %s", field, b)
			}
		}
	}
	project(svc, `{"spec":{"selector":{"private":"private"},"ports":[{"port":80,"targetPort":"http"}]}}`, `"selectorKeys":1`)
	pod := kube.ResourceRef{Kind: "Pod", APIVersion: "v1", Namespace: "shop", Name: "app", UID: "p"}
	project(pod, `{"metadata":{"labels":{"private":"private"}}}`, `"matchesServiceSelector":true`)
	project(pod, `{"metadata":{"labels":{"private":"other"}}}`, `"matchesServiceSelector":false`)
	slice := kube.ResourceRef{Kind: "EndpointSlice", APIVersion: "discovery.k8s.io/v1", Namespace: "shop", Name: "store-a", UID: "s"}
	project(slice, `{"metadata":{"labels":{"kubernetes.io/service-name":"store"}},"ports":[{"name":"http","port":8080}],"endpoints":[{"addresses":["private"],"targetRef":{"kind":"Pod","name":"app","namespace":"shop","uid":"p"},"conditions":{"ready":true,"serving":true,"terminating":false}},{"targetRef":{"kind":"Pod","namespace":"other","name":"private","uid":"x"}}]}`, `"serviceName":"store"`, `"port":8080`, `"pod":"app"`, `"serving":true`, `"terminating":false`)

	const evidence = `{"endpoints":[{"targetRef":{"kind":"Pod","name":"app","namespace":"shop","uid":"p"}}]}`
	run.resource(pod, "pods") // A reference from an owner alone is not a Pod observation.
	var unverified Snapshot
	if err := run.serviceStatus(&unverified, slice, evidence); err != nil {
		t.Fatal(err)
	}
	if raw, _ := Project(unverified); strings.Contains(string(raw), "podUIDMatches") {
		t.Error("unverified Pod match")
	}
	if _, err := run.entry(pod, "pods", nil, nil); err != nil {
		t.Fatal(err)
	}
	project(slice, evidence, `"podUIDMatches":true`)
	project(slice, strings.Replace(evidence, `"uid":"p"`, `"uid":"old"`, 1), `"podUIDMatches":false`)
	pod.UID = "replacement"
	if _, err := run.entry(pod, "pods", nil, nil); err != ErrStale {
		t.Fatal("replaced Pod accepted", err)
	}
	svc.Namespace = "other"
	project(svc, `{"spec":{"selector":{"private":"other"},"ports":[{"port":8081}]}}`, `"port":8081`)
	if run.inspectedService.Namespace == "other" {
		t.Error("cached a one-time Service selector")
	}
}

func TestRoutePortEvidence(t *testing.T) {
	run := NewRun(Scope{Namespace: "shop"})
	for _, tc := range []struct {
		kind, version, raw string
		want               []string
	}{
		{"Ingress", "networking.k8s.io/v1", `{"spec":{"ingressClassName":"private","defaultBackend":{"service":{"name":"web","port":{"name":"http"}}}},"status":{"loadBalancer":{"ingress":[{"hostname":"private"}]}}}`, []string{`"classSpecified":true`, `"reportedAddresses":1`, `"servicePort":"http"`}},
		{"Service", "v1", `{"spec":{"ports":[{"name":"http","port":80,"targetPort":"web","protocol":"TCP"}]}}`, []string{`"portName":"http"`, `"protocol":"TCP"`, `"targetPort":"web"`}},
		{"EndpointSlice", "discovery.k8s.io/v1", `{"ports":[{"name":"http","port":8080,"protocol":"TCP"},{"port":9000,"protocol":"private"}]}`, []string{`"protocol":"TCP"`, `"port":8080`}},
	} {
		var s Snapshot
		p := kube.ResourceRef{Kind: tc.kind, APIVersion: tc.version, Namespace: "shop", Name: "web", UID: "one"}
		if err := run.serviceStatus(&s, p, tc.raw); err != nil {
			t.Fatal(err)
		}
		b, _ := Project(s)
		for _, want := range tc.want {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s missing %s in %s", tc.kind, want, b)
			}
		}
		if strings.Contains(string(b), "private") {
			t.Error("raw status exposed")
		}
	}
}

func TestClearComparisonsAfterReview(t *testing.T) {
	svc := kube.ResourceRef{Kind: "Service", Name: "web", UID: "service", Namespace: "shop", APIVersion: "v1"}
	pod := kube.ResourceRef{Kind: "Pod", Name: "old", UID: "p", Namespace: "shop", APIVersion: "v1"}
	slice := kube.ResourceRef{Kind: "EndpointSlice", Name: "web-a", UID: "s", Namespace: "shop", APIVersion: "discovery.k8s.io/v1"}
	run := NewRun(Scope{Namespace: "shop", Selection: &svc})
	const labels = `{"metadata":{"labels":{"app":"old"}}}`
	const endpoints = `{"metadata":{"labels":{"kubernetes.io/service-name":"web"}},"endpoints":[{"targetRef":{"kind":"Pod","name":"old","namespace":"shop","uid":"p"}}]}`
	project := func(ref kube.ResourceRef, raw string) string {
		t.Helper()
		var snapshot Snapshot
		if err := run.serviceStatus(&snapshot, ref, raw); err != nil {
			t.Fatal(err)
		}
		body, err := Project(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	project(svc, `{"spec":{"selector":{"app":"old"}}}`)
	entry, err := run.entry(pod, "pods", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(project(pod, labels), `"matchesServiceSelector":true`) || !strings.Contains(project(slice, endpoints), `"podUIDMatches":true`) {
		t.Fatal("missing pre-change comparisons")
	}
	run.ClearComparisons()
	if strings.Contains(project(pod, labels), "matchesServiceSelector") || strings.Contains(project(slice, endpoints), "podUIDMatches") || strings.Contains(project(slice, endpoints), "serviceName") {
		t.Fatal("stale pre-change comparison")
	}
	if run.objects[entry["ref"].(string)].ref != pod || run.objects["selected"].ref != svc {
		t.Fatal("reset removed pinned identities")
	}
	project(svc, `{"spec":{"selector":{"app":"new"}}}`)
	if _, err := run.entry(pod, "pods", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(project(pod, labels), `"matchesServiceSelector":false`) || !strings.Contains(project(slice, endpoints), `"podUIDMatches":true`) {
		t.Fatal("fresh comparison missing")
	}
}
