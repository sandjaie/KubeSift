/*
Purpose: Limit Sift proposals to the OpenShift APIs discovered for this scope.
Used by: The live tool schema and native action bridge.
Responsibilities: Resolve new names and original objects without inventing UIDs.
Important: Capability discovery never grants permission to mutate.
*/
package ai

import (
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

const routeVersion = "route.openshift.io/v1"

func OpenShiftActions(s inv.Scope, p kube.ProjectCapabilities, w kube.WorkflowDiscovery) []string {
	var actions []string
	if s.ClusterWide && p.Request {
		actions = append(actions, "request-project")
	}
	if p.Delete && p.Get && (s.ProjectUID != "" || s.Selection != nil && s.Selection.Kind == "Project" && s.Selection.APIVersion == kube.ProjectVersion) {
		actions = append(actions, "delete-project")
	}
	if s.ProjectUID == "" {
		return actions
	}
	for _, d := range w.Resources {
		if d.Kind == "Route" && d.Get {
			if d.Create {
				actions = append(actions, "create-route")
			}
			if d.Patch {
				actions = append(actions, "edit-route")
			}
			if d.Delete {
				actions = append(actions, "delete-route")
			}
		}
	}
	return actions
}

func (p Proposal) OpenShift() bool {
	switch p.Action {
	case "request-project", "delete-project", "create-route", "edit-route", "delete-route":
		return true
	}
	return false
}

func (p Proposal) openShiftRef(s inv.Scope, ref kube.ResourceRef, err error) (kube.ResourceRef, error) {
	switch p.Action {
	case "request-project":
		if s.ClusterWide {
			return kube.ResourceRef{Connection: s.Connection, APIVersion: kube.ProjectVersion, Kind: "Project", Name: p.Name}, nil
		}
	case "delete-project":
		if p.Ref == "project" && s.ProjectUID != "" {
			return kube.ResourceRef{Connection: s.Connection, Kind: "Project", APIVersion: kube.ProjectVersion, Name: s.Namespace, UID: s.ProjectUID}, nil
		}
		if err == nil && s.Selection != nil && *s.Selection == ref && ref.Kind == "Project" && ref.APIVersion == kube.ProjectVersion && ref.Namespace == "" {
			return ref, nil
		}
	case "create-route":
		if s.ProjectUID != "" && s.Namespace == p.Namespace {
			return kube.ResourceRef{Connection: s.Connection, Namespace: p.Namespace, APIVersion: routeVersion, Kind: "Route", Name: p.Name}, nil
		}
	case "edit-route", "delete-route":
		if err == nil && s.ProjectUID != "" && s.Namespace == ref.Namespace && ref.Kind == "Route" && ref.APIVersion == routeVersion {
			return ref, nil
		}
	}
	return kube.ResourceRef{}, invalidCall
}
