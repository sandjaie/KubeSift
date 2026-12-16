/*
Purpose: Share bounded status and declared relationships from OpenShift readers.
Used by: KubeSift read-only investigations.
Responsibilities: Exclude route hosts, source locations, images and unstructured messages.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"encoding/json"
	"github.com/sandjaie/KubeSift/internal/kube"
)

// workflowSummary consumes only the already projected fields returned by ReadWorkflow.
func workflowSummary(v kube.WorkflowItem) (item, []kube.WorkflowLink, error) {
	i := item{}
	links := v.Links
	var conditions []kube.RouteCondition
	switch v.Resource.Kind {
	case "Route":
		route, err := kube.ProjectRoute([]byte(v.Fields))
		if err != nil {
			return nil, nil, err
		}
		if route.Spec.Port != nil {
			i.port(route.Spec.Port.TargetPort)
		}
		for _, router := range route.Status.Ingress {
			conditions = append(conditions, router.Conditions...)
		}
		for _, backend := range append([]kube.RouteBackend{route.Spec.To}, route.Spec.AlternateBackends...) {
			if (backend.Kind == "" || backend.Kind == "Service") && nameOK(backend.Name) {
				links = append(links, kube.WorkflowLink{Kind: "Service", Namespace: v.Resource.Namespace, Name: backend.Name})
			}
		}
	default:
		var status struct {
			Phase, Reason string
			Conditions    []kube.RouteCondition
			Status        struct{ Conditions []kube.RouteCondition }
		}
		if json.Unmarshal([]byte(v.Fields), &status) != nil {
			return nil, nil, ErrInvalid
		}
		i.status("phase", status.Phase)
		i.status("reason", status.Reason)
		conditions = append(status.Conditions, status.Status.Conditions...)
	}
	// Do not present the first router as representative of all routers.
	for _, c := range conditions {
		if code(c.Type) == "" || code(c.Status) == "" {
			continue
		}
		if i["condition"] == nil {
			i.status("condition", c.Type)
			i.status("status", c.Status)
			i.status("conditionReason", c.Reason)
		} else {
			i["additionalConditions"] = true
			break
		}
	}
	return i, links, nil
}

func (a *Run) projectWorkflow(s *Snapshot, v kube.WorkflowItem, plural string) error {
	status, links, err := workflowSummary(v)
	if err != nil {
		return err
	}
	i, err := a.entry(v.Resource, plural, nil, status)
	if err != nil {
		return err
	}
	i["kind"] = v.Resource.Kind
	if v.Resource.Kind == "Route" && len(links) == 0 {
		s.Result.Gap = "unavailable backend"
	}
	if i["additionalConditions"] != nil {
		s.Result.Partial = true
	}
	if !s.add(i) {
		return nil
	}
	for _, link := range links {
		p, resource, ok := link.InvestigationTarget(a.Scope.Connection)
		if !ok || !nameOK(p.Namespace) || !objectNameOK(p.APIVersion, p.Kind, p.Name) || len(p.UID) > 256 {
			s.Result.Partial = true
			continue
		}
		related := item{"relatedKind": p.Kind, "ref": a.resource(p, resource)}
		if a.Scope.covers(p) {
			related["name"] = p.Name
		}
		if !s.add(related) {
			break
		}
	}
	return nil
}
