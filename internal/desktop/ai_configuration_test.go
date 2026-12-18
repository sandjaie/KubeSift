/*
Purpose: Exercise Sift editor routing and guarded submission.
Used by: Desktop bridge tests.
Responsibilities: Verify discovery, scope, local edits and uncertain named creation.
Important: All HTTP traffic goes to the synthetic test API.
*/
package desktop

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/operation"
)

func TestSiftConfiguration(t *testing.T) {
	const live = `{"kind":"Widget","apiVersion":"review.test/v1","metadata":{"name":"web","namespace":"default","uid":"uid","resourceVersion":"7"},"spec":{"marker":"old"}}`
	const privateMarker = "localOverride"
	var creates, writes atomic.Int32
	x, ref := workloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/apis/review.test/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"review.test/v1","resources":[{"name":"widgets","kind":"Widget","namespaced":true,"verbs":["get","create","patch"]}]}`)
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/widgets/web"):
			if writes.Load() > 0 {
				fmt.Fprint(w, strings.Replace(live, "old", privateMarker, 1))
			} else {
				fmt.Fprint(w, live)
			}
		case r.Method == "PATCH" && strings.HasSuffix(r.URL.Path, "/widgets/web"):
			if r.URL.Query().Get("dryRun") != "All" {
				writes.Add(1)
			}
			fmt.Fprint(w, strings.Replace(live, "old", privateMarker, 1))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/widgets"):
			if r.URL.Query().Get("dryRun") == "All" {
				w.WriteHeader(http.StatusCreated)
				fmt.Fprint(w, strings.Replace(live, "web", "new", 1))
				return
			}
			creates.Add(1)
			w.WriteHeader(500)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})
	ref.APIVersion, ref.Kind = "review.test/v1", "Widget"
	target := ai.ReviewTarget{Resource: ref, Plural: "widgets", Proposal: ai.Proposal{Action: "edit", Changes: []operation.SiftField{{Path: "/spec/marker", JSON: `"suggested"`}}}}
	target.Scope.Connection = ref.Connection
	target.Scope.Namespace = ref.Namespace
	open := func() ActionDraft {
		d, err := openConfiguration(x, "open", target)
		if err != nil {
			t.Fatal(err)
		}
		target.DraftID, target.Suggested = d.id(), d.digest()
		return d
	}
	var review ai.NativeReview
	bind := func(r ai.NativeReview) (string, error) { review = r; return "handle", nil }
	d := open()
	if !strings.Contains(d.Suggested, "suggested") || !strings.Contains(d.Edit.YAML, "old") {
		t.Fatal("lost original draft")
	}
	input := ActionInput{Edit: &operation.EditRequest{DraftID: d.Edit.ID, YAML: strings.Replace(d.Suggested, "suggested", privateMarker, 1)}}
	if pv, err := x.PrepareEdit("manual-edit", *input.Edit); err == nil || pv.Token != "" {
		t.Error("Sift edit accepted as manual")
	}
	preview, e := prepareConfiguration(x, "prepare", target, input, bind)
	if e != nil || preview.Edit.Token != "handle" || !review.InputChanged {
		t.Fatal("review", e)
	}
	_, receipt, e := executeWorkload(x, review, "")
	if e != nil || receipt.State != "accepted" || writes.Load() != 1 {
		t.Fatal(receipt, e)
	}
	observed, e := (actionObserver{x}).Observe(t.Context(), target, receipt)
	if e != nil || observed.Effect != "observed" || strings.Contains(observed.Detail, privateMarker) {
		t.Fatal(observed, e)
	}
	target.Proposal.Action = "apply"
	d = open()
	if pv, err := x.PrepareApply("manual-apply", operation.ApplyRequest{DraftID: d.id(), YAML: d.Suggested}); err == nil || pv.Token != "" {
		t.Error("Sift apply accepted as manual")
	}
	if _, e := prepareConfiguration(x, "force", target, ActionInput{Apply: &operation.ApplyRequest{DraftID: d.Apply.ID, YAML: d.Suggested, TakeOwnership: true}}, bind); e == nil {
		t.Fatal("force without matching conflict")
	}
	x.CloseApply(d.Apply.ID)
	target.Proposal.Action = "create"
	target.Resource.Name, target.Resource.UID = "new", ""
	target.Resource.Namespace = "another"
	if _, err := openConfiguration(x, "scope", target); err == nil {
		t.Fatal("scope escaped")
	}
	target.Resource.Namespace = "default"
	d = open()
	in := ActionInput{Create: &operation.CreateRequest{DraftID: d.Create.ID, Namespace: "default", YAML: strings.Replace(d.Suggested, "new", "changed", 1)}}
	if _, e = prepareConfiguration(x, "changed", target, in, bind); e == nil {
		t.Fatal("changed name admitted")
	}
	in.Create.YAML = d.Suggested
	if pv, err := x.PrepareCreate("manual-create", *in.Create); err == nil || pv.Token != "" {
		t.Error("Sift create accepted as manual")
	}
	if _, e = prepareConfiguration(x, "create", target, in, bind); e != nil {
		t.Fatal(e)
	}
	result, receipt, e := executeWorkload(x, review, "")
	if e != nil || receipt.State != "unknown" || creates.Load() != 1 || result.Operation.Resource.UID != "" {
		t.Fatal("adopted uncertain creation", receipt, e)
	}
}
