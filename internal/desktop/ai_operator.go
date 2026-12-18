/*
Purpose: Connect the current chat plan to one native dialog.
Used by: Ask AI in the sidebar and expanded workspace.
Responsibilities: Resolve an explicit target, attach previews and relay the native outcome.
Important: The only confirmation input is a single-use handle and the native acknowledgement.
*/
package desktop

import (
	"encoding/json"
	"errors"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/helmmanager"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/operation"
)

type ActionSeed struct {
	RemovalID string              `json:"removalID,omitempty"`
	Project   *kube.Project       `json:"project,omitempty"`
	Workflow  *kube.WorkflowItem  `json:"workflow,omitempty"`
	Query     *kube.WorkflowQuery `json:"query,omitempty"`
	Desired   *int32              `json:"desired,omitempty"`
	Action    string              `json:"action"`
	Resource  kube.ResourceRef    `json:"resource"`
	Version   string              `json:"version"`
	Replicas  *int32              `json:"replicas,omitempty"`
	Revision  *int64              `json:"revision,omitempty"`
}

type ActionInput struct {
	Build    *operation.BuildActionRequest `json:"build,omitempty"`
	Operator *operation.OperatorRequest    `json:"operator,omitempty"`
	Project  *operation.ProjectFields      `json:"project,omitempty"`
	Route    *operation.RouteRequest       `json:"route,omitempty"`
	Helm     *HelmInput                    `json:"helm,omitempty"`
	Node     *operation.NodeRequest        `json:"node,omitempty"`
	Edit     *operation.EditRequest        `json:"edit,omitempty"`
	Apply    *operation.ApplyRequest       `json:"apply,omitempty"`
	Create   *operation.CreateRequest      `json:"create,omitempty"`
	Scale    *operation.ScaleRequest       `json:"scale,omitempty"`
	Restart  *operation.RestartRequest     `json:"restart,omitempty"`
	Rollback *operation.RollbackRequest    `json:"rollback,omitempty"`
	Delete   *operation.DeleteRequest      `json:"delete,omitempty"`
}

type ActionPreview struct {
	Project  *operation.ProjectRequestPreview `json:"project,omitempty"`
	Workflow *operation.WorkflowPreview       `json:"workflow,omitempty"`
	Helm     *helmmanager.Review              `json:"helm,omitempty"`
	Node     *operation.NodePreview           `json:"node,omitempty"`
	Edit     *operation.EditPreview           `json:"edit,omitempty"`
	Apply    *operation.ApplyReview           `json:"apply,omitempty"`
	Create   *operation.CreatePreview         `json:"create,omitempty"`
	Scale    *operation.ScalePreview          `json:"scale,omitempty"`
	Restart  *operation.RestartPreview        `json:"restart,omitempty"`
	Rollback *operation.RollbackPreview       `json:"rollback,omitempty"`
	Delete   *operation.DeletePreview         `json:"delete,omitempty"`
}

type ActionResult struct {
	Helm      *helmmanager.Result        `json:"helm,omitempty"`
	Apply     *operation.ApplyExecution  `json:"apply,omitempty"`
	Scale     *operation.ScaleResult     `json:"scale,omitempty"`
	Operation *operation.OperationResult `json:"operation,omitempty"`
}

var invalidAction = errors.New("This change is unavailable for the reviewed target. Check the plan and refresh the target.")

func (s *AIService) OpenAction(k ai.PlanKey) (ActionSeed, error) {
	a, err := s.chatStore()
	if err != nil {
		return ActionSeed{}, err
	}
	t, err := a.ReviewTarget(k)
	if err != nil {
		return ActionSeed{}, err
	}
	p := t.Proposal
	if p.OpenShift() {
		seed, e := openShiftSeed(s.explorer, t)
		if e != nil {
			return ActionSeed{}, e
		}
		if _, e = a.ReviewTarget(k); e != nil {
			return ActionSeed{}, e
		}
		return seed, nil
	}
	if p.Configuration() || p.HelmAction() != "" {
		return ActionSeed{Action: p.Action, Resource: t.Resource}, nil
	}
	if !t.AllowsNode() && !operation.SupportsWorkloadAction(p.Action, t.Resource) {
		return ActionSeed{}, invalidAction
	}
	detail, err := s.explorer.ReadResource(model.ID(), kube.DetailRequest{Resource: t.Resource})
	if err != nil {
		return ActionSeed{}, err
	}
	if detail.Resource != t.Resource || detail.ResourceVersion == "" {
		return ActionSeed{}, invalidAction
	}
	if _, err = a.ReviewTarget(k); err != nil {
		return ActionSeed{}, err
	}
	return workloadSeed(p, detail), nil
}

func workloadSeed(p ai.Proposal, detail kube.ResourceDetail) ActionSeed {
	seed := ActionSeed{Action: p.Action, Resource: detail.Resource, Version: detail.ResourceVersion, Replicas: p.Replicas, Revision: p.Revision}
	if p.Action == "scale" {
		var data struct{ Spec struct{ Replicas *int32 } }
		if json.Unmarshal([]byte(detail.ObjectJSON), &data) == nil {
			seed.Desired = data.Spec.Replicas
		}
	}
	return seed
}

func (s *AIService) PrepareAction(id string, k ai.PlanKey, in ActionInput) (ActionPreview, error) {
	a, err := s.chatStore()
	if err != nil {
		return ActionPreview{}, err
	}
	nonce, err := a.BeginPreview(k)
	if err != nil {
		return ActionPreview{}, err
	}
	t, err := a.ReviewTarget(k)
	if err != nil {
		return ActionPreview{}, err
	}
	prepare := prepareWorkload
	if t.Proposal.Configuration() {
		prepare = prepareConfiguration
	} else if t.Proposal.Node() {
		prepare = prepareNode
	} else if t.Proposal.HelmAction() != "" {
		prepare = prepareHelm
	} else if t.Proposal.OpenShift() {
		prepare = prepareOpenShift
	}
	return prepare(s.explorer, id, t, in, func(r ai.NativeReview) (string, error) {
		r.PreviewID = nonce
		return a.BindReview(k, r)
	})
}

func (s *AIService) RevokeAction(k ai.PlanKey, handle string) error {
	a, err := s.chatStore()
	if err != nil {
		return err
	}
	a.RevokePreview(k, handle)
	return nil
}

func (s *AIService) DismissAction(k ai.PlanKey, reject bool) error {
	a, err := s.chatStore()
	if err != nil {
		return err
	}
	return a.DismissReview(k, reject)
}

func (s *AIService) ActionResultID(k ai.PlanKey) (string, error) {
	a, err := s.chatStore()
	if err != nil {
		return "", err
	}
	return a.ActionResultID(k), nil
}

func (s *AIService) ConfirmAction(k ai.PlanKey, handle, ack string) (ActionResult, error) {
	a, err := s.chatStore()
	if err != nil {
		return ActionResult{}, err
	}
	review, err := a.ClaimReview(k, handle)
	if err != nil {
		return ActionResult{}, err
	}
	out, receipt, err := executeWorkload(s.explorer, review, ack)
	// Stop or chat deletion can win after claim. Native Results still owns
	// the outcome and the submitting dialog must receive it.
	_ = a.RecordAction(k, receipt)
	return out, err
}
