/*
Purpose: Run one reviewed request per thread.
Used by: KubeSift Ask AI.
Responsibilities: Validate after credential access and publish only safe current generations.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

func (a *Chats) finishLocked(t *thread, id string, err error, cancelled bool) ChatEvent {
	if t == nil || id == "" || t.ActiveRequestID != id {
		return ChatEvent{}
	}
	t.cancel()
	t.cancel = nil
	t.ActiveRequestID = ""
	unused := t.reserved
	r := t.records[id]
	if _, sent := t.sent[id]; sent || r != nil {
		turn := &t.Turns[len(t.Turns)-1]
		if !cancelled && r == nil {
			a.caps.observe(t.bound, turn.Model, 0, err)
		}
		unused = maxReply - len(turn.Answer)
		if r != nil {
			t.decision = nil
			turn.Run.Pending = nil
			switch {
			case err != nil:
				turn.Run.StopReason = err.Error()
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
	}
	if err != nil {
		t.Problem = err.Error()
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
				t.Problem = routeChanged.Error()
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
func containsKey(p prepared, key string) bool {
	var body struct {
		System, Model string
		Messages      []message
	}
	if json.Unmarshal(p.body, &body) != nil || strings.Contains(string(p.body), key) || strings.Contains(p.url, key) || strings.Contains(body.Model, key) || strings.Contains(body.System, key) {
		return true
	}
	for _, m := range body.Messages {
		if strings.Contains(m.Content, key) {
			return true
		}
	}
	return false
}
func (a *Chats) run(ctx context.Context, id, req string, b binding, p prepared, payload Payload, question string) {
	defer a.workers.Done()
	var err error
	defer func() {
		a.mu.Lock()
		ev := a.finishLocked(a.threads[id], req, err, false)
		a.mu.Unlock()
		a.emit(ev)
	}()
	key, e := a.s.savedCredential(ctx, b.route.Revision, b.route.ProfileRevision, b.route.ProfileID, b.endpoint)
	if e != nil {
		err = e
		return
	}
	if containsKey(p, key) {
		err = unsafeText
		return
	}
	var started ChatEvent
	err = a.withRoutes(ctx, func(c Config, ids []Identity) error {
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
		return
	}
	a.emit(started)
	gate := outputGate{key: key}
	var last time.Time
	publish := func(chunk string, final bool) error {
		if ctx.Err() != nil {
			return chatTimeout
		}
		text, e := gate.push(chunk, final)
		if e != nil || text == "" {
			return e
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
	err = a.s.stream(ctx, b, p, key, func(text string) error { return publish(text, false) })
	if err == nil || err == invalidStream || err == chatTransport {
		if e := publish("", true); e != nil {
			err = e
		}
	}
}
