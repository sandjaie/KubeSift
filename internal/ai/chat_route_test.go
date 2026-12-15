/*
Purpose: Verify target pinning.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Cover changed and duplicate identities.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import "testing"

func TestChatRoute(t *testing.T) {
	p := profile("Pin")
	p.ID = "p"
	p.Revision = "r"
	d := profile("Default")
	d.ID = "d"
	c := Config{DefaultID: "d", Profiles: []Profile{p, d}, Assignments: []Assignment{{"", "a", "same", "fp", "disabled", ""}, {"", "b", "same", "fp", "profile", "p"}}}
	other := identity
	other.SourceID = "b"
	ids := []Identity{identity, other}
	for _, x := range []ChatTarget{{}, {Cluster: identity.Target}, {General: true, Cluster: other.Target}, {Cluster: Target{"absent", "snap", "same"}}} {
		if _, e := bindChat(c, ids, x); e == nil {
			t.Fatal("invalid route")
		}
	}
	b, e := bindChat(c, ids, ChatTarget{Cluster: other.Target})
	if e != nil || b.route.ProfileID != "p" {
		t.Fatal("wrong binding")
	}
	g, e := bindChat(c, ids, ChatTarget{General: true})
	if e != nil || g.route.ProfileID != "d" {
		t.Fatal("default")
	}
	c.DefaultID = "p"
	ids[1].SnapshotID = "new"
	c.Revision = "unrelated"
	if _, e = g.recheck(c, ids); e == nil {
		t.Fatal("changed default")
	}
	if fresh, e := b.recheck(c, ids); e != nil || fresh.identity.SnapshotID != "new" {
		t.Fatal("refresh")
	}
	if _, e = b.recheck(c, nil); e == nil {
		t.Fatal("missing source")
	}
	ids[1].Fingerprint = "new"
	if _, e = b.recheck(c, ids); e == nil {
		t.Fatal("changed source")
	}
	ids[1] = other
	c.Profiles[0].Revision = "changed"
	if _, e = b.recheck(c, ids); e == nil {
		t.Fatal("rotated")
	}
	c.Assignments[1].ProfileID = "missing"
	if _, e = bindChat(c, ids, ChatTarget{Cluster: other.Target}); e == nil {
		t.Fatal("invalid pin")
	}
	c.DefaultID = ""
	if _, e = bindChat(c, ids, ChatTarget{General: true}); e == nil {
		t.Fatal("missing default")
	}
}
