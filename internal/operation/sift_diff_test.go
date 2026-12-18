/*
Purpose: Keep Sift YAML changes separate from dedicated operations.
Used by: Native operation tests.
Responsibilities: Cover final edits, sparse apply, admission and ordinary manual reviews.
Important: Only a synthetic API can receive dry runs.
*/
package operation

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/session"
)

func TestSiftDedicatedDiff(t *testing.T) {
	const live = `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"default","uid":"uid","resourceVersion":"7"},"spec":{"replicas":1,"template":{"spec":{"containers":[{"name":"web","image":"old"}]}}}}`
	image := strings.Replace(live, "old", "new", 1)
	mixed := strings.Replace(image, `"replicas":1`, `"replicas":0`, 1)
	for _, tc := range []struct {
		version, kind, before, after string
		blocked                      bool
	}{
		{"apps/v1", "Deployment", live, mixed, true},
		{"apps/v1", "Deployment", live, image, false},
		{"apps/v1", "Deployment", "", mixed, false},
		{"apps/v1", "Deployment", live, strings.Replace(image, `"replicas":1,`, "", 1), true},
		{"apps/v1", "StatefulSet", `{"spec":{"replicas":9007199254740993}}`, `{"spec":{"replicas":9007199254740992}}`, true},
		{"apps/v1", "DaemonSet", "{}", `{"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"now"}}}}}`, true},
		{"example.test/v1", "Deployment", "{}", `{"spec":{"replicas":0}}`, false},
		{"v1", "Node", "{}", `{"spec":{"unschedulable":true}}`, true},
		{"v1", "Secret", `{"type":"helm.sh/release.v1"}`, "{}", true},
		{"v1", "ConfigMap", "", `{"metadata":{"labels":{"owner":"helm"}}}`, true},
		{"v1", "Secret", "", `{"type":"Opaque"}`, false},
		{"build.openshift.io/v1", "Build", "{}", `{"status":{"cancelled":true}}`, true},
		{"operators.coreos.com/v1alpha1", "InstallPlan", "{}", `{"spec":{"approved":true}}`, true},
		{"operators.coreos.com/v1alpha1", "Subscription", "", "{}", true},
		{"route.openshift.io/v1", "Route", "{}", `{"spec":{"host":"new"}}`, true},
		{"project.openshift.io/v1", "ProjectRequest", "", "{}", true},
	} {
		err := CheckSiftDiff(kube.ResourceRef{APIVersion: tc.version, Kind: tc.kind}, []byte(tc.before), []byte(tc.after), tc.before == "")
		if errors.Is(err, ErrSeparateReview) != tc.blocked || !tc.blocked && err != nil {
			t.Errorf("%s %s: %v", tc.version, tc.kind, err)
		}
	}
	for _, mode := range []string{"local correction", "admission", "manual", "sparse retained", "ownership omission", "apply explicit", "image"} {
		t.Run(mode, func(t *testing.T) {
			scale, req := scaleServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == "/apis/apps/v1":
					fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true,"verbs":["get","patch"]}]}`)
				case r.Method == "GET" && r.URL.Path == scalePath:
					fmt.Fprint(w, live)
				case r.Method == "PATCH" && r.URL.Query().Get("dryRun") == "All":
					if mode == "admission" || mode == "manual" || mode == "ownership omission" {
						fmt.Fprint(w, mixed)
					} else {
						fmt.Fprint(w, image)
					}
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(400)
				}
			})
			ctx := t.Context()
			reader := kube.NewService(scale.connections, session.NewManager(nil))
			target := kube.EditTarget{Connection: req.Resource.Connection, Group: "apps", Version: "v1", Kind: "Deployment", Namespace: "default", Name: "web", UID: "uid"}
			var token string
			var err error
			switch mode {
			case "sparse retained", "ownership omission", "apply explicit":
				s := NewApplyService(scale.connections, reader, scale.coordinator)
				d, e := s.OpenSiftApply(ctx, target)
				if e != nil {
					t.Fatal(e)
				}
				yaml := strings.Replace(image, `"replicas":1,`, "", 1)
				if mode == "apply explicit" {
					yaml = mixed
				}
				p, e := s.PrepareSiftApply(ctx, ApplyRequest{DraftID: d.ID, YAML: yaml})
				token, err = p.Token, e
			default:
				s := NewEditService(scale.connections, reader, scale.coordinator)
				open := s.OpenSiftEdit
				if mode == "manual" {
					open = s.OpenEdit
				}
				d, e := open(ctx, target)
				if e != nil {
					t.Fatal(e)
				}
				input := EditRequest{DraftID: d.ID, YAML: image}
				prepare := s.PrepareSiftEdit
				if mode == "manual" {
					prepare = s.PrepareEdit
					input.YAML = mixed
				}
				if mode == "local correction" {
					if p, e := prepare(ctx, input); e != nil || p.Token == "" {
						t.Fatal("initial suggestion", e)
					}
					input.YAML = mixed
				}
				p, e := prepare(ctx, input)
				token, err = p.Token, e
			}
			scale.coordinator.mu.Lock()
			issuedTokens := len(scale.coordinator.pending)
			scale.coordinator.mu.Unlock()
			if mode == "manual" || mode == "image" || mode == "sparse retained" {
				if err != nil || token == "" || issuedTokens != 1 {
					t.Fatal("ordinary change", err, issuedTokens)
				}
			} else if !errors.Is(err, ErrSeparateReview) || issuedTokens != 0 || token != "" {
				t.Fatal("missing dedicated review", err, issuedTokens)
			}
		})
	}
}

func TestSiftAdmittedIntent(t *testing.T) {
	const base = `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo"},"data":{"REDIS_HOST":"old"}}`
	const removed = `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo"}}`
	desired := strings.Replace(base, "old", "new", 1)
	if SiftAdmittedIntent(base, desired, base) || SiftAdmittedIntent(base, removed, base) || SiftAdmittedIntent("", desired, removed) {
		t.Fatal("admission silently undid the change")
	}
	if !SiftAdmittedIntent(base, desired, desired) || !SiftAdmittedIntent("", desired, strings.Replace(desired, `"new"`, `"new","added":"default"`, 1)) {
		t.Fatal("valid intent not recognized")
	}
}
