/*
Purpose: Expose Sift readiness and submission to the desktop.
Used by: KubeSift Ask AI.
Responsibilities: Delegate to the native conversation store and its connection lifetime checks.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package desktop

import "github.com/sandjaie/KubeSift/internal/ai"

func (s *AIService) CheckChatTarget(target ai.ChatTarget) (ai.TurnState, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.TurnState{}, e
	}
	return a.CheckChatTarget(target)
}
func (s *AIService) CheckTurn(q ai.TurnInput) (ai.TurnState, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.TurnState{}, e
	}
	return a.CheckTurn(q)
}
func (s *AIService) PrepareTurn(q ai.TurnInput) (ai.TurnReview, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.TurnReview{}, e
	}
	return a.PrepareTurn(q)
}
func (s *AIService) StartTurn(q ai.TurnInput, id string, confirm bool) (ai.TurnStart, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.TurnStart{}, e
	}
	return a.StartTurn(q, id, confirm)
}
