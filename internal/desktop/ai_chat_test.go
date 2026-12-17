/*
Purpose: Exercise the desktop conversation boundary.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Verify projection, shutdown and source invalidation without cluster traffic.
Important: Keep credentials and conversation content out of diagnostics.
*/
package desktop

import (
	"encoding/json"
	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/connection"
	"github.com/sandjaie/KubeSift/internal/explorer"
	"github.com/sandjaie/KubeSift/internal/sources"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type chatVault struct{ ai.Vault }

func (chatVault) Put(string, ai.Credential) error { return nil }
func chatDesktop(t *testing.T) (*AIService, ai.Target, string) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	t.Setenv("KUBECONFIG", path)
	if e := os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\nclusters:\n- name: c\n  cluster: {server: https://fixture.invalid}\ncontexts:\n- name: same\n  context: {cluster: c}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	reg, e := sources.NewRegistry(filepath.Join(dir, "sources.json"))
	if e != nil {
		t.Fatal(e)
	}
	c := explorer.NewCoordinator(reg, connection.NewManager(nil), nil)
	t.Cleanup(func() { c.Close() })
	s := newAIService(&ExplorerService{coordinator: c})
	t.Cleanup(s.shutdown)
	s.service, e = ai.Open(filepath.Join(dir, "ai.json"), chatVault{})
	if e != nil {
		t.Fatal(e)
	}
	v, e := s.GetAISettings()
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.ApplyAIChange(ai.Change{Action: "save", ExpectedRevision: v.Revision, SourceRevision: v.SourceRevision, Draft: &ai.Draft{Model: "test-model", Key: "fixture-private", Endpoint: ai.Endpoint{Provider: "claude", Auth: "apiKey", BaseURL: "https://api.anthropic.com"}}})
	if e != nil {
		t.Fatal(e)
	}
	return s, v.Rows[0].Target, path
}
func TestAIChatBridge(t *testing.T) {
	s, target, _ := chatDesktop(t)
	v, e := s.OpenChat(ai.ChatTarget{Cluster: target})
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.PrepareTurn(ai.TurnInput{ThreadID: v.ThreadID, Version: v.Version, Workspace: v.Target, Model: "m", Question: "logs?"})
	p := r.Payload
	if r.ID == "" {
		t.Fatal(r.State)
	}
	if e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(v)
	if strings.Contains(string(data), "fingerprint") || strings.Contains(p.Body, "fixture-private") || strings.Contains(p.Body, "same") {
		t.Fatal("private data")
	}
	ctx, e := s.start("test")
	if e != nil {
		t.Fatal(e)
	}
	s.DeleteChat(v.ThreadID)
	if ctx.Err() != nil {
		t.Fatal("discovery cancelled")
	}
	s.shutdown()
	if _, e = s.ViewChat(v.ThreadID); e == nil || ctx.Err() == nil {
		t.Fatal("shutdown")
	}
}
func TestAIChatInvalidation(t *testing.T) {
	s, target, path := chatDesktop(t)
	var event ai.ChatEvent
	s.chatNotify = func(ev ai.ChatEvent) { event = ev }
	v, e := s.OpenChat(ai.ChatTarget{Cluster: target})
	if e != nil {
		t.Fatal(e)
	}
	s.explorer.ReloadSource("default")
	if fresh, e := s.ViewChat(v.ThreadID); e != nil || fresh.Status == "blocked" {
		t.Fatal("same identity")
	}
	data, _ := os.ReadFile(path)
	if e = os.WriteFile(path, []byte(strings.Replace(string(data), "fixture.invalid", "new.invalid", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	s.explorer.ReloadSource("default")
	if event.ThreadID != v.ThreadID || event.Version == 0 {
		t.Fatal("invalid event")
	}
	if fresh, _ := s.ViewChat(v.ThreadID); fresh.Status != "blocked" {
		t.Fatal("changed identity")
	}
}

func TestAIChatInvalidationSettings(t *testing.T) {
	s, target, _ := chatDesktop(t)
	chat, e := s.OpenChat(ai.ChatTarget{Cluster: target})
	if e != nil {
		t.Fatal(e)
	}
	view, e := s.GetAISettings()
	if e != nil {
		t.Fatal(e)
	}
	view, e = s.ApplyAIChange(ai.Change{Action: "save", ExpectedRevision: view.Revision, SourceRevision: view.SourceRevision, Draft: &ai.Draft{Model: "other", Key: "synthetic-other", Endpoint: ai.Endpoint{Provider: "openai", Auth: "bearer", BaseURL: "https://api.openai.com"}}})
	if e != nil {
		t.Fatal(e)
	}
	if fresh, _ := s.ViewChat(chat.ThreadID); fresh.Status != "ready" {
		t.Fatal("unrelated edit")
	}
	_, e = s.ApplyAIChange(ai.Change{Action: "assign", ExpectedRevision: view.Revision, SourceRevision: view.SourceRevision, Target: target, Mode: "disabled"})
	if e != nil {
		t.Fatal(e)
	}
	if fresh, _ := s.ViewChat(chat.ThreadID); fresh.Status != "blocked" {
		t.Fatal("disabled chat")
	}
}

func TestAIChatInvalidationOnImplicitReload(t *testing.T) {
	for _, name := range []string{"connect", "approve"} {
		t.Run(name, func(t *testing.T) {
			s, target, path := chatDesktop(t)
			v, e := s.OpenChat(ai.ChatTarget{Cluster: target})
			if e != nil {
				t.Fatal(e)
			}
			data, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(path, []byte(strings.Replace(string(data), "fixture.invalid", "changed.invalid", 1)), 0600); e != nil {
				t.Fatal(e)
			}
			if name == "connect" {
				_, e = s.explorer.StartConnection(explorer.ConnectRequest{SourceID: target.SourceID, SnapshotID: target.SnapshotID, Context: target.Context})
			} else {
				// The stale identity must stop approval before a trust store is needed.
				s.explorer.core = &Service{auth: &lazyAuth{}}
				s.explorer.core.auth.once.Do(func() {})
				_, e = s.explorer.ApproveHelper(target.SourceID, target.SnapshotID, target.Context, "unused")
			}
			if e == nil || !strings.Contains(e.Error(), "changed") {
				t.Fatalf("expected stale target, got %v", e)
			}
			if fresh, e := s.ViewChat(v.ThreadID); e != nil || fresh.Status != "blocked" {
				t.Fatal("old chat still available after reload")
			}
		})
	}
}

func TestChatHistoryBridge(t *testing.T) {
	s, target, path := chatDesktop(t)
	before, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "ai.json"))
	x, e := s.NewChat(ai.ChatTarget{Cluster: target})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.RenameChat(x.ThreadID, "local title"); e != nil {
		t.Fatal(e)
	}
	rows, e := s.ListChats(x.ThreadID, "LOCAL")
	if e != nil || len(rows) != 1 {
		t.Fatal("search")
	}
	data, _ := json.Marshal(rows)
	for _, v := range []string{"fingerprint", "question", "endpoint", "fixture-private", "sourceID", "target"} {
		if strings.Contains(string(data), v) {
			t.Fatal("unsafe summary")
		}
	}
	if e = s.DeleteChat(x.ThreadID); e != nil {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "ai.json"))
	if len(before) == 0 || string(before) != string(after) {
		t.Fatal("changed metadata")
	}
}
