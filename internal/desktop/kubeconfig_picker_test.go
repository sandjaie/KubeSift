/*
Purpose: Verify that choosing an existing source renews its file grant.
Used by: Go tests of desktop source settings.
Responsibilities: Keep the source identity when a grant succeeds or fails.
Important: Uses a missing synthetic file and an isolated source registry.
*/
package desktop

import (
	"github.com/sandjaie/KubeSift/internal/explorer"
	"github.com/sandjaie/KubeSift/internal/sources"
	"path/filepath"
	"testing"
)

func TestChooseExistingSourceRenewsGrant(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing")
	t.Setenv("KUBECONFIG", path)
	r, err := sources.NewRegistry(filepath.Join(dir, "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := r.Add(path)
	if err != nil {
		t.Fatal(err)
	}
	service := ExplorerService{coordinator: explorer.NewCoordinator(r, nil, nil)}
	for _, allowed := range []bool{false, true} {
		called := false
		err := service.registerChosenFile(path, func(id, file string) bool {
			called = true
			if id != src.SourceID || file != path {
				t.Fatal("grant targets a different source")
			}
			return allowed
		})
		if !called || (err == nil) != allowed {
			t.Fatalf("grant result %v: %v", allowed, err)
		}
		list := r.List()
		if len(list) != 2 || list[1].SourceID != src.SourceID {
			t.Fatal("existing source changed")
		}
	}
}
