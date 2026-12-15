/*
Purpose: Manage session-only conversations.
Used by: KubeSift Ask AI.
Responsibilities: Own target identity, reviewed payloads and bounded per-thread state.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"context"
	"crypto/sha256"
	"errors"
	"github.com/sandjaie/KubeSift/internal/model"
	"slices"
	"sync"
	"time"
)

type ChatEvent struct {
	ThreadID  string `json:"threadID"`
	RequestID string `json:"requestID"`
	Version   uint64 `json:"version"`
}
type Submission struct {
	ThreadID          string    `json:"threadID"`
	Model             string    `json:"model"`
	Question          string    `json:"question"`
	RetryID           string    `json:"retryID"`
	PreviewID         string    `json:"previewID"`
	Hints             Hints     `json:"hints"`
	ConfirmedEndpoint *Endpoint `json:"confirmedEndpoint"`
}
type ChatView struct {
	ThreadID        string     `json:"threadID"`
	Version         uint64     `json:"version"`
	Target          ChatTarget `json:"target"`
	Route           Resolution `json:"route"`
	Model           string     `json:"model"`
	Turns           []Turn     `json:"turns"`
	ActiveRequestID string     `json:"activeRequestID"`
	Omitted         int        `json:"omitted"`
	Status          string     `json:"status"`
	Problem         string     `json:"problem"`
}
type Payload struct {
	ReviewID    string `json:"reviewID"`
	Body        string `json:"body"`
	Omitted     int    `json:"omitted"`
	Model       string `json:"model"`
	Destination string `json:"destination"`
}
type thread struct {
	ChatView
	bound            binding
	sent             map[string]Payload
	digest           [32]byte
	review           string
	expires          time.Time
	cancel           context.CancelFunc
	charge, reserved int
}
type Chats struct {
	s       *Service
	guard   IdentityGuard
	notify  func(ChatEvent)
	mu      sync.Mutex
	workers sync.WaitGroup
	threads map[string]*thread
	used    int
	closed  bool
}

const sessionLimit = 16 << 20

var capacity = errors.New("Chat capacity reached. Clear a chat with New chat to continue.")
var reviewAgain = errors.New("Request changed. Review the payload again.")

func NewChats(s *Service, guard IdentityGuard, notify func(ChatEvent)) *Chats {
	return &Chats{s: s, guard: guard, notify: notify, threads: map[string]*thread{}}
}
func (t *thread) view() ChatView            { v := t.ChatView; v.Turns = slices.Clone(v.Turns); return v }
func (t *thread) event(id string) ChatEvent { t.Version++; return ChatEvent{t.ThreadID, id, t.Version} }
func (a *Chats) emit(ev ChatEvent) {
	if ev.ThreadID != "" && a.notify != nil {
		a.notify(ev)
	}
}

// Lock order is configuration, source registry, then conversation state.
func (a *Chats) withRoutes(ctx context.Context, fn func(Config, []Identity) error) error {
	return a.s.lockedContext(ctx, func(d *disk) error {
		return a.guard(func(ids []Identity) error {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.closed || ctx.Err() != nil {
				return routeChanged
			}
			return fn(d.Config, ids)
		})
	})
}
func (a *Chats) Open(target ChatTarget) (view ChatView, err error) {
	err = a.withRoutes(context.Background(), func(c Config, ids []Identity) error {
		b, e := bindChat(c, ids, target)
		if e != nil {
			return e
		}
		for _, t := range a.threads {
			if t.Target.General == target.General && t.Target.Cluster.SourceID == target.Cluster.SourceID && t.Target.Cluster.Context == target.Cluster.Context {
				if t.Status != "blocked" {
					if _, e = t.bound.recheck(c, ids); e != nil {
						return e
					}
					t.bound = b
					t.Target = target
					t.Route = b.route
				}
				view = t.view()
				return nil
			}
		}
		if len(a.threads) >= 64 || a.used+maxRequest > sessionLimit {
			return capacity
		}
		view = ChatView{ThreadID: model.ID(), Version: 1, Target: target, Route: b.route, Model: b.route.Model, Turns: []Turn{}, Status: "ready"}
		a.threads[view.ThreadID] = &thread{ChatView: view, bound: b, sent: map[string]Payload{}, charge: maxRequest}
		a.used += maxRequest
		return nil
	})
	return
}
func (a *Chats) View(id string) (ChatView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.threads[id]; t != nil {
		return t.view(), nil
	}
	return ChatView{}, routeChanged
}
func (a *Chats) Sent(id, req string) (Payload, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.threads[id]; t != nil {
		if p, ok := t.sent[req]; ok {
			return p, nil
		}
	}
	return Payload{}, errors.New("No sent payload for this request.")
}
func (a *Chats) Preview(q Submission) (Payload, error) { p, _, e := a.prepare(q, false); return p, e }
func (a *Chats) Send(q Submission) (ChatView, error)   { _, v, e := a.prepare(q, true); return v, e }
func (a *Chats) prepare(q Submission, send bool) (payload Payload, v ChatView, err error) {
	err = a.withRoutes(context.Background(), func(c Config, ids []Identity) error {
		t := a.threads[q.ThreadID]
		if t == nil || t.Status == "blocked" {
			return routeChanged
		}
		if t.ActiveRequestID != "" {
			return errors.New("Wait for the current reply or stop it.")
		}
		b, e := t.bound.recheck(c, ids)
		if e != nil {
			return e
		}
		if q.RetryID != "" {
			n := len(t.Turns)
			if n == 0 {
				return reviewAgain
			}
			last := t.Turns[n-1]
			if last.RequestID != q.RetryID || last.Status == "complete" {
				return reviewAgain
			}
			q.Model = last.Model
			q.Question = last.Question
		}
		if checkText(q.Model) != nil {
			return unsafeText
		}
		p, e := buildRequest(b, q.Model, q.Question, t.Turns, q.Hints)
		if e != nil {
			return e
		}
		cost := len(q.Question) + len(q.Model) + len(p.body) + len(p.url) + maxReply + 128
		if len(t.Turns) >= 256 || a.used+cost > sessionLimit {
			return capacity
		}
		digest := sha256.Sum256(p.body)
		if !send {
			t.digest = digest
			t.review = model.ID()
			t.expires = time.Now().Add(5 * time.Minute)
		}
		if t.review == "" || send && (q.PreviewID != t.review || digest != t.digest || time.Now().After(t.expires)) {
			return reviewAgain
		}
		payload = Payload{t.review, string(p.body), p.omitted, q.Model, p.url}
		if !send {
			return nil
		}
		if b.endpoint.BaseURL != providers[b.endpoint.Provider].base && (q.ConfirmedEndpoint == nil || *q.ConfirmedEndpoint != b.endpoint) {
			return errors.New("Confirm this gateway and authentication method.")
		}
		t.bound = b
		t.Route = b.route
		t.Target = b.target()
		t.review = ""
		t.ActiveRequestID = model.ID()
		t.Problem = ""
		t.Omitted = p.omitted
		t.reserved = cost
		t.charge += cost
		a.used += cost
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		t.cancel = cancel
		t.event(t.ActiveRequestID)
		v = t.view()
		a.workers.Add(1)
		go a.run(ctx, t.ThreadID, t.ActiveRequestID, b, p, payload, q.Question)
		return nil
	})
	if err != nil {
		return Payload{}, ChatView{}, err
	}
	return
}
func (a *Chats) Reset(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.threads[id]; t != nil {
		if t.cancel != nil {
			t.cancel()
		}
		a.used -= t.charge
		delete(a.threads, id)
	}
	return nil
}
func (a *Chats) Close() {
	a.mu.Lock()
	a.closed = true
	for _, t := range a.threads {
		if t.cancel != nil {
			t.cancel()
		}
	}
	a.threads = nil
	a.used = 0
	a.mu.Unlock()
	a.workers.Wait()
}
