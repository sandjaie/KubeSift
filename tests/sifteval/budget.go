/*
Purpose: Reserve a conservative cost before every evaluation submission.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Serialize and reconcile private, durable micro-dollar estimates.
Important: Uncertain outcomes retain the full reservation across restarts.
*/
package sifteval

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"
)

var caps = [3]int64{4_000_000, 8_000_000, 10_000_000}
var denied = errors.New("evaluation spending paused")
var identifier = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,64}$")

type Balance struct {
	Sequence, Settled, Pending int64
	Initial                    bool
}
type Rates struct {
	Model, Date          string
	Input, Output, Units int64
}
type Request struct {
	Run, Submission, Model, Destination, Depth string
	Rates                                      Rates
	Input, Output                              int64
}
type Ticket struct {
	Sequence   int64
	Submission string
}
type Usage struct {
	Input, Output       int64
	HasInput, HasOutput bool
}
type entry struct {
	Request
	Upper, Charge int64
	Usage         Usage
	Outcome       string
}
type record struct {
	Balance Balance
	Entries []entry
}
type Budget struct {
	mu     sync.Mutex
	dir    string
	lock   *os.File
	cap    int64
	data   record
	active Ticket
	pinned Rates
	halted bool
}

func price(count, rate, units int64) (int64, error) {
	if count < 0 || rate <= 0 || units <= 0 || count > math.MaxInt64/rate {
		return 0, denied
	}
	v := count * rate
	cost := v / units
	if v%units != 0 {
		cost++
	}
	return cost, nil
}
func (r Request) cost(in, out int64) (int64, error) {
	a, e := price(in, r.Rates.Input, r.Rates.Units)
	if e != nil {
		return 0, e
	}
	b, e := price(out, r.Rates.Output, r.Rates.Units)
	if e != nil || a > math.MaxInt64-b {
		return 0, denied
	}
	return a + b, nil
}
func (r Request) upper() (int64, error) {
	if r.Destination != "direct-openai" || r.Model != r.Rates.Model || !identifier.MatchString(r.Model) || !identifier.MatchString(r.Run) || !identifier.MatchString(r.Submission) || r.Input <= 0 || r.Output <= 0 {
		return 0, denied
	}
	if _, e := time.Parse(time.DateOnly, r.Rates.Date); e != nil {
		return 0, denied
	}
	switch r.Depth {
	case "quick", "standard", "deep", "text":
	default:
		return 0, denied
	}
	return r.cost(r.Input, r.Output)
}

// Each new ticket increases the sequence once. Only the final entry may
// represent a crash between reservation and recording the outcome.
func (d record) validate(prior Balance, cap int64) error {
	var sum Balance
	ids := map[string]bool{}
	for n, item := range d.Entries {
		upper, e := item.upper()
		if e != nil || upper != item.Upper || ids[item.Submission] || upper > cap-sum.Pending-sum.Settled {
			return denied
		}
		ids[item.Submission] = true
		sum.Sequence++
		switch item.Outcome {
		case "complete":
			u := item.Usage
			amount, e := item.cost(u.Input, u.Output)
			if !u.HasInput || !u.HasOutput || u.Input <= 0 || u.Input > item.Input || u.Output > item.Output || e != nil || amount != item.Charge {
				return denied
			}
			sum.Settled += amount
		case "reserved", "failed", "cancelled", "partial":
			if item.Charge != 0 || item.Outcome == "reserved" && n != len(d.Entries)-1 {
				return denied
			}
			sum.Pending += upper
		default:
			return denied
		}
	}
	if sum != d.Balance {
		return denied
	}
	if sum == prior {
		return nil
	}
	if len(d.Entries) > 0 {
		last := d.Entries[len(d.Entries)-1]
		sum.Sequence--
		sum.Pending -= last.Upper
		if last.Outcome == "reserved" && sum == prior {
			return nil
		}
	}
	return denied
}

