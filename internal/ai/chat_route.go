/*
Purpose: Pin a conversation to an explicit profile.
Used by: KubeSift Ask AI.
Responsibilities: Match exact snapshots and allow only identity-preserving refreshes.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import "errors"

type ChatTarget struct {
	General bool   `json:"general"`
	Cluster Target `json:"cluster"`
}
type binding struct {
	identity Identity
	endpoint Endpoint
	route    Resolution
}

var assignmentReview = errors.New("The cluster identity or assignment changed. Review the AI assignment in Manage cluster.")
var routeChanged = errors.New("Chat route unavailable or changed. Review Settings and start a new chat.")

func bindChat(c Config, ids []Identity, t ChatTarget) (binding, error) {
	var id Identity
	var r Resolution
	if t.General {
		if t.Cluster != (Target{}) {
			return binding{}, routeChanged
		}
		i := c.index(c.DefaultID)
		if i < 0 || c.DefaultID == "" {
			return binding{}, missingProfile
		}
		p := c.Profiles[i]
		r = Resolution{"configured", "general", p.ID, p.Revision, p.Endpoint.Provider, p.Model, p.Endpoint.BaseURL, c.Revision}
	} else {
		for _, v := range ids {
			if v.Target == t.Cluster {
				id = v
				break
			}
		}
		r = Resolve(c, id)
		if r.Status == "disabled" {
			return binding{}, disabled
		}
		if r.Status == "review" || r.Status == "invalidPin" {
			return binding{}, assignmentReview
		}
		if r.Status == "noDefault" {
			return binding{}, missingProfile
		}
		if r.Status != "configured" {
			return binding{}, routeChanged
		}
	}
	p := c.Profiles[c.index(r.ProfileID)]
	ep, e := canonical(p.Endpoint)
	if e != nil || ep != p.Endpoint || !modelOK(p.Model) {
		return binding{}, routeChanged
	}
	return binding{id, ep, r}, nil
}
func (b binding) target() ChatTarget {
	return ChatTarget{b.route.Origin == "general", b.identity.Target}
}
func (b binding) recheck(c Config, ids []Identity) (binding, error) {
	t := b.target()
	if !t.General {
		for _, v := range ids {
			if v.SourceID == t.Cluster.SourceID && v.Context == t.Cluster.Context {
				t.Cluster = v.Target
				break
			}
		}
	}
	fresh, e := bindChat(c, ids, t)
	b.identity.SnapshotID = t.Cluster.SnapshotID
	b.route.Revision = c.Revision
	if e != nil || b != fresh {
		return binding{}, routeChanged
	}
	return fresh, nil
}
