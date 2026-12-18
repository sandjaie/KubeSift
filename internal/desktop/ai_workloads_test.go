/*
Purpose: Exercise Sift workload previews against native services.
Used by: Desktop integration tests.
Responsibilities: Count real submissions separately from previews and test shared manual locks.
Important: The API server and all objects are synthetic and local.
*/
package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/config"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/operation"
)

func workloadServer(t *testing.T, handler http.HandlerFunc) (*ExplorerService, kube.ResourceRef) {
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
	core := NewService()
	t.Cleanup(func() { core.ServiceShutdown() })
	c, err := core.connections.Open(t.Context(), resolved)
	if err != nil {
		t.Fatal(err)
	}
	return newExplorerService(core), kube.ResourceRef{Connection: c, Kind: "Deployment", APIVersion: "apps/v1", Namespace: "default", Name: "web", UID: "uid"}
}

func TestSiftWorkloadReview(t *testing.T) {
	const deployment = `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"default","uid":"uid","resourceVersion":"7"},"spec":{"replicas":1,"template":{"metadata":{"annotations":{}},"spec":{"containers":[{"name":"app","image":"demo:new"}]}}},"status":{}}`
	const scale = `{"kind":"Scale","apiVersion":"autoscaling/v1","metadata":{"name":"web","namespace":"default","uid":"uid","resourceVersion":"7"},"spec":{"replicas":1}}`
	for _, tc := range []struct {
		action, scenario, want string
		writes                 int32
	}{
		{"scale", "double", "accepted", 1}, {"scale", "lost", "unknown", 1},
		{"scale", "changed", "stale", 0}, {"scale", "replaced", "stale", 0},
		{"scale", "wrong acknowledgement", "failed", 0}, {"scale", "expired", "failed", 0},
		{"scale", "manual lock", "failed", 1}, {"delete", "double", "accepted", 1},
		{"restart", "double", "accepted", 1}, {"rollback", "double", "accepted", 1},
	} {
		t.Run(tc.action+"/"+tc.scenario, func(t *testing.T) {
			var writes atomic.Int32
			var reviewed atomic.Bool
			entered, release := make(chan struct{}), make(chan struct{})
			x, ref := workloadServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case "GET":
					switch {
					case strings.HasSuffix(r.URL.Path, "/scale"):
						fmt.Fprint(w, scale)
					case strings.HasSuffix(r.URL.Path, "/web-old"):
						fmt.Fprint(w, `{"kind":"ReplicaSet","apiVersion":"apps/v1","metadata":{"name":"web-old","namespace":"default","uid":"source","resourceVersion":"11","annotations":{"deployment.kubernetes.io/revision":"2"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"web","uid":"uid","controller":true}]},"spec":{"template":{"spec":{"containers":[{"name":"app","image":"demo:old"}]}}}}`)
					default:
						body := deployment
						if reviewed.Load() && tc.scenario == "changed" {
							body = strings.Replace(body, `"7"`, `"8"`, 1)
						}
						if reviewed.Load() && tc.scenario == "replaced" {
							body = strings.Replace(body, `"uid":"uid"`, `"uid":"other"`, 1)
						}
						fmt.Fprint(w, body)
					}
				case "POST":
					w.WriteHeader(403)
				default:
					var body json.RawMessage
					if json.NewDecoder(r.Body).Decode(&body) != nil {
						t.Error("missing payload")
					}
					if r.URL.Query().Get("dryRun") != "All" && !strings.Contains(string(body), `"dryRun"`) {
						writes.Add(1)
						if tc.scenario == "lost" {
							w.WriteHeader(503)
							return
						}
						if tc.scenario == "manual lock" {
							close(entered)
							<-release
						}
					}
					switch r.Method {
					case "DELETE":
						fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Success"}`)
					case "PUT":
						count := "2"
						if tc.scenario == "wrong acknowledgement" {
							count = "0"
						}
						fmt.Fprint(w, strings.Replace(scale, `"replicas":1`, `"replicas":`+count, 1))
					case "PATCH":
						if tc.action == "rollback" {
							fmt.Fprint(w, strings.Replace(deployment, "demo:new", "demo:old", 1))
							return
						}
						var ops []struct{ Value any }
						json.Unmarshal(body, &ops)
						value, _ := json.Marshal(ops[len(ops)-1].Value)
						fmt.Fprint(w, strings.Replace(deployment, `"annotations":{}`, `"annotations":{"kubectl.kubernetes.io/restartedAt":`+string(value)+`}`, 1))
					}
				}
			})
			now := time.Now()
			if tc.scenario == "expired" {
				x.core.coordinator = operation.NewCoordinator(x.core.connections, func() time.Time { return now })
				x.core.scale = operation.NewScaleService(x.core.connections, x.core.coordinator)
			}
			count := int32(2)
			target := ai.ReviewTarget{Resource: ref, Proposal: ai.Proposal{Action: tc.action, Replicas: &count}}
			source := kube.ResourceRef{Connection: ref.Connection, APIVersion: "apps/v1", Kind: "ReplicaSet", Namespace: "default", Name: "web-old", UID: "source"}
			in := ActionInput{}
			switch tc.action {
			case "scale":
				in.Scale = &operation.ScaleRequest{Resource: ref, SourceVersion: "7", ReplicasText: "2"}
				if tc.scenario == "wrong acknowledgement" {
					in.Scale.ReplicasText = "0"
				}
			case "delete":
				in.Delete = &operation.DeleteRequest{Resource: ref, SourceVersion: "7"}
			case "restart":
				in.Restart = &operation.RestartRequest{Resource: ref, SourceVersion: "7"}
			case "rollback":
				in.Rollback = &operation.RollbackRequest{Resource: ref, ResourceVersion: "7", Source: source, SourceVersion: "11", Revision: "2"}
			}
			var native ai.NativeReview
			preview, err := prepareWorkload(x, "preview", target, in, func(r ai.NativeReview) (string, error) { native = r; return "handle", nil })
			if err != nil || native.Token == "" || native.Token == "handle" || writes.Load() != 0 {
				t.Fatal("preview", err)
			}
			raw, _ := json.Marshal(preview)
			if strings.Contains(string(raw), native.Token) || !strings.Contains(string(raw), "handle") {
				t.Fatal("token exposed")
			}
			if _, err := x.ExecuteScale("handle", "web"); err == nil {
				t.Fatal("manual claim")
			}
			if tc.scenario == "manual lock" {
				manual, e := x.PrepareScale("manual", *in.Scale)
				if e != nil {
					t.Fatal(e)
				}
				done := make(chan struct{})
				go func() { defer close(done); x.ExecuteScale(manual.Token, "") }()
				defer func() { close(release); <-done }()
				select {
				case <-entered:
				case <-time.After(3 * time.Second):
					t.Fatal("no manual write")
				}
			}
			ack := "web"
			if tc.scenario == "wrong acknowledgement" {
				ack = ""
			}
			if tc.scenario == "expired" {
				now = now.Add(10 * time.Minute)
			}
			reviewed.Store(true)
			_, receipt, e := executeWorkload(x, native, ack)
			if tc.scenario == "manual lock" && (receipt.FailureCode != "busy" || receipt.ResultID != "") {
				t.Fatal("manual conflict lost its pre-submission reason", receipt)
			}
			if receipt.State != tc.want || writes.Load() != tc.writes {
				t.Fatal(receipt, e, writes.Load())
			}
			if tc.writes == 1 && tc.scenario != "manual lock" {
				_, again, _ := executeWorkload(x, native, ack)
				if again.ResultID != receipt.ResultID || writes.Load() != 1 {
					t.Fatal("replayed")
				}
			}
		})
	}
	s, _, _ := chatDesktop(t)
	if _, e := s.ConfirmAction(ai.PlanKey{}, "approved", "web"); e == nil {
		t.Fatal("forged approval")
	}
}

func TestSiftScaleSeed(t *testing.T) {
	ref := kube.ResourceRef{Kind: "Deployment", Name: "web", UID: "123"}
	seed := workloadSeed(ai.Proposal{Action: "scale"}, kube.ResourceDetail{Resource: ref, ResourceVersion: "42", ObjectJSON: `{"spec":{"replicas":0,"template":{"private":"sentinel"}}}`})
	b, _ := json.Marshal(seed)
	if seed.Desired == nil || *seed.Desired != 0 || strings.Contains(string(b), "sentinel") {
		t.Fatal(string(b))
	}
}
