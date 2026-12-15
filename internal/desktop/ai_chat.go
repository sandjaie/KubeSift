/*
Purpose: Connect the session chat store to Wails.
Used by: KubeSift Ask AI.
Responsibilities: Expose bounded views and forward identity changes.
Important: Keep credentials and conversation content out of diagnostics.
*/
package desktop

import (
	"errors"
	"github.com/sandjaie/KubeSift/internal/ai"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
)

func (s *AIService) chatStore() (*ai.Chats, error) {
	svc, e := s.get()
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("Application is closing.")
	}
	if s.chats == nil {
		s.chats = ai.NewChats(svc, s.guard, s.chatNotify)
		if x := s.explorer; x != nil && x.core != nil {
			s.chats.SetAgentAccess(agentAccess{inv.NewReader(x.core.kube, x.core.helm), x})
		}
	}
	return s.chats, nil
}
func (s *AIService) revalidateChats() {
	s.mu.Lock()
	a := s.chats
	s.mu.Unlock()
	if a != nil {
		a.Revalidate()
	}
}
func (s *AIService) OpenChat(target ai.ChatTarget) (ai.ChatView, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.ChatView{}, e
	}
	return a.Open(target)
}
func (s *AIService) ViewChat(id string) (ai.ChatView, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.ChatView{}, e
	}
	return a.View(id)
}
func (s *AIService) PreviewChat(q ai.Submission) (ai.Payload, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.Payload{}, e
	}
	return a.Preview(q)
}
func (s *AIService) SendChat(q ai.Submission) (ai.ChatView, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.ChatView{}, e
	}
	return a.Send(q)
}
func (s *AIService) SentChat(id, req string) (ai.Payload, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.Payload{}, e
	}
	return a.Sent(id, req)
}
func (s *AIService) StopChat(id, req string) error {
	a, e := s.chatStore()
	if e != nil {
		return e
	}
	return a.Stop(id, req)
}
func (s *AIService) NewChat(target ai.ChatTarget) (ai.ChatView, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.ChatView{}, e
	}
	return a.New(target)
}
func (s *AIService) ListChats(anchorID, query string) ([]ai.ThreadSummary, error) {
	a, e := s.chatStore()
	if e != nil {
		return nil, e
	}
	return a.List(anchorID, query)
}
func (s *AIService) RenameChat(id, title string) (ai.ThreadSummary, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.ThreadSummary{}, e
	}
	return a.Rename(id, title)
}
func (s *AIService) DeleteChat(id string) error {
	a, e := s.chatStore()
	if e != nil {
		return e
	}
	return a.Delete(id)
}
