/*
Purpose: Verify Sift OpenShift workflows with synthetic API discovery.
Used by: Desktop integration tests.
Responsibilities: Count submissions and distinguish visibility from acceptance.
Important: No ProjectRequest is posted on review or to probe permission.
*/
package desktop

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/operation"
)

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
