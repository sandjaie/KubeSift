/*
Purpose: Pin an investigation and constrain every read to its reviewed scope.
Used by: KubeSift read-only investigations.
Responsibilities: Resolve opaque handles before requesting permission for one additional operation.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"errors"
	"fmt"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"strings"
	"time"
)

type Scope struct {
	Connection      model.ConnectionRef `json:"connection"`
	Namespace       string              `json:"namespace"`
	ProjectUID      string              `json:"projectUID"`
	SelectionPlural string              `json:"selectionPlural"`
	ClusterWide     bool                `json:"clusterWide"`
	Selection       *kube.ResourceRef   `json:"selection"`
}

func (s Scope) Validate() error {
	if s.Connection.ID == "" || s.Connection.Generation == 0 || s.Namespace != "" && (!nameOK(s.Namespace) || s.ClusterWide) || s.ProjectUID != "" && s.Namespace == "" {
		return ErrInvalid
	}
	p := s.Selection
	if p == nil {
		if s.SelectionPlural != "" || s.Namespace == "" && !s.ClusterWide {
			return ErrInvalid
		}
		return nil
	}
	if p.Connection != s.Connection || p.UID == "" || len(p.UID) > 256 || !objectNameOK(p.APIVersion, p.Kind, p.Name) || len(p.Kind) > 128 || !kindRE.MatchString(p.Kind) || p.Namespace != s.Namespace && !s.ClusterWide || p.Namespace != "" && !nameOK(p.Namespace) {
		return ErrInvalid
	}
	parts := strings.Split(p.APIVersion, "/")
	if len(parts) > 2 || !nameOK(parts[0]) || len(parts) == 2 && !nameOK(parts[1]) || s.SelectionPlural != "" && !nameOK(s.SelectionPlural) {
		return ErrInvalid
	}
	return nil
}

type Decision struct {
	ID            string `json:"id"`
	Operation     string `json:"operation"`
	Target        string `json:"target"`
	Reason        string `json:"reason"`
	NeedsApproval bool   `json:"needsApproval"`
	Read          Read   `json:"-"`
}
type object struct {
	ref    kube.ResourceRef
	plural string
}
type container struct {
	pod  kube.ResourceRef
	name string
}
type Run struct {
	observedPods     map[[2]string]string
	inspectedService kube.ResourceRef
	serviceSelector  map[string]string
	HistoryRevision  string
	HistoryWindow    string
	HistoryEnd       time.Time
	Scope            Scope
	expires          time.Time
	objects          map[string]object
	resources        map[string]kube.APIResourceDescriptor
	containers       map[string]container
	pages            map[string]continuation
	sequence         int
	pending          *Decision
	denied           map[string]bool
}

var ErrDeclined = errors.New("Read declined.")

func NewRun(s Scope) *Run {
	return NewRunUntil(s, time.Now().Add(2*time.Minute), "")
}
func NewRunUntil(s Scope, deadline time.Time, selectedContainer string) *Run {
	run := &Run{pages: map[string]continuation{}, Scope: s, expires: deadline, objects: map[string]object{}, resources: map[string]kube.APIResourceDescriptor{}, containers: map[string]container{}, denied: map[string]bool{}}
	if s.Selection != nil {
		p := *s.Selection
		run.Scope.Selection = &p
		run.observePod(p)
		run.objects["selected"] = object{p, s.SelectionPlural}
		if selectedContainer != "" && p.Kind == "Pod" && p.APIVersion == "v1" {
			run.containers["selected-container"] = container{p, selectedContainer}
		}
	}
	return run
}

// Only selected and directly read Pods establish identity. Owner references
// can be stale. A conflicting later entry stops the run with ErrStale.
func (a *Run) observePod(p kube.ResourceRef) {
	if p.APIVersion == "v1" && p.Kind == "Pod" && p.UID != "" && a.Scope.covers(p) {
		if a.observedPods == nil {
			a.observedPods = make(map[[2]string]string)
		}
		a.observedPods[[2]string{p.Namespace, p.Name}] = p.UID
	}
}
func (a *Run) resource(p kube.ResourceRef, plural string) string {
	// Keep aliases stable within this run, including the selected object.
	if p.UID != "" {
		for id, old := range a.objects {
			if old.ref == p && (old.plural == plural || id == "selected" && old.plural == "") {
				return id
			}
		}
	}
	token := model.ID()
	a.objects[token] = object{p, plural}
	return token
}
func (s Scope) covers(p kube.ResourceRef) bool {
	return p.Connection == s.Connection && (s.ClusterWide || s.Namespace != "" && p.Namespace == s.Namespace || s.Selection != nil && *s.Selection == p)
}
func (r Read) label() string {
	p := r.Target
	suffix := ""
	switch r.Action {
	case "list":
		suffix = fmt.Sprintf("prefix %q · page %s · up to 50", r.NamePrefix, r.Page)
	case "logs":
		suffix = fmt.Sprintf("%s · previous %t · %d lines", r.containerName, r.Previous, r.Lines)
	case "metrics":
		suffix = r.Preset + " " + r.containerName
	case "inspect":
		suffix = r.Section
	}
	return strings.TrimSpace(fmt.Sprintf("%s %s %s %s/%s %s", p.APIVersion, p.Kind, r.plural, p.Namespace, p.Name, suffix))
}
func (a *Run) Check(r Read) (Decision, error) {
	var d Decision
	if a.Scope.Validate() != nil || !time.Now().Before(a.expires) || a.pending != nil {
		return d, ErrInvalid
	}
	switch r.Action {
	case "discover":
		return Decision{Operation: "discover", Read: r}, nil
	case "list", "inspect", "logs", "metrics":
	default:
		return d, ErrInvalid
	}
	if r.Ref != "" {
		o, ok := a.objects[r.Ref]
		if c, found := a.containers[r.Ref]; found && r.Action == "metrics" && r.Preset != "current" {
			o = object{c.pod, "pods"}
			r.containerName = c.name
			ok = true
		}
		if !ok || o.ref.Connection != a.Scope.Connection {
			return d, ErrInvalid
		}
		r.Target, r.plural = o.ref, o.plural
	} else {
		desc, ok := a.resources[r.Resource]
		if !ok || r.Action == "list" && !desc.List || r.Action == "inspect" && !desc.Get {
			return d, ErrInvalid
		}
		if desc.Namespaced {
			if r.Namespace == "" {
				r.Namespace = a.Scope.Namespace
			}
			if r.Namespace == "" {
				return d, ErrInvalid
			}
		} else if r.Namespace != "" {
			return d, ErrInvalid
		}
		r.descriptor, r.plural = desc, desc.Resource
		api := desc.Version
		if desc.Group != "" {
			api = desc.Group + "/" + api
		}
		if r.Name != "" && !objectNameOK(api, desc.Kind, r.Name) {
			return d, ErrInvalid
		}
		r.Target = kube.ResourceRef{Connection: a.Scope.Connection, Namespace: r.Namespace, Name: r.Name, Kind: desc.Kind, APIVersion: api}
		if p := a.Scope.Selection; p != nil && p.Name == r.Name && p.Namespace == r.Namespace && p.Kind == desc.Kind && p.APIVersion == api {
			r.Target = *p
		}
	}
	if r.Action == "logs" {
		c, ok := a.containers[r.Container]
		if !ok || r.Target.Kind != "Pod" || c.pod != r.Target {
			return d, ErrInvalid
		}
		r.containerName = c.name
	}
	if r.Page != "" && a.pages[r.Page].key != r.query() {
		return d, ErrInvalid
	}
	d = Decision{Operation: r.Action, Target: r.label(), Read: r}
	if !a.Scope.covers(r.Target) {
		if a.denied[d.Operation+d.Target] {
			return Decision{}, ErrDeclined
		}
		d.NeedsApproval = true
		d.ID = model.ID()
		d.Reason = "Outside the reviewed namespace or selected object. Allow only this read?"
		a.pending = &d
	}
	return d, nil
}
func (a *Run) Decide(id string, allow bool) (Read, error) {
	d := a.pending
	if d == nil || d.ID != id || !time.Now().Before(a.expires) {
		return Read{}, ErrInvalid
	}
	a.pending = nil
	if !allow {
		a.denied[d.Operation+d.Target] = true
		return Read{}, ErrDeclined
	}
	return d.Read, nil
}

// ActionPlural returns the discovered collection bound to a validated object.
func (a *Run) ActionPlural(ref string) string { return a.objects[ref].plural }

// ActionRef resolves only identities in the original scope. Temporary read
// permissions never extend the set of objects eligible for review.
func (a *Run) ActionRef(ref string) (kube.ResourceRef, error) {
	o, ok := a.objects[ref]
	if !ok || a.pending != nil || !time.Now().Before(a.expires) || a.Scope.Validate() != nil || !a.Scope.covers(o.ref) {
		return kube.ResourceRef{}, ErrInvalid
	}
	s := a.Scope
	s.Selection, s.SelectionPlural = &o.ref, o.plural
	if s.Validate() != nil {
		return kube.ResourceRef{}, ErrInvalid
	}
	return o.ref, nil
}

// ClearComparisons requires new observations after a change review. Keep
// pinned identities, scope decisions and the stale-object checks intact.
func (a *Run) ClearComparisons() {
	a.inspectedService = kube.ResourceRef{}
	a.serviceSelector = nil
	clear(a.observedPods)
}
