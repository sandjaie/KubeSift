/*
Purpose: Exercise bounded native reads against synthetic discovery and inventory.
Used by: Investigation regression tests.
Responsibilities: Check pagination, disclosure, descriptor and identity failures.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"context"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/config"
	"github.com/sandjaie/KubeSift/internal/connection"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/session"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func workloadServer(t *testing.T, handler http.HandlerFunc) (*kube.Service, model.ConnectionRef) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	path := filepath.Join(t.TempDir(), "config")
	data := fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","clusters":[{"name":"test","cluster":{"server":%q}}],"contexts":[{"name":"test","context":{"cluster":"test","user":"test"}}],"users":[{"name":"test","user":{}}]}`, server.URL)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := config.Load([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := snapshot.Resolve("test")
	if err != nil {
		t.Fatal(err)
	}
	connections := connection.NewManager(nil)
	sessions := session.NewManager(func(model.Event) {})
	service := kube.NewService(connections, sessions)
	ref, err := connections.Open(context.Background(), resolved)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(connections.CloseAll)
	return service, ref
}

func fixture(t *testing.T) (*Reader, *Run) {
	k, c := workloadServer(t, func(w http.ResponseWriter, q *http.Request) {
		if q.Method != "GET" {
			t.Error("write")
		}
		w.Header().Set("Content-Type", "application/json")
		switch q.URL.Path {
		case "/api":
			fmt.Fprint(w, `{"kind":"APIVersions","versions":["v1"]}`)
		case "/apis":
			fmt.Fprint(w, `{"kind":"APIGroupList","groups":[]}`)
		case "/api/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"pods","kind":"Pod","namespaced":true,"verbs":["list","get"]},{"name":"widgets","kind":"Widget","namespaced":true,"verbs":["list"]},{"name":"things","kind":"Thing","namespaced":true,"verbs":["get"]}]}`)
		case "/api/v1/namespaces/shop/widgets":
			a := []string{}
			for i := 1; i <= 100; i++ {
				a = append(a, fmt.Sprintf(`{"apiVersion":"v1","kind":"Widget","metadata":{"name":"item-%03d","namespace":"shop","uid":"private-%d"},"spec":{"key":"private"}}`, i, i))
			}
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"WidgetList","metadata":{"resourceVersion":"1","continue":"private"},"items":[%s]}`, strings.Join(a, ","))
		case "/api/v1/namespaces/shop/pods/web", "/api/v1/namespaces/shop/things/web":
			kind := "Pod"
			if strings.Contains(q.URL.Path, "things") {
				kind = "Thing"
			}
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":%q,"metadata":{"namespace":"shop","name":"web","uid":"one","resourceVersion":"7","annotations":{"note":"private"}},"spec":{"nodeName":"private","containers":[{"name":"private"}]},"status":{"phase":"Pending","message":"private","containerStatuses":[{"name":"private","state":{"waiting":{"reason":"ImagePullBackOff","message":"private"}}}]}}`, kind)
		default:
			w.WriteHeader(403)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","reason":"Forbidden","code":403,"message":"private"}`)
		}
	})
	p := pod
	p.Connection = c
	return NewReader(k, nil), NewRun(Scope{Connection: c, Namespace: "shop", Selection: &p})
}
func readFixture(t *testing.T, b *Reader, a *Run, r Read) Snapshot {
	t.Helper()
	d, e := a.Check(r)
	if e != nil || d.NeedsApproval {
		t.Fatal(e, d)
	}
	s, e := b.Read(context.Background(), a, d.Read)
	if e != nil {
		t.Fatal(e)
	}
	data, e := Project(s)
	if e != nil || strings.Contains(string(data), "private") || len(data) > 8192 {
		t.Fatal(e, string(data))
	}
	return s
}
func TestAgentInventory(t *testing.T) {
	b, a := fixture(t)
	readFixture(t, b, a, Read{Action: "discover", Version: "v1"})
	var r Read
	for key, d := range a.resources {
		if d.Kind == "Widget" {
			r = Read{Action: "list", Resource: key}
		}
	}
	s := readFixture(t, b, a, r)
	if len(s.Result.Items) != 50 || s.Result.Next == "" {
		t.Fatal(s.Result)
	}
	r.Page = s.Result.Next
	r.NamePrefix = "x"
	if _, e := a.Check(r); e == nil {
		t.Fatal("changed filter")
	}
	r.NamePrefix = ""
	s = readFixture(t, b, a, r)
	if s.Result.Items[0]["name"] != "item-051" {
		t.Fatal(s)
	}
	if _, e := a.Check(r); e == nil {
		t.Fatal("replay")
	}
}
func TestAgentInspect(t *testing.T) {
	b, a := fixture(t)
	ctx := context.Background()
	if e := b.ValidateSelection(ctx, a.Scope); e != nil {
		t.Fatal(e)
	}
	s := readFixture(t, b, a, Read{Action: "inspect", Ref: "selected", Section: "overview"})
	data, _ := Project(s)
	if !strings.Contains(string(data), "ImagePullBackOff") {
		t.Fatal(string(data))
	}
	readFixture(t, b, a, Read{Action: "discover", Version: "v1"})
	for k, d := range a.resources {
		if d.Kind == "Thing" {
			s = readFixture(t, b, a, Read{Action: "inspect", Resource: k, Name: "web", Section: "overview"})
			if len(s.Result.Items) != 1 || s.Result.Items[0]["phase"] != nil {
				t.Fatal(s)
			}
		}
		if d.Kind == "Pod" {
			s = readFixture(t, b, a, Read{Action: "list", Resource: k})
			if s.Result.Gap != "forbidden" {
				t.Fatal(s)
			}
		}
	}
	a.Scope.Selection.UID = "replacement"
	if b.ValidateSelection(ctx, a.Scope) == nil {
		t.Fatal("replacement")
	}
}

func TestAgentInventoryFamilies(t *testing.T) {
	for _, tc := range []struct {
		group, kind, plural string
		ns                  bool
	}{
		{"apps", "Deployment", "deployments", true}, {"", "Service", "services", true}, {"", "PersistentVolumeClaim", "persistentvolumeclaims", true}, {"", "ConfigMap", "configmaps", true}, {"rbac.authorization.k8s.io", "Role", "roles", true}, {"policy", "PodDisruptionBudget", "poddisruptionbudgets", true}, {"", "Namespace", "namespaces", false}, {"", "Node", "nodes", false}, {"", "Event", "events", true}, {"route.openshift.io", "Route", "routes", true}, {"example.org", "Widget", "widgets", true},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			prefix, version := "/api/v1", "v1"
			if tc.group != "" {
				version = tc.group + "/v1"
				prefix = "/apis/" + version
			}
			ns, path := "", prefix+"/"
			if tc.ns {
				ns = "shop"
				path += "namespaces/shop/"
			}
			k, c := workloadServer(t, func(w http.ResponseWriter, q *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch q.URL.Path {
				case "/api":
					fmt.Fprint(w, `{"kind":"APIVersions","versions":["v1"]}`)
				case "/apis":
					if tc.group == "" {
						w.WriteHeader(403)
						return
					}
					fmt.Fprintf(w, `{"kind":"APIGroupList","groups":[{"name":%q,"versions":[{"groupVersion":%q,"version":"v1"}],"preferredVersion":{"groupVersion":%q,"version":"v1"}}]}`, tc.group, version, version)
				case prefix:
					fmt.Fprintf(w, `{"kind":"APIResourceList","groupVersion":%q,"resources":[{"name":%q,"kind":%q,"namespaced":%t,"verbs":["list","get"]}]}`, version, tc.plural, tc.kind, tc.ns)
				case path + tc.plural:
					fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,"metadata":{"resourceVersion":"7"},"items":[]}`, version, tc.kind+"List")
				default:
					t.Errorf("unexpected route %s", q.URL.Path)
					w.WriteHeader(404)
				}
			})
			b := NewReader(k, nil)
			a := NewRun(Scope{Connection: c, ClusterWide: true})
			if tc.group == "" && !readFixture(t, b, a, Read{Action: "discover"}).Result.Partial {
				t.Fatal("missing partial catalog")
			}
			readFixture(t, b, a, Read{Action: "discover", Group: tc.group, Version: "v1"})
			if len(a.resources) != 1 {
				t.Fatal("missing descriptor")
			}
			if _, e := k.ReadAPIGroups(context.Background(), c, true); e != nil {
				t.Fatal(e)
			}
			for key := range a.resources {
				if s := readFixture(t, b, a, Read{Action: "list", Resource: key, Namespace: ns}); s.Result.Gap != "" {
					t.Fatal(s)
				}
			}
		})
	}
}
