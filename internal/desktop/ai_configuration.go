/*
Purpose: Open a separate native configuration draft for one Sift step.
Used by: The desktop operator bridge and its YAML dialogs.
Responsibilities: Bind discovered identity, local input and a single native review.
Important: Only the submitting editor receives YAML. Chat retains no draft text.
*/
package desktop

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/operation"
)

type ActionDraft struct {
	Edit      *operation.EditDraft   `json:"edit,omitempty"`
	Apply     *operation.ApplyDraft  `json:"apply,omitempty"`
	Create    *operation.CreateDraft `json:"create,omitempty"`
	Suggested string                 `json:"suggested"`
}

func (d ActionDraft) id() string {
	switch {
	case d.Edit != nil:
		return d.Edit.ID
	case d.Apply != nil:
		return d.Apply.ID
	case d.Create != nil:
		return d.Create.ID
	}
	return ""
}
func (d ActionDraft) digest() [32]byte { return sha256.Sum256([]byte(d.Suggested)) }
func (x *ExplorerService) closeConfiguration(action, id string) {
	switch action {
	case "edit":
		x.CloseEdit(id)
	case "create":
		x.CloseCreate(id)
	case "apply":
		x.CloseApply(id)
	}
}

func (s *AIService) OpenActionDraft(id string, k ai.PlanKey) (ActionDraft, error) {
	a, e := s.chatStore()
	if e != nil {
		return ActionDraft{}, e
	}
	target, e := a.ReviewTarget(k)
	if e != nil {
		return ActionDraft{}, e
	}
	d, e := openConfiguration(s.explorer, id, target)
	if e != nil {
		return ActionDraft{}, e
	}
	if e = a.BindDraft(k, d.id(), d.digest()); e != nil {
		s.explorer.closeConfiguration(target.Proposal.Action, d.id())
		return ActionDraft{}, e
	}
	return d, nil
}

func editTarget(t ai.ReviewTarget) kube.EditTarget {
	r := t.Resource
	g, v, grouped := strings.Cut(r.APIVersion, "/")
	if !grouped {
		v, g = g, ""
	}
	return kube.EditTarget{Connection: r.Connection, Group: g, Version: v, Resource: t.Plural, Kind: r.Kind, Namespace: r.Namespace, Name: r.Name, UID: r.UID}
}

func openConfiguration(x *ExplorerService, id string, t ai.ReviewTarget) (ActionDraft, error) {
	r, q, s := t.Resource, t.Proposal, t.Scope
	if !q.Configuration() || s.Validate() != nil || s.Connection != r.Connection || !s.ClusterWide && r.Namespace != s.Namespace {
		return ActionDraft{}, invalidAction
	}
	ctx, done, err := x.beginWorkloadRead(id)
	if err != nil {
		return ActionDraft{}, err
	}
	defer done()
	var out ActionDraft
	var original string
	switch q.Action {
	case "create":
		if r.UID != "" || !s.ClusterWide && s.Namespace == "" {
			return ActionDraft{}, invalidAction
		}
		d, e := x.core.creation.OpenSiftCreate(ctx, r.Connection, r.Namespace)
		if e != nil {
			return ActionDraft{}, e
		}
		out.Create = &d
	case "edit":
		d, e := x.core.editing.OpenSiftEdit(ctx, editTarget(t))
		if e != nil {
			return ActionDraft{}, e
		}
		out.Edit, original = &d, d.YAML
	case "apply":
		d, e := x.core.applying.OpenSiftApply(ctx, editTarget(t))
		if e != nil {
			return ActionDraft{}, e
		}
		out.Apply, original = &d, d.YAML
	}
	yaml, e := operation.SiftYAML(r, original, q.Changes)
	if e != nil {
		x.closeConfiguration(q.Action, out.id())
		return ActionDraft{}, e
	}
	out.Suggested = yaml
	return out, nil
}

