/*
Purpose: Reuse the OpenShift workspace's scoped operations for Sift.
Used by: Desktop review, confirmation and observation.
Responsibilities: Check current APIs and identities and report bounded effects.
Important: Only the original Project, connection and reviewed native request may be used.
*/
package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
)

func (a actionObserver) PlatformActions(scope inv.Scope) []string {
	p, w := a.x.core.kube.CachedPlatform(scope.Connection)
	return ai.OpenShiftActions(scope, p, w)
}

func workflowQuery(t ai.ReviewTarget) kube.WorkflowQuery {
	r := t.Resource
	return kube.WorkflowQuery{Connection: r.Connection, ProjectUID: t.Scope.ProjectUID, Namespace: r.Namespace, Kind: r.Kind, Name: r.Name, UID: r.UID}
}

func checkPlatform(x *ExplorerService, t ai.ReviewTarget, refresh bool) error {
	ref := t.Resource.Connection
	if ref != t.Scope.Connection {
		return invalidAction
	}
	var p kube.ProjectCapabilities
	var w kube.WorkflowDiscovery
	var err error
	if t.Resource.Kind == "Project" {
		p, err = x.ProjectCapabilities(model.ID(), ref, refresh)
	} else {
		if t.Resource.Namespace != t.Scope.Namespace || t.Scope.ProjectUID == "" {
			return invalidAction
		}
		w, err = x.WorkflowDiscovery(model.ID(), ref, refresh)
	}
	if err != nil {
		return err
	}
	if !slices.Contains(ai.OpenShiftActions(t.Scope, p, w), t.Proposal.Action) {
		return model.Fail("unsupported", "This OpenShift operation needs the original Project and advertised API. Refresh the workspace.")
	}
	return nil
}

func openShiftSeed(x *ExplorerService, t ai.ReviewTarget) (ActionSeed, error) {
	seed := ActionSeed{Resource: t.Resource, Action: t.Proposal.Action}
	if err := checkPlatform(x, t, false); err != nil {
		return ActionSeed{}, err
	}
	r := t.Resource
	if seed.Action == "request-project" {
		return seed, nil
	}
	if seed.Action == "delete-project" {
		p, err := x.ReadProject(model.ID(), r.Connection, r.Name, r.UID)
		if err != nil {
			return ActionSeed{}, err
		}
		if p.Resource != r {
			return ActionSeed{}, invalidAction
		}
		seed.Project = &p
		return seed, nil
	}
	q := workflowQuery(t)
	seed.Query = &q
	if r.UID != "" {
		page, err := x.ReadWorkflow(model.ID(), q)
		if err != nil {
			return ActionSeed{}, err
		}
		if len(page.Items) != 1 || page.Items[0].Resource != r {
			return ActionSeed{}, invalidAction
		}
		seed.Workflow = &page.Items[0]
		if seed.Action == "remove-csv" {
			for _, row := range x.ListOperationResults() {
				if row.Action == "remove-subscription" && row.State == "accepted" && row.InstalledCSV != nil && *row.InstalledCSV == r {
					seed.RemovalID = row.OperationID
					break
				}
			}
			if seed.RemovalID == "" {
				return ActionSeed{}, model.Fail("unverified", "Confirm removal of the owning Subscription first.")
			}
		}
	}
	return seed, nil
}

