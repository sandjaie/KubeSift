/*
Purpose: Test exact read grants.
Used by: Investigation regression tests.
Responsibilities: Check closed arguments, immutable targets and denied reads.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"testing"
	"time"
)

var conn = model.ConnectionRef{ID: "fixture", Generation: 1}
var pod = kube.ResourceRef{Connection: conn, APIVersion: "v1", Kind: "Pod", Namespace: "shop", Name: "web", UID: "one"}

func TestScope(t *testing.T) {
	s := Scope{Connection: conn, Namespace: "shop", Selection: &pod}
	for _, bad := range []Scope{{Connection: conn}, {Connection: conn, Namespace: "other", Selection: &pod}, {Connection: conn, Namespace: "shop", ClusterWide: true}, {Connection: model.ConnectionRef{ID: "fixture", Generation: 2}, Namespace: "shop", Selection: &pod}} {
		if bad.Validate() == nil {
			t.Fatal("accepted invalid scope")
		}
	}
	run := NewRun(s)
	d, err := run.Check(Read{Action: "inspect", Ref: "selected"})
	if err != nil || d.NeedsApproval || d.Read.Target.UID != "one" {
		t.Fatal(d, err)
	}
	node := kube.ResourceRef{Connection: conn, APIVersion: "v1", Kind: "Node", Name: "host", UID: "two"}
	r := Read{Action: "inspect", Ref: run.resource(node, "nodes")}
	d, err = run.Check(r)
	if err != nil || !d.NeedsApproval {
		t.Fatal("scope escaped")
	}
	if got, e := run.Decide(d.ID, true); e != nil || got.Target != node {
		t.Fatal("wrong target")
	}
	if _, e := run.Decide(d.ID, true); e == nil {
		t.Fatal("replay")
	}
	d, _ = run.Check(r)
	run.expires = time.Now().Add(-time.Second)
	if _, e := run.Decide(d.ID, true); e == nil {
		t.Fatal("expired")
	}
	run = NewRun(s)
	r.Ref = run.resource(node, "nodes")
	d, _ = run.Check(r)
	run.Decide(d.ID, false)
	r.Ref = run.resource(node, "nodes")
	if _, e := run.Check(r); e != ErrDeclined {
		t.Fatal("repeat denial")
	}
}

func TestToolArguments(t *testing.T) {
	for _, raw := range []string{`{"ref":"a","ref":"b"}`, `{"ref":"a","URL":"b"}`, `{"ref":"a","name":"../x"}`, `{"ref":null}`, `{}{}`, `{"ref":{"shell":"x"}}`, `{"ref":"a","section":"raw"}`} {
		if _, e := Parse(Call{"id", "inspect", []byte(raw)}); e == nil {
			t.Fatal(raw)
		}
	}
	if _, e := Parse(Call{"id", "logs", []byte(`{"ref":"selected","container":"token","lines":100,"previous":false}`)}); e != nil {
		t.Fatal(e)
	}
}

func TestScopeRBAC(t *testing.T) {
	q := kube.ResourceRef{Connection: conn, Kind: "ClusterRole", Name: "system:discovery", APIVersion: "rbac.authorization.k8s.io/v1", UID: "role"}
	a := NewRun(Scope{Connection: conn, Selection: &q})
	if e := a.Scope.Validate(); e != nil {
		t.Fatal("RBAC identity", e)
	}
	if _, e := a.entry(q, "clusterroles", nil, nil); e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{"../x", "bad/name", "http://abc", "a%2fb", "bad?key", "bad#fragment", "bad code"} {
		q.Name = v
		if (Scope{Connection: conn, Selection: &q}).Validate() == nil {
			t.Fatal(v)
		}
	}
}
func TestScopeAPIService(t *testing.T) {
	q := kube.ResourceRef{Connection: conn, Kind: "APIService", Name: "v1.", APIVersion: "apiregistration.k8s.io/v1", UID: "api"}
	a := NewRun(Scope{Connection: conn, Selection: &q})
	if e := a.Scope.Validate(); e != nil {
		t.Fatal("API identity", e)
	}
	if _, e := a.entry(q, "apiservices", nil, nil); e != nil {
		t.Fatal(e)
	}
}
