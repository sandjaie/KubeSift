/*
Purpose: Prove that a temporary read grant cannot change action scope.
Used by: Sift investigation tests.
Responsibilities: Check pinned identity and expiration.
Important: Use synthetic references only.
*/
package investigation

import (
	"testing"
	"time"

	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
)

func TestActionRef(t *testing.T) {
	p := kube.ResourceRef{Connection: model.ConnectionRef{ID: "a", Generation: 1}, Namespace: "shop", APIVersion: "v1", Kind: "Pod", Name: "api", UID: "original"}
	run := NewRun(Scope{Connection: p.Connection, Namespace: p.Namespace, Selection: &p})
	for _, key := range []string{"selected", run.resource(p, "pods")} {
		if got, e := run.ActionRef(key); e != nil || got != p {
			t.Fatal(e)
		}
	}
	other := p
	other.Namespace = "elsewhere"
	key := run.resource(other, "pods")
	d, e := run.Check(Read{Action: "inspect", Ref: key})
	if e != nil || !d.NeedsApproval {
		t.Fatal(e)
	}
	if _, e := run.Decide(d.ID, true); e != nil {
		t.Fatal(e)
	}
	missing, stale := p, p
	missing.UID = ""
	stale.Connection.Generation++
	for _, id := range []string{key, "unknown", run.resource(missing, "pods"), run.resource(stale, "pods")} {
		if _, e := run.ActionRef(id); e == nil {
			t.Fatal("accepted invalid identity")
		}
	}
	run.expires = time.Now()
	if _, e := run.ActionRef("selected"); e == nil {
		t.Fatal("expired")
	}
}
