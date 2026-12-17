/*
Purpose: Check single-attempt chat transport.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Verify paths, timeouts, headers and safe provider failures.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func sse(body string) *http.Response {
	r := reply(200, body)
	r.Header.Set("Content-Type", "text/event-stream; charset=utf-8")
	return r
}
func TestChatTransport(t *testing.T) {
	s, _, _ := fixture(t)
	for _, ep := range []Endpoint{claude, {"claude", "https://gateway.invalid/team", "bearer"}, {"openai", "https://api.openai.com", "bearer"}, {"openrouter", "https://openrouter.ai/api", "bearer"}} {
		b := binding{endpoint: ep}
		p, _ := buildRequest(b, "m", "hi", nil, Hints{})
		calls := 0
		s.transport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			suffix := "/v1/chat/completions"
			if ep.Provider == "claude" {
				suffix = "/v1/messages"
				if r.Header.Get("anthropic-version") == "" {
					t.Error("version")
				}
			}
			body, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.String() != ep.BaseURL+suffix || strings.Contains(string(body), sentinel) || string(body) != string(p.body) {
				t.Error("request")
			}
			if (r.Header.Get("X-Api-Key") == sentinel) != (ep.Auth == "apiKey") || (r.Header.Get("Authorization") == "Bearer "+sentinel) != (ep.Auth == "bearer") {
				t.Error("auth")
			}
			if ep.Provider == "claude" {
				return sse(claudeSuccess), nil
			}
			return sse(openSuccess), nil
		})
		if e := s.stream(context.Background(), b, p, sentinel, func(string) error { return nil }); e != nil || calls != 1 {
			t.Fatal(e)
		}
	}
	b := binding{endpoint: claude}
	p, _ := buildRequest(b, "m", "hi", nil, Hints{})
	for _, code := range []int{200, 307, 400, 401, 403, 404, 429, 503} {
		calls := 0
		s.transport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			resp := reply(code, sentinel)
			resp.Header.Set("Location", "https://other.invalid")
			return resp, nil
		})
		if e := s.stream(context.Background(), b, p, sentinel, nil); e == nil || strings.Contains(e.Error(), sentinel) || calls != 1 {
			t.Fatal("unsafe error")
		}
	}
	s.chatIdle = 10 * time.Millisecond
	s.transport = transport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	if e := s.stream(context.Background(), b, p, sentinel, nil); e == nil || !strings.Contains(e.Error(), "timed out") {
		t.Fatal(e)
	}
}
