/*
Purpose: Check bounded discovery and stale credentials.
Used by: Phase 2A.1 regression tests.
Responsibilities: Exercise cursor limits, denial, malformed input and cancellation.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCatalogLimits(t *testing.T) {
	s, v, c := fixture(t)
	c = apply(t, s, save(c, sentinel))
	q := DiscoveryRequest{ExpectedRevision: c.Revision, ProfileID: c.DefaultID, Endpoint: claude}
	calls := 0
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		if calls > 0 && r.URL.Query().Get("after_id") != fmt.Sprint(calls) {
			t.Fatal("cursor")
		}
		calls++
		return reply(200, fmt.Sprintf(`{"data":[{"id":"m%d"}],"has_more":true,"last_id":"%d"}`, calls, calls)), nil
	})
	v.deny = true
	if _, e := s.Discover(context.Background(), q); e == nil || calls != 0 {
		t.Fatal("locked")
	}
	v.deny = false
	out, e := s.Discover(context.Background(), q)
	if e != nil || !out.Truncated || calls != 5 || len(out.Models) != 5 {
		t.Fatal("page limit")
	}
	for _, code := range []int{401, 403, 404, 405, 429, 500, 200} {
		s.transport = transport(func(*http.Request) (*http.Response, error) { return reply(code, "<html>"+sentinel), nil })
		if _, err := s.Discover(context.Background(), q); err == nil || strings.Contains(err.Error(), sentinel) {
			t.Fatal("unsafe error")
		}
	}
	s.transport = transport(func(*http.Request) (*http.Response, error) { return reply(200, strings.Repeat(" ", 4<<20)+"{}"), nil })
	if _, err := s.Discover(context.Background(), q); err == nil {
		t.Fatal("oversized")
	}
	s.timeout = time.Millisecond
	s.transport = transport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	if _, e := s.Discover(context.Background(), q); e == nil || !strings.Contains(e.Error(), "timed out") {
		t.Fatal("deadline")
	}
}

func TestCatalogPartialAndNoDispatch(t *testing.T) {
	s, _, c := fixture(t)
	c = apply(t, s, save(c, sentinel))
	q := DiscoveryRequest{ProfileID: c.DefaultID, ExpectedRevision: c.Revision, Endpoint: claude}
	calls := 0
	body := `{"data":[],"has_more":true,"last_id":"again"}`
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls++; return reply(200, body), nil })
	changed := q
	changed.Endpoint.BaseURL = "https://other.invalid"
	changed.ConfirmedEndpoint = &changed.Endpoint
	if _, e := s.Discover(context.Background(), changed); e == nil || calls != 0 {
		t.Fatal("changed destination")
	}
	changed = q
	changed.ExpectedRevision = "old"
	if _, e := s.Discover(context.Background(), changed); e == nil || calls != 0 {
		t.Fatal("stale")
	}
	out, e := s.Discover(context.Background(), q)
	if e != nil || calls != 2 || !out.Truncated {
		t.Fatal("repeated cursor")
	}
	rows := []string{}
	for n := 0; n < 1001; n++ {
		rows = append(rows, fmt.Sprintf(`{"id":"id%d"}`, n))
	}
	body = `{"data":[` + strings.Join(rows, ",") + `]}`
	out, e = s.Discover(context.Background(), q)
	if e != nil || len(out.Models) != 1000 || !out.Truncated {
		t.Fatal("model bound")
	}
	body = `{"data":[]}`
	out, e = s.Discover(context.Background(), q)
	if e != nil || len(out.Models) != 0 || out.Truncated {
		t.Fatal("empty catalog")
	}
}