func prepareConfiguration(x *ExplorerService, id string, t ai.ReviewTarget, in ActionInput, bind func(ai.NativeReview) (string, error)) (ActionPreview, error) {
	var out ActionPreview
	q := t.Proposal
	if t.DraftID == "" || in.count() != 1 {
		return out, invalidAction
	}
	ctx, done, err := x.beginWorkloadRead(id)
	if err != nil {
		return out, err
	}
	defer done()
	var token *string
	var expires time.Time
	var revoke func(string)
	var yaml, server, before, desired string
	var check ai.ConfigurationCheck
	switch {
	case q.Action == "edit" && in.Edit != nil && in.Edit.DraftID == t.DraftID:
		v, e := x.core.editing.PrepareSiftEdit(ctx, *in.Edit)
		if e != nil {
			return out, e
		}
		out.Edit, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeEdit
		before, desired = v.BeforeYAML, v.ProposedYAML
		yaml, server = in.Edit.YAML, v.ServerYAML
		if server == "" {
			server = v.ProposedYAML
		}
	case q.Action == "apply" && in.Apply != nil && in.Apply.DraftID == t.DraftID:
		v, e := x.core.applying.PrepareSiftApply(ctx, *in.Apply)
		if e != nil {
			return out, e
		}
		if v.Token == "" {
			out.Apply = &v
			return out, nil
		}
		out.Apply, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeApply
		desired = v.ProposedYAML
		yaml, server = in.Apply.YAML, v.ServerYAML
		check.Ownership = v.SiftOwnership()
	case q.Action == "create" && in.Create != nil && in.Create.DraftID == t.DraftID:
		if e := operation.CheckSiftCreateIdentity(t.Resource, *in.Create); e != nil {
			return out, e
		}
		v, e := x.core.creation.PrepareSiftCreate(ctx, *in.Create)
		if e != nil {
			return out, e
		}
		out.Create, token, expires, revoke = &v, &v.Token, v.ExpiresAt, x.RevokeCreate
		desired = v.ProposedYAML
		yaml, server = in.Create.YAML, v.ServerYAML
	default:
		return out, invalidAction
	}
	raw := *token
	check.ExpiresAt = expires
	check.Fields, err = operation.SiftFingerprint(server)
	if err != nil {
		revoke(raw)
		return ActionPreview{}, err
	}
	if !operation.SiftAdmittedIntent(before, desired, server) {
		// Approval still authorizes the reviewed server result. Do not infer the intended effect.
		check.Fields = [32]byte{}
	}
	handle, err := bind(ai.NativeReview{Action: q.Action, DraftID: t.DraftID, Token: raw, InputChanged: sha256.Sum256([]byte(yaml)) != t.Suggested, ExpiresAt: expires, Comparison: check, Revoke: func() { revoke(raw) }})
	if err != nil {
		return ActionPreview{}, err
	}
	*token = handle
	return out, nil
}

func (a actionObserver) configuration(ctx context.Context, t ai.ReviewTarget, r ai.Receipt, result operation.OperationResult) (ai.Observation, error) {
	ref := result.Resource
	out := ai.Observation{State: result.State, Effect: "unverified", Detail: "reviewed fields unavailable"}
	if r.Action == "create" {
		if result.Create == nil || result.Create.Target.Ref() != t.Resource {
			return out, invalidAction
		}
		if result.State != "accepted" || ref.UID == "" {
			return out, nil
		}
		t.Resource.UID = ref.UID
		t.Plural = result.Create.Target.Resource
	}
	if ref != t.Resource {
		return out, invalidAction
	}
	if r.Comparison.Fields == ([32]byte{}) {
		out.Detail = "admission changed the requested fields"
		return out, nil
	}
	if !time.Now().Before(r.Comparison.ExpiresAt) {
		return out, invalidAction
	}
	capture, e := a.x.core.kube.CaptureEdit(ctx, editTarget(t))
	if e != nil {
		return out, nil
	}
	out.At = time.Now().UTC()
	if operation.SiftMatches(capture, r.Comparison.Fields, r.Comparison.Ownership, r.Action == "apply") {
		out.Effect, out.Detail = "observed", "reviewed configuration observed"
		if r.Action == "apply" {
			out.Detail = "reviewed configuration and ownership observed"
		}
	} else {
		out.Detail = "configuration or ownership could not be confirmed"
	}
	return out, nil
}
