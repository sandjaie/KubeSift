/*
Purpose: Store a bounded private AI configuration.
Used by: The native AI configuration service.
Responsibilities: Lock and reload the current revision before each change.
Important: Only metadata and pending cleanup references go to disk.
*/
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/sandjaie/KubeSift/internal/model"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

const maxFile = 4 << 20

var storage = errors.New("AI configuration unavailable. Check the local configuration file and retry.")

type pending struct {
	ProfileID, Ref string
	Endpoint       Endpoint
}
type disk struct {
	Version      int
	Installation string
	Config       Config
	Refs         map[string]string
	Pending      []pending
}
type Service struct {
	chatIdle, chatTotal time.Duration
	readSlot            chan struct{}
	transport           http.RoundTripper
	timeout             time.Duration
	path                string
	vault               Vault
	rename              func(string, string) error
}

var opaque = regexp.MustCompile("^[a-f0-9]{32}$")

func (d *disk) valid() bool {
	c := d.Config
	if d.Version != 1 || !opaque.MatchString(d.Installation) || !opaque.MatchString(c.Revision) || c.Profiles == nil || c.Assignments == nil || len(c.Profiles) > 32 || d.Refs == nil || len(d.Refs) != len(c.Profiles) || len(c.Warnings) > 0 || len(d.Pending) > 128 {
		return false
	}
	if len(c.Profiles) == 0 && c.DefaultID != "" || len(c.Profiles) > 0 && c.index(c.DefaultID) < 0 {
		return false
	}
	seen := map[string]bool{}
	for i, p := range c.Profiles {
		ref := d.Refs[p.ID]
		norm, e := NormalizeProfile(p, c.Profiles[:i])
		if e != nil || norm != p || !opaque.MatchString(p.ID) || !opaque.MatchString(p.Revision) || c.index(p.ID) != i || !opaque.MatchString(ref) || seen[ref] {
			return false
		}
		seen[ref] = true
	}
	for _, a := range d.Pending {
		ep, e := canonical(a.Endpoint)
		if !opaque.MatchString(a.ProfileID) || !opaque.MatchString(a.Ref) || seen[a.Ref] || e != nil || ep != a.Endpoint {
			return false
		}
		seen[a.Ref] = true
	}
	keys := map[[2]string]bool{}
	for _, a := range c.Assignments {
		k := [2]string{a.SourceID, a.Context}
		if !a.valid(c) || keys[k] {
			return false
		}
		keys[k] = true
	}
	return true
}
func Open(path string, v Vault) (*Service, error) {
	if !filepath.IsAbs(path) || v == nil || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return nil, storage
	}
	s := &Service{readSlot: make(chan struct{}, 1), path: path, vault: v, rename: os.Rename}
	err := s.locked(func(d *disk) error { s.cleanup(d); return nil })
	if err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Service) locked(fn func(*disk) error) error {
	return s.lockedContext(context.Background(), fn)
}
func (s *Service) lockedContext(ctx context.Context, fn func(*disk) error) error {
	lock, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return storage
	}
	defer lock.Close()
	for {
		if ctx.Err() != nil {
			return networkError(ctx)
		}
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if err != syscall.EWOULDBLOCK {
			return storage
		}
		select {
		case <-ctx.Done():
			return networkError(ctx)
		case <-time.After(10 * time.Millisecond):
		}
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	marker, err := io.ReadAll(io.LimitReader(lock, 33))
	if err != nil {
		return storage
	}
	var d disk
	f, e := os.OpenFile(s.path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if os.IsNotExist(e) && len(marker) == 0 {
		d = disk{Version: 1, Installation: model.ID(), Config: Config{Revision: model.ID(), Profiles: []Profile{}, Assignments: []Assignment{}}, Refs: map[string]string{}}
		if s.write(&d) != nil {
			return storage
		}
	} else {
		if e != nil {
			return storage
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > maxFile {
			return storage
		}
		data, e := io.ReadAll(io.LimitReader(f, maxFile+1))
		if e != nil || len(data) > maxFile {
			return storage
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || !d.valid() {
			return storage
		}
	}
	if len(marker) == 0 {
		if _, err = lock.WriteString(d.Installation); err != nil || lock.Sync() != nil {
			return storage
		}
	} else if string(marker) != d.Installation {
		return storage
	}
	return fn(&d)
}
func (s *Service) write(d *disk) error {
	if !d.valid() {
		return storage
	}
	b, e := json.Marshal(d)
	if e != nil || len(b) > maxFile {
		return storage
	}
	dir := filepath.Dir(s.path)
	f, e := os.CreateTemp(dir, ".ai-*")
	if e != nil {
		return storage
	}
	defer os.Remove(f.Name())
	_, err := f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || s.rename(f.Name(), s.path) != nil {
		return storage
	}
	if folder, e := os.Open(dir); e == nil {
		folder.Sync()
		folder.Close()
	}
	return nil
}
func (d *disk) view() Config {
	c := d.Config
	if len(d.Pending) > 0 {
		c.Warnings = []string{"Keychain cleanup pending. Retry after unlocking Keychain."}
	}
	return c
}
func (s *Service) Snapshot() (Config, error) {
	return s.snapshot(context.Background())
}
func (s *Service) snapshot(ctx context.Context) (Config, error) {
	var c Config
	err := s.lockedContext(ctx, func(d *disk) error { c = d.view(); return nil })
	return c, err
}
