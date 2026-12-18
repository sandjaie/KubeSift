/*
Purpose: Verify Sift OpenShift workflows with synthetic API discovery.
Used by: Desktop integration tests.
Responsibilities: Count submissions and distinguish visibility from acceptance.
Important: No ProjectRequest is posted on review or to probe permission.
*/
package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/explorer"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/sources"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/operation"
)

func TestSiftWorkflowAbsence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		missing    bool
	}{
		{"unstructured", "", false},
		{"text/plain", "proxy miss", false},
		{"text/html", "<h1>Not Found</h1>", false},
		{"api", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`, false},
		{"other", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404,"details":{"group":"route.openshift.io","kind":"routes","name":"other"}}`, false},
		{"target", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404,"details":{"group":"route.openshift.io","kind":"routes","name":"web"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x, ref := platformServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasPrefix(tc.name, "text/") {
					w.Header().Set("Content-Type", tc.name)
				}
				w.WriteHeader(404)
				fmt.Fprint(w, tc.body)
			})
			_, err := x.ReadWorkflow("observation", kube.WorkflowQuery{Connection: ref.Connection, Namespace: "demo", Kind: "Route", Name: "web", UID: "uid"})
			var p *model.Problem
			if !errors.As(err, &p) || (p.Code == "not_found") != tc.missing {
				t.Fatalf("unexpected absence evidence %v", err)
			}
		})
	}
}