func prepareOpenShift(x *ExplorerService, id string, t ai.ReviewTarget, in ActionInput, bind func(ai.NativeReview) (string, error)) (ActionPreview, error) {
	var out ActionPreview
	if in.count() != 1 {
		return out, invalidAction
	}
	if err := checkPlatform(x, t, false); err != nil {
		return out, err
	}
	action := t.Proposal.Action
	var token *string
	var expiry time.Time
	var revoke func(string)
	var digest [32]byte
	switch action {
	case "request-project":
		if in.Project == nil || in.Project.Name != t.Resource.Name {
			return out, invalidAction
		}
		p, e := x.PrepareProjectRequest(id, t.Resource.Connection, *in.Project)
		if e != nil {
			return out, e
		}
		out.Project, token, expiry, revoke = &p, &p.Token, p.ExpiresAt, x.RevokeProjectRequest
	case "delete-project":
		if in.Delete == nil || in.Delete.Resource != t.Resource {
			return out, invalidAction
		}
		p, e := x.PrepareDelete(id, *in.Delete)
		if e != nil {
			return out, e
		}
		out.Delete, token, expiry, revoke = &p, &p.Token, p.ExpiresAt, x.RevokeDelete
	case "start-build", "rebuild", "cancel-build":
		if in.Build == nil || in.Build.Target != workflowQuery(t) || in.Build.Action != action {
			return out, invalidAction
		}
		p, e := x.PrepareBuildAction(id, *in.Build)
		if e != nil {
			return out, e
		}
		out.Workflow, token, expiry, revoke = &p, &p.Token, p.ExpiresAt, func(v string) { x.RevokeBuildAction(action, v) }
	case "install-operator", "approve-plan", "remove-subscription", "remove-csv":
		if in.Operator == nil || in.Operator.Target != workflowQuery(t) || in.Operator.Action != action {
			return out, invalidAction
		}
		if action == "install-operator" {
			req := in.Operator
			digest = subscriptionDigest(req.Catalog, req.CatalogNamespace, req.Package, req.Channel, "Manual")
		}
		p, e := x.PrepareOperator(id, *in.Operator)
		if e != nil {
			return out, e
		}
		out.Workflow, token, expiry, revoke = &p, &p.Token, p.ExpiresAt, func(v string) { x.RevokeOperator(action, v) }
	case "create-route", "edit-route", "delete-route":
		if in.Route == nil || in.Route.Target != workflowQuery(t) || in.Route.Action != action {
			return out, invalidAction
		}
		p, e := x.PrepareRoute(id, *in.Route)
		if e != nil {
			return out, e
		}
		digest = routeDigest(p.Admitted)
		out.Workflow, token, expiry, revoke = &p, &p.Token, p.ExpiresAt, func(v string) { x.RevokeRoute(action, v) }
	default:
		return out, invalidAction
	}
	raw := *token
	h, e := bind(ai.NativeReview{Action: action, Template: digest, Token: raw, ExpiresAt: expiry, Preflight: func() error { return checkPlatform(x, t, true) }, Revoke: func() { revoke(raw) }})
	if e != nil {
		return ActionPreview{}, e
	}
	*token = h
	return out, nil
}

func subscriptionDigest(catalog, namespace, pkg, channel, approval string) [32]byte {
	raw, _ := json.Marshal([5]string{catalog, namespace, pkg, channel, approval})
	return sha256.Sum256(raw)
}

func routeDigest(fields string) [32]byte {
	v, err := kube.ProjectRoute([]byte(fields))
	if err != nil {
		return [32]byte{}
	}
	raw, _ := json.Marshal(v.Spec)
	return sha256.Sum256(raw)
}

