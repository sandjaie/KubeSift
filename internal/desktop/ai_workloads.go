/*
Purpose: Adapt the existing workload operations for Sift.
Used by: The desktop action bridge.
Responsibilities: Check the single typed input and substitute an opaque handle for the native token.
Important: Manual and Sift confirmations use the same service, locks and preconditions.
*/
package desktop

import (
	"crypto/sha256"
	"errors"
	"strconv"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/operation"
)

func (in ActionInput) count() int {
	count := 0
	for _, present := range []bool{in.Build != nil, in.Operator != nil, in.Route != nil, in.Project != nil, in.Helm != nil, in.Node != nil, in.Scale != nil, in.Restart != nil, in.Rollback != nil, in.Delete != nil, in.Edit != nil, in.Create != nil, in.Apply != nil} {
		if present {
			count++
		}
	}
	return count
}

func prepareWorkload(x *ExplorerService, id string, t ai.ReviewTarget, in ActionInput, bind func(ai.NativeReview) (string, error)) (ActionPreview, error) {
	var out ActionPreview
	q, ref := t.Proposal, t.Resource
	if in.count() != 1 || !operation.SupportsWorkloadAction(q.Action, ref) {
		return out, invalidAction
	}
	var token *string
	var expires time.Time
	var revoke func(string)
	var changed bool
	var template [32]byte
	switch {
	case q.Action == "scale" && in.Scale != nil && in.Scale.Resource == ref && q.Replicas != nil:
		v, err := x.PrepareScale(id, *in.Scale)
		if err != nil {
			return out, err
		}
		changed = v.After != *q.Replicas
		out.Scale, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeScale
	case q.Action == "restart" && in.Restart != nil && in.Restart.Resource == ref:
		v, err := x.PrepareRestart(id, *in.Restart)
		if err != nil {
			return out, err
		}
		out.Restart, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeRestart
	case q.Action == "delete" && in.Delete != nil && in.Delete.Resource == ref:
		v, err := x.PrepareDelete(id, *in.Delete)
		if err != nil {
			return out, err
		}
		out.Delete, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeDelete
	case q.Action == "rollback" && in.Rollback != nil && in.Rollback.Resource == ref && in.Rollback.Source.Connection == ref.Connection && in.Rollback.Source.Namespace == ref.Namespace:
		v, err := x.PrepareRollback(id, *in.Rollback)
		if err != nil {
			return out, err
		}
		reviewed := v.ServerYAML
		if reviewed == "" {
			reviewed = v.ProposedYAML
		}
		template = sha256.Sum256([]byte(reviewed))
		changed = q.Revision != nil && strconv.FormatInt(*q.Revision, 10) != in.Rollback.Revision
		out.Rollback, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeRollback
	default:
		return out, invalidAction
	}
	raw := *token
	if raw == "" {
		return out, nil
	}
	handle, err := bind(ai.NativeReview{Template: template, Token: raw, Action: q.Action, ExpiresAt: expires, InputChanged: changed, Revoke: func() { revoke(raw) }})
	if err != nil {
		return ActionPreview{}, err
	}
	*token = handle
	return out, nil
}

func executeWorkload(x *ExplorerService, r ai.NativeReview, ack string) (ActionResult, ai.Receipt, error) {
	receipt := ai.Receipt{Comparison: r.Comparison, Template: r.Template, Action: r.Action, InputChanged: r.InputChanged, State: "failed"}
	// Native executors return errors only before submission. Later failures
	// and uncertain outcomes have an operation result.
	failed := func(err error) (ActionResult, ai.Receipt, error) {
		var problem *model.Problem
		if errors.As(err, &problem) {
			receipt.FailureCode = problem.Code
		}
		return ActionResult{}, receipt, err
	}
	var result operation.OperationResult
	var err error
	if r.DraftID != "" {
		defer x.closeConfiguration(r.Action, r.DraftID)
	}
	if r.Preflight != nil {
		if e := r.Preflight(); e != nil {
			r.Revoke()
			return failed(e)
		}
	}
	switch r.Action {
	case "start-build", "rebuild", "cancel-build":
		result, err = x.ExecuteBuildAction(r.Action, r.Token, ack)
	case "install-operator", "approve-plan", "remove-subscription", "remove-csv":
		result, err = x.ExecuteOperator(r.Action, r.Token, ack)
	case "request-project":
		result, err = x.ExecuteProjectRequest(r.Token, ack)
	case "delete-project":
		result, err = x.ExecuteDelete(r.Token, ack)
	case "create-route", "edit-route", "delete-route":
		result, err = x.ExecuteRoute(r.Action, r.Token, ack)
	case "helm-install", "helm-upgrade", "helm-rollback", "helm-uninstall":
		defer x.DiscardHelmDraft(r.Token)
		h, e := x.core.helmManagement.ExecuteReviewed(r.Token)
		if e != nil {
			return failed(e)
		}
		receipt.Helm, receipt.ResultID, receipt.State = r.Helm, h.ID, h.State
		return ActionResult{Helm: &h}, receipt, nil
	case "edit":
		result, err = x.ExecuteEdit(r.Token)
	case "create":
		result, err = x.ExecuteCreate(r.Token)
	case "apply":
		applied, e := x.ExecuteApply(r.Token)
		if e != nil {
			return failed(e)
		}
		receipt.ResultID, receipt.State = applied.OperationID, applied.State
		return ActionResult{Apply: &applied}, receipt, nil
	case "scale":
		v, e := x.ExecuteScale(r.Token, ack)
		if e != nil {
			return failed(e)
		}
		receipt.ResultID, receipt.State = v.OperationID, v.State
		receipt.Scale = &ai.ScaleCounts{Before: v.Before, Requested: v.Requested}
		return ActionResult{Scale: &v}, receipt, nil
	case "cordon", "uncordon", "drain":
		result, err = x.ExecuteNodeAction(r.Token, ack)
	case "restart":
		result, err = x.ExecuteRestart(r.Token, ack)
	case "delete":
		result, err = x.ExecuteDelete(r.Token, ack)
	case "rollback":
		result, err = x.ExecuteRollback(r.Token)
	default:
		return ActionResult{}, receipt, invalidAction
	}
	if err != nil {
		return failed(err)
	}
	receipt.ResultID, receipt.State = result.OperationID, result.State
	return ActionResult{Operation: &result}, receipt, nil
}
