/*
Purpose: Protect deliberate cluster choices.
Used by: Phase 2A.1 regression tests.
Responsibilities: Distinguish stale, disabled and unavailable routing.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import "testing"

var identity = Identity{Target{"a", "snap", "same"}, "fp"}

func TestIdentityReview(t *testing.T) {
	for _, mode := range []string{"inherit", "disabled", "profile"} {
		c := Config{Assignments: []Assignment{{"a", "same", "old", mode, "p"}}}
		if Resolve(c, identity).Status != "review" {
			t.Fatal(mode)
		}
	}
}
func TestRouting(t *testing.T) {
	p := profile("name")
	p.ID = "p"
	c := Config{Profiles: []Profile{p}}
	if Resolve(c, identity).Status != "noDefault" || Resolve(c, Identity{}).Status != "unavailable" {
		t.Fatal("absence")
	}
	c.DefaultID = "p"
	c.Assignments = []Assignment{{"a", "same", "fp", "profile", "missing"}}
	if Resolve(c, identity).Status != "invalidPin" {
		t.Fatal("fallback")
	}
	other := identity
	other.SourceID = "b"
	if Resolve(c, other).ProfileID != "p" {
		t.Fatal("duplicate names")
	}
	c.Assignments[0].ProfileID = "p"
	c.DefaultID = ""
	fresh := identity
	fresh.SnapshotID = "new"
	if Resolve(c, fresh).ProfileID != "p" {
		t.Fatal("pin")
	}
	c.Assignments[0].Mode = "disabled"
	c.Assignments[0].ProfileID = ""
	if Resolve(c, identity).Status != "disabled" {
		t.Fatal("disabled")
	}
	c.Assignments[0].Mode = "inherit"
	if Resolve(c, identity).Status != "noDefault" {
		t.Fatal("inherit")
	}
}
