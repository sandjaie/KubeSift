/*
Purpose: Drive one serial investigation under the conversation deadline.
Used by: KubeSift read-only investigations.
Responsibilities: Recheck the route and selection around waits, reads and provider submissions.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"context"
	"errors"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"regexp"
	"strings"
	"time"
)

type agentWorker struct {
	a   *Chats
	ctx context.Context
	q   Investigation
	b   binding
	id  string
	run *inv.Run
}

func (w *agentWorker) execute(first prepared) {
	defer w.a.workers.Done()
	err := w.loop(first)
	if w.ctx.Err() == context.DeadlineExceeded {
		err = chatTimeout
	} else if w.ctx.Err() != nil {
		err = routeChanged
	}
	w.a.mu.Lock()
	ev := w.a.finishLocked(w.a.threads[w.q.ThreadID], w.id, err, w.ctx.Err() != nil)
	w.a.mu.Unlock()
	w.a.emit(ev)
}
func (w *agentWorker) update(fn func(*thread, *record, *Turn)) error {
	a := w.a
	if w.ctx.Err() != nil {
		return routeChanged
	}
	life, e := a.access.Lifetime(w.b.target(), w.q.Scope)
	if e != nil || life == nil || life.Err() != nil {
		return routeChanged
	}
	history, e := a.access.HistoryRevision(w.q.Scope.Connection)
	if e != nil || history != w.run.HistoryRevision {
		return inv.ErrStale
	}
	var ev ChatEvent
	e = a.withRoutes(w.ctx, func(c Config, ids []Identity) error {
		t := a.threads[w.q.ThreadID]
		if t == nil || t.ActiveRequestID != w.id || life.Err() != nil || w.ctx.Err() != nil {
			return routeChanged
		}
		if _, err := w.b.recheck(c, ids); err != nil {
			return err
		}
		if fn == nil {
			return nil
		}
		if t.records == nil {
			t.records = map[string]*record{}
		}
		r := t.records[w.id]
		if r == nil {
			l := depthLimits(w.q.Depth)
			deadline, _ := w.ctx.Deadline()
			r = &record{evidence: map[string]EvidenceView{}, bytes: len(w.q.Question) + len(w.q.Model) + 16384}
			t.records[w.id] = r
			t.Model = w.q.Model
			t.Turns = append(t.Turns, Turn{RequestID: w.id, Investigation: true, Question: w.q.Question, Model: w.q.Model, Status: "streaming", Run: &RunView{Depth: l.depth, RemainingCalls: l.calls, RemainingSubmissions: l.calls + 1, Deadline: deadline.UTC().Format(time.RFC3339), ScopeLabel: scopeLabel(w.q.Scope), Activity: []string{}, EvidenceIDs: []string{}}})
		}
		fn(t, r, &t.Turns[len(t.Turns)-1])
		ev = t.event(w.id)
		return nil
	})
	a.emit(ev)
	return e
}
func (w *agentWorker) validate() error {
	if e := w.update(nil); e != nil {
		return e
	}
	if e := w.a.access.ValidateSelection(w.ctx, w.q.Scope); e != nil {
		return inv.ErrStale
	}
	return w.update(nil)
}

var citation = regexp.MustCompile(`\[(E[0-9]+)\]`)
var agentLimit = errors.New("The requested reads exceed the investigation limit. Narrow the scope or choose a deeper investigation.")

func (w *agentWorker) loop(p prepared) error {
	b := w.b
	key, e := w.a.s.savedCredential(w.ctx, b.route.Revision, b.route.ProfileRevision, b.route.ProfileID, b.endpoint)
	if e != nil {
		return e
	}
	seen := map[string]bool{}
	var steps []agentStep
	l := depthLimits(w.q.Depth)
	remaining := l.calls
	for n := 0; n <= l.calls; n++ {
		if n > 0 {
			p, e = agentRequest(b, w.q, steps, remaining)
			if e != nil {
				return e
			}
		}
		if len(p.body) > maxRequest || safeJSON(p.body, key, true) != nil || !validKey(key) || strings.Contains(p.url, key) {
			return unsafeText
		}
		if e = w.validate(); e != nil {
			return e
		}
		if e = w.update(func(t *thread, r *record, v *Turn) {
			r.steps = append(r.steps, Payload{Body: string(p.body), Destination: p.url, Model: w.q.Model})
			r.bytes += len(p.body) + len(p.url) + len(w.q.Model) + 128
			v.Run.Steps = len(r.steps)
			v.Run.RemainingSubmissions--
		}); e != nil {
			return e
		}
		mode := roundTools
		if remaining == 0 {
			mode = roundFinal
		}
		reply, e := w.a.s.round(w.ctx, b, p, key, mode, nil)
		if err := w.update(func(_ *thread, _ *record, _ *Turn) { w.a.caps.observe(b, w.q.Model, len(reply.Calls), e) }); err != nil {
			return err
		}
		if e != nil {
			return e
		}
		if e = w.validate(); e != nil {
			return e
		}
		if len(reply.Calls) == 0 {
			return w.update(func(t *thread, r *record, v *Turn) {
				v.Answer = reply.Text
				matches := citation.FindAllStringSubmatch(reply.Text, -1)
				v.Run.Unverified = len(matches) == 0
				for _, m := range matches {
					if _, ok := r.evidence[m[1]]; !ok {
						v.Run.Unverified = true
					}
				}
			})
		}
		if remaining == 0 {
			return agentLimit
		}
		reads := make([]inv.Read, len(reply.Calls))
		for i, c := range reply.Calls {
			if seen[c.ID] {
				return repeatedCall
			}
			seen[c.ID] = true
			reads[i], e = inv.Parse(inv.Call(c))
			if e != nil {
				return invalidCall
			}
		}
		if len(reads) > remaining {
			// Do not run or replay any part of an oversized batch. Use one
			// remaining submission for a summary only if prior results exist.
			if len(steps) == 0 {
				return agentLimit
			}
			remaining = 0
			if e = w.update(func(_ *thread, _ *record, v *Turn) {
				v.Run.RemainingCalls = 0
				v.Run.Partial = true
				v.Run.Activity = append(v.Run.Activity, "Read limit · Skipped batch and requested a summary")
			}); e != nil {
				return e
			}
			continue
		}
		remaining -= len(reads)
		if e = w.update(func(_ *thread, _ *record, v *Turn) { v.Run.RemainingCalls = remaining }); e != nil {
			return e
		}
		step := agentStep{Reply: agentReply{Calls: reply.Calls}}
		for _, read := range reads {
			res, e := w.read(read)
			if e != nil {
				return e
			}
			step.Results = append(step.Results, res)
		}
		steps = append(steps, step)
	}
	return agentLimit
}
func (w *agentWorker) read(read inv.Read) (inv.Result, error) {
	var none inv.Result
	if e := w.update(nil); e != nil {
		return none, e
	}
	d, e := w.run.Check(read)
	r := d.Read
	if e == nil && d.NeedsApproval {
		ch := make(chan bool, 1)
		if e = w.update(func(t *thread, _ *record, v *Turn) {
			t.decision = ch
			v.Run.Pending = &inv.Decision{ID: d.ID, Operation: d.Operation, Target: d.Target, Reason: d.Reason, NeedsApproval: true}
		}); e != nil {
			return none, e
		}
		select {
		case <-w.ctx.Done():
			return none, routeChanged
		case ok := <-ch:
			if e = w.validate(); e != nil {
				return none, e
			}
			r, e = w.run.Decide(d.ID, ok)
		}
	}
	if e != nil {
		reason := "Invalid or expired reference"
		if errors.Is(e, inv.ErrDeclined) {
			reason = "Declined"
		}
		return inv.Result{Gap: reason, Partial: true}, w.update(func(_ *thread, _ *record, v *Turn) {
			v.Run.Partial = true
			v.Run.Activity = append(v.Run.Activity, read.Action+" · "+reason)
		})
	}
	label := r.Action + " " + r.Target.Kind + " " + r.Section
	if e = w.update(func(_ *thread, _ *record, v *Turn) { v.Run.Activity = append(v.Run.Activity, strings.TrimSpace(label)) }); e != nil {
		return none, e
	}
	if e = w.validate(); e != nil {
		return none, e
	}
	s, e := w.a.access.Read(w.ctx, w.run, r)
	if e != nil {
		return none, inv.ErrStale
	}
	data, e := inv.Project(s)
	if e != nil || safeJSON(data, "", false) != nil || len(s.Local) > 16384 || len(s.Target) > 4096 {
		return none, unsafeText
	}
	x := s.Result
	ev := EvidenceView{ID: x.ID, Source: x.Source, Target: s.Target, At: x.At.Format(time.RFC3339), Body: string(data), Local: s.Local, Partial: x.Partial}
	return x, w.update(func(_ *thread, rec *record, v *Turn) {
		rec.evidence[x.ID] = ev
		rec.bytes += len(data) + len(ev.Local) + len(ev.Target) + 256
		u := v.Run
		u.EvidenceIDs = append(u.EvidenceIDs, x.ID)
		u.Partial = u.Partial || x.Partial
		i := len(u.Activity) - 1
		u.Activity[i] += " · " + x.ID
		if x.Gap != "" {
			u.Activity[i] += " · " + x.Gap
		}
	})
}

func scopeLabel(s inv.Scope) string {
	label := "Selected object only"
	if s.ClusterWide {
		label = "Entire cluster"
	} else if s.Namespace != "" {
		label = "Namespace " + s.Namespace
	}
	if p := s.Selection; p != nil {
		label += " · " + p.Kind + " "
		if s.ClusterWide && p.Namespace != "" {
			label += p.Namespace + "/"
		}
		label += p.Name
	}
	return label
}
