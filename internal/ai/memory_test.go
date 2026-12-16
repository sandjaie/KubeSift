/*
Purpose: Check per-thread replay isolation.
Used by: KubeSift Ask AI.
Responsibilities: Exercise boundary changes, historical citations and encoded byte limits.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"fmt"
	"strings"
	"testing"
)

func remember(t *thread, k memoryKey, id string, reset bool) {
	t.acceptMemory(k, id, reset)
	t.Turns = append(t.Turns, Turn{RequestID: id, Question: id, Status: "complete", Answer: "OOMKilled [E1]", Run: &RunView{Partial: true}})
}
func TestThreadMemory(t *testing.T) {
	_, _, _, q := agentFixture(t)
	k := memoryKeyFor(binding{identity: identity}, "m", &q.Scope, "native")
	var a, a2, b, g thread
	for i := 0; i < 7; i++ {
		remember(&a, k, fmt.Sprint(i), false)
		remember(&a2, k, fmt.Sprint("thread-A2", i), false)
		remember(&b, memoryKey{1}, fmt.Sprint("B", i), false)
		remember(&g, memoryKey{2}, fmt.Sprint("general", i), false)
	}
	w := a.replay(k, false)
	if len(w.Pairs) != 6 || w.Omitted != 1 || w.Pairs[0][0].Content != "1" || w.Pairs[5][0].Content != "6" || !strings.Contains(w.Pairs[0][1].Content, "incomplete") {
		t.Fatal(w)
	}
	q.Scope.Connection.Generation++
	if k == memoryKeyFor(binding{identity: identity}, "m", &q.Scope, "native") {
		t.Fatal("generation")
	}
}
func TestMemoryBarriers(t *testing.T) {
	var a thread
	k := memoryKey{1}
	remember(&a, k, "first", false)
	if len(a.replay(k, true).Pairs) != 0 || len(a.replay(k, false).Pairs) != 1 {
		t.Fatal("preview reset")
	}
	remember(&a, k, "interrupted", false)
	a.Turns[1].Status = "incomplete"
	if len(a.replay(k, false).Pairs) != 1 {
		t.Fatal("partial")
	}
	a.acceptMemory(memoryKey{2}, "failed-before-transfer", false)
	if len(a.replay(k, false).Pairs) != 0 {
		t.Fatal("revived context")
	}
	remember(&a, k, "one-time-result", false)
	a.excludeMemory("one-time-result")
	remember(&a, k, "next", false)
	if len(a.replay(k, false).Pairs) != 1 {
		t.Fatal("grant")
	}
	remember(&a, k, "fresh", true)
	if len(a.replay(k, false).Pairs) != 1 {
		t.Fatal("reset")
	}
}
func TestFitRound(t *testing.T) {
	for provider, d := range providers {
		ep := Endpoint{provider, d.base, d.auth}
		a, _ := adapterFor(provider)
		r := modelRound{Model: "m", Mode: roundText, Messages: []message{{"user", "fix?"}}}
		var th thread
		k := memoryKey{}
		remember(&th, k, "large", false)
		th.Turns[0].Answer = strings.Repeat("<", 13000)
		remember(&th, k, "cause", false)
		p, w, e := fitRound(a, ep, r, th.replay(k, false))
		body := string(p.body)
		if e != nil || len(body) > maxRequest || len(w.Pairs) != 1 || !strings.Contains(body, "OOMKilled") || strings.Contains(body, "[E1]") || strings.Count(body, "fix?") != 1 {
			t.Fatal(e)
		}
		th.Turns[1].Answer = "token: synthetic"
		if _, _, e = fitRound(a, ep, r, th.replay(k, false)); e != unsafeText {
			t.Fatal("unsafe replay")
		}
	}
}
