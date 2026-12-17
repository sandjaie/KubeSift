/*
Purpose: Keep credential ownership native.
Used by: The native AI configuration service.
Responsibilities: Bind every secret to one installation, profile and endpoint.
Important: Never include vault errors or references in public results.
*/
package ai

import (
	"context"
	"errors"
)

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
var vaultError = errors.New("Keychain unavailable. Check access in Keychain Access and retry.")
var noDefaultKeychain = errors.New("Keychain unavailable. The key was not saved. Check the default keychain in Keychain Access, then try Save again.")
var lockedKeychain = errors.New("Keychain unavailable. The key was not saved. Unlock your login keychain in Keychain Access, then try Save again.")
var cancelledSave = errors.New("Keychain unavailable. Save cancelled. Your previous settings are unchanged.")

func (s *Service) saved(ctx context.Context, revision, id string, ep Endpoint) (string, error) {
	return s.savedCredential(ctx, revision, "", id, ep)
}

// Discovery reviews the whole configuration. A chat pins its individual profile.
func (s *Service) savedCredential(ctx context.Context, revision, profileRevision, id string, ep Endpoint) (string, error) {
	var ref, installation string
	validate := func(d *disk) error {
		i := d.Config.index(id)
		if i < 0 || d.Config.Profiles[i].Endpoint != ep {
			return stale
		}
		if profileRevision != "" {
			if d.Config.Profiles[i].Revision != profileRevision {
				return stale
			}
		} else if d.Config.Revision != revision {
			return stale
		}
		if ref != "" && (ref != d.Refs[id] || installation != d.Installation) {
			return stale
		}
		ref = d.Refs[id]
		installation = d.Installation
		return nil
	}
	if err := s.lockedContext(ctx, validate); err != nil {
		return "", err
	}
	item, e := s.readCredential(ctx, ref)
	if ctx.Err() != nil {
		return "", networkError(ctx)
	}
	if e == missing {
		return "", missing
	}
	if e != nil || item.Ref != ref || item.ProfileID != id || item.Installation != installation || item.Endpoint != ep || !validKey(item.Secret) {
		return "", vaultError
	}
	if err := s.lockedContext(ctx, validate); err != nil {
		return "", err
	}
	return item.Secret, nil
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

// Keychain can wait for system UI. Let discovery stop waiting without
// accumulating more native reads behind an outstanding prompt.
func (s *Service) readCredential(ctx context.Context, ref string) (Credential, error) {
	select {
	case s.readSlot <- struct{}{}:
	case <-ctx.Done():
		return Credential{}, networkError(ctx)
	}
	type result struct {
		item Credential
		err  error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-s.readSlot }()
		if ctx.Err() != nil {
			return
		}
		item, e := s.vault.Get(ref)
		done <- result{item, e}
	}()
	select {
	case got := <-done:
		return got.item, got.err
	case <-ctx.Done():
		return Credential{}, networkError(ctx)
	}
}
