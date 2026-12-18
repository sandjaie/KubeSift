/*
Purpose: Run one reviewed request per thread.
Used by: KubeSift Ask AI.
Responsibilities: Validate after credential access and publish only safe current generations.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"context"
	"slices"
	"time"
)

func (a *Chats) finishLocked(t *thread, id string, err error, cancelled bool) ChatEvent {
	if t == nil || id == "" || t.ActiveRequestID != id {
		return ChatEvent{}
	}
	t.cancel()
	t.cancel = nil
	t.ActiveRequestID = ""
	if err != nil {
		state := turnFailure(err, t.caps.lookup(t.bound, t.Model))
		t.Failure = &state
		t.Problem = state.Message
	}
	unused := t.reserved
	r := t.records[id]
	if _, sent := t.sent[id]; sent || r != nil {
		turn := &t.Turns[len(t.Turns)-1]
		turn.Retryable = (cancelled && err == nil) || (err != nil && slices.Contains(t.Failure.Actions, "retry"))
		if !cancelled && r == nil {
			a.caps.observe(t.bound, turn.Model, 0, err)
		}
		unused = maxReply - len(turn.Answer)
		if r != nil {
			t.decision = nil
			turn.Run.Pending = nil
			turn.Run.Excerpt = nil
			r.excerpt = nil
			r.sources = nil
			if p := turn.Run.Plan; p != nil {
				turn.Retryable = false
				if err == chatTimeout {
					t.Problem = "Chat timed out. Unconfirmed steps have ended."
					if p.Submitted {
						t.Problem = "Chat timed out. Check Operation results before requesting another change."
					}
					t.Failure.Message = t.Problem
					t.Failure.Actions = slices.DeleteFunc(t.Failure.Actions, func(action string) bool { return action == "retry" })
					p.CanContinue = r.continuation != nil && (p.State == "Submitting" || r.continuation.receipt.ResultID != "")
				} else if cancelled || err == routeChanged {
					p.CanContinue = false
				}
				if p.CanReview {
					p.setState("Ended")
				}
				if p.State == "Submitting" {
					p.setState("Check Results")
				}
			}
			switch {
			case err != nil:
				turn.Run.StopReason = t.Problem
			case cancelled:
				turn.Run.StopReason = "Stopped"
			default:
				turn.Run.StopReason = "Completed"
			}
			turn.Run.Partial = turn.Run.Partial || err != nil || cancelled
			unused = t.reserved - r.bytes - len(turn.Answer)
		}
		switch {
		case cancelled:
			turn.Status = "cancelled"
		case err == nil:
			turn.Status = "complete"
		case turn.Answer != "":
			turn.Status = "incomplete"
		default:
			turn.Status = "failed"
		}
	} else {
		delete(t.memory.ids, id)
	}
	a.used -= unused
	t.charge -= unused
	t.reserved = 0
	return t.event(id)
}
func (a *Chats) Stop(id, req string) error {
	a.mu.Lock()
	ev := a.finishLocked(a.threads[id], req, nil, true)
	a.mu.Unlock()
	a.emit(ev)
	return nil
}
func (a *Chats) Revalidate() {
	var events []ChatEvent
	check := func(c Config, ids []Identity) error {
		for _, t := range a.threads {
			if t.Status == "blocked" {
				continue
			}
			b, e := t.bound.recheck(c, ids)
			if e != nil {
				a.finishLocked(t, t.ActiveRequestID, routeChanged, true)
				t.Status = "blocked"
				state := turnFailure(routeChanged, t.caps.lookup(t.bound, t.Model))
				t.Failure = &state
				t.Problem = state.Message
				t.review = ""
			} else if b == t.bound {
				continue
			} else {
				t.bound = b
				t.Route = b.route
				t.Target = b.target()
			}
			events = append(events, t.event(t.ActiveRequestID))
		}
		return nil
	}
	if a.withRoutes(context.Background(), check) != nil {
		a.mu.Lock()
		check(Config{}, nil)
		a.mu.Unlock()
	}
	for _, ev := range events {
		a.emit(ev)
	}
}
func (w *agentWorker) text(p prepared, key string) error {
	a, id, req, ctx, b := w.a, w.q.ThreadID, w.id, w.ctx, w.b
	payload := Payload{w.reviewID, string(p.body), p.omitted, w.q.Model, p.url}
	question := w.q.Question
	var started ChatEvent
	err := a.withRoutes(ctx, func(c Config, ids []Identity) error {
		t := a.threads[id]
		if t == nil || t.ActiveRequestID != req || ctx.Err() != nil {
			return routeChanged
		}
		fresh, e := b.recheck(c, ids)
		if e != nil {
			return e
		}
		t.bound = fresh
		t.Route = fresh.route
		t.Target = fresh.target()
		t.Model = payload.Model
		t.sent[req] = payload
		t.Turns = append(t.Turns, Turn{RequestID: req, Question: question, Model: payload.Model, Status: "streaming"})
		started = t.event(req)
		return nil
	})
	if err != nil {
		return err
	}
	a.emit(started)
	var last time.Time
	publish := func(text string) error {
		if ctx.Err() != nil {
			return chatTimeout
		}

		a.mu.Lock()
		t := a.threads[id]
		if t == nil || t.ActiveRequestID != req {
			a.mu.Unlock()
			return routeChanged
		}
		t.Turns[len(t.Turns)-1].Answer += text
		var ev ChatEvent
		if time.Since(last) >= 50*time.Millisecond {
			ev = t.event(req)
			last = time.Now()
		}
		a.mu.Unlock()
		a.emit(ev)
		return nil
	}
	return a.s.stream(ctx, b, p, key, publish)
}
