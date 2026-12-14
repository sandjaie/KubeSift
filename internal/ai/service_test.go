/*
Purpose: Ensure restrictions survive profile edits.
Used by: Phase 2A.1 regression tests.
Responsibilities: Exercise pinning, disappearance and explicit disable.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import "testing"

func TestAssignmentLifecycle(t *testing.T) {
	s, v, c := fixture(t)
	c = apply(t, s, save(c, "fixture"))
	if len(c.Assignments) != 0 || c.DefaultID == "" {
		t.Fatal("first default")
	}
	x := save(c, "")
	x.ProfileID = c.DefaultID
	x.Draft.Model = "new"
	c = apply(t, s, x)
	if len(v.items) != 1 {
		t.Fatal("rotation")
	}
	x.ExpectedRevision = c.Revision
	x.Draft.Endpoint.BaseURL = "https://different.invalid"
	if _, e := s.Apply(x, guard); e == nil {
		t.Fatal("changed endpoint reused key")
	}
	c = apply(t, s, Change{Action: "assign", ExpectedRevision: c.Revision, SourceRevision: x.SourceRevision, Target: identity.Target, Mode: "profile", ProfileID: c.DefaultID})
	remove := Change{Action: "remove", ExpectedRevision: c.Revision, SourceRevision: x.SourceRevision, ProfileID: c.DefaultID}
	if _, e := s.Apply(remove, guard); e == nil {
		t.Fatal("removed pin")
	}
	absent := func(fn func([]Identity) error) error { return fn(nil) }
	target := identity.Target
	target.SnapshotID = ""
	c, e := s.Apply(Change{Action: "disableUnavailable", ExpectedRevision: c.Revision, Target: target, SourceRevision: SourceRevision(nil)}, absent)
	if e != nil {
		t.Fatal(e)
	}
	remove.ExpectedRevision = c.Revision
	remove.SourceRevision = SourceRevision(nil)
	c, e = s.Apply(remove, absent)
	if e != nil || Resolve(c, identity).Status != "disabled" {
		t.Fatal("lost restriction")
	}
}
