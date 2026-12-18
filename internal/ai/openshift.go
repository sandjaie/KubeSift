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
	byKind := map[string]kube.APIResourceDescriptor{}
	for _, d := range w.Resources {
		byKind[d.Kind] = d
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
	build := byKind["Build"]
	if build.Get {
		if byKind["BuildConfig"].Get && w.BuildActions["buildconfigs/instantiate"] {
			actions = append(actions, "start-build")
		}
		if w.BuildActions["builds/clone"] {
			actions = append(actions, "rebuild")
		}
		if build.Patch {
			actions = append(actions, "cancel-build")
		}
	}
	sub, plan, csv := byKind["Subscription"], byKind["InstallPlan"], byKind["ClusterServiceVersion"]
	if byKind["OperatorGroup"].List && sub.Get {
		if sub.Create && byKind["PackageManifest"].Get && byKind["CatalogSource"].Get {
			actions = append(actions, "install-operator")
		}
		if plan.Get && plan.Patch {
			actions = append(actions, "approve-plan")
		}
		if sub.Delete {
			actions = append(actions, "remove-subscription")
		}
		if csv.Get && csv.List && csv.Delete && sub.List {
			actions = append(actions, "remove-csv")
		}
	}
	return actions
}

func (p Proposal) OpenShift() bool {
	switch p.Action {
	case "request-project", "delete-project", "create-route", "edit-route", "delete-route", "start-build", "rebuild", "cancel-build", "install-operator", "approve-plan", "remove-subscription", "remove-csv":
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
	case "install-operator":
		if s.ProjectUID != "" && s.Namespace == p.Namespace {
			return kube.ResourceRef{Connection: s.Connection, Namespace: p.Namespace, APIVersion: "operators.coreos.com/v1alpha1", Kind: "Subscription", Name: p.Name}, nil
		}
	case "start-build", "rebuild", "cancel-build", "approve-plan", "remove-subscription", "remove-csv":
		kind, api := "Subscription", "operators.coreos.com/v1alpha1"
		switch p.Action {
		case "start-build":
			kind, api = "BuildConfig", "build.openshift.io/v1"
		case "rebuild", "cancel-build":
			kind, api = "Build", "build.openshift.io/v1"
		case "remove-csv":
			kind = "ClusterServiceVersion"
		}
		if err == nil && s.ProjectUID != "" && s.Namespace == ref.Namespace && ref.Kind == kind && ref.APIVersion == api && ref.UID != "" {
			return ref, nil
		}
	case "edit-route", "delete-route":
		if err == nil && s.ProjectUID != "" && s.Namespace == ref.Namespace && ref.Kind == "Route" && ref.APIVersion == routeVersion {
			return ref, nil
		}
	}
	return kube.ResourceRef{}, invalidCall
}
