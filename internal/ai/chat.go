/*
Purpose: Manage session-only conversations.
Used by: KubeSift Ask AI.
Responsibilities: Own target identity, reviewed payloads and bounded per-thread state.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"context"
	"errors"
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
	Failure         *TurnState   `json:"failure,omitempty"`
	Capabilities    Capabilities `json:"capabilities"`
	GroupID         string       `json:"groupID"`
	ThreadID        string       `json:"threadID"`
	Version         uint64       `json:"version"`
	Target          ChatTarget   `json:"target"`
	Route           Resolution   `json:"route"`
	Model           string       `json:"model"`
	Turns           []Turn       `json:"turns"`
	ActiveRequestID string       `json:"activeRequestID"`
	Omitted         int          `json:"omitted"`
	Status          string       `json:"status"`
	Problem         string       `json:"problem"`
}
type Payload struct {
	ReviewID    string `json:"reviewID"`
	Body        string `json:"body"`
	Omitted     int    `json:"omitted"`
	Model       string `json:"model"`
	Destination string `json:"destination"`
}
type thread struct {
	confirmed map[bool]bool
	memory    memorySegment
	caps      capabilityCache
	records   map[string]*record
	decision  chan bool
	number    uint64
	title     string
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
	registry *toolRegistry
	caps     capabilityCache
	access   AgentAccess
	next     uint64
	s        *Service
	guard    IdentityGuard
	notify   func(ChatEvent)
	mu       sync.Mutex
	workers  sync.WaitGroup
	threads  map[string]*thread
	used     int
	closed   bool
}

const sessionLimit = 16 << 20

var capacity = errors.New("Chat capacity reached. Delete a chat from history to continue.")
var reviewAgain = errors.New("Request changed. Review the payload again.")

func NewChats(s *Service, guard IdentityGuard, notify func(ChatEvent)) *Chats {
	return &Chats{caps: capabilityCache{}, s: s, guard: guard, notify: notify, threads: map[string]*thread{}}
}
func (t *thread) view() ChatView {
	v := t.ChatView
	if v.Failure != nil {
		f := *v.Failure
		f.Actions = slices.Clone(f.Actions)
		v.Failure = &f
	}
	v.Capabilities = t.caps.lookup(t.bound, t.Model)
	v.Turns = slices.Clone(v.Turns)
	for i := range v.Turns {
		v.Turns[i].Run = v.Turns[i].Run.copy()
	}
	return v
}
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
func (a *Chats) compatInput(id string) (TurnInput, Endpoint) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.threads[id]; t != nil {
		return TurnInput{ThreadID: id, Version: t.Version, Workspace: t.Target}, t.bound.endpoint
	}
	return TurnInput{}, Endpoint{}
}
func (a *Chats) legacyText(q Submission, stage turnStage) (TurnReview, ChatView, error) {
	in, ep := a.compatInput(q.ThreadID)
	in.Question, in.Model, in.RetryID, in.Hints = q.Question, q.Model, q.RetryID, q.Hints
	return a.prepareTurn(in, stage, q.PreviewID, q.ConfirmedEndpoint != nil && *q.ConfirmedEndpoint == ep)
}
func (a *Chats) Preview(q Submission) (Payload, error) {
	r, _, e := a.legacyText(q, reviewTurn)
	return r.Payload, e
}
func (a *Chats) Send(q Submission) (ChatView, error) {
	_, v, e := a.legacyText(q, startTurn)
	return v, e
}
func (a *Chats) Delete(id string) error {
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
