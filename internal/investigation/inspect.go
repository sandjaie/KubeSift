/*
Purpose: Capture exact object overviews, event codes and declared references.
Used by: KubeSift read-only investigations.
Responsibilities: Keep custom fields, messages, labels and container names out of provider data.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"context"
	"encoding/json"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	core "k8s.io/api/core/v1"
	"strings"
	"time"
)

func (b *Reader) inspect(ctx context.Context, a *Run, r Read, s *Snapshot) error {
	if r.Target.UID == "" || r.Section == "events" || r.descriptor.InvestigationRoute() == "limited" {
		if e := b.identity(ctx, &r); e != nil {
			return e
		}
	}
	p, d := r.Target, r.descriptor
	if r.Section == "events" {
		page, e := b.k.ReadResourceEvents(ctx, kube.EventRequest{Resource: p})
		if e != nil {
			return e
		}
		for _, v := range page.Items {
			if !s.AddEvent(v) {
				break
			}
		}
		if page.Page.NextCursor != "" {
			s.Result.Partial = true
			s.Result.Gap = "truncated"
		}
		return nil
	}
	if r.Section == "helm" {
		s.Result.Gap = "unsupported"
		return nil
	}
	var raw string
	var details bool
	switch d.InvestigationRoute() {
	case "dedicated":
		x, e := b.k.ReadResource(ctx, kube.DetailRequest{Resource: p})
		if e != nil {
			return e
		}
		if x.Resource != p {
			return ErrStale
		}
		raw = x.ObjectJSON
		details = p.Kind != "Secret"
	case "generic":
		x, e := b.k.ReadGenericDetail(ctx, kube.GenericDetailRequest{Connection: p.Connection, Handle: d.Handle, Namespace: p.Namespace, Name: p.Name, UID: p.UID})
		if e != nil {
			return e
		}
		raw = x.ObjectJSON
	case "workflow":
		page, e := b.k.ReadWorkflow(ctx, workflow(a, p, ""))
		if e != nil {
			return e
		}
		if len(page.Items) != 1 || page.Items[0].Resource != p {
			return ErrStale
		}
		return a.projectWorkflow(s, page.Items[0], r.plural)
	case "project":
		x, e := b.k.ReadProject(ctx, p.Connection, p.Name, p.UID)
		if e != nil {
			return e
		}
		i := item{}
		i.status("phase", x.Phase)
		s.add(i)
	case "limited":
	default:
		return ErrInvalid
	}
	var x overview
	if raw != "" {
		if details {
			if e := json.Unmarshal([]byte(raw), &x); e != nil {
				return ErrInvalid
			}
		} else {
			var meta struct {
				Metadata struct{ CreationTimestamp *time.Time }
			}
			if json.Unmarshal([]byte(raw), &meta) == nil {
				x.Metadata.CreationTimestamp = meta.Metadata.CreationTimestamp
			}
		}
	}
	i, e := a.entry(p, r.plural, x.Metadata.CreationTimestamp, nil)
	if e != nil {
		return e
	}
	i["kind"] = p.Kind
	if details {
		i.status("phase", x.Status.Phase)
		i.status("reason", x.Status.Reason)
		i.count("desired", x.Spec.Replicas)
		i.count("updated", x.Status.UpdatedReplicas)
		if p.Kind == "Pod" && x.Status.StartTime != nil {
			i["podStarted"] = x.Status.StartTime
		}
		i.count("replicas", x.Status.Replicas)
		i.count("ready", x.Status.ReadyReplicas)
		i.count("available", x.Status.AvailableReplicas)
		i.count("failed", x.Status.Failed)
		i.count("succeeded", x.Status.Succeeded)
	} else if r.Section == "relationships" {
		s.Result.Partial = true
		s.Result.Gap = "unsupported"
	}
	s.add(i)
	if details {
		if err := a.serviceStatus(s, p, raw); err != nil {
			return err
		}
	} else if d.Group == "monitoring.coreos.com" && (p.Kind == "ServiceMonitor" || p.Kind == "PodMonitor") {
		s.Result.Gap = "scrape status unverified"
	}
	for _, v := range x.Status.Conditions {
		j := item{}
		if v.LastUpdateTime != nil {
			j["lastUpdate"] = v.LastUpdateTime
		}
		if v.LastTransitionTime != nil {
			j["lastTransition"] = v.LastTransitionTime
		}
		j.status("condition", v.Type)
		j.status("status", v.Status)
		j.status("reason", v.Reason)
		if j["condition"] != nil && !s.add(j) {
			return nil
		}
	}
	for index, o := range x.Metadata.OwnerReferences {
		if index >= 8 {
			s.Result.Partial = true
			break
		}
		if !kindRE.MatchString(o.Kind) || !objectNameOK(o.APIVersion, o.Kind, o.Name) || o.UID == "" || len(o.UID) > 256 || len(o.Kind) > 128 || len(o.APIVersion) > 253 {
			continue
		}
		// A namespaced dependent can have a cluster-scoped owner.
		group, version, grouped := strings.Cut(o.APIVersion, "/")
		if !grouped {
			group, version = "", group
		}
		if grouped && !nameOK(group) || !nameOK(version) {
			s.Result.Partial = true
			continue
		}
		cat, err := b.catalog(ctx, p.Connection, group, version)
		var owner *kube.APIResourceDescriptor
		for _, entry := range cat.Resources {
			if entry.Kind == o.Kind {
				if owner != nil {
					owner = nil
					break
				}
				owner = &entry
			}
		}
		if err != nil || owner == nil || owner.InvestigationRoute() == "" || !owner.SupportsManifestRead() || owner.Namespaced && p.Namespace == "" {
			s.Result.Partial = true
			continue
		}
		q := kube.ResourceRef{Connection: p.Connection, APIVersion: o.APIVersion, Kind: o.Kind, Name: o.Name, UID: o.UID}
		if owner.Namespaced {
			q.Namespace = p.Namespace
		}
		j := item{"ownerKind": o.Kind, "ref": a.resource(q, owner.Resource)}
		if a.Scope.covers(q) {
			j["name"] = q.Name
		}
		if !s.add(j) {
			return nil
		}
	}
	if p.Kind != "Pod" || !details {
		return nil
	}
	if nameOK(x.Spec.NodeName) {
		q := kube.ResourceRef{Connection: p.Connection, Kind: "Node", APIVersion: "v1", Name: x.Spec.NodeName}
		j := item{"kind": "Node", "ref": a.resource(q, "nodes")}
		if a.Scope.covers(q) {
			j["name"] = q.Name
		}
		s.add(j)
	}
	statuses := append(x.Status.ContainerStatuses, x.Status.InitContainerStatuses...)
	for _, v := range append(x.Spec.Containers, x.Spec.InitContainers...) {
		if !nameOK(v.Name) {
			continue
		}
		c := container{p, v.Name}
		key := "selected-container"
		if a.containers[key] != c {
			key = model.ID()
			a.containers[key] = c
		}
		j := item{"container": key}
		switch v.ImagePullPolicy {
		case core.PullAlways, core.PullNever, core.PullIfNotPresent:
			j["imagePullPolicy"] = v.ImagePullPolicy
		}
		j.resources("request.", v.Resources.Requests)
		j.resources("limit.", v.Resources.Limits)
		for _, z := range statuses {
			if z.Name == v.Name {
				j["ready"] = z.Ready
				if z.State.Running.StartedAt != nil {
					j["started"] = z.State.Running.StartedAt
				}
				if z.LastState.Terminated.FinishedAt != nil {
					j["lastFinished"] = z.LastState.Terminated.FinishedAt
				}
				j.count("restarts", z.RestartCount)
				j.status("waiting", z.State.Waiting.Reason)
				j.status("terminated", z.State.Terminated.Reason)
				j.status("lastTermination", z.LastState.Terminated.Reason)
				break
			}
		}
		if !s.add(j) {
			break
		}
	}
	return nil
}

type containerStatus struct {
	Name             string
	Ready            bool
	RestartCount     *int32
	State, LastState struct {
		Running             struct{ StartedAt *time.Time }
		Waiting, Terminated struct {
			Reason     string
			FinishedAt *time.Time
		}
	}
}
type overview struct {
	Metadata struct {
		CreationTimestamp *time.Time
		OwnerReferences   []struct{ APIVersion, Kind, Name, UID string }
	}
	Spec struct {
		Replicas                   *int32
		NodeName                   string
		Containers, InitContainers []struct {
			Name            string
			ImagePullPolicy core.PullPolicy
			Resources       core.ResourceRequirements
		}
	}
	Status struct {
		Phase, Reason                                                 string
		StartTime                                                     *time.Time
		UpdatedReplicas                                               *int32
		Replicas, ReadyReplicas, AvailableReplicas, Failed, Succeeded *int32
		Conditions                                                    []struct {
			Type, Status, Reason               string
			LastUpdateTime, LastTransitionTime *time.Time
		}
		ContainerStatuses, InitContainerStatuses []containerStatus
	}
}
