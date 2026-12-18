/*
Purpose: Connect one Sift plan to native Helm review and progress.
Used by: Local release selection, chart review and explicit Continue.
Responsibilities: Pin storage identity, preserve native token ownership and verify the fresh release head.
Important: Never forward chart inputs, hook text, credentials or raw storage records to chat.
*/
package desktop

import (
	"context"
	"strconv"
	"time"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/helmmanager"
	"github.com/sandjaie/KubeSift/internal/helmreader"
)

type HelmInput struct {
	Request helmmanager.PrepareRequest `json:"request"`
	Head    *helmreader.RecordRef      `json:"head"`
	Digest  string                     `json:"digest"`
}

func helmTarget(t ai.ReviewTarget, target helmmanager.Target) bool {
	r := t.Resource
	return target.Connection == t.Scope.Connection && target.Connection == r.Connection && (t.Scope.ClusterWide || t.Scope.Namespace == target.Namespace) &&
		target.Namespace == r.Namespace && target.ReleaseName == r.Name && r.Kind == "HelmRelease" && t.Proposal.HelmAction() != "" && (target.Driver == "secret" || target.Driver == "configmap")
}

func sameHelmReview(t ai.ReviewTarget, in HelmInput, p helmmanager.Review) bool {
	if !helmTarget(t, p.Target) || p.Target != in.Request.Target || p.Action != t.Proposal.HelmAction() || p.Action != in.Request.Action || p.Digest != in.Digest {
		return false
	}
	if p.Action == "install" {
		return in.Head == nil && p.Current == nil
	}
	return in.Head != nil && p.Current != nil && *in.Head == *p.Current && p.Current.Scope == p.Target
}

func prepareHelm(x *ExplorerService, id string, t ai.ReviewTarget, in ActionInput, bind func(ai.NativeReview) (string, error)) (ActionPreview, error) {
	if in.count() != 1 || in.Helm == nil {
		return ActionPreview{}, invalidAction
	}
	req := in.Helm.Request
	if !helmTarget(t, req.Target) || req.Action != t.Proposal.HelmAction() || req.RollbackRecord != nil && req.RollbackRecord.Scope != req.Target {
		return ActionPreview{}, invalidAction
	}
	p, err := x.PrepareHelmAction(id, req)
	if err != nil {
		return ActionPreview{}, err
	}
	raw := p.Token
	revoke := func() { x.DiscardHelmDraft(raw) }
	if !sameHelmReview(t, *in.Helm, p) {
		revoke()
		return ActionPreview{}, invalidAction
	}
	revision := 1
	if p.Current != nil {
		revision, err = strconv.Atoi(p.Current.Revision)
		if err != nil || revision < 1 {
			revoke()
			return ActionPreview{}, invalidAction
		}
		if req.Action != "uninstall" {
			revision++
		}
	}
	check := ai.HelmCheck{Driver: p.Target.Driver, Revision: strconv.Itoa(revision), KeepHistory: p.Options.KeepHistory}
	p.Token, err = bind(ai.NativeReview{Action: t.Proposal.Action, Token: raw, ExpiresAt: p.ExpiresAt, Revoke: revoke, Helm: check})
	if err != nil {
		return ActionPreview{}, err
	}
	return ActionPreview{Helm: &p}, nil
}

func (s *AIService) ReadActionSection(id string, k ai.PlanKey, handle, section string, offset int) (helmmanager.ReviewSection, error) {
	a, err := s.chatStore()
	if err != nil {
		return helmmanager.ReviewSection{}, err
	}
	token, err := a.HelmToken(k, handle, false)
	if err != nil {
		return helmmanager.ReviewSection{}, err
	}
	part, err := s.explorer.ReadHelmReview(id, token, section, offset)
	if err != nil {
		return helmmanager.ReviewSection{}, err
	}
	if _, err = a.HelmToken(k, handle, false); err != nil {
		return helmmanager.ReviewSection{}, err
	}
	return part, nil
}

func (s *AIService) ReviseActionChart(k ai.PlanKey, handle string) (helmmanager.ChartSnapshot, error) {
	a, err := s.chatStore()
	if err != nil {
		return helmmanager.ChartSnapshot{}, err
	}
	token, err := a.HelmToken(k, handle, true)
	if err != nil {
		return helmmanager.ChartSnapshot{}, err
	}
	defer s.explorer.DiscardHelmDraft(token)
	chart, err := s.explorer.ReviseHelmReview(token)
	if err != nil {
		return helmmanager.ChartSnapshot{}, err
	}
	if _, err = a.ReviewTarget(k); err != nil {
		s.explorer.DiscardHelmDraft(chart.ID)
		return helmmanager.ChartSnapshot{}, err
	}
	return chart, nil
}

func (a actionObserver) helm(ctx context.Context, t ai.ReviewTarget, r ai.Receipt) (ai.Observation, error) {
	for {
		running := false
		for _, row := range a.x.ListHelmResults() {
			if row.ID != r.ResultID {
				continue
			}
			if row.Action != t.Proposal.HelmAction() || !helmTarget(t, row.Target) || row.Target.Driver != r.Helm.Driver {
				return ai.Observation{}, invalidAction
			}
			if row.FinishedAt == nil {
				running = true
				break
			}
			head, err := a.x.core.helm.CurrentRelease(ctx, row.Target)
			if err != nil {
				return ai.Observation{State: "unverified", Effect: "unverified", Detail: "release status unavailable, workload health unverified", At: time.Now().UTC()}, nil
			}
			return helmEffect(row, head, r.Helm), nil
		}
		if !running {
			return ai.Observation{}, invalidAction
		}
		select {
		case <-ctx.Done():
			return ai.Observation{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func helmEffect(row helmmanager.Result, head *helmreader.ReleaseSummary, check ai.HelmCheck) ai.Observation {
	o := ai.Observation{State: "partial", Effect: "unverified", At: time.Now().UTC(), Detail: "release may have changed, workload health unverified"}
	if row.State == "unknown" {
		o.State = "unknown"
		return o
	}
	if row.State != "succeeded" {
		return o
	}
	o.State = "accepted"
	if row.Action == "uninstall" && !check.KeepHistory {
		if head == nil {
			o.Effect = "observed"
			o.Detail = "release record absent, retained resources unverified"
		}
		return o
	}
	if head == nil || row.Observed == nil || head.Record != row.Observed.Record || head.Record.Scope != row.Target || head.Record.Revision != check.Revision {
		return o
	}
	status := "deployed"
	if row.Action == "uninstall" {
		status = "uninstalled"
	}
	if head.Status != status || row.Observed.Status != status {
		return o
	}
	o.Effect = "observed"
	o.Detail = "release revision " + check.Revision + " " + status + ", workload health and retained resources unverified"
	return o
}
