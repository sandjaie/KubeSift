/*
Purpose: Constrain investigation inputs independently of the web view.
Used by: KubeSift read-only investigations.
Responsibilities: Pin reviewed time hints and resolve depth without granting additional access.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"regexp"
	"slices"
	"time"
)

type ContextHints struct {
	View      string `json:"view"`
	Platform  string `json:"platform"`
	Container string `json:"container"`
	Window    string `json:"window"`
}
type limits struct {
	depth    string
	calls    int
	duration time.Duration
	reserve  int
}

func depthLimits(depth string) limits {
	switch depth {
	case "", "quick":
		return limits{"quick", 8, 2 * time.Minute, agentBudget}
	case "standard":
		return limits{"standard", 25, 5 * time.Minute, 6 << 20}
	case "deep":
		return limits{"deep", 60, 10 * time.Minute, 12 << 20}
	}
	return limits{}
}

var containerName = regexp.MustCompile("^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$")

func (q Investigation) describe(scope wire) error {
	h := q.Hints
	p := q.Scope.Selection
	l := depthLimits(q.Depth)
	if l.calls == 0 {
		return inv.ErrInvalid
	}
	scope["depth"] = l.depth
	scope["maxCalls"] = l.calls
	if h.Platform != "" {
		if h.Platform != "OpenShift" || q.Scope.ProjectUID == "" {
			return inv.ErrInvalid
		}
		scope["platform"] = h.Platform
	}
	if h.View != "" {
		if !slices.Contains([]string{"Overview", "Logs", "Events", "YAML", "Workspace"}, h.View) || h.View == "Logs" && (p == nil || p.Kind != "Pod" || p.APIVersion != "v1") {
			return inv.ErrInvalid
		}
		scope["view"] = h.View
	}
	if h.Container != "" {
		if p == nil || p.Kind != "Pod" || p.APIVersion != "v1" || !containerName.MatchString(h.Container) {
			return inv.ErrInvalid
		}
		scope["container"] = "selected-container"
	}
	if h.Window != "" {
		d := map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour}[h.Window]
		if d == 0 || q.reviewedAt.IsZero() || p == nil || p.APIVersion != "v1" || (p.Kind != "Pod" && p.Kind != "Node") {
			return inv.ErrInvalid
		}
		scope["windowStart"] = q.reviewedAt.Add(-d)
		scope["windowEnd"] = q.reviewedAt
	}
	return nil
}
