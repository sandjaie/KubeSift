/*
Purpose: Verify isolated thread lifetimes.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Control simultaneous turns, cancellation, invalidation and memory.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func chatFixture(t *testing.T) (*Chats, ChatView, *Service, Config) {
	s, _, c := fixture(t)
	c = apply(t, s, save(c, sentinel))
	other := identity
	other.SourceID = "b"
	a := NewChats(s, func(f func([]Identity) error) error { return f([]Identity{identity, other}) }, nil)
	t.Cleanup(a.Close)
	v, e := a.Open(ChatTarget{General: true})
	if e != nil {
		t.Fatal(e)
	}
	return a, v, s, c
}
func submit(t *testing.T, a *Chats, q Submission) ChatView {
	t.Helper()
	p, e := a.Preview(q)
	if e != nil {
		t.Fatal(e)
	}
	q.PreviewID = p.ReviewID
	v, e := a.Send(q)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func settled(t *testing.T, a *Chats, id string) ChatView {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for time.Now().Before(until) {
		v, e := a.View(id)
		if e != nil {
			t.Fatal(e)
		}
		if v.ActiveRequestID == "" {
			return v
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("still active")
	return ChatView{}
}
func TestChatLifecycle(t *testing.T) {
	a, g, s, c := chatFixture(t)
	s.transport = transport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return sse(claudeSuccess), nil })
	x, _ := a.Open(ChatTarget{Cluster: identity.Target})
	other := identity.Target
	other.SourceID = "b"
	y, _ := a.Open(ChatTarget{Cluster: other})
	q := Submission{ThreadID: g.ThreadID, Question: "q", Model: "m"}
	v := submit(t, a, q)
	if _, e := a.Send(q); e == nil {
		t.Fatal("duplicate")
	}
	a.Stop(g.ThreadID, v.ActiveRequestID)
	next := submit(t, a, q)
	a.Stop(g.ThreadID, v.ActiveRequestID)
	if current, _ := a.View(g.ThreadID); current.ActiveRequestID != next.ActiveRequestID {
		t.Fatal("stale stop")
	}
	for _, id := range []string{x.ThreadID, y.ThreadID} {
		q.ThreadID = id
		submit(t, a, q)
	}
	apply(t, s, Change{ExpectedRevision: c.Revision, SourceRevision: SourceRevision([]Identity{identity}), Action: "assign", Target: identity.Target, Mode: "disabled"})
	a.Revalidate()
	if v, _ := a.View(x.ThreadID); v.ActiveRequestID != "" || v.Status != "blocked" {
		t.Fatal("not blocked")
	}
	if v, _ := a.View(y.ThreadID); v.ActiveRequestID == "" {
		t.Fatal("unrelated cancellation")
	}
	a.Delete(y.ThreadID)
	if _, e := a.View(y.ThreadID); e == nil {
		t.Fatal("reset")
	}
	a.Close()
	if _, e := a.View(g.ThreadID); e == nil {
		t.Fatal("retained")
	}
}
func TestChatBudget(t *testing.T) {
	a, g, _, _ := chatFixture(t)
	q := Submission{ThreadID: g.ThreadID, Question: "token: nope", Model: "m"}
	if _, e := a.Preview(q); e == nil {
		t.Fatal("secret")
	}
	q.Question = "q"
	a.used = 16 << 20
	if _, e := a.Preview(q); e == nil {
		t.Fatal("over budget")
	}
	for _, n := range []int{32768, 32769} {
		var gate outputGate
		_, e := gate.push(strings.Repeat("a", n), true)
		if (e == nil) != (n == 32768) {
			t.Fatal(n)
		}
	}
}

func TestChatFirstFragment(t *testing.T) {
	a, g, s, _ := chatFixture(t)
	seen := make(chan struct{}, 1)
	a.notify = func(e ChatEvent) {
		v, _ := a.View(e.ThreadID)
		if v.ActiveRequestID != "" && len(v.Turns) > 0 && v.Turns[0].Answer != "" {
			select {
			case seen <- struct{}{}:
			default:
			}
		}
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	s.transport = transport(func(*http.Request) (*http.Response, error) { r := sse(""); r.Body = reader; return r, nil })
	submit(t, a, Submission{ThreadID: g.ThreadID, Question: "test", Model: "m"})
	go io.WriteString(writer, strings.Replace(claudeText, "π", strings.Repeat("hello ", 7), 1))
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("first publish waited for another fragment")
	}
}
