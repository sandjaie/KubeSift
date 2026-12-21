/*
Purpose: Return safe conversation recovery choices.
Used by: KubeSift Ask AI.
Responsibilities: Keep setup, review and asynchronous failures consistent.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"context"
	"errors"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
)

var missingProfile = errors.New("Choose a provider in Settings.")
var disabled = errors.New("AI is disabled for this context. Review the cluster assignment.")
var rateLimit = errors.New("Rate limited. Wait before retrying.")
var accessDenied = errors.New("Access denied. Review the profile key and model permissions.")
var unsupportedModel = errors.New("Unsupported model or streaming endpoint. Check the model ID and gateway protocol.")

type unsupportedOption string

func (o unsupportedOption) Error() string {
	return "The endpoint rejected the " + string(o) + " setting. Check the gateway or provider configuration."
}

func turnFailure(e error, c Capabilities) TurnState {
	state := func(code, msg string, actions ...string) TurnState {
		return TurnState{Code: code, Message: msg, Actions: actions, Capabilities: c}
	}
	switch e {
	case assignmentReview:
		return state("assignmentReview", e.Error(), "manage")
	case disabled:
		return state("disabled", e.Error(), "manage")
	case missingProfile:
		return state("missingProfile", e.Error(), "providers")
	case missing, vaultError, accessDenied:
		return state("missingCredential", e.Error(), "providers", "retry")
	case missingModel:
		return state("missingModel", e.Error(), "model")
	case wrongWorkspace:
		return state("otherWorkspace", e.Error(), "returnToChat", "newHere")
	case disconnected:
		return state("disconnected", e.Error(), "reconnect", "readsOff")
	case scopeChanged:
		return state("draftScopeChanged", e.Error(), "originalScope", "useScope")
	case routeChanged:
		return state("staleRoute", e.Error(), "newChat", "manage")
	case inv.ErrStale:
		return state("staleSelection", "The selected object, project or source changed. Reselect it before sending.", "reselect")
	case inv.ErrInvalid:
		return state("missingScope", "Select a namespace or resource, or explicitly choose the entire cluster.", "reselect", "readsOff")
	case noTools:
		return state("noTools", e.Error(), "model", "readsOff")
	case noStream, unsupportedModel:
		return state("noStream", e.Error(), "model", "providers")
	case busy:
		return state("busy", e.Error(), "stop")
	case missingResult:
		return state("missingResult", e.Error())
	case confirmRequired, reviewAgain:
		return state("reviewChanged", e.Error(), "review")
	case emptyQuestion:
		return state("empty", e.Error())
	case unsafeText:
		return state("unsafe", e.Error(), "edit")
	case capacity:
		return state("capacity", e.Error(), "history")
	case chatTimeout, excerptExpired:
		return state("timeout", e.Error(), "retry")
	case rateLimit:
		return state("rateLimit", e.Error(), "retry")
	case declinedAgent:
		return state("refused", e.Error(), "edit")
	case invalidCall, invalidReads, invalidProposal, invalidExcerpt, repeatedCall, unsupportedAgent, invalidResult:
		return state("invalidCall", e.Error(), "retry", "model")
	case requestLimit, replyLimit, cutOff, agentLimit:
		return state("limit", e.Error(), "edit")
	case chatTransport, invalidStream:
		return state("interrupted", e.Error(), "retry")
	}
	if _, ok := e.(planIssue); ok {
		return state("invalidCall", e.Error(), "retry", "model")
	}
	if _, ok := e.(unsupportedOption); ok {
		return state("unsupportedOption", e.Error(), "providers", "model")
	}
	return state("interrupted", "The request was interrupted. Check the connection and retry.", "retry")
}
func (a *Chats) CheckChatTarget(target ChatTarget) (TurnState, error) {
	var s TurnState
	e := a.withRoutes(context.Background(), func(c Config, ids []Identity) error {
		b, e := bindChat(c, ids, target)
		if e != nil {
			return e
		}
		s = TurnState{Code: "ready", Capabilities: a.caps.lookup(b, b.route.Model)}
		return nil
	})
	if e != nil {
		s = turnFailure(e, s.Capabilities)
	}
	return s, nil
}
func (a *Chats) CheckTurn(q TurnInput) (TurnState, error) {
	r, _, e := a.prepareTurn(q, checkTurn, "", false)
	if e != nil {
		return turnFailure(e, r.State.Capabilities), nil
	}
	return r.State, nil
}
