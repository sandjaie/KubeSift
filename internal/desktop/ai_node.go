/*
Purpose: Connect Sift to native Node review and progress.
Used by: The desktop action bridge and continuation checks.
Responsibilities: Bind the exact request and report fresh scheduling and aggregate Pod impact.
Important: Ending the chat stops observation only. Results owns drain cancellation.
*/
package desktop

import (
	"context"
	"fmt"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
)

func prepareNode(x *ExplorerService, id string, t ai.ReviewTarget, in ActionInput, bind func(ai.NativeReview) (string, error)) (ActionPreview, error) {
	req := in.Node
	if in.count() != 1 || req == nil || !t.AllowsNode() || req.Resource != t.Resource || req.Action != t.Proposal.Action {
		return ActionPreview{}, invalidAction
	}
	p, err := x.PrepareNodeAction(id, *req)
	if err != nil {
		return ActionPreview{}, err
	}
	if raw := p.Token; raw != "" {
		p.Token, err = bind(ai.NativeReview{Action: req.Action, Token: raw, ExpiresAt: p.ExpiresAt, Revoke: func() { x.RevokeNodeReview(raw) }})
		if err != nil {
			return ActionPreview{}, err
		}
	}
	return ActionPreview{Node: &p}, nil
}

func (a actionObserver) node(ctx context.Context, t ai.ReviewTarget, r ai.Receipt) (ai.Observation, error) {
	if !t.AllowsNode() || r.Action != t.Proposal.Action {
		return ai.Observation{}, invalidAction
	}
	for {
		result, err := a.x.GetOperationResult(r.ResultID)
		if err != nil || result.OperationID != r.ResultID || result.Resource != t.Resource || result.Action != "node" || result.Node == nil || result.Node.Action != r.Action {
			return ai.Observation{}, invalidAction
		}
		if result.FinishedAt == nil {
			select {
			case <-ctx.Done():
				return ai.Observation{}, ctx.Err()
			case <-time.After(500 * time.Millisecond):
				continue
			}
		}
		o := ai.Observation{State: result.State, Effect: "unverified", Detail: "scheduling unavailable", At: time.Now().UTC()}
		if o.State == "completed" {
			o.State = "accepted"
		}
		cordoned, counts, err := a.x.core.coordinator.CheckNode(ctx, r.ResultID)
		if cordoned == nil {
			return o, nil
		}
		o.Detail = fmt.Sprintf("cordoned %t", *cordoned)
		if err != nil {
			o.Detail += ", Pod inventory unavailable"
			return o, nil
		}
		matches := *cordoned == (r.Action != "uncordon")
		if r.Action == "drain" {
			remaining := counts["candidate"] + counts["terminating"] + counts["blocked"]
			o.Detail += fmt.Sprintf(", remaining %d, blocked %d, skipped %d", remaining, counts["blocked"], counts["skipped"])
			matches = matches && remaining == 0
		}
		o.Effect = "contradicted"
		if matches {
			o.Effect = "observed"
		}
		return o, nil
	}
}
