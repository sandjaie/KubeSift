/*
Purpose: Check session capability evidence.
Used by: Investigation regression tests.
Responsibilities: Exercise explicit rejections, manual models, serial calls and route isolation.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestModelCapabilities(t *testing.T) {
	a, s, _, q := agentFixture(t)
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"unsupported_parameter","param":"tools","message":"private"}}`))}, nil
	})
	x, e := a.ReviewInvestigation(q)
	if e != nil || x.Capabilities.Tools != "unknown" {
		t.Fatal(e, x.Capabilities)
	}
	startAgent(t, a, q)
	v := settled(t, a, q.ThreadID)
	if v.Capabilities.Tools != "unsupported" || v.Capabilities.Text != "unknown" || strings.Contains(v.Problem, "private") {
		t.Fatal(v)
	}
	if _, e = a.ReviewInvestigation(q); e != noTools {
		t.Fatal(e)
	}
	if _, e = a.Preview(Submission{ThreadID: q.ThreadID, Question: "hello", Model: q.Model}); e != nil {
		t.Fatal(e)
	}
	b := a.threads[q.ThreadID].bound
	b.endpoint.BaseURL = "https://other.example.org"
	if a.caps.lookup(b, q.Model).Tools != "unknown" {
		t.Fatal("gateway leak")
	}
	q.Model = "manual"
	x, e = a.ReviewInvestigation(q)
	if e != nil || x.Capabilities.Tools != "unknown" {
		t.Fatal(e)
	}
	n := 0
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		n++
		if n == 1 {
			return sse(claudeCall), nil
		}
		return sse(agentText), nil
	})
	startAgent(t, a, q)
	c := settled(t, a, q.ThreadID).Capabilities
	if c.Tools != "supported" || c.Text != "supported" || c.Streaming != "supported" || c.Multiple != "unknown" || c.Structured != "unknown" {
		t.Fatal(c)
	}
	if _, e = a.ReviewInvestigation(q); e != nil {
		t.Fatal(e)
	}
}

func TestRejectedStreaming(t *testing.T) {
	a, s, _, q := agentFixture(t)
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"unsupported_parameter","param":"stream"}}`))}, nil
	})
	a.caps.observe(a.threads[q.ThreadID].bound, q.Model, 0, noTools)
	text := Submission{ThreadID: q.ThreadID, Question: "hello", Model: q.Model}
	submit(t, a, text)
	v := settled(t, a, q.ThreadID)
	if v.Capabilities.Streaming != "unsupported" {
		t.Fatal(v)
	}
	if _, e := a.Preview(text); e != noStream {
		t.Fatal(e)
	}
	if _, e := a.ReviewInvestigation(q); e != noStream {
		t.Fatal(e)
	}
}

func TestRejectedToolControls(t *testing.T) {
	for _, param := range []string{"tool_choice", "parallel_tool_calls"} {
		a, s, f, q := agentFixture(t)
		n := 0
		s.transport = transport(func(*http.Request) (*http.Response, error) {
			n++
			if n == 1 {
				return sse(claudeCall), nil
			}
			body := `{"error":{"code":"unsupported_parameter","param":"` + param + `","message":"private"}}`
			return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		startAgent(t, a, q)
		a.workers.Wait()
		v := settled(t, a, q.ThreadID)
		if n != 2 || f.reads.Load() != 1 || !strings.Contains(v.Problem, param) || strings.Contains(v.Problem, "private") || v.Capabilities.Streaming != "supported" || v.Capabilities.Tools != "supported" {
			t.Fatal(param, n, f.reads.Load(), v.Problem, v.Capabilities)
		}
	}
}

func TestInvalidBatchCapabilities(t *testing.T) {
	start := strings.Index(claudeCall, `data: {"type":"content_block_start"`)
	end := strings.Index(claudeCall, `data: {"type":"message_delta"`)
	second := strings.ReplaceAll(claudeCall[start:end], `"index":0`, `"index":1`)
	for _, block := range []string{second, strings.NewReplacer("first", "second", "discover", "unknown").Replace(second)} {
		a, s, f, q := agentFixture(t)
		s.transport = transport(func(*http.Request) (*http.Response, error) {
			return sse(claudeCall[:end] + block + claudeCall[end:]), nil
		})
		startAgent(t, a, q)
		v := settled(t, a, q.ThreadID)
		if v.Problem == "" || v.Capabilities.Tools != "unknown" || v.Capabilities.Multiple != "unknown" || f.reads.Load() != 0 {
			t.Error("invalid batch changed capabilities", v.Capabilities)
		}
	}
}
