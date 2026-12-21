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
	inspections map[inspection]string
	kinds       map[string]string
	network     networkEvidence
	scaleReads  []string
	clock       *reviewClock
	grants      map[string]excerptGrant
	declined    map[declinedExcerpt]bool
	resume      *continuation
	rejected    map[string]bool
	window      replayWindow
	reviewID    string
	registry    *toolRegistry
	a           *Chats
	ctx         context.Context
	q           Investigation
	b           binding
	id          string
	run         *inv.Run
}

func (w *agentWorker) execute(first prepared) {
	defer w.a.workers.Done()
	err := w.loop(first)
	if context.Cause(w.ctx) == excerptExpired {
		err = excerptExpired
	} else if context.Cause(w.ctx) == context.DeadlineExceeded {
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
			if w.clock != nil {
				deadline = w.clock.deadline
			}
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
	if w.run == nil {
		if !safeRequest(p, key) {
			return unsafeText
		}
		return w.text(p, key)
	}
	var steps []modelStep
	var correction string
	corrected := false
	l := depthLimits(w.q.Depth)
	remaining := l.calls
	if w.resume != nil {
		if err := w.resumeCheck(&remaining); err != nil {
			return err
		}
	}
	for n := 0; n <= l.calls; n++ {
		if n > 0 || w.resume != nil {
			if e = w.checkExcerpts(steps, ""); e != nil {
				return e
			}
			r, err := liveRound(w.q, w.registry, steps, remaining)
			if err != nil {
				return err
			}
			if correction != "" {
				r.System += "\n" + correction
				correction = ""
			}
			adapter, err := adapterFor(b.endpoint.Provider)
			if err != nil {
				return err
			}
			p, w.window, e = fitRound(adapter, b.endpoint, r, w.window)
			if e != nil {
				return e
			}
		}
		if !safeRequest(p, key) {
			return unsafeText
		}
		if e = w.validate(); e != nil {
			return e
		}
		if e = w.update(func(t *thread, r *record, v *Turn) {
			t.Omitted = w.window.Omitted
			r.steps = append(r.steps, Payload{Omitted: w.window.Omitted, Body: string(p.body), Destination: p.url, Model: w.q.Model})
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
		if e = w.checkExcerpts(steps, p.url); e != nil {
			return e
		}
		reply, e := w.a.s.round(w.ctx, b, p, key, mode, nil)
		var admitted batch
		var batchErr error
		if e == nil && len(reply.Calls) > 0 {
			admitted, batchErr = w.registry.admit(w.run, reply.Calls, remaining)
			if batchErr != nil {
				failure, hint := w.registry.rejection(reply.Calls, batchErr)
				// Reserve a tool unit for the extra submission. Keep the last
				// submission for a summary even if the replacement uses every unit.
				if hint != "" && !corrected && remaining > 1 && w.resume == nil &&
					!hasAction(steps) && (batchErr != agentLimit || len(steps) > 0) {
					remaining--
					corrected = true
					correction = "No operation ran in the rejected batch. " + hint
					if err := w.update(func(_ *thread, _ *record, v *Turn) {
						v.Run.RemainingCalls = remaining
						label := "Invalid read arguments"
						switch failure {
						case invalidProposal:
							label = "Incomplete or invalid plan"
						case invalidExcerpt:
							label = "Invalid excerpt request"
						case agentLimit:
							label = "Read limit · Skipped oversized batch"
							v.Run.Partial = true
						}
						if issue, ok := failure.(planIssue); ok {
							label = "Incomplete or invalid plan · " + string(issue)
						}
						v.Run.Activity = append(v.Run.Activity, label+" · Requested correction.")
					}); err != nil {
						return err
					}
					continue
				}
				if batchErr != agentLimit {
					return failure
				}
			}
		}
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
			overclaim := w.network.overclaim(reply.Text)
			conflict := overclaim || citationConflict(reply.Text, w.kinds)
			// A final rewrite can only use existing observations. Do not send the
			// rejected answer back or repeat a diagnostic grant for a rewrite.
			if conflict && !corrected && remaining > 0 && !hasAction(steps) && w.resume == nil && len(w.grants) == 0 {
				corrected = true
				remaining = 0
				correction = "A citation did not match the resource kind in the claim. Write the answer again using only the existing evidence. Cite the correct source for each observation or state the gap."
				label := "Citation mismatch"
				if overclaim {
					label = "Unverified traffic claim"
					correction = "Rewrite from the existing evidence only. Report observed configuration, numeric ports, readiness and any explicit selector comparisons with their own citations. HTTP reachability and traffic health cannot be established from Kubernetes object state."
				}
				if err := w.update(func(_ *thread, _ *record, v *Turn) {
					v.Run.RemainingCalls = 0
					v.Run.Activity = append(v.Run.Activity, label+" · Requested a corrected summary")
				}); err != nil {
					return err
				}
				continue
			}
			return w.update(func(t *thread, r *record, v *Turn) {
				decision := v.Run.Plan.scaleAnswer()
				if decision != "" {
					reply.Text = decision
					if len(w.scaleReads) != 0 {
						reply.Text += "\n\nAdditional checks after the decision\n\n- " + strings.Join(w.scaleReads, "\n- ")
					}
					conflict = false
				}
				v.Answer = reply.Text
				if v.Run.Plan == nil && (overclaim || w.network.relevant()) {
					if overclaim {
						v.Run.Partial = true
						v.Answer = "I could not verify traffic health from these snapshots."
					}
					v.Answer += w.network.note()
				}
				// Locally added evidence must not hide uncited model claims.
				matches := citation.FindAllStringSubmatch(reply.Text, -1)
				v.Run.Unverified = conflict || decision == "" && (v.Run.ReadStarted || len(r.evidence) > 0) && len(matches) == 0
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
		if batchErr == agentLimit {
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
		remaining -= len(reply.Calls)
		if e = w.update(func(_ *thread, _ *record, v *Turn) { v.Run.RemainingCalls = remaining }); e != nil {
			return e
		}
		var step modelStep
		if admitted.Excerpt != nil {
			result, err := w.requestExcerpt(*admitted.Excerpt, reply.Calls[0].ID)
			if err != nil {
				return err
			}
			step = append(step, modelResult{reply.Calls[0], result})
		}
		if admitted.Proposal != nil {
			// The next observation must reflect the result of the native review.
			clear(w.inspections)
			w.network = networkEvidence{}
			w.scaleReads = nil
			w.run.ClearComparisons()
			result, err := w.propose(*admitted.Proposal, &remaining)
			if err != nil {
				return err
			}
			step = append(step, modelResult{reply.Calls[0], result})
		}
		for i, read := range admitted.Reads {
			res, e := w.read(read)
			if e != nil {
				return e
			}
			step = append(step, modelResult{reply.Calls[i], res})
		}
		steps = append(steps, step)
	}
	return agentLimit
}
func (w *agentWorker) read(read inv.Read) ([]byte, error) {
	var none []byte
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
			if e == nil && ok {
				if err := w.update(func(t *thread, _ *record, _ *Turn) { t.excludeMemory(w.id) }); err != nil {
					return none, err
				}
			}
		}
	}
	if e != nil {
		reason := "Invalid or expired reference"
		if errors.Is(e, inv.ErrDeclined) {
			reason = "Declined"
		}
		data, err := inv.Project(inv.Snapshot{Result: inv.Result{Gap: reason, Partial: true}})
		if err != nil {
			return nil, err
		}
		return data, w.update(func(_ *thread, _ *record, v *Turn) {
			v.Run.Partial = true
			v.Run.Activity = append(v.Run.Activity, read.Action+" · "+reason)
		})
	}
	label := r.Action + " " + r.Target.Kind + " " + r.Section
	if e = w.validate(); e != nil {
		return none, e
	}
	if w.reusable(r, d.NeedsApproval) {
		if id := w.inspections[inspection{r.Target, r.Section}]; id != "" {
			// Keep the call correlated with its original evidence and timestamp.
			return []byte(`{"evidence":"` + id + `","reused":true}`), w.update(func(_ *thread, _ *record, v *Turn) {
				v.Run.Activity = append(v.Run.Activity, strings.TrimSpace(label)+" · Reused "+id)
			})
		}
	}
	if e = w.update(func(_ *thread, _ *record, v *Turn) {
		v.Run.ReadStarted = true
		v.Run.Activity = append(v.Run.Activity, strings.TrimSpace(label))
	}); e != nil {
		return none, e
	}
	s, e := w.registry.execute(w.ctx, w.run, r)
	if e != nil {
		return none, e
	}
	data, e := inv.Project(s)
	if e != nil || safeJSON(data, "", false) != nil {
		return none, unsafeText
	}
	x := s.Result
	w.remember(r, x, d.NeedsApproval)
	ev := EvidenceView{ID: x.ID, Source: w.registry.sourceID(r.Action) + " · " + x.Source, Target: s.Target, At: x.At.Format(time.RFC3339), Body: string(data), Local: s.Local, Partial: x.Partial}
	return data, w.update(func(_ *thread, rec *record, v *Turn) {
		rec.evidence[x.ID] = ev
		rec.bytes += len(data) + s.LocalBytes() + len(ev.Target) + 256
		if w.registry.sourceID(r.Action) == "native" && (r.Action == "logs" || r.Action == "inspect" && r.Section == "events") && s.LocalBytes() > 0 {
			if rec.sources == nil {
				rec.sources = make(map[string]excerptSource)
			}
			rec.sources[x.ID] = excerptSource{snapshot: s, target: r.Target}
			rec.bytes += len(data) + 512
		}
		u := v.Run
		if u.Plan != nil && u.Plan.Action == "scale" {
			w.scaleReads = append(w.scaleReads, scaleReadSummary(r, x))
		}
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
