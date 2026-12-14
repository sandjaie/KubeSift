/*
Purpose: Keep credential ownership native.
Used by: The native AI configuration service.
Responsibilities: Bind every secret to one installation, profile and endpoint.
Important: Never include vault errors or references in public results.
*/
package ai

import "errors"

type Credential struct {
	Installation, ProfileID, Ref, Secret string
	Endpoint                             Endpoint
}
type Vault interface {
	Put(string, Credential) error
	Get(string) (Credential, error)
	Delete(string) error
}

var missing = errors.New("Key missing. Replace it in Settings.")
var vaultError = errors.New("Keychain unavailable. Unlock and retry or replace the key.")

func (s *Service) saved(revision, id string, ep Endpoint) (string, error) {
	var secret string
	err := s.locked(func(d *disk) error {
		i := d.Config.index(id)
		if d.Config.Revision != revision || i < 0 || d.Config.Profiles[i].Endpoint != ep {
			return stale
		}
		ref := d.Refs[id]
		item, e := s.vault.Get(ref)
		if e == missing {
			return missing
		}
		if e != nil || item.Ref != ref || item.ProfileID != id || item.Installation != d.Installation || item.Endpoint != ep || !validKey(item.Secret) {
			return vaultError
		}
		secret = item.Secret
		return nil
	})
	return secret, err
}
func (s *Service) cleanup(d *disk) {
	pending := d.Pending
	if len(pending) == 0 {
		return
	}
	d.Pending = nil
	for _, p := range pending {
		item, err := s.vault.Get(p.Ref)
		if errors.Is(err, missing) {
			continue
		}
		if err != nil || item.Installation != d.Installation || item.Ref != p.Ref || item.ProfileID != p.ProfileID || item.Endpoint != p.Endpoint {
			d.Pending = append(d.Pending, p)
			continue
		}
		if e := s.vault.Delete(p.Ref); e != nil && !errors.Is(e, missing) {
			d.Pending = append(d.Pending, p)
		}
	}
	if len(d.Pending) != len(pending) && s.write(d) != nil {
		d.Pending = pending
	}
}
