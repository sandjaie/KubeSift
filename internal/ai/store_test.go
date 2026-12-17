/*
Purpose: Protect metadata across interruptions.
Used by: Phase 2A.1 regression tests.
Responsibilities: Simulate rename failure and concurrent changes.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeVault struct {
	items map[string]Credential
	deny  bool
}

func (v *fakeVault) Put(ref string, item Credential) error {
	if v.deny {
		return errors.New("private")
	}
	v.items[ref] = item
	return nil
}
func (v *fakeVault) Get(ref string) (Credential, error) {
	if v.deny {
		return Credential{}, errors.New("private")
	}
	item, ok := v.items[ref]
	if !ok {
		return Credential{}, missing
	}
	return item, nil
}
func (v *fakeVault) Delete(ref string) error {
	if v.deny {
		return vaultError
	}
	delete(v.items, ref)
	return nil
}
func fixture(t *testing.T) (*Service, *fakeVault, Config) {
	t.Helper()
	v := &fakeVault{items: map[string]Credential{}}
	s, err := Open(filepath.Join(t.TempDir(), "ai.json"), v)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return s, v, c
}
func guard(commit func([]Identity) error) error { return commit([]Identity{identity}) }
func save(c Config, key string) Change {
	return Change{ExpectedRevision: c.Revision, Action: "save", SourceRevision: SourceRevision([]Identity{identity}), Draft: &Draft{Endpoint: claude, Model: "team/model", Key: key}}
}
func apply(t *testing.T, s *Service, x Change) Config {
	t.Helper()
	c, err := s.Apply(x, guard)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestRotateRollback(t *testing.T) {
	s, v, c := fixture(t)
	c = apply(t, s, save(c, "synthetic-old"))
	x := save(c, "synthetic-next")
	x.ProfileID = c.DefaultID
	count := 0
	s.rename = func(a, b string) error {
		count++
		if count == 2 {
			return invalid
		}
		return os.Rename(a, b)
	}
	if _, err := s.Apply(x, guard); err == nil {
		t.Fatal("rename failure")
	}
	s.rename = os.Rename
	after, err := s.Snapshot()
	if err != nil || after.Revision != c.Revision {
		t.Fatal("lost prior state")
	}
	if len(v.items) != 1 {
		t.Fatal("leaked staged item")
	}
	for _, item := range v.items {
		if item.Secret != "synthetic-old" {
			t.Fatal("lost key")
		}
	}
}
func TestRecovery(t *testing.T) {
	s, v, c := fixture(t)
	c = apply(t, s, save(c, "synthetic-remove"))
	v.deny = true
	out := apply(t, s, Change{ExpectedRevision: c.Revision, SourceRevision: SourceRevision([]Identity{identity}), Action: "remove", ProfileID: c.DefaultID})
	if len(out.Warnings) == 0 || out.DefaultID != "" || len(v.items) != 1 {
		t.Fatal("retirement not journaled")
	}
	v.deny = false
	if _, err := Open(s.path, v); err != nil || len(v.items) != 0 {
		t.Fatal("orphan")
	}
}
func TestTamperedBase(t *testing.T) {
	s, _, c := fixture(t)
	c = apply(t, s, save(c, "synthetic-secret"))
	b, _ := os.ReadFile(s.path)
	if strings.Contains(string(b), "synthetic-secret") {
		t.Fatal("plaintext")
	}
	os.WriteFile(s.path, []byte(strings.ReplaceAll(string(b), claude.BaseURL, "https://other.invalid")), 0600)
	if _, err := s.saved(context.Background(), c.Revision, c.DefaultID, Endpoint{"claude", "https://other.invalid", "apiKey"}); err == nil {
		t.Fatal("redirected secret")
	}
	os.WriteFile(s.path, []byte("{}"), 0600)
	if _, err := s.Snapshot(); err == nil {
		t.Fatal("reset corruption")
	}
}
func TestStaleWriter(t *testing.T) {
	s, v, c := fixture(t)
	other, err := Open(s.path, v)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, s, save(c, "fixture"))
	if _, err := other.Apply(save(c, "other"), guard); err != stale {
		t.Fatal("lost update")
	}
}

func TestJournalOwnership(t *testing.T) {
	s, v, c := fixture(t)
	c = apply(t, s, save(c, "fixture"))
	for _, stage := range []string{"before", "inserted", "foreign"} {
		err := s.locked(func(d *disk) error {
			p := pending{c.DefaultID, d.Refs[c.DefaultID], claude}
			d.Pending = []pending{p}
			if d.valid() {
				t.Fatal("live credential in cleanup journal")
			}
			d.Pending[0].Ref = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			item := Credential{d.Installation, c.DefaultID, d.Pending[0].Ref, "fixture", claude}
			if stage == "foreign" {
				item.ProfileID = "foreign"
			}
			if stage != "before" {
				v.items[item.Ref] = item
			}
			return s.write(d)
		})
		if err != nil {
			t.Fatal(err)
		}
		reopened, e := Open(s.path, v)
		if e != nil {
			t.Fatal(e)
		}
		view, e := reopened.Snapshot()
		if e != nil || view.Revision != c.Revision {
			t.Fatal("lost state")
		}
		if stage == "foreign" {
			if len(v.items) != 2 || len(view.Warnings) == 0 {
				t.Fatal("foreign item deleted")
			}
		} else if len(v.items) != 1 || len(view.Warnings) != 0 {
			t.Fatal("unrecovered stage")
		}
	}
}
func TestSecondProfileAndLockedVault(t *testing.T) {
	s, v, c := fixture(t)
	c = apply(t, s, save(c, "fixture"))
	first := c.DefaultID
	second := apply(t, s, save(c, "fixture-two"))
	if second.DefaultID != first || len(second.Profiles) != 2 {
		t.Fatal("default changed")
	}
	x := Change{ExpectedRevision: second.Revision, SourceRevision: SourceRevision([]Identity{identity}), Action: "remove", ProfileID: first}
	if _, err := s.Apply(x, guard); err == nil {
		t.Fatal("removed default")
	}
	v.deny = true
	if _, err := s.Apply(save(second, "fixture-three"), guard); err != vaultError {
		t.Fatal("vault failure")
	}
	v.deny = false
	after, err := Open(s.path, v)
	if err != nil {
		t.Fatal(err)
	}
	current, err := after.Snapshot()
	if err != nil || current.Revision != second.Revision {
		t.Fatal("stale revision")
	}
}

func TestRejectCredentialInMetadata(t *testing.T) {
	for _, field := range []string{"url", "name", "model"} {
		t.Run(field, func(t *testing.T) {
			s, v, c := fixture(t)
			x := save(c, sentinel)
			switch field {
			case "url":
				x.Draft.Endpoint.BaseURL = "https://gateway.invalid/" + sentinel
			case "name":
				name := "office " + sentinel
				x.Draft.Name = &name
			case "model":
				x.Draft.Model = "org/" + sentinel
			}
			s.rename = func(string, string) error { t.Fatal("attempted to journal unsafe draft"); return storage }
			result, err := s.Apply(x, guard)
			if err != invalid || len(v.items) != 0 || len(result.Profiles) != 0 {
				t.Fatal("unsafe draft was accepted")
			}
		})
	}
}
func TestMissingAssignmentsFailClosed(t *testing.T) {
	for _, replacement := range []string{"", `"assignments":null,`} {
		s, _, c := fixture(t)
		c = apply(t, s, save(c, "synthetic-key"))
		b, err := os.ReadFile(s.path)
		if err != nil {
			t.Fatal(err)
		}
		damaged := strings.Replace(string(b), `"assignments":[],`, replacement, 1)
		if damaged == string(b) || os.WriteFile(s.path, []byte(damaged), 0600) != nil {
			t.Fatal("fixture")
		}
		if _, err := s.Snapshot(); err != storage {
			t.Error("accepted damaged assignments")
		}
		if _, err := s.Apply(save(c, "synthetic-next"), guard); err != storage {
			t.Error("accepted change")
		}
		after, e := os.ReadFile(s.path)
		if e != nil || string(after) != damaged {
			t.Fatal("overwrote damaged metadata")
		}
	}
}
