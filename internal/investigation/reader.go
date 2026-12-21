/*
Purpose: Resolve explicit investigation targets against current discovery.
Used by: KubeSift read-only investigations.
Responsibilities: Recheck advertised read operations, scope and object identity before collecting evidence.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"context"
	"errors"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/helmreader"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"strings"
	"time"
)

type Reader struct {
	k *kube.Service
	h *helmreader.Service
}

func NewReader(k *kube.Service, h *helmreader.Service) *Reader { return &Reader{k, h} }

var ErrStale = errors.New("Target changed. Select it again.")

func gap(err error) string {
	var e *model.Error
	if errors.As(err, &e) {
		switch e.Code {
		case "forbidden", "denied", "access_denied", "permission_denied":
			return "forbidden"
		case "stale_target", "resource_replaced", "list_changed", "catalog_expired", "stale":
			return "stale"
		case "not_found":
			return "missing"
		case "capacity":
			return "truncated"
		case "invalid", "unsupported":
			return "unsupported"
		}
	}
	if errors.Is(err, ErrStale) {
		return "stale"
	}
	return "unavailable"
}
func (b *Reader) catalog(ctx context.Context, c model.ConnectionRef, g, v string) (kube.APIResourceCatalog, error) {
	for i := 0; i < 2; i++ {
		if _, e := b.k.ReadAPIGroups(ctx, c, i > 0); e != nil {
			return kube.APIResourceCatalog{}, e
		}
		cat, e := b.k.ReadAPIResources(ctx, c, g, v, false)
		if gap(e) != "stale" || i == 1 {
			return cat, e
		}
	}
	return kube.APIResourceCatalog{}, ErrStale
}
func (b *Reader) resolve(ctx context.Context, r *Read) error {
	p := r.Target
	g, v, ok := strings.Cut(p.APIVersion, "/")
	if !ok {
		v, g = g, ""
	}
	cat, e := b.catalog(ctx, p.Connection, g, v)
	if e != nil {
		return e
	}
	var hit *kube.APIResourceDescriptor
	for _, d := range cat.Resources {
		if d.Kind == p.Kind && d.Namespaced == (p.Namespace != "") && (r.plural == "" || d.Resource == r.plural) {
			if hit != nil {
				return ErrStale
			}
			hit = &d
		}
	}
	if hit == nil || hit.InvestigationRoute() == "" {
		return ErrStale
	}
	if r.Action == "list" && !hit.List || r.Action != "list" && !hit.SupportsManifestRead() {
		return model.Fail("unsupported", "Read unavailable")
	}
	r.plural = hit.Resource
	r.descriptor = *hit
	return nil
}
func (b *Reader) identity(ctx context.Context, r *Read) error {
	d, p := r.descriptor, r.Target
	ref, e := b.k.ReadCurrentManifestIdentity(ctx, kube.ManifestAddress{Connection: p.Connection, Group: d.Group, Version: d.Version, Resource: d.Resource, Kind: p.Kind, Namespace: p.Namespace, Name: p.Name})
	if e != nil {
		return e
	}
	if ref.UID == "" || p.UID != "" && p != ref {
		return ErrStale
	}
	r.Target = ref
	return nil
}
func (b *Reader) ValidateSelection(ctx context.Context, s Scope) error {
	if e := s.Validate(); e != nil {
		return e
	}
	if s.ProjectUID != "" {
		if _, e := b.k.ReadProject(ctx, s.Connection, s.Namespace, s.ProjectUID); e != nil {
			return ErrStale
		}
	}
	if s.Selection == nil {
		return nil
	}
	r := Read{Target: *s.Selection, plural: s.SelectionPlural}
	if e := b.resolve(ctx, &r); e != nil {
		return e
	}
	return b.identity(ctx, &r)
}
func (b *Reader) Read(ctx context.Context, a *Run, r Read) (Snapshot, error) {
	if e := ctx.Err(); e != nil {
		return Snapshot{}, e
	}
	a.sequence++
	s := Snapshot{Target: r.label(), Result: Result{Kind: r.Target.Kind, ID: fmt.Sprintf("E%d", a.sequence), Source: r.Action, At: time.Now().UTC().Truncate(time.Second), Items: []item{}}}
	var e error
	if r.Action == "discover" {
		s.Target = strings.TrimSpace(r.Group + " " + r.Version)
		e = b.discover(ctx, a, r, &s)
	} else if r.Target.Connection != a.Scope.Connection {
		return Snapshot{}, ErrInvalid
	} else if r.Section == "helm" {
		b.helm(r, &s)
	} else if e = b.resolve(ctx, &r); e == nil {
		switch r.Action {
		case "logs", "metrics":
			e = b.observe(ctx, a, r, &s)
		case "list":
			e = b.inventory(ctx, a, r, &s)
		case "inspect":
			e = b.inspect(ctx, a, r, &s)
		default:
			s.Result.Gap = "unsupported"
		}
	}
	if ctx.Err() != nil {
		return Snapshot{}, ctx.Err()
	}
	if e != nil {
		if errors.Is(e, ErrStale) || a.Scope.Selection != nil && r.Target == *a.Scope.Selection && (gap(e) == "stale" || gap(e) == "missing") {
			return Snapshot{}, ErrStale
		}
		s.Result.Gap = gap(e)
		s.Result.Items = nil
	}
	if s.Result.Gap != "" {
		s.Result.Partial = true
	}
	for {
		if _, err := Project(s); err == nil {
			break
		}
		if len(s.Result.Items) == 0 {
			return Snapshot{}, ErrInvalid
		}
		s.Result.Items = s.Result.Items[:len(s.Result.Items)-1]
		s.Result.Partial = true
		s.Result.Gap = "truncated"
	}
	return s, nil
}
func (b *Reader) discover(ctx context.Context, a *Run, r Read, s *Snapshot) error {
	c := a.Scope.Connection
	if r.Version == "" {
		cat, e := b.k.ReadAPIGroups(ctx, c, false)
		if e != nil {
			return e
		}
		s.Result.At = cat.FetchedAt
		s.Result.Partial = cat.CoreProblem != nil || cat.APIsProblem != nil
		for _, g := range cat.Groups {
			if !s.add(item{"group": g.Group, "versions": g.Versions, "preferred": g.Preferred}) {
				break
			}
		}
		return nil
	}
	cat, e := b.catalog(ctx, c, r.Group, r.Version)
	if e != nil {
		return e
	}
	s.Result.At = cat.FetchedAt
	for _, d := range cat.Resources {
		if d.InvestigationRoute() == "" || !d.List && !d.SupportsManifestRead() {
			continue
		}
		key := model.ID()
		if !s.add(item{"resource": key, "kind": d.Kind, "plural": d.Resource, "namespaced": d.Namespaced, "list": d.List, "get": d.SupportsManifestRead()}) {
			break
		}
		a.resources[key] = d
	}
	return nil
}
