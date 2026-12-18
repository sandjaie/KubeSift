/*
Purpose: Verify Sift Node consent and observation on a synthetic server.
Used by: Desktop integration tests.
Responsibilities: Exercise the native drain and enforce a pinned Node and scope.
Important: Checking progress must never evict a Pod or uncordon a Node.
*/
package desktop

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/explorer"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/sources"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/operation"
)

type platformProbe struct{}

func (platformProbe) ProbeAccess(context.Context, model.ConnectionRef, string, string) (kube.AccessResult, error) {
	return kube.AccessResult{AuthorizedRead: true}, nil
}

func platformServer(t *testing.T, handler http.HandlerFunc) (*ExplorerService, kube.ResourceRef) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	t.Setenv("KUBECONFIG", path)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	cfg := fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","clusters":[{"name":"test","cluster":{"server":%q,"certificate-authority-data":%q}}],"contexts":[{"name":"test","context":{"cluster":"test","user":"test"}}],"users":[{"name":"test","user":{"token":"fixture"}}]}`, server.URL, base64.StdEncoding.EncodeToString(ca))
	if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := sources.NewRegistry(filepath.Join(dir, "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	src := reg.List()[0]
	core := NewService()
	t.Cleanup(func() { core.ServiceShutdown() })
	x := newExplorerService(core)
	x.coordinator = explorer.NewCoordinator(reg, core.connections, platformProbe{})
	t.Cleanup(x.coordinator.Close)
	attempt, err := x.StartConnection(explorer.ConnectRequest{SourceID: src.SourceID, SnapshotID: src.SnapshotID, Context: "test"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := x.GetAttempt(attempt.ID)
	if err != nil || v.Ref == nil {
		t.Fatalf("fixture connection %v %v", err, v.Problem)
	}
	return x, kube.ResourceRef{Connection: *v.Ref, Name: "web", UID: "uid"}
}

func TestSiftNode(t *testing.T) {
	for _, scenario := range []string{"outside", "denied", "blocked", "replacement", "completed", "partial", "replaced-during-check", "uncordoned-during-check"} {
		t.Run(scenario, func(t *testing.T) {
			var evictions, inventory atomic.Int32
			var verifying, afterInventory atomic.Bool
			x, ref := platformServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/eviction") {
					evictions.Add(1)
					w.WriteHeader(403)
					return
				}
				switch r.URL.Path {
				case "/api/v1/nodes/web":
					uid := "uid"
					if scenario == "replacement" || scenario == "replaced-during-check" && afterInventory.Load() {
						uid = "other"
					}
					fmt.Fprintf(w, `{"kind":"Node","apiVersion":"v1","metadata":{"name":"web","uid":%q,"resourceVersion":"7"},"spec":{"unschedulable":%t}}`, uid, !(scenario == "uncordoned-during-check" && afterInventory.Load()))
				case "/api/v1":
					fmt.Fprint(w, `{"resources":[{"name":"pods/eviction","kind":"Eviction","group":"policy","version":"v1","verbs":["create"]}]}`)
				case "/api/v1/pods":
					if scenario == "denied" {
						w.WriteHeader(403)
						return
					}
					n := inventory.Add(1)
					if verifying.Load() {
						afterInventory.Store(true)
					}
					row := ""
					if scenario == "blocked" || scenario == "partial" && n >= 3 {
						row = `{"metadata":{"namespace":"other","name":"private","uid":"pod","resourceVersion":"6"},"spec":{"nodeName":"web"}}`
					}
					fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PodList","metadata":{"resourceVersion":"9"},"items":[%s]}`, row)
				default:
					w.WriteHeader(404)
				}
			})
			ref.Kind, ref.Namespace, ref.APIVersion = "Node", "", "v1"
			target := ai.ReviewTarget{Resource: ref, Proposal: ai.Proposal{Action: "drain"}}
			target.Scope.Connection = ref.Connection
			target.Scope.ClusterWide = scenario != "outside"
			var review ai.NativeReview
			in := ActionInput{Node: &operation.NodeRequest{Resource: ref, SourceVersion: "7", Action: "drain", WaitPreset: 10}}
			p, err := prepareNode(x, "test", target, in, func(r ai.NativeReview) (string, error) { review = r; return "handle", nil })
			if scenario == "completed" || scenario == "partial" || strings.HasSuffix(scenario, "-during-check") {
				if err != nil || p.Node == nil || p.Node.Token != "handle" {
					t.Fatalf("preview %v %v", p, err)
				}
				_, receipt, e := executeWorkload(x, review, "web")
				if e != nil || receipt.ResultID == "" {
					t.Fatalf("execute %v", e)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()
				for pass := range 2 {
					verifying.Store(pass == 1)
					o, e := (actionObserver{x}).Observe(ctx, target, receipt)
					if pass == 1 && strings.HasSuffix(scenario, "-during-check") {
						want := "unverified"
						if scenario == "uncordoned-during-check" {
							want = "contradicted"
						}
						if e != nil || o.Effect != want || !afterInventory.Load() {
							t.Fatalf("unsafe drain verification %+v %v", o, e)
						}
						continue
					}
					if e != nil || !strings.Contains(o.Detail, "cordoned") || strings.Contains(o.Detail, "private") || (scenario == "completed" && (o.State != "accepted" || o.Effect != "observed")) || (scenario == "partial" && (o.State != "partial" || o.Effect == "observed" || !strings.Contains(o.Detail, "blocked 1"))) {
						t.Fatalf("observation %+v %v", o, e)
					}
				}
			} else if review.Token != "" || scenario != "blocked" && err == nil || scenario == "blocked" && (err != nil || p.Node == nil || p.Node.Counts["blocked"] != 1) {
				t.Fatalf("unsafe preview %+v %v", p, err)
			}
			if evictions.Load() != 0 || scenario == "outside" && inventory.Load() != 0 {
				t.Fatal("unexpected eviction or inventory")
			}
		})
	}
}
