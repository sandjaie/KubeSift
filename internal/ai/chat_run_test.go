/*
Purpose: Verify native request review.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Match actual payloads and exclude interrupted replies and key echoes.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestChatReview(t *testing.T) {
	a, g, s, _ := chatFixture(t)
	q := Submission{ThreadID: g.ThreadID, Question: "question", Model: "first"}
	p, e := a.Preview(q)
	if e != nil {
		t.Fatal(e)
	}
	q.PreviewID = p.ReviewID
	q.Question = "edited"
	if _, e := a.Send(q); e == nil {
		t.Fatal("changed preview")
	}
	q.Question = "question"
	var calls atomic.Int32
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if calls.Add(1) == 1 {
			if string(b) != p.Body {
				t.Error("payload mismatch")
			}
			return sse(claudeText), nil
		}
		return sse(claudeSuccess), nil
	})
	req := submit(t, a, q).ActiveRequestID
	v := settled(t, a, g.ThreadID)
	if len(v.Turns) != 1 || v.Turns[0].Status != "incomplete" {
		t.Fatal("incomplete lost")
	}
	if sent, e := a.Sent(g.ThreadID, req); e != nil || sent.Body != p.Body {
		t.Fatal("sent")
	}
	if _, e := a.Sent("another", req); e == nil {
		t.Fatal("scope")
	}
	q.RetryID = req
	q.Model = "other"
	q.Question = ""
	submit(t, a, q)
	v = settled(t, a, g.ThreadID)
	if v.Turns[1].Model != "first" || v.Turns[1].Status != "complete" {
		t.Fatal("retry")
	}
	q.RetryID = ""
	q.Question = "follow-up"
	p, _ = a.Preview(q)
	if strings.Contains(p.Body, "question\"") {
		t.Fatal("model change replayed another context")
	}
	q.Model = "first"
	p, _ = a.Preview(q)
	if strings.Count(p.Body, "question\"") != 1 {
		t.Fatal("replay")
	}
	q.Question = sentinel
	id := submit(t, a, q).ActiveRequestID
	v = settled(t, a, g.ThreadID)
	if len(v.Turns) != 2 || calls.Load() != 2 {
		t.Fatal("echo")
	}
	if _, e = a.Sent(g.ThreadID, id); e == nil {
		t.Fatal("unsent")
	}
}
func TestChatReviewLookup(t *testing.T) {
	a, g, s, c := chatFixture(t)
	gate := waitVault{s.vault, make(chan struct{}, 1), make(chan struct{})}
	s.vault = gate
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls.Add(1); return sse(claudeSuccess), nil })
	submit(t, a, Submission{ThreadID: g.ThreadID, Question: "hi", Model: "m"})
	<-gate.entered
	x := save(c, "")
	x.ProfileID = c.DefaultID
	x.Draft.Model = "other"
	apply(t, s, x)
	close(gate.release)
	settled(t, a, g.ThreadID)
	if calls.Load() != 0 {
		t.Fatal("stale dispatch")
	}
}

func TestChatReviewHintsAndConsent(t *testing.T) {
	a, _, s, c := chatFixture(t)
	x := save(c, "synthetic-gateway")
	x.ProfileID = c.DefaultID
	x.Draft.Endpoint = Endpoint{"claude", "https://gateway.invalid/team", "bearer"}
	apply(t, s, x)
	v, e := a.Open(ChatTarget{Cluster: identity.Target})
	if e != nil {
		t.Fatal(e)
	}
	q := Submission{ThreadID: v.ThreadID, Question: "how?", Model: "m", Hints: Hints{v.Target, "Logs", "Pod"}}
	p, e := a.Preview(q)
	if e != nil {
		t.Fatal(e)
	}
	q.PreviewID = p.ReviewID
	wrong := x.Draft.Endpoint
	wrong.Auth = "apiKey"
	q.ConfirmedEndpoint = &wrong
	if _, e = a.Send(q); e == nil {
		t.Fatal("auth consent")
	}
	q.ConfirmedEndpoint = &x.Draft.Endpoint
	q.Hints.Screen = "Events"
	if _, e = a.Send(q); e != reviewAgain {
		t.Fatal("changed hints")
	}
	s.transport = transport(func(*http.Request) (*http.Response, error) {
		return sse(strings.Replace(claudeText, "π", "synthetic-", 1) + strings.Replace(claudeSuccess, "π", "gateway", 1)), nil
	})
	submit(t, a, q)
	v = settled(t, a, v.ThreadID)
	if len(v.Turns) != 1 || v.Turns[0].Answer != "" || v.Turns[0].Status == "complete" {
		t.Fatal("output echo")
	}
}

func TestChatUnrelatedAssignmentDuringLookup(t *testing.T) {
	a, g, s, c := chatFixture(t)
	gate := waitVault{s.vault, make(chan struct{}, 1), make(chan struct{})}
	s.vault = gate
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls.Add(1); return sse(claudeSuccess), nil })
	submit(t, a, Submission{ThreadID: g.ThreadID, Question: "hi", Model: "m"})
	<-gate.entered
	apply(t, s, Change{ExpectedRevision: c.Revision, SourceRevision: SourceRevision([]Identity{identity}), Action: "assign", Target: identity.Target, Mode: "disabled"})
	a.Revalidate()
	close(gate.release)
	if v := settled(t, a, g.ThreadID); calls.Load() != 1 || len(v.Turns) != 1 || v.Turns[0].Status != "complete" {
		t.Fatal("unrelated change cancelled dispatch")
	}
}

func TestNestedCredential(t *testing.T) {
	a, g, s, _ := chatFixture(t)
	before := a.used
	var calls atomic.Int32
	s.transport = transport(func(*http.Request) (*http.Response, error) { calls.Add(1); return sse(claudeSuccess), nil })
	id := submit(t, a, Submission{ThreadID: g.ThreadID, Model: "m", Question: `{"note":"synthetic\u002dprivate"}`}).ActiveRequestID
	v := settled(t, a, g.ThreadID)
	if _, err := a.Sent(g.ThreadID, id); err == nil || len(v.Turns) != 0 || calls.Load() != 0 || a.used != before || v.Problem != unsafeText.Error() {
		t.Fatal("blocked key retained or submitted")
	}
}
