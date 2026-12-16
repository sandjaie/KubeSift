/*
Purpose: Verify bounded Pod log reads.
Used by: Investigation regression tests.
Responsibilities: Reject follow, invalid containers, cancellation and replacements.
Important: Keep private data local and use explicit targets.
*/
package kube

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLogSnapshot(t *testing.T) {
	var replace atomic.Bool
	s, c := workloadServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/log") {
			if r.URL.Query().Get("previous") != "true" || r.URL.Query().Get("container") != "side" || r.URL.Query().Get("follow") == "true" {
				t.Error("wrong container")
			}
			fmt.Fprint(w, "2026-01-01T00:00:00Z private\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web","namespace":"shop","uid":"%t"},"spec":{"containers":[{"name":"app"},{"name":"side"}]}}`, replace.Load())
	})
	q := LogRequest{Resource: ResourceRef{Connection: c, Kind: "Pod", APIVersion: "v1", Namespace: "shop", Name: "web", UID: "false"}, Container: "side", Previous: true, TailLines: 10}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	x, e := s.LogSnapshot(ctx, q)
	if e != nil || x.Lines != 1 || x.Start == nil || !strings.Contains(x.Text, "private") {
		t.Fatal(x, e)
	}
	for _, v := range []LogRequest{{Resource: q.Resource, Follow: true, TailLines: 1, Container: "side"}, {Resource: q.Resource, TailLines: 101, Container: "side"}, {Resource: q.Resource, TailLines: 1, Container: "bad"}} {
		if _, e = s.LogSnapshot(ctx, v); e == nil {
			t.Fatal("invalid request")
		}
	}
	replace.Store(true)
	if _, e = s.LogSnapshot(ctx, q); e == nil {
		t.Fatal("stale")
	}
	replace.Store(false)
	cancel()
	if _, e = s.LogSnapshot(ctx, q); e == nil {
		t.Fatal("cancelled")
	}
}
