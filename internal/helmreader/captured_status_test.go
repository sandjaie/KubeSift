/*
Purpose: Check local Helm status lifetime.
Used by: Investigation regression tests.
Responsibilities: Prove a lookup without a storage client and reject other scopes.
Important: Keep private data local and use explicit targets.
*/
package helmreader

import (
	"github.com/sandjaie/KubeSift/internal/model"
	"testing"
	"time"
)

func TestCapturedStatus(t *testing.T) {
	q := Scope{Connection: model.ConnectionRef{ID: "test", Generation: 1}, Driver: "secret", Namespace: "shop", ReleaseName: "web"}
	k := scopeKey{q.Connection, q.Namespace, q.Driver}
	s := &Service{snapshots: map[scopeKey]*snapshot{k: {captured: map[string]CapturedRelease{"web": {Name: "web", Revision: "2", Status: "deployed", At: time.Now()}}}}}
	if x, ok := s.CapturedStatus(q); !ok || x.Revision != "2" {
		t.Fatal(x)
	}
	bad := q
	bad.Connection.Generation++
	if _, ok := s.CapturedStatus(bad); ok {
		t.Fatal("other generation")
	}
	s.CloseScope(q.Connection, q.Namespace, q.Driver)
	if _, ok := s.CapturedStatus(q); ok {
		t.Fatal("closed")
	}
}
