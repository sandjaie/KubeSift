/*
Purpose: Protect deliberate cluster choices.
Used by: Phase 2A.1 regression tests.
Responsibilities: Distinguish stale, disabled and unavailable routing.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import (
	"encoding/json"
	"testing"
)

var identity = Identity{Target{"a", "snap", "same"}, "fp"}

func TestIdentityReview(t *testing.T) {
	for _, mode := range []string{"inherit", "disabled", "profile"} {
		c := Config{Assignments: []Assignment{{"", "a", "same", "old", mode, "p"}}}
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
	c.Assignments = []Assignment{{"", "a", "same", "fp", "profile", "missing"}}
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

func TestClusterModelOverride(t *testing.T) {
	s, _, c := fixture(t)
	c = apply(t, s, save(c, "synthetic-key"))
	ids := []Identity{identity}
	prior, e := bindChat(c, ids, ChatTarget{Cluster: identity.Target})
	if e != nil {
		t.Fatal(e)
	}
	x := Change{Action: "assign", ExpectedRevision: c.Revision, SourceRevision: SourceRevision(ids), Target: identity.Target, Mode: "profile", ProfileID: c.DefaultID}
	if e = json.Unmarshal([]byte(`{"modelOverride":"vendor/special"}`), &x); e != nil {
		t.Fatal(e)
	}
	apply(t, s, x)
	c, e = s.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	other := identity
	other.Context = "other"
	if Resolve(c, identity).Model != "vendor/special" || Resolve(c, other).Model != "team/model" || c.Profiles[0].Model != "team/model" {
		t.Fatal("incorrect per-cluster model")
	}
	if _, e = prior.recheck(c, ids); e == nil {
		t.Fatal("previous conversation remained eligible")
	}
	x.ExpectedRevision = c.Revision
	x.Mode = "inherit"
	x.ProfileID = ""
	if _, e = s.Apply(x, guard); e == nil {
		t.Fatal("accepted override without profile")
	}
	x.Mode = "profile"
	x.ProfileID = c.DefaultID
	if e = json.Unmarshal([]byte(`{"modelOverride":"bad model"}`), &x); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Apply(x, guard); e == nil {
		t.Fatal("invalid model accepted")
	}
	if e = json.Unmarshal([]byte(`{"modelOverride":""}`), &x); e != nil {
		t.Fatal(e)
	}
	c = apply(t, s, x)
	if Resolve(c, identity).Model != "team/model" {
		t.Fatal("clearing did not restore profile model")
	}
}
