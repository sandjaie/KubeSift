/*
Purpose: Check a confirmed operation against its original native result and a fresh object.
Used by: Sift after confirmation and explicit Continue.
Responsibilities: Compare reviewed inputs locally and return only bounded status evidence.
Important: A successful request does not prove rollout readiness or application recovery.
*/
package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/sandjaie/KubeSift/internal/operation"
)

type actionObserver struct{ x *ExplorerService }

func (a actionObserver) Observe(ctx context.Context, t ai.ReviewTarget, r ai.Receipt) (ai.Observation, error) {
	if t.Proposal.OpenShift() {
		return a.openShift(ctx, t, r)
	}
	if t.Proposal.HelmAction() != "" {
		return a.helm(ctx, t, r)
	}
	if t.Proposal.Node() {
		return a.node(ctx, t, r)
	}
	result, err := a.x.GetOperationResult(r.ResultID)
	if err != nil || result.OperationID != r.ResultID || result.Action != r.Action || ctx.Err() != nil {
		return ai.Observation{}, invalidAction
	}
	if t.Proposal.Configuration() {
		return a.configuration(ctx, t, r, result)
	}
	if result.Resource != t.Resource {
		return ai.Observation{}, invalidAction
	}
	unknown := ai.Observation{State: result.State, At: time.Now().UTC(), Effect: "unverified", Detail: "unavailable"}
	if r.Action == "delete" {
		obs, e := a.x.core.deletion.CheckDeleteTarget(ctx, r.ResultID)
		if e != nil {
			return unknown, nil
		}
		out := deleteEffect(obs)
		out.State = result.State
		return out, nil
	}
	detail, err := a.x.core.kube.ReadResource(ctx, kube.DetailRequest{Resource: t.Resource})
	if err != nil {
		var problem *model.Problem
		if errors.As(err, &problem) && problem.Code == "forbidden" {
			unknown.Detail = "forbidden"
		}
		return unknown, nil
	}
	return workloadEffect(detail, result, r), nil
}

func deleteEffect(obs operation.DeleteObservation) ai.Observation {
	o := ai.Observation{At: obs.CheckedAt, Effect: "unverified", Detail: obs.State}
	if obs.Problem != nil && obs.Problem.Code == "forbidden" {
		o.Detail = "forbidden"
	}
	switch obs.State {
	case "absent", "replaced":
		o.Effect = "observed"
	case "terminating", "present":
		o.Effect = "pending"
	}
	return o
}

func workloadEffect(detail kube.ResourceDetail, result operation.OperationResult, r ai.Receipt) ai.Observation {
	o := ai.Observation{State: result.State, At: detail.FetchedAt, Effect: "unverified", Detail: "unavailable"}
	var obj struct {
		Metadata struct{ Generation int64 }
		Spec     struct {
			Replicas *int32
			Template json.RawMessage
		}
		Status struct {
			ObservedGeneration                                                                               int64
			UpdatedReplicas, AvailableReplicas, ReadyReplicas, Replicas, NumberReady, DesiredNumberScheduled *int32
		}
	}
	if json.Unmarshal([]byte(detail.ObjectJSON), &obj) != nil {
		return o
	}
	var observed bool
	switch r.Action {
	case "scale":
		if result.Scale == nil || obj.Spec.Replicas == nil {
			return o
		}
		desired, status := *obj.Spec.Replicas, obj.Status
		o.Detail = fmt.Sprintf("desired %d", desired)
		// A controller can still be reporting the previous generation after the
		// scale subresource accepted the desired count. Missing counts are unknown.
		missing, pending := false, false
		for _, field := range []struct {
			name  string
			count *int32
		}{
			{"current", status.Replicas}, {"ready", status.ReadyReplicas}, {"available", status.AvailableReplicas}, {"updated", status.UpdatedReplicas},
		} {
			if field.count == nil {
				if field.name != "updated" || detail.Resource.Kind == "Deployment" {
					missing = true
					o.Detail += ", " + field.name + " unknown"
				}
				continue
			}
			o.Detail += fmt.Sprintf(", %s %d", field.name, *field.count)
			if *field.count != desired {
				pending = true
			}
		}
		generation, observedGeneration := obj.Metadata.Generation, status.ObservedGeneration
		o.Detail += fmt.Sprintf(", generation %d, observed generation %d", generation, observedGeneration)
		switch {
		case desired != result.Scale.Requested:
			o.Effect = "contradicted"
		case generation <= 0 || observedGeneration <= 0:
			o.Effect = "unverified"
		case generation != observedGeneration || pending:
			o.Effect = "pending"
		case !missing:
			o.Effect = "observed"
		}
		return o
	case "restart":
		var tpl struct {
			Metadata struct{ Annotations map[string]string }
		}
		if result.Restart == nil || result.Restart.RequestedAt == "" || json.Unmarshal(obj.Spec.Template, &tpl) != nil {
			return o
		}
		observed = tpl.Metadata.Annotations["kubectl.kubernetes.io/restartedAt"] == result.Restart.RequestedAt
		o.Detail = "restart marker checked"
	case "rollback":
		if r.Template == ([32]byte{}) {
			return o
		}
		var template map[string]any
		d := json.NewDecoder(bytes.NewReader(obj.Spec.Template))
		d.UseNumber()
		if d.Decode(&template) != nil || template == nil {
			return o
		}
		raw, err := json.Marshal(template)
		if err != nil {
			return o
		}
		yaml, err := kube.RenderEditYAML(raw)
		if err != nil {
			return o
		}
		observed = sha256.Sum256([]byte(yaml)) == r.Template
		o.Detail = "reviewed template checked"
	default:
		return o
	}
	o.Effect = "contradicted"
	if observed {
		o.Effect = "observed"
	}
	ready, desired := obj.Status.ReadyReplicas, obj.Spec.Replicas
	if detail.Resource.Kind == "DaemonSet" {
		ready, desired = obj.Status.NumberReady, obj.Status.DesiredNumberScheduled
	}
	if ready != nil && desired != nil {
		o.Detail += fmt.Sprintf(", ready %d of %d", *ready, *desired)
	} else {
		o.Detail += ", readiness unknown"
	}
	return o
}
