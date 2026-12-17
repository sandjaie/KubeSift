/*
Purpose: Expose safe provider and routing views to Settings.
Used by: The shared Wails workspace.
Responsibilities: Adapt the existing source coordinator and bound lookup lifetimes.
Important: Keys are write-only inputs. Fingerprints never leave Go.
*/
package desktop

import (
	"context"
	"errors"
	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/sources"
	"os"
	"path/filepath"
	"sync"
)

type AIRow struct {
	ModelOverride string        `json:"modelOverride,omitempty"`
	Target        ai.Target     `json:"target"`
	Mode          string        `json:"mode"`
	ProfileID     string        `json:"profileID"`
	Resolution    ai.Resolution `json:"resolution"`
}
type AIView struct {
	Revision       string       `json:"revision"`
	SourceRevision string       `json:"sourceRevision"`
	Profiles       []ai.Profile `json:"profiles"`
	DefaultID      string       `json:"defaultID"`
	Rows           []AIRow      `json:"rows"`
	Unavailable    []AIRow      `json:"unavailable"`
	Warnings       []string     `json:"warnings"`
}

type AIService struct {
	chats      *ai.Chats
	chatNotify func(ai.ChatEvent)
	explorer   *ExplorerService
	initMu     sync.Mutex
	service    *ai.Service
	mu         sync.Mutex
	closed     bool
	active     string
	cancel     context.CancelFunc
	retired    []string
}

func newAIService(e *ExplorerService) *AIService {
	s := &AIService{explorer: e}
	if e != nil {
		e.sourcesChanged = s.revalidateChats
	}
	return s
}
func (s *AIService) get() (*ai.Service, error) {
	s.initMu.Lock()
	defer s.initMu.Unlock()
	if s.service == nil {
		dir, err := os.UserConfigDir()
		if err != nil || dir == "" {
			return nil, errors.New("AI configuration directory unavailable.")
		}
		service, err := ai.Open(filepath.Join(dir, "kubesift", "ai-profiles.json"), ai.NewVault())
		if err != nil {
			return nil, err
		}
		s.service = service
	}
	return s.service, nil
}
func (s *AIService) guard(commit func([]ai.Identity) error) error {
	c, e := s.explorer.get()
	if e != nil {
		return errors.New("Cluster sources unavailable. Check Settings.")
	}
	return c.WithContextIdentities(func(list []sources.ContextIdentity) error {
		ids := make([]ai.Identity, 0, len(list))
		for _, v := range list {
			ids = append(ids, ai.Identity{Target: ai.Target{SourceID: v.SourceID, SnapshotID: v.SnapshotID, Context: v.Context}, Fingerprint: v.Fingerprint})
		}
		return commit(ids)
	})
}
func projectAI(c ai.Config, ids []ai.Identity) AIView {
	v := AIView{Revision: c.Revision, SourceRevision: ai.SourceRevision(ids), Profiles: c.Profiles, DefaultID: c.DefaultID, Warnings: c.Warnings, Rows: []AIRow{}, Unavailable: []AIRow{}}
	bindings := map[[2]string]ai.Assignment{}
	for _, a := range c.Assignments {
		bindings[[2]string{a.SourceID, a.Context}] = a
	}
	for _, id := range ids {
		k := [2]string{id.SourceID, id.Context}
		r := ai.Resolve(c, id)
		v.Rows = append(v.Rows, AIRow{bindings[k].ModelOverride, id.Target, r.Origin, bindings[k].ProfileID, r})
		delete(bindings, k)
	}
	for _, a := range c.Assignments {
		if _, ok := bindings[[2]string{a.SourceID, a.Context}]; ok {
			v.Unavailable = append(v.Unavailable, AIRow{a.ModelOverride, ai.Target{SourceID: a.SourceID, Context: a.Context}, a.Mode, a.ProfileID, ai.Resolution{Status: "unavailable", Origin: a.Mode, Revision: c.Revision}})
		}
	}
	return v
}
func (s *AIService) GetAISettings() (AIView, error) {
	svc, e := s.get()
	if e != nil {
		return AIView{}, e
	}
	c, e := svc.Snapshot()
	if e != nil {
		return AIView{}, e
	}
	var ids []ai.Identity
	e = s.guard(func(current []ai.Identity) error { ids = current; return nil })
	if e != nil {
		return AIView{}, e
	}
	return projectAI(c, ids), nil
}
func (s *AIService) ApplyAIChange(change ai.Change) (AIView, error) {
	svc, e := s.get()
	if e != nil {
		return AIView{}, e
	}
	var ids []ai.Identity
	c, e := svc.Apply(change, func(commit func([]ai.Identity) error) error {
		return s.guard(func(current []ai.Identity) error { ids = current; return commit(current) })
	})
	if e != nil {
		return AIView{}, e
	}
	s.revalidateChats()
	return projectAI(c, ids), nil
}

var cancelledAI = errors.New("Discovery cancelled.")

func (s *AIService) retire(id string) {
	if id == "" || len(id) > 128 {
		return
	}
	s.retired = append(s.retired, id)
	if len(s.retired) > 1024 {
		s.retired = s.retired[1:]
	}
}
func (s *AIService) start(id string) (context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || id == "" || len(id) > 128 || s.active == id {
		return nil, cancelledAI
	}
	for _, old := range s.retired {
		if old == id {
			return nil, cancelledAI
		}
	}
	if s.cancel != nil {
		s.cancel()
		s.retire(s.active)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.active = id
	s.cancel = cancel
	return ctx, nil
}
func (s *AIService) CancelAIDiscovery(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == id && s.cancel != nil {
		s.cancel()
		s.active = ""
		s.cancel = nil
	}
	s.retire(id)
	return nil
}
func (s *AIService) shutdown() {
	s.mu.Lock()
	a := s.chats
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	if a != nil {
		a.Close()
	}
}
func (s *AIService) DiscoverAIModels(id string, q ai.DiscoveryRequest) (ai.Catalog, error) {
	ctx, e := s.start(id)
	if e != nil {
		return ai.Catalog{}, e
	}
	defer s.CancelAIDiscovery(id)
	svc, e := s.get()
	if e != nil {
		return ai.Catalog{}, e
	}
	out, e := svc.Discover(ctx, q)
	if ctx.Err() != nil {
		return ai.Catalog{}, cancelledAI
	}
	return out, e
}
