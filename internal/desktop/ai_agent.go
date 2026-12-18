/*
Purpose: Bind investigations to the existing explorer connection.
Used by: KubeSift read-only investigations.
Responsibilities: Validate context and source before returning a cancellation lifetime and expose reviewed chat operations.
Important: Keep private data local and use explicit targets.
*/
package desktop

import (
	"context"
	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/explorer"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
)

type agentAccess struct {
	*inv.Reader
	explorer *ExplorerService
}

func agentMatches(t ai.ChatTarget, s inv.Scope, v explorer.ConnectionView) bool {
	return !t.General && s.Validate() == nil && v.Ref != nil && *v.Ref == s.Connection && v.Context == t.Cluster.Context && v.SourceID == t.Cluster.SourceID && (v.State == "connected" || v.State == "restricted")
}
func (a agentAccess) Lifetime(t ai.ChatTarget, s inv.Scope) (context.Context, error) {
	v, e := a.explorer.GetConnection(s.Connection)
	if e != nil || !agentMatches(t, s, v) {
		return nil, inv.ErrStale
	}
	return a.explorer.core.connections.Lifetime(s.Connection)
}
func (s *AIService) Evidence(id, req, eid string) (ai.EvidenceView, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.EvidenceView{}, e
	}
	return a.Evidence(id, req, eid)
}
func (s *AIService) SentStep(id, req string, index int) (ai.Payload, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.Payload{}, e
	}
	return a.SentStep(id, req, index)
}
func (s *AIService) DecideRead(id, req, decision string, allow bool) error {
	a, e := s.chatStore()
	if e != nil {
		return e
	}
	return a.DecideRead(id, req, decision, allow)
}

func (s *AIService) PreviewExcerpt(thread, request, evidence string, item, first, last int) (ai.ExcerptPreview, error) {
	a, e := s.chatStore()
	if e != nil {
		return ai.ExcerptPreview{}, e
	}
	return a.PreviewExcerpt(thread, request, evidence, item, first, last)
}
func (s *AIService) DecideExcerpt(thread, request, id string, allow bool) error {
	a, e := s.chatStore()
	if e != nil {
		return e
	}
	return a.DecideExcerpt(thread, request, id, allow)
}