func TestSiftProjectRoute(t *testing.T) {
	var posts, writes atomic.Int32
	var changed atomic.Bool
	x, ref := platformServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		const project = `{"apiVersion":"project.openshift.io/v1","kind":"Project","metadata":{"name":"demo","uid":"%s","resourceVersion":"7"},"status":{"phase":"Active"}}`
		switch r.Method + " " + r.URL.Path {
		case "GET /api":
			fmt.Fprint(w, `{"kind":"APIVersions","versions":["v1"]}`)
		case "GET /apis":
			fmt.Fprint(w, `{"kind":"APIGroupList","groups":[{"name":"project.openshift.io","versions":[{"groupVersion":"project.openshift.io/v1","version":"v1"}]},{"name":"route.openshift.io","versions":[{"groupVersion":"route.openshift.io/v1","version":"v1"}]}]}`)
		case "GET /apis/project.openshift.io/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"project.openshift.io/v1","resources":[{"name":"projects","kind":"Project","namespaced":false,"verbs":["get","list","delete"]},{"name":"projectrequests","kind":"ProjectRequest","namespaced":false,"verbs":["list","create"]}]}`)
		case "GET /apis/route.openshift.io/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"route.openshift.io/v1","resources":[{"name":"routes","kind":"Route","namespaced":true,"verbs":["get","list","create","patch","delete"]}]}`)
		case "GET /apis/project.openshift.io/v1/projectrequests":
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
		case "POST /apis/project.openshift.io/v1/projectrequests":
			posts.Add(1)
			w.WriteHeader(201)
			fmt.Fprintf(w, project, "original")
		case "GET /apis/project.openshift.io/v1/projects/demo":
			if posts.Load() == 0 {
				w.WriteHeader(404)
				return
			}
			if changed.Load() {
				fmt.Fprintf(w, project, "other")
				return
			}
			fmt.Fprintf(w, project, "original")
		case "POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			fmt.Fprint(w, `{"kind":"SelfSubjectAccessReview","apiVersion":"authorization.k8s.io/v1","status":{"allowed":true}}`)
		case "POST /apis/route.openshift.io/v1/namespaces/demo/routes":
			if r.URL.Query().Get("dryRun") != "All" {
				writes.Add(1)
			}
			fmt.Fprint(w, `{"kind":"Route","apiVersion":"route.openshift.io/v1","metadata":{"name":"web","namespace":"demo","uid":"route","resourceVersion":"9"},"spec":{"to":{"name":"web","kind":"Service"}}}`)
		default:
			w.WriteHeader(403)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`)
		}
	})
	var review ai.NativeReview
	bind := func(r ai.NativeReview) (string, error) { review = r; return "handle", nil }
	target := ai.ReviewTarget{Proposal: ai.Proposal{Action: "request-project", Name: "demo", Ref: "new"}}
	target.Scope.Connection = ref.Connection
	target.Scope.ClusterWide = true
	target.Resource = kube.ResourceRef{Connection: ref.Connection, Kind: "Project", APIVersion: kube.ProjectVersion, Name: "demo"}
	p, e := prepareOpenShift(x, "preview", target, ActionInput{Project: &operation.ProjectFields{Name: "demo"}}, bind)
	if e != nil || posts.Load() != 0 || p.Project == nil || p.Project.Token != "handle" {
		t.Fatalf("unexpected preview %v posts %d", e, posts.Load())
	}
	_, receipt, e := executeWorkload(x, review, "")
	if e != nil || receipt.State != "accepted" || posts.Load() != 1 {
		t.Fatalf("project %v %v", receipt, e)
	}
	o, e := (actionObserver{x}).Observe(t.Context(), target, receipt)
	if e != nil || o.Effect != "observed" {
		t.Fatalf("project observation %+v %v", o, e)
	}
	target.Scope.ClusterWide = false
	target.Scope.Namespace = "demo"
	target.Scope.ProjectUID = "original"
	target.Proposal = ai.Proposal{Action: "create-route", Name: "web", Namespace: "demo", Ref: "new"}
	target.Resource = kube.ResourceRef{Connection: ref.Connection, Kind: "Route", APIVersion: "route.openshift.io/v1", Name: "web", Namespace: "demo"}
	req := operation.RouteRequest{Target: workflowQuery(target), Action: "create-route", Fields: kube.RouteFields{To: kube.RouteBackend{Kind: "Service", Name: "web"}}}
	in := ActionInput{Route: &req}
	for _, replace := range []bool{false, true} {
		_, e = prepareOpenShift(x, "review", target, in, bind)
		if e != nil {
			t.Fatal(e)
		}
		changed.Store(replace)
		_, receipt, e = executeWorkload(x, review, "")
		if e != nil || writes.Load() != 1 {
			t.Fatalf("writes after replacement %d %v", writes.Load(), e)
		}
		if !replace {
			o, e = (actionObserver{x}).Observe(t.Context(), target, receipt)
			if e != nil || o.Effect != "unverified" || o.Detail != "forbidden" {
				t.Fatalf("forbidden %+v %v", o, e)
			}
		} else if receipt.State != "cancelled-before-send" {
			t.Fatal(receipt.State)
		}
	}
}

func TestSiftBuildCancellation(t *testing.T) {
	for phase, want := range map[string]string{"Running": "pending", "New": "pending", "Pending": "pending", "Cancelled": "observed", "Complete": "contradicted", "Error": "contradicted", "Failed": "contradicted", "unrecognized": "unverified"} {
		got := buildEffect(ai.Observation{State: "accepted", Effect: "unverified"}, "cancel-build", kube.BuildEvidence{Phase: phase, Cancelled: true})
		if got.Effect != want || got.State != "accepted" {
			t.Errorf("%s %+v", phase, got)
		}
	}
}

func TestSiftBuildOperator(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	fixture := exec.CommandContext(ctx, "python3", "-B", "../../scripts/project-fixture.py", "--workflows", dir)
	if err := fixture.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	defer func() { cancel(); _ = fixture.Wait() }()
	path := filepath.Join(dir, "projects.kubeconfig")
	for {
		if data, e := os.ReadFile(path); e == nil && json.Valid(data) {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("synthetic server unavailable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Setenv("KUBECONFIG", path)
	reg, err := sources.NewRegistry(filepath.Join(dir, "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	src := reg.List()[0]
	core := NewService()
	defer core.ServiceShutdown()
	x := newExplorerService(core)
	x.coordinator = explorer.NewCoordinator(reg, core.connections, platformProbe{})
	defer x.coordinator.Close()
	attempt, err := x.StartConnection(explorer.ConnectRequest{SourceID: src.SourceID, SnapshotID: src.SnapshotID, Context: "openshift-project-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := x.GetAttempt(attempt.ID)
	if err != nil || v.Ref == nil {
		t.Fatal("fixture connection failed")
	}
	target := func(action, kind, name string, newObject bool) ai.ReviewTarget {
		api := "operators.coreos.com/v1alpha1"
		if kind == "Build" || kind == "BuildConfig" {
			api = "build.openshift.io/v1"
		}
		r := kube.ResourceRef{Connection: *v.Ref, Namespace: "team-a", Kind: kind, APIVersion: api, Name: name}
		if !newObject {
			r.UID = name + "-uid"
		}
		return ai.ReviewTarget{Resource: r, Scope: inv.Scope{Connection: *v.Ref, Namespace: "team-a", ProjectUID: "fixture-a"}, Proposal: ai.Proposal{Action: action}}
	}
	var review ai.NativeReview
	bind := func(v ai.NativeReview) (string, error) { review = v; return "bound", nil }
	run := func(q ai.ReviewTarget, in ActionInput) operation.OperationResult {
		t.Helper()
		p, e := prepareOpenShift(x, "preview", q, in, bind)
		if e != nil || p.Workflow == nil || p.Workflow.Token != "bound" {
			t.Fatalf("preview %s %v", q.Proposal.Action, e)
		}
		ack := ""
		if p.Workflow.Typed {
			ack = p.Workflow.Name
		}
		result, r, e := executeWorkload(x, review, ack)
		if e != nil || r.State != "accepted" {
			t.Fatalf("submit %s %v %v", q.Proposal.Action, r.State, e)
		}
		o, e := (actionObserver{x}).Observe(ctx, q, r)
		want := "observed"
		if q.Proposal.Action == "cancel-build" {
			want = "pending"
		}
		if e != nil || o.Effect != want || strings.Contains(o.Detail, "fixture-private") {
			t.Errorf("observe %s %+v %v", q.Proposal.Action, o, e)
		}
		if q.Proposal.Action == "install-operator" {
			// Same identity and Manual approval, but different reviewed inputs.
			req := in.Operator
			for _, change := range []func(*operation.OperatorRequest){
				func(v *operation.OperatorRequest) { v.Package = "other" },
				func(v *operation.OperatorRequest) { v.Channel = "other" },
				func(v *operation.OperatorRequest) { v.Catalog = "other" },
				func(v *operation.OperatorRequest) { v.CatalogNamespace = "other" },
			} {
				other := *req
				change(&other)
				r.Template = subscriptionDigest(other.Catalog, other.CatalogNamespace, other.Package, other.Channel, "Manual")
				mismatch, err := (actionObserver{x}).Observe(ctx, q, r)
				if err != nil || mismatch.Effect != "contradicted" {
					t.Errorf("accepted a different Subscription spec: %+v %v", mismatch, err)
				}
			}
		}
		return *result.Operation
	}
	reject := func(q ai.ReviewTarget, in ActionInput) {
		t.Helper()
		n := len(x.ListOperationResults())
		if _, e := prepareOpenShift(x, "bad", q, in, bind); e == nil || len(x.ListOperationResults()) != n {
			t.Fatal("stale input accepted", q.Proposal.Action)
		}
	}
	for _, q := range []ai.ReviewTarget{target("start-build", "BuildConfig", "builder", false), target("rebuild", "Build", "builder-run", false), target("cancel-build", "Build", "builder-run", false)} {
		req := operation.BuildActionRequest{Action: q.Proposal.Action, Target: workflowQuery(q), Version: "stale"}
		reject(q, ActionInput{Build: &req})
		req.Version = "3"
		run(q, ActionInput{Build: &req})
	}
	install := target("install-operator", "Subscription", "new-sub", true)
	req := operation.OperatorRequest{Action: "install-operator", Target: workflowQuery(install), Catalog: "gone", CatalogNamespace: "team-a", Package: "demo", Channel: "stable"}
	reject(install, ActionInput{Operator: &req})
	req.Catalog = "catalog"
	run(install, ActionInput{Operator: &req})
	for _, row := range x.ListOperationResults() {
		if row.Action == "approve-plan" {
			t.Fatal("installation approved a plan")
		}
	}
	approve := target("approve-plan", "Subscription", "demo", false)
	run(approve, ActionInput{Operator: &operation.OperatorRequest{Action: "approve-plan", Target: workflowQuery(approve), Version: "3"}})
	remove := target("remove-subscription", "Subscription", "demo", false)
	prior := run(remove, ActionInput{Operator: &operation.OperatorRequest{Action: "remove-subscription", Target: workflowQuery(remove), Version: "3"}})
	for _, row := range x.ListOperationResults() {
		if row.Action == "remove-csv" {
			t.Fatal("removed CSV with Subscription")
		}
	}
	csv := target("remove-csv", "ClusterServiceVersion", "demo.v1", false)
	seed, e := openShiftSeed(x, csv)
	if e != nil || seed.RemovalID != prior.OperationID {
		t.Fatal("missing receipt", e)
	}
	del := operation.OperatorRequest{Action: "remove-csv", Target: workflowQuery(csv), Version: "3", RemovalID: "stale"}
	reject(csv, ActionInput{Operator: &del})
	del.RemovalID = seed.RemovalID
	run(csv, ActionInput{Operator: &del})
}
