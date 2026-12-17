/*
Purpose: Keep prior regression fixtures compatible.
Used by: KubeSift Ask AI.
Responsibilities: Translate previous test inputs to the unified controller.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import inv "github.com/sandjaie/KubeSift/internal/investigation"

type Submission struct {
	ThreadID          string    `json:"threadID"`
	Model             string    `json:"model"`
	Question          string    `json:"question"`
	RetryID           string    `json:"retryID"`
	PreviewID         string    `json:"previewID"`
	Hints             Hints     `json:"hints"`
	ConfirmedEndpoint *Endpoint `json:"confirmedEndpoint"`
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

type Review struct {
	Capabilities Capabilities `json:"capabilities"`
	ID           string       `json:"id"`
	Payload      Payload      `json:"payload"`
	Scope        inv.Scope    `json:"scope"`
	Endpoint     Endpoint     `json:"endpoint"`
	Sharing      string       `json:"sharing"`
}

func (a *Chats) ReviewInvestigation(q Investigation) (Review, error) {
	v, _, e := a.prepareAgent(q, "", false)
	return v, e
}
func (a *Chats) StartInvestigation(q Investigation, id string) (ChatView, error) {
	_, v, e := a.prepareAgent(q, id, true)
	return v, e
}
func (a *Chats) prepareAgent(q Investigation, id string, start bool) (Review, ChatView, error) {
	in, ep := a.compatInput(q.ThreadID)
	in.Question, in.Model, in.Depth, in.Context = q.Question, q.Model, q.Depth, q.Hints
	in.AllowReads, in.Scope, in.DraftScope, in.PinnedConnection = true, &q.Scope, &q.Scope, &q.Scope.Connection
	stage := reviewTurn
	if start {
		stage = startTurn
	}
	r, v, e := a.prepareTurn(in, stage, id, q.ConfirmedEndpoint != nil && *q.ConfirmedEndpoint == ep)
	return Review{r.State.Capabilities, r.ID, r.Payload, q.Scope, r.Endpoint, r.Sharing}, v, e
}
