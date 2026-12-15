/*
Purpose: Verify provider requests without network access.
Used by: Phase 2A.1 regression tests.
Responsibilities: Check paths, authentication, consent and redirects.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

const sentinel = "synthetic-private"

func TestCatalog(t *testing.T) {
	for _, tc := range []struct {
		name         string
		ep           Endpoint
		path, header string
	}{
		{"ClaudeCatalog", claude, "/v1/models", "X-Api-Key"},
		{"OpenAIList", Endpoint{"openai", "https://api.openai.com", "bearer"}, "/v1/models", "Authorization"},
		{"RouterList", Endpoint{"openrouter", "https://openrouter.ai/api", "bearer"}, "/api/v1/models/user", "Authorization"},
		{"Gateway", Endpoint{"claude", "https://gateway.invalid/team/", "bearer"}, "/team/v1/models", "Authorization"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, c := fixture(t)
			calls := 0
			s.transport = transport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != tc.path || r.URL.RawQuery != "" || r.Body != nil {
					t.Fatal("unexpected payload")
				}
				want := sentinel
				if tc.header == "Authorization" {
					want = "Bearer " + sentinel
				}
				if r.Header.Get(tc.header) != want || len(r.Header.Values("Authorization"))+len(r.Header.Values("X-Api-Key")) != 1 {
					t.Fatal("authentication")
				}
				if tc.ep.Provider == "claude" && r.Header.Get("anthropic-version") != "2023-06-01" {
					t.Fatal("version")
				}
				return reply(200, `{"data":[{"id":"org/test"},{"id":"org/test"},{"id":"synthetic-private"},{"id":"bad id"},null]}`), nil
			})
			q := DiscoveryRequest{ExpectedRevision: c.Revision, Endpoint: tc.ep, DraftKey: sentinel}
			if tc.name == "Gateway" {
				if _, err := s.Discover(context.Background(), q); err == nil || calls != 0 {
					t.Fatal("no consent")
				}
				q.ConfirmedEndpoint = &tc.ep
			}
			out, e := s.Discover(context.Background(), q)
			if e != nil || calls != 1 || len(out.Models) != 1 || out.Models[0].ID != "org/test" || !out.Truncated {
				t.Fatal("filtering", e)
			}
		})
	}
}
func TestRedirect(t *testing.T) {
	s, _, c := fixture(t)
	calls := 0
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		resp := reply(307, sentinel)
		resp.Header.Set("Location", "https://other.invalid")
		return resp, nil
	})
	_, e := s.Discover(context.Background(), DiscoveryRequest{ExpectedRevision: c.Revision, Endpoint: claude, DraftKey: sentinel})
	if e == nil || calls != 1 || strings.Contains(e.Error(), sentinel) {
		t.Fatal("redirect")
	}
}
