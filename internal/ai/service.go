/*
Purpose: Apply revision-checked provider changes.
Used by: The native AI configuration service.
Responsibilities: Stage fresh keys and commit against captured source identities.
Important: Never wait on Keychain under source locks.
*/
package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/sandjaie/KubeSift/internal/model"
	"slices"
	"strings"
)

type Draft struct {
	Name     *string  `json:"name"`
	Endpoint Endpoint `json:"endpoint"`
	Model    string   `json:"model"`
	Key      string   `json:"key"`
}
type Change struct {
	ModelOverride    string `json:"modelOverride,omitempty"`
	ExpectedRevision string `json:"expectedRevision"`
	SourceRevision   string `json:"sourceRevision"`
	Action           string `json:"action"`
	ProfileID        string `json:"profileID"`
	Draft            *Draft `json:"draft"`
	Target           Target `json:"target"`
	Mode             string `json:"mode"`
}

type IdentityGuard func(func([]Identity) error) error

func SourceRevision(ids []Identity) string {
	pairs := map[string]string{}
	for _, id := range ids {
		pairs[id.SourceID] = id.SnapshotID
	}
	b, _ := json.Marshal(pairs)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (s *Service) Apply(x Change, guard IdentityGuard) (Config, error) {
	var result Config
	err := s.locked(func(d *disk) error {
		if d.Config.Revision != x.ExpectedRevision {
			return stale
		}
		if guard == nil || x.SourceRevision == "" || (x.Action == "save") != (x.Draft != nil) {
			return invalid
		}
		assignment := x.Action == "assign" || x.Action == "disableUnavailable"
		if x.Action != "assign" && x.ModelOverride != "" {
			return invalid
		}
		if !assignment && (x.Target != (Target{}) || x.Mode != "") {
			return invalid
		}
		// Reject credential echoes before staging a key or touching the cleanup journal.
		if draft := x.Draft; draft != nil && draft.Key != "" {
			ep, err := canonical(draft.Endpoint)
			key := draft.Key
			if err != nil || !validKey(key) || strings.Contains(draft.Endpoint.BaseURL, key) || strings.Contains(ep.BaseURL, key) ||
				strings.Contains(draft.Model, key) || draft.Name != nil && strings.Contains(*draft.Name, key) {
				return invalid
			}
		}
		s.cleanup(d)
		next := *d
		next.Refs = map[string]string{}
		for k, v := range d.Refs {
			next.Refs[k] = v
		}
		next.Config.Profiles = slices.Clone(d.Config.Profiles)
		next.Config.Assignments = slices.Clone(d.Config.Assignments)
		next.Pending = slices.Clone(d.Pending)
		c := &next.Config
		i := c.index(x.ProfileID)
		if x.ProfileID != "" && i < 0 {
			return invalid
		}
		switch x.Action {
		case "save":
			p := Profile{ID: x.ProfileID, Revision: model.ID(), Endpoint: x.Draft.Endpoint, Model: x.Draft.Model}
			if x.Draft.Name != nil {
				p.Name = *x.Draft.Name
				if strings.TrimSpace(p.Name) == "" {
					return invalid
				}
			} else if i >= 0 {
				p.Name = c.Profiles[i].Name
			}
			p, e := NormalizeProfile(p, c.Profiles)
			if e != nil {
				return e
			}
			if i < 0 {
				p.ID = model.ID()
			}
			if x.Draft.Key == "" {
				if i < 0 || c.Profiles[i].Endpoint != p.Endpoint {
					return errors.New("Enter a new API key for this destination.")
				}
			} else {
				if strings.Contains(p.Name, x.Draft.Key) || len(d.Pending) >= 128 {
					return invalid
				}
				ref := model.ID()
				if i >= 0 {
					next.retire(i)
				}
				next.Refs[p.ID] = ref
				d.Pending = append(d.Pending, pending{p.ID, ref, p.Endpoint})
				if e = s.write(d); e != nil {
					return e
				}
				if e = s.vault.Put(ref, Credential{d.Installation, p.ID, ref, x.Draft.Key, p.Endpoint}); e != nil {
					// A rejected preflight or cancelled add created no item. Avoid another
					// Keychain lookup while unwinding the uncommitted metadata.
					if e == noDefaultKeychain || e == lockedKeychain || e == cancelledSave {
						d.Pending = d.Pending[:len(d.Pending)-1]
						if err := s.write(d); err != nil {
							return err
						}
						return e
					}
					s.cleanup(d)
					return vaultError
				}
			}
			if i < 0 {
				if len(c.Profiles) == 0 {
					c.DefaultID = p.ID
				}
				c.Profiles = append(c.Profiles, p)
			} else {
				c.Profiles[i] = p
			}
		case "makeDefault":
			if i < 0 {
				return invalid
			}
			c.DefaultID = x.ProfileID
		case "remove":
			if i < 0 {
				return invalid
			}
			for _, a := range c.Assignments {
				if a.ProfileID == x.ProfileID {
					return errors.New("Reassign or disable pinned contexts first.")
				}
			}
			if c.DefaultID == x.ProfileID {
				if len(c.Profiles) > 1 {
					return errors.New("Make another profile the default first.")
				}
				c.DefaultID = ""
			}
			next.retire(i)
			c.Profiles = slices.Delete(c.Profiles, i, i+1)
		case "assign", "disableUnavailable":
		default:
			return invalid
		}
		c.Revision = model.ID()
		committed := false
		err := guard(func(ids []Identity) error {
			if SourceRevision(ids) != x.SourceRevision {
				return stale
			}
			if assignment {
				if e := c.assign(x, ids); e != nil {
					return e
				}
			}
			if e := s.write(&next); e != nil {
				return e
			}
			committed = true
			return nil
		})
		if !committed {
			s.cleanup(d)
			if err == nil {
				return stale
			}
			return err
		}
		s.cleanup(&next)
		result = next.view()
		return nil
	})
	return result, err
}
func (d *disk) retire(i int) {
	p := d.Config.Profiles[i]
	d.Pending = append(d.Pending, pending{p.ID, d.Refs[p.ID], p.Endpoint})
	delete(d.Refs, p.ID)
}
func (c *Config) assign(x Change, ids []Identity) error {
	t := x.Target
	if t.SourceID == "" || t.Context == "" {
		return invalid
	}
	var current Identity
	for _, id := range ids {
		if id.Context == t.Context && id.SourceID == t.SourceID {
			current = id
			break
		}
	}
	i := slices.IndexFunc(c.Assignments, func(a Assignment) bool { return a.SourceID == t.SourceID && a.Context == t.Context })
	if x.Action == "disableUnavailable" {
		if current.Fingerprint != "" || t.SnapshotID != "" || i < 0 || x.ProfileID != "" || x.Mode != "" || c.Assignments[i].Mode != "profile" {
			return invalid
		}
		c.Assignments[i].Mode = "disabled"
		c.Assignments[i].ProfileID = ""
		c.Assignments[i].ModelOverride = ""
		return nil
	}
	if current.Target != t || t.SnapshotID == "" {
		return stale
	}
	a := Assignment{SourceID: t.SourceID, Context: t.Context, Fingerprint: current.Fingerprint, Mode: x.Mode, ProfileID: x.ProfileID, ModelOverride: x.ModelOverride}
	if !a.valid(*c) {
		return invalid
	}
	if i < 0 {
		c.Assignments = append(c.Assignments, a)
	} else {
		c.Assignments[i] = a
	}
	return nil
}
