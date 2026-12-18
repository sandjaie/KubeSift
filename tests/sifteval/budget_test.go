/*
Purpose: Try to bypass cumulative exposure limits.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Exercise concurrent processes, crash recovery and exact ceilings.
Important: Only fabricated usage in temporary directories.
*/
package sifteval

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func testRequest(id string, total int64) Request {
	return Request{Run: "baseline", Submission: id, Depth: "quick", Destination: "direct-openai", Model: "fixture", Input: total - 1, Output: 1, Rates: Rates{Model: "fixture", Input: 1, Output: 1, Units: 1, Date: "2026-12-18"}}
}
func startBudget(t *testing.T, dir string, phase int, prior Balance) *Budget {
	t.Helper()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b, e := OpenBudget(dir, phase, prior)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { b.Close() })
	return b
}
func TestBudgetLimits(t *testing.T) {
	if caps != [3]int64{4000000, 8000000, 10000000} {
		t.Fatal(caps)
	}
	if n, e := price(1, 1, 3); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	dir := t.TempDir()
	b := startBudget(t, dir, 1, Balance{Initial: true})
	var balance Balance
	for idx, amount := range []int64{3000000, 5000000, 2000000} {
		if idx > 0 {
			b.Close()
			b = startBudget(t, dir, idx+1, balance)
		}
		r := testRequest([]string{"one", "two", "three"}[idx], amount)
		ticket, e := b.Reserve(r)
		if e != nil {
			t.Fatal(e)
		}
		balance, e = b.Finish(ticket, Usage{r.Input, 1, true, true}, "complete")
		if e != nil || balance.Settled != []int64{3000000, 8000000, 10000000}[idx] || balance.Pending != 0 {
			t.Fatal(balance, e)
		}
		if _, e = b.Finish(ticket, Usage{}, "failed"); e == nil {
			t.Fatal("duplicate finish")
		}
		if _, e = b.Reserve(r); e == nil {
			t.Fatal("duplicate ID")
		}
	}
	// Each positive input and output rounds to at least one micro-dollar.
	// Reopen at the exact cap with no pinned rates, then test a one-unit overrun independently.
	b.Close()
	b = startBudget(t, dir, 3, balance)
	if _, e := b.Reserve(testRequest("extra", 2)); e == nil {
		t.Fatal("over total")
	}
	almost := startBudget(t, t.TempDir(), 1, Balance{Initial: true})
	tk, e := almost.Reserve(testRequest("pending", 3999999))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = almost.Finish(tk, Usage{}, "cancelled"); e != nil {
		t.Fatal(e)
	}
	if _, e = almost.Reserve(testRequest("one-over", 2)); e == nil {
		t.Fatal("accepted one micro over ceiling")
	}
}
func TestBudgetRecovery(t *testing.T) {
	dir := t.TempDir()
	b := startBudget(t, dir, 1, Balance{Initial: true})
	for _, change := range []func(*Request){
		func(r *Request) { r.Output = 0 }, func(r *Request) { r.Input = -1 }, func(r *Request) { r.Input = math.MaxInt64; r.Rates.Input = 3 },
		func(r *Request) { r.Model = "different" }, func(r *Request) { r.Destination = "gateway" }, func(r *Request) { r.Input = 4000000 },
	} {
		r := testRequest("bad", 10)
		change(&r)
		if _, e := b.Reserve(r); e == nil {
			t.Fatal(r)
		}
	}
	if _, e := b.Reserve(testRequest("crash", 50)); e != nil {
		t.Fatal(e)
	}
	b.Close()
	b = startBudget(t, dir, 1, Balance{})
	if b.Balance().Pending != 50 {
		t.Fatal("lost crash exposure")
	}
	for n, u := range []Usage{{1, 0, true, false}, {0, 1, false, true}, {1, 1, true, true}} {
		r := testRequest([]string{"partial", "lost", "cancel"}[n], 10)
		tk, e := b.Reserve(r)
		if e != nil {
			t.Fatal(e)
		}
		after, e := b.Finish(tk, u, []string{"complete", "complete", "cancelled"}[n])
		if e != nil || after.Pending != int64(60+10*n) {
			t.Fatal(after, e)
		}
	}
	changed := testRequest("rate", 20)
	changed.Rates.Input++
	if _, e := b.Reserve(changed); e == nil {
		t.Fatal("rate changed")
	}
	prior := b.Balance()
	b.Close()
	if _, e := OpenBudget(dir, 1, Balance{}); e == nil {
		t.Fatal("old handoff")
	}
	b = startBudget(t, dir, 1, prior)
	tk, e := b.Reserve(testRequest("overrun", 10))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.Finish(tk, Usage{20, 1, true, true}, "complete"); e == nil {
		t.Fatal("overrun")
	}
	if _, e = b.Reserve(testRequest("again", 5)); e == nil {
		t.Fatal("not halted")
	}
	b.Close()
	if _, e = OpenBudget(dir, 1, b.Balance()); e == nil {
		t.Fatal("halt lost")
	}
	if e = os.Remove(filepath.Join(dir, "budget.json")); e != nil {
		t.Fatal(e)
	}
	for _, p := range []Balance{prior, {Initial: true}} {
		if _, e = OpenBudget(dir, 1, p); e == nil {
			t.Fatal("reset")
		}
	}
}
func TestBudgetContention(t *testing.T) {
	if dir := os.Getenv("SIFT_LOCK_TEST"); dir != "" {
		if _, e := OpenBudget(dir, 1, Balance{}); e == nil {
			t.Fatal("two runners")
		}
		return
	}
	dir := t.TempDir()
	b := startBudget(t, dir, 1, Balance{Initial: true})
	cmd := exec.Command(os.Args[0], "-test.run=^TestBudgetContention$")
	cmd.Env = append(os.Environ(), "SIFT_LOCK_TEST="+dir)
	if e := cmd.Run(); e != nil {
		t.Fatal(e)
	}
	var count atomic.Int32
	var wg sync.WaitGroup
	for _, id := range []string{"one", "two", "three"} {
		wg.Go(func() {
			if _, e := b.Reserve(testRequest(id, 10)); e == nil {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
	dir = t.TempDir()
	b = startBudget(t, dir, 1, Balance{Initial: true})
	if e := os.Rename(dir, dir+"-moved"); e != nil {
		t.Fatal(e)
	}
	defer os.Rename(dir+"-moved", dir)
	if _, e := b.Reserve(testRequest("write", 5)); e == nil {
		t.Fatal("undurable ticket")
	}
}