func OpenBudget(dir string, phase int, prior Balance) (*Budget, error) {
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 || phase < 1 || phase > len(caps) {
		return nil, denied
	}
	lock, e := os.OpenFile(filepath.Join(dir, "budget.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, denied
	}
	b := &Budget{dir: dir, lock: lock, cap: caps[phase-1]}
	ok := false
	defer func() {
		if !ok {
			lock.Close()
		}
	}()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return nil, denied
	}
	st, e := lock.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		return nil, denied
	}
	path := filepath.Join(dir, "budget.json")
	stat, e := os.Lstat(path)
	if prior.Initial {
		if phase != 1 || prior != (Balance{Initial: true}) || st.Size() != 0 || !os.IsNotExist(e) {
			return nil, denied
		}
		if _, e = lock.WriteString("v1"); e != nil || lock.Sync() != nil || b.persist() != nil {
			return nil, denied
		}
	} else {
		if e != nil || !stat.Mode().IsRegular() || stat.Mode().Perm() != 0600 || st.Size() != 2 || stat.Size() > 8<<20 {
			return nil, denied
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, denied
		}
		if json.Unmarshal(raw, &b.data) != nil || b.data.validate(prior, b.cap) != nil {
			return nil, denied
		}
		canonical, _ := json.Marshal(b.data)
		if !bytes.Equal(raw, canonical) {
			return nil, denied
		}
		if n := len(b.data.Entries); n > 0 && b.data.Entries[n-1].Outcome == "reserved" {
			b.data.Entries[n-1].Outcome = "partial"
			if b.persist() != nil {
				return nil, denied
			}
		}
	}
	ok = true
	return b, nil
}

// Commit before returning a ticket. Any failed write stops this runner.
// A restart can only recover the previous full reservation or the new record.
func (b *Budget) persist() error {
	b.halted = true
	raw, e := json.Marshal(b.data)
	if e != nil || len(raw) > 8<<20 {
		return denied
	}
	f, e := os.CreateTemp(b.dir, ".reserve-")
	if e != nil {
		return denied
	}
	defer os.Remove(f.Name())
	_, e = f.Write(raw)
	if e == nil {
		e = f.Sync()
	}
	if f.Close() != nil || e != nil || os.Rename(f.Name(), filepath.Join(b.dir, "budget.json")) != nil {
		return denied
	}
	dir, e := os.Open(b.dir)
	if e != nil {
		return denied
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return denied
	}
	b.halted = false
	return nil
}

func (b *Budget) Reserve(r Request) (Ticket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	upper, e := r.upper()
	bal := &b.data.Balance
	if e != nil || b.lock == nil || b.halted || b.active.Sequence != 0 || upper > b.cap-bal.Settled-bal.Pending || b.pinned.Model != "" && r.Rates != b.pinned {
		return Ticket{}, denied
	}
	for _, v := range b.data.Entries {
		if v.Submission == r.Submission {
			return Ticket{}, denied
		}
	}
	b.pinned = r.Rates
	bal.Sequence++
	bal.Pending += upper
	b.data.Entries = append(b.data.Entries, entry{Request: r, Upper: upper, Outcome: "reserved"})
	if b.persist() != nil {
		return Ticket{}, denied
	}
	b.active = Ticket{bal.Sequence, r.Submission}
	return b.active, nil
}

func (b *Budget) Finish(t Ticket, u Usage, outcome string) (Balance, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	bal := &b.data.Balance
	if b.halted || b.lock == nil || t.Sequence == 0 || b.active != t {
		return *bal, denied
	}
	item := &b.data.Entries[t.Sequence-1]
	amount, e := item.cost(u.Input, u.Output)
	halt := e != nil || u.Input > item.Input || u.Output > item.Output || u.HasInput && u.Input == 0
	switch {
	case halt:
		item.Outcome = "overrun"
		if e == nil && amount > item.Upper && amount <= math.MaxInt64-(bal.Pending-item.Upper) {
			bal.Pending = bal.Pending - item.Upper + amount
		}
	case outcome == "complete" && u.HasInput && u.HasOutput:
		item.Charge = amount
		bal.Pending -= item.Upper
		bal.Settled += amount
		item.Outcome = "complete"
	case outcome == "failed" || outcome == "cancelled":
		item.Outcome = outcome
	default:
		item.Outcome = "partial"
	}
	item.Usage = u
	b.active = Ticket{}
	if b.persist() != nil || halt {
		b.halted = true
		return *bal, fmt.Errorf("%w after settlement", denied)
	}
	return *bal, nil
}
func (b *Budget) Balance() Balance { b.mu.Lock(); defer b.mu.Unlock(); return b.data.Balance }
func (b *Budget) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return nil
	}
	defer func() { b.lock = nil }()
	return b.lock.Close()
}
