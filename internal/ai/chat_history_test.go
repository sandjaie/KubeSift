/*
Purpose: Verify local conversation history.
Used by: Native conversation tests.
Responsibilities: Check exact scope, search, deletion and capacity under concurrent replies.
Important: Use synthetic profiles and transports only.
*/
package ai

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestChatHistoryScope(t *testing.T) {
	a, g, s, _ := chatFixture(t)
	target := ChatTarget{Cluster: identity.Target}
	x, e := a.Open(target)
	if e != nil {
		t.Fatal(e)
	}
	y, e := a.New(target)
	if e != nil || x.ThreadID == y.ThreadID || x.GroupID != y.GroupID {
		t.Fatal("new thread")
	}
	other := target
	other.Cluster.SourceID = "b"
	z, e := a.New(other)
	if e != nil || z.GroupID == x.GroupID || z.GroupID == g.GroupID {
		t.Fatal("source")
	}
	for _, id := range []string{x.ThreadID, y.ThreadID} {
		r, e := a.Rename(id, "  π [sample]  ")
		if e != nil || r.Title != "π [sample]" {
			t.Fatal("title")
		}
	}
	for _, title := range []string{" ", "bad\nname", "sk-private", strings.Repeat("π", 81)} {
		if _, e := a.Rename(x.ThreadID, title); e == nil {
			t.Fatal("unsafe title")
		}
	}
	if _, e := a.List(x.ThreadID, strings.Repeat("π", 257)); e == nil {
		t.Fatal("query")
	}
	check := func(id, q string, n int) {
		t.Helper()
		r, e := a.List(id, q)
		if e != nil || len(r) != n {
			t.Fatal("scope", n, e)
		}
		if n == 2 && r[0].ThreadID != y.ThreadID {
			t.Fatal("order")
		}
	}
	check(x.ThreadID, "Π [SAMPLE]", 2)
	check(x.ThreadID, ".*", 0)
	check(g.ThreadID, "", 1)
	check(z.ThreadID, "", 1)
	s.transport = transport(func(*http.Request) (*http.Response, error) { return sse(claudeSuccess), nil })
	submit(t, a, Submission{ThreadID: x.ThreadID, Question: "First fragment", Model: "m"})
	settled(t, a, x.ThreadID)
	check(y.ThreadID, "FRAGMENT", 1)
	p, e := a.Preview(Submission{ThreadID: y.ThreadID, Question: "other", Model: "m2"})
	if e != nil || strings.Contains(p.Body, "fragment") || strings.Contains(p.Body, "sample") {
		t.Fatal("cross-thread request")
	}
	next := identity
	next.SnapshotID = "next"
	a.guard = func(f func([]Identity) error) error { return f([]Identity{next}) }
	a.Revalidate()
	fresh, e := a.Open(ChatTarget{Cluster: next.Target})
	if e != nil || fresh.GroupID != x.GroupID {
		t.Fatal("snapshot churn")
	}
	next.Fingerprint = "replacement"
	next.SnapshotID = "final"
	a.Revalidate()
	replacement, e := a.Open(ChatTarget{Cluster: next.Target})
	if e != nil || replacement.GroupID == x.GroupID {
		t.Fatal("replacement")
	}
	check(replacement.ThreadID, "", 1)
	check(x.ThreadID, "", 2)
	if old, _ := a.View(x.ThreadID); old.Status != "blocked" {
		t.Fatal("stale chat")
	}
	check(z.ThreadID, "", 1)
}
func TestPaddedChatTitle(t *testing.T) {
	a, x, _, _ := chatFixture(t)
	name := strings.Repeat("😀", 80)
	row, err := a.Rename(x.ThreadID, strings.Repeat(" ", 65536)+name)
	if err != nil || row.Title != name {
		t.Fatal("expected trimmed 80-character title", err)
	}
}

func TestChatHistoryDelete(t *testing.T) {
	a, x, s, _ := chatFixture(t)
	y, _ := a.New(x.Target)
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	defer close(release)
	s.transport = transport(func(r *http.Request) (*http.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return sse(claudeSuccess), nil
	})
	req := submit(t, a, Submission{ThreadID: x.ThreadID, Question: "one", Model: "first"}).ActiveRequestID
	submit(t, a, Submission{ThreadID: y.ThreadID, Question: "two", Model: "other"})
	for range 2 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("missing concurrent stream")
		}
	}
	if _, e := a.Sent(x.ThreadID, req); e != nil {
		t.Fatal(e)
	}
	if e := a.Delete(x.ThreadID); e != nil {
		t.Fatal(e)
	}
	if _, e := a.Sent(x.ThreadID, req); e == nil {
		t.Fatal("retained payload")
	}
	if _, e := a.View(x.ThreadID); e == nil {
		t.Fatal("resurrected")
	}
	if v, e := a.View(y.ThreadID); e != nil || v.Model != "other" || v.ActiveRequestID == "" {
		t.Fatal("sibling")
	}
	a.Delete(y.ThreadID)
	a.workers.Wait()
	if a.used != 0 {
		t.Fatal("capacity leak")
	}
	for range 64 {
		if _, e := a.New(x.Target); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := a.New(x.Target); e != capacity {
		t.Fatal("thread cap")
	}
	list, _ := a.Open(x.Target)
	a.Delete(list.ThreadID)
	if _, e := a.New(x.Target); e != nil {
		t.Fatal(e)
	}
}
