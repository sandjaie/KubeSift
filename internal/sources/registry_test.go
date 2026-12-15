/*
Purpose: Protect source isolation and strict metadata persistence.
Used by: Go tests.
Responsibilities: Exercise independent snapshots, label review and non-destructive file handling.
Important: All kubeconfigs and settings are synthetic temporary files.
*/
package sources

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSourcesIsolateSnapshotsAndPersistMetadata(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KUBECONFIG", filepath.Join(dir, "missing"))
	fixture := func(path, server string) {
		t.Helper()
		err := os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\nclusters:\n- name: cluster\n  cluster:\n    server: "+server+"\ncontexts:\n- name: same\n  context:\n    cluster: cluster\n    user: user\nusers:\n- name: user\n  user:\n    token: synthetic\n"), 0600)
		if err != nil {
			t.Fatal(err)
		}
	}
	aPath, bPath := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	fixture(aPath, "https://a.invalid")
	fixture(bPath, "https://b.invalid")
	appearance := filepath.Join(dir, "preferences.json")
	os.WriteFile(appearance, []byte("untouched"), 0600)
	store := filepath.Join(dir, "sources.json")
	r, err := NewRegistry(store)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.Add(aPath)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Add(bPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Add(filepath.Join(dir, ".", "a")); err == nil {
		t.Fatal("duplicate accepted")
	}
	if err = r.SetLabel(a.SourceID, a.SnapshotID, "same", "Development"); err != nil {
		t.Fatal(err)
	}
	fixture(aPath, "https://changed.invalid")
	fresh, err := r.Reload(a.SourceID)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.SetLabel(a.SourceID, a.SnapshotID, "same", "old label"); err == nil {
		t.Fatal("assigned a label across a stale snapshot")
	}
	if !fresh.Contexts[0].LabelNeedsReview || fresh.Contexts[0].Environment != "" {
		t.Fatal("old label trusted after target change")
	}
	if _, err = r.Resolve(a.SourceID, a.SnapshotID, "same"); err == nil {
		t.Fatal("superseded snapshot resolved")
	}
	if _, err = r.Resolve(b.SourceID, b.SnapshotID, "same"); err != nil {
		t.Fatal("B invalidated", err)
	}
	os.WriteFile(aPath, []byte("malformed: ["), 0600)
	bad, _ := r.Reload(a.SourceID)
	if bad.Problem == nil {
		t.Fatal("malformed source hidden")
	}
	if _, err = r.Resolve(b.SourceID, b.SnapshotID, "same"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(bPath)
	if err = r.Remove(b.SourceID); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(bPath)
	if string(before) != string(after) {
		t.Fatal("kubeconfig changed")
	}
	bytes, _ := os.ReadFile(appearance)
	if string(bytes) != "untouched" {
		t.Fatal("appearance changed")
	}
	for _, invalid := range []string{`{"version":1,"version":1,"sources":[],"labels":[]}`, `{"version":1,"sources":null,"labels":[]}`, `{"version":1,"sources":[],"labels":[],"unknown":true}`, `{"version":1,"sources":[],"labels":[]} {}`} {
		os.WriteFile(store, []byte(invalid), 0600)
		if _, err = NewRegistry(store); err == nil {
			t.Fatalf("invalid store accepted: %s", invalid)
		}
		data, _ := os.ReadFile(store)
		if string(data) != invalid {
			t.Fatal("invalid store overwritten")
		}
	}
}

func TestContextIdentities(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	t.Setenv("KUBECONFIG", path)
	os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\nclusters:\n- name: c\n  cluster: {server: https://example.invalid}\ncontexts:\n- name: same\n  context: {cluster: c}\n"), 0600)
	r, e := NewRegistry(filepath.Join(dir, "sources.json"))
	if e != nil {
		t.Fatal(e)
	}
	capture := func() ContextIdentity {
		var out ContextIdentity
		r.WithContextIdentities(func(rows []ContextIdentity) error {
			if len(rows) != 1 || rows[0].Fingerprint == "" {
				t.Fatal("missing identity")
			}
			out = rows[0]
			return nil
		})
		return out
	}
	first := capture()
	r.Reload("default")
	second := capture()
	if first.SnapshotID == second.SnapshotID || first.Fingerprint != second.Fingerprint {
		t.Fatal("refresh conflated with identity")
	}
}

func TestDefaultFileDuplicate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	alias := filepath.Join(dir, "alias")
	if e := os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\nclusters:\n- name: c\n  cluster: {server: https://example.invalid}\ncontexts:\n- name: same\n  context: {cluster: c}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(path, alias); e != nil {
		t.Fatal(e)
	}
	t.Setenv("KUBECONFIG", path)
	store := filepath.Join(dir, "sources.json")
	r, e := NewRegistry(store)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.Add(alias); e == nil {
		t.Fatal("accepted the default file twice")
	}
	hard := filepath.Join(dir, "hard")
	if e = os.Link(path, hard); e != nil {
		t.Fatal(e)
	}
	if _, e = r.Add(hard); e == nil {
		t.Fatal("accepted a hard link to the default")
	}
	t.Setenv("KUBECONFIG", path+string(os.PathListSeparator)+filepath.Join(dir, "other"))
	r, e = NewRegistry(store)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.Add(alias); e != nil {
		t.Fatal("merged config is distinct", e)
	}
	t.Setenv("KUBECONFIG", path)
	r, e = NewRegistry(store)
	if e != nil {
		t.Fatal(e)
	}
	entries := r.List()
	if len(entries) != 2 || !entries[1].DuplicateDefault || entries[0].DuplicateDefault || len(entries[1].Contexts) != 1 {
		t.Fatal("legacy duplicate must remain manageable")
	}
	if e = r.SetEnabled("default", false); e != nil {
		t.Fatal(e)
	}
	if r.List()[1].DuplicateDefault {
		t.Fatal("disabled source masked only usable file")
	}
}
