/*
Purpose: Manage session conversations within a single native identity.
Used by: Desktop chat history controls.
Responsibilities: Allocate, name and search local threads without provider calls.
Important: Never expose source fingerprints or send titles and queries.
*/
package ai

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sandjaie/KubeSift/internal/model"
)

type ThreadSummary struct {
	ThreadID string `json:"threadID"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Model    string `json:"model"`
	Version  uint64 `json:"version"`
}

func (a *Chats) Open(target ChatTarget) (ChatView, error) { return a.open(target, false) }
func (a *Chats) New(target ChatTarget) (ChatView, error)  { return a.open(target, true) }
func (a *Chats) open(target ChatTarget, create bool) (view ChatView, err error) {
	err = a.withRoutes(context.Background(), func(c Config, ids []Identity) error {
		b, e := bindChat(c, ids, target)
		if e != nil {
			return e
		}
		var latest *thread
		for _, t := range a.threads {
			prior := t.bound.identity
			prior.SnapshotID = b.identity.SnapshotID
			if prior == b.identity && t.Target.General == target.General && (latest == nil || t.number > latest.number) {
				latest = t
			}
		}
		group := model.ID()
		if latest != nil {
			group = latest.GroupID
			if !create {
				if latest.Status != "blocked" {
					if _, e := latest.bound.recheck(c, ids); e != nil {
						return e
					}
					latest.bound = b
					latest.Target = target
					latest.Route = b.route
				}
				view = latest.view()
				return nil
			}
		}
		const reservation = maxRequest + 80*utf8.UTFMax
		if len(a.threads) >= 64 || a.used+reservation > sessionLimit {
			return capacity
		}
		a.next++
		view = ChatView{Capabilities: a.caps.lookup(b, b.route.Model), ThreadID: model.ID(), GroupID: group, Version: 1, Target: target, Route: b.route, Model: b.route.Model, Turns: []Turn{}, Status: "ready"}
		a.threads[view.ThreadID] = &thread{caps: a.caps, ChatView: view, number: a.next, title: fmt.Sprintf("Chat %d", a.next), bound: b, sent: map[string]Payload{}, charge: reservation}
		a.used += reservation
		return nil
	})
	return
}
func (t *thread) summary() ThreadSummary {
	status := t.Status
	if t.ActiveRequestID != "" {
		status = "streaming"
	}
	return ThreadSummary{t.ThreadID, t.title, status, t.Model, t.Version}
}
func (t *thread) matches(query string) bool {
	if query == "" || strings.Contains(strings.ToLower(t.title), query) {
		return true
	}
	for _, turn := range t.Turns {
		if strings.Contains(strings.ToLower(turn.Question), query) || strings.Contains(strings.ToLower(turn.Answer), query) {
			return true
		}
	}
	return false
}
func (a *Chats) List(anchorID, query string) ([]ThreadSummary, error) {
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 256 {
		return nil, errors.New("Chat search must be at most 256 characters.")
	}
	query = strings.ToLower(query)
	a.mu.Lock()
	defer a.mu.Unlock()
	anchor := a.threads[anchorID]
	if anchor == nil {
		return nil, routeChanged
	}
	rows := []ThreadSummary{}
	for _, t := range a.threads {
		if t.GroupID == anchor.GroupID && t.matches(query) {
			rows = append(rows, t.summary())
		}
	}
	slices.SortFunc(rows, func(aRow, bRow ThreadSummary) int {
		return cmp.Compare(a.threads[bRow.ThreadID].number, a.threads[aRow.ThreadID].number)
	})
	return rows, nil
}
func (a *Chats) Rename(id, title string) (ThreadSummary, error) {
	if strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return ThreadSummary{}, errors.New("Chat titles cannot contain control characters.")
	}
	title = strings.TrimSpace(title)
	if !textOK(title, 80) {
		return ThreadSummary{}, errors.New("Chat titles must contain 1 to 80 characters.")
	}
	if e := checkText(title); e != nil {
		return ThreadSummary{}, e
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.threads[id]
	if t == nil {
		return ThreadSummary{}, routeChanged
	}
	t.title = strings.Clone(title)
	t.Version++
	return t.summary(), nil
}