func (a actionObserver) openShift(ctx context.Context, t ai.ReviewTarget, r ai.Receipt) (ai.Observation, error) {
	result, err := a.x.GetOperationResult(r.ResultID)
	action := r.Action
	if action == "delete-project" {
		action = "delete"
	}
	if err != nil || result.OperationID != r.ResultID || result.Action != action || t.Proposal.Action != r.Action || ctx.Err() != nil {
		return ai.Observation{}, invalidAction
	}
	ref := t.Resource
	if ref.UID == "" {
		ref.UID = result.Resource.UID
	}
	// Approval targets the plan resolved and pinned by the native Subscription review.
	if action == "approve-plan" && result.Resource.Kind == "InstallPlan" && result.Resource.Namespace == ref.Namespace && result.Resource.APIVersion == ref.APIVersion && result.Resource.Connection == ref.Connection {
		ref = result.Resource
	}
	if result.Resource != ref {
		return ai.Observation{}, invalidAction
	}
	o := ai.Observation{State: result.State, Detail: "unavailable", Effect: "unverified", At: time.Now().UTC()}
	if action == "start-build" || action == "rebuild" || action == "cancel-build" {
		b := result.ReturnedBuild
		if b == nil || b.Connection != ref.Connection || b.Namespace != ref.Namespace || b.Kind != "Build" || b.APIVersion != ref.APIVersion {
			return o, nil
		}
		ref = *b
	}
	removing := action == "delete-route" || action == "remove-subscription" || action == "remove-csv"
	unavailable := func(err error) (ai.Observation, error) {
		var p *model.Problem
		if errors.As(err, &p) {
			if p.Code == "forbidden" {
				o.Detail = "forbidden"
			}
			if p.Code == "not_found" && removing && result.State == "accepted" {
				o.Detail = "absent"
				o.Effect = "observed"
			}
		}
		return o, nil
	}
	if ref.UID == "" {
		return o, nil
	}
	switch r.Action {
	case "delete-project":
		obs, e := a.x.core.deletion.CheckDeleteTarget(ctx, r.ResultID)
		if e != nil {
			return unavailable(e)
		}
		o = deleteEffect(obs)
		o.State = result.State
		return o, nil
	case "request-project":
		p, e := a.x.core.kube.ReadProject(ctx, ref.Connection, ref.Name, ref.UID)
		if e != nil {
			return unavailable(e)
		}
		o.Detail = "Project visible, activation pending"
		o.Effect = "pending"
		if p.Phase == "Active" && p.DeletingAt == "" {
			o.Detail = "Project active, template effects unverified"
			o.Effect = "observed"
		}
		return o, nil
	}
	q := workflowQuery(t)
	q.Kind, q.Name, q.UID = ref.Kind, ref.Name, ref.UID
	page, e := a.x.core.kube.ReadWorkflow(ctx, q)
	if e != nil {
		return unavailable(e)
	}
	if len(page.Items) != 1 || page.Items[0].Resource != ref {
		return o, nil
	}
	if removing {
		o.Effect = "pending"
		o.Detail = ref.Kind + " still present"
		return o, nil
	}
	fields := page.Items[0].Fields
	switch ref.Kind {
	case "Build":
		var b kube.BuildEvidence
		if json.Unmarshal([]byte(fields), &b) != nil {
			return o, nil
		}
		return buildEffect(o, action, b), nil
	case "Subscription", "InstallPlan":
		var v kube.OperatorEvidence
		if json.Unmarshal([]byte(fields), &v) != nil {
			return o, nil
		}
		o.Effect = "contradicted"
		if ref.Kind == "Subscription" && v.Approval == "Manual" && r.Template == subscriptionDigest(v.Catalog, v.CatalogNamespace, v.Package, v.Channel, v.Approval) {
			o.Detail = "Manual Subscription present, installation unverified"
			o.Effect = "observed"
		} else if ref.Kind == "InstallPlan" && v.Approved {
			o.Detail = "InstallPlan approval observed, installation unverified"
			o.Effect = "observed"
		}
		return o, nil
	}
	v, e := kube.ProjectRoute([]byte(fields))
	if e != nil {
		return o, nil
	}
	admitted := 0
	for _, router := range v.Status.Ingress {
		for _, c := range router.Conditions {
			if c.Type == "Admitted" && c.Status == "True" {
				admitted++
				break
			}
		}
	}
	backend := "unverified"
	if _, e := a.x.core.kube.ReadRouteService(ctx, q, v.Spec.To.Name); e == nil {
		backend = "visible"
	}
	o.Detail = fmt.Sprintf("admitted routers %d of %d, primary Service %s, connectivity unverified", admitted, len(v.Status.Ingress), backend)
	if r.Template != ([32]byte{}) && routeDigest(fields) == r.Template {
		o.Effect = "observed"
	} else {
		o.Effect = "contradicted"
	}
	return o, nil
}

// A cancellation request can race completion. Only the final phase establishes cancellation.
func buildEffect(o ai.Observation, action string, b kube.BuildEvidence) ai.Observation {
	switch b.Phase {
	case "New", "Pending", "Running":
		o.Effect = "observed"
		if action == "cancel-build" {
			o.Effect = "pending"
		}
	case "Complete", "Failed", "Error":
		o.Effect = "observed"
		if action == "cancel-build" {
			o.Effect = "contradicted"
		}
	case "Cancelled":
		o.Effect = "observed"
	default:
		return o
	}
	o.Detail = "Build phase " + b.Phase
	if o.Effect == "pending" && b.Cancelled {
		o.Detail += ", cancellation requested"
	}
	return o
}
