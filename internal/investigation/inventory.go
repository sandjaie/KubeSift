/*
Purpose: Route inventory requests through their existing family readers.
Used by: KubeSift read-only investigations.
Responsibilities: Keep overflow and upstream pagination private to a single approved query.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"context"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"strings"
	"time"
)

type continuation struct {
	key, cursor string
	rows        []item
	at          time.Time
}

func (r Read) query() string {
	return strings.Join([]string{r.Resource, r.Namespace, r.NamePrefix}, "/")
}
func (b *Reader) inventory(ctx context.Context, a *Run, r Read, s *Snapshot) error {
	c := continuation{key: r.query()}
	if r.Page != "" {
		c = a.pages[r.Page]
		if c.key != r.query() {
			return ErrInvalid
		}
		delete(a.pages, r.Page)
	}
	if len(c.rows) == 0 {
		if e := b.fetch(ctx, a, r, &c); e != nil {
			return e
		}
		c.at = time.Now().UTC()
	}
	s.Result.At = c.at
	// Reserve the continuation before measuring whole items.
	s.Result.Next = model.ID()
	s.Result.Partial = true
	for len(c.rows) > 0 && len(s.Result.Items) < 50 {
		s.Result.Items = append(s.Result.Items, c.rows[0])
		if _, e := Project(*s); e != nil {
			s.Result.Items = s.Result.Items[:len(s.Result.Items)-1]
			break
		}
		c.rows[0] = nil
		c.rows = c.rows[1:]
	}
	if len(c.rows) > 0 || c.cursor != "" {
		a.pages[s.Result.Next] = c
	} else {
		s.Result.Next = ""
		s.Result.Partial = false
	}
	return nil
}
func (b *Reader) fetch(ctx context.Context, a *Run, r Read, c *continuation) error {
	p, d := r.Target, r.descriptor
	var err error
	add := func(ref kube.ResourceRef, at *time.Time, i item) {
		if err != nil || !strings.HasPrefix(ref.Name, r.NamePrefix) {
			return
		}
		if ref.Namespace != p.Namespace || ref.Kind != p.Kind || ref.APIVersion != p.APIVersion || len(c.rows) >= 100 {
			err = ErrInvalid
			return
		}
		var row item
		row, err = a.entry(ref, r.plural, at, i)
		if err == nil {
			c.rows = append(c.rows, row)
		}
	}
	q := kube.PageRequest{Connection: p.Connection, Namespace: p.Namespace, Kind: p.Kind, Cursor: c.cursor}
	switch d.InvestigationRoute() {
	case "workflow":
		page, e := b.k.ReadWorkflow(ctx, workflow(a, p, c.cursor))
		if e != nil {
			return e
		}
		c.cursor = page.Next
		for _, v := range page.Items {
			i, _, e := workflowSummary(v)
			if e != nil {
				return e
			}
			add(v.Resource, nil, i)
		}
	case "project":
		page, e := b.k.ListProjects(ctx, p.Connection, c.cursor)
		if e != nil {
			return e
		}
		c.cursor = page.Next
		for _, v := range page.Items {
			i := item{}
			i.status("phase", v.Phase)
			add(v.Resource, nil, i)
		}
	case "generic", "limited":
		req := kube.GenericPageRequest{Connection: p.Connection, Handle: d.Handle, Namespace: p.Namespace, Cursor: c.cursor}
		var page kube.GenericResourcePage
		var e error
		if d.InvestigationRoute() == "generic" {
			page, e = b.k.ReadGenericResources(ctx, req)
		} else {
			page, e = b.k.ReadListOnly(ctx, req, d)
		}
		if e != nil {
			return e
		}
		c.cursor = page.Page.NextCursor
		for _, v := range page.Items {
			ref := p
			ref.Name = v.Resource.Name
			ref.UID = v.Resource.UID
			add(ref, v.CreatedAt, nil)
		}
	case "dedicated":
		switch p.Kind {
		case "Pod", "ReplicationController", "Deployment", "ReplicaSet", "StatefulSet", "DaemonSet", "Job", "CronJob":
			page, e := b.k.ReadWorkloads(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				i := item{}
				i.status("phase", v.Phase)
				i.status("reason", v.Reason)
				i.count("ready", v.Ready)
				i.count("desired", v.Desired)
				i.count("available", v.Available)
				i.count("restarts", v.Restarts)
				add(v.Resource, v.CreatedAt, i)
			}
		case "Service", "Ingress", "IngressClass", "EndpointSlice", "NetworkPolicy":
			page, e := b.k.ReadNetworking(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, v.CreatedAt, nil)
			}
		case "PersistentVolume", "PersistentVolumeClaim", "StorageClass", "VolumeAttachment", "CSIDriver", "CSINode":
			page, e := b.k.ReadStorage(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, v.CreatedAt, nil)
			}
		case "ServiceAccount", "Role", "RoleBinding", "ClusterRole", "ClusterRoleBinding":
			page, e := b.k.ReadAccessControl(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, v.CreatedAt, nil)
			}
		case "HorizontalPodAutoscaler", "PodDisruptionBudget", "ControllerRevision":
			page, e := b.k.ReadAvailability(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, v.CreatedAt, nil)
			}
		case "Namespace", "ResourceQuota", "LimitRange", "ConfigMap", "Secret":
			page, e := b.k.ReadConfiguration(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, v.CreatedAt, nil)
			}
		case "Node", "PriorityClass", "RuntimeClass", "Lease", "CustomResourceDefinition", "APIService":
			page, e := b.k.ReadClusterResources(ctx, q)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, v.CreatedAt, nil)
			}
		case "Event":
			page, e := b.k.EventInventoryVersion(ctx, q, p.APIVersion)
			if e != nil {
				return e
			}
			c.cursor = page.Page.NextCursor
			for _, v := range page.Items {
				add(v.Resource, nil, eventItem(v.Event))
			}
		default:
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return err
}
func workflow(a *Run, p kube.ResourceRef, cursor string) kube.WorkflowQuery {
	q := kube.WorkflowQuery{Connection: p.Connection, Namespace: p.Namespace, Kind: p.Kind, Name: p.Name, UID: p.UID, Cursor: cursor}
	if p.Namespace == a.Scope.Namespace {
		q.ProjectUID = a.Scope.ProjectUID
	}
	return q
}
