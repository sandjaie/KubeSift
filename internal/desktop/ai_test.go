/*
Purpose: Protect AI bridge privacy and cancellation.
Used by: Phase 2A.1 regression tests.
Responsibilities: Test projections and request ownership without providers.
Important: Use only synthetic fixtures and isolated storage.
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

func TestAIViewPrivacy(t *testing.T) {
	target := ai.Target{SourceID: "source", SnapshotID: "snapshot", Context: "same"}
	id := ai.Identity{Target: target, Fingerprint: "private-sentinel"}
	c := ai.Config{Assignments: []ai.Assignment{{SourceID: "source", Context: "same", Fingerprint: id.Fingerprint, Mode: "disabled"}, {SourceID: "lost", Context: "same", Fingerprint: id.Fingerprint, Mode: "inherit"}}}
	v := projectAI(c, []ai.Identity{id})
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "private-sentinel") || strings.Contains(string(b), "fingerprint") || len(v.Rows) != 1 || v.Rows[0].Resolution.Status != "disabled" || len(v.Unavailable) != 1 {
		t.Fatal("unsafe projection")
	}
}
func TestCancelAIDiscovery(t *testing.T) {
	s := newAIService(nil)
	s.CancelAIDiscovery("late")
	if _, err := s.start("late"); err == nil {
		t.Fatal("cancel before start")
	}
	a, e := s.start("one")
	if e != nil {
		t.Fatal(e)
	}
	if _, err := s.start("one"); err == nil || a.Err() != nil {
		t.Fatal("duplicate cancelled original")
	}
	b, e := s.start("two")
	if e != nil || a.Err() == nil {
		t.Fatal("supersession")
	}
	s.CancelAIDiscovery("one")
	if b.Err() != nil {
		t.Fatal("unrelated cancel")
	}
	s.shutdown()
	if b.Err() == nil {
		t.Fatal("shutdown")
	}
}

func TestAIRejectsStaleSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	t.Setenv("KUBECONFIG", path)
	if err := os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\nclusters:\n- name: c\n  cluster: {server: https://fixture.invalid}\ncontexts:\n- name: same\n  context: {cluster: c}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := sources.NewRegistry(filepath.Join(dir, "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	coordinator := explorer.NewCoordinator(reg, connection.NewManager(nil), nil)
	defer coordinator.Close()
	s := newAIService(&ExplorerService{coordinator: coordinator})
	s.service, err = ai.Open(filepath.Join(dir, "providers.json"), unusedVault{})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.GetAISettings()
	if err != nil || len(v.Rows) != 1 {
		t.Fatal("projection failed")
	}
	change := ai.Change{Action: "assign", ExpectedRevision: v.Revision, SourceRevision: v.SourceRevision, Target: v.Rows[0].Target, Mode: "disabled"}
	coordinator.ReloadSource("default")
	if _, e := s.ApplyAIChange(change); e == nil {
		t.Fatal("stale source applied")
	}
	fresh, e := s.GetAISettings()
	if e != nil || fresh.Revision != v.Revision {
		t.Fatal("changed configuration")
	}
	change.Target = fresh.Rows[0].Target
	change.SourceRevision = fresh.SourceRevision
	result, e := s.ApplyAIChange(change)
	if e != nil || result.Rows[0].Resolution.Status != "disabled" {
		t.Fatal("new source rejected")
	}
}

type unusedVault struct{ ai.Vault }
