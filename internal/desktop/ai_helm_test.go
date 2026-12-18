/*
Purpose: Test Sift release binding and redacted completion checks.
Used by: Desktop approval tests.
Responsibilities: Reject changed targets and distinguish storage status from readiness.
Important: Tests use local release summaries only.
*/
package desktop

import (
	"errors"
	"strings"
	"testing"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/helmmanager"
	"github.com/sandjaie/KubeSift/internal/helmreader"
	"github.com/sandjaie/KubeSift/internal/model"
)

func TestSiftHelm(t *testing.T) {
	for _, action := range []string{"install", "upgrade", "rollback", "uninstall"} {
		t.Run(action, func(t *testing.T) {
			target := helmmanager.Target{Connection: model.ConnectionRef{ID: "local", Generation: 1}, Namespace: "shop", ReleaseName: "web", Driver: "secret"}
			q := ai.ReviewTarget{Proposal: ai.Proposal{Action: "helm-" + action, Name: "web", Namespace: "shop"}}
			q.Scope.Connection = target.Connection
			q.Scope.Namespace = "shop"
			q.Resource.Connection = target.Connection
			q.Resource.Name = "web"
			q.Resource.Namespace = "shop"
			q.Resource.Kind = "HelmRelease"
			in := HelmInput{Request: helmmanager.PrepareRequest{Action: action, Target: target}}
			if action != "install" {
				in.Head = &helmreader.RecordRef{Scope: target, UID: "old", Revision: "2", ResourceVersion: "7"}
			}
			if action == "install" || action == "upgrade" {
				in.Digest = "sha256:fixed"
			}
			p := helmmanager.Review{Action: action, Target: target, Current: in.Head, Digest: in.Digest}
			if !sameHelmReview(q, in, p) {
				t.Fatal("matching release refused")
			}
			if in.Head != nil {
				stale := *in.Head
				stale.Revision = "3"
				p.Current = &stale
				if sameHelmReview(q, in, p) {
					t.Fatal("stale revision")
				}
				p.Current = in.Head
			}
			p.Digest = "sha256:different"
			if sameHelmReview(q, in, p) {
				t.Fatal("stale digest")
			}
			p.Digest = in.Digest
			p.Target.Connection.Generation++
			if sameHelmReview(q, in, p) {
				t.Fatal("different connection")
			}
			revision := "3"
			if action == "install" {
				revision = "1"
			}
			head := &helmreader.ReleaseSummary{Record: helmreader.RecordRef{Scope: target, Revision: revision, UID: "fresh"}, Status: "deployed", ChartName: "private"}
			res := helmmanager.Result{Action: action, Target: target, State: "succeeded", Observed: head}
			if action == "uninstall" {
				head = nil
				res.Observed = nil
			}
			o := helmEffect(res, head, ai.HelmCheck{Driver: "secret", Revision: revision}, nil)
			if o.Effect != "observed" || !strings.Contains(o.Detail, "unverified") || strings.Contains(o.Detail, "private") {
				t.Fatalf("%+v", o)
			}
			for _, tc := range []struct{ state, want string }{{"succeeded", "accepted"}, {"unknown", "unknown"}, {"failed", "partial"}} {
				res.State = tc.state
				got := helmEffect(res, nil, ai.HelmCheck{Revision: revision}, errors.New("private"))
				if got.State != tc.want || got.Effect != "unverified" || strings.Contains(got.Detail, "private") {
					t.Errorf("read failure %+v", got)
				}
			}
			res.State = "unknown"
			if got := helmEffect(res, head, ai.HelmCheck{Revision: revision}, nil); got.State != "unknown" || got.Effect == "observed" {
				t.Fatalf("uncertain %+v", got)
			}
		})
	}
}
