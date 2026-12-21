/*
Purpose: Validate an inert plan for one native review.
Used by: Sift's live tool registry.
Responsibilities: Bound the visible sequence and accept inputs only for its current action.
Important: A model cannot supply approval, a connection or an execution route.
*/
package ai

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/operation"
)

const proposalName = "propose_change"
const scaleName = "propose_scale"

// A simple scale needs no model-authored step index or display text.
// Both formats enter the same target resolver and native review.
var scaleDefinition = inv.Definition{
	Name:        scaleName,
	Description: "Propose a single Deployment or StatefulSet replica count for native review. Send alone. Use selected or an object ref from this run.",
	Schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["ref","replicas"],"properties":{"ref":{"type":"string","pattern":"^(selected|[a-f0-9]{32})$"},"replicas":{"type":"integer","minimum":0,"maximum":2147483647}}}`),
}

func isProposal(name string) bool { return name == proposalName || name == scaleName }

// Only fixed local reasons can reach the user or the provider.
type planIssue string

const (
	badFields      planIssue = "The plan has an unexpected, repeated or incorrectly typed field."
	badIndex       planIssue = "The current step must identify one of 1 to 12 steps, starting at index 0."
	badText        planIssue = "Use short plain text for the goal, reason and steps, without commands or formatting."
	badRef         planIssue = "Use selected or an object reference from this investigation."
	badScaleTarget planIssue = "Use a Deployment or StatefulSet selected or resolved in this investigation."
	badCount       planIssue = "The replica count must be a whole number from 0 to 2147483647."
)

func (e planIssue) Error() string {
	return "Sift could not validate the change plan. " + string(e) + " No change from this request was submitted."
}

var proposalActions = []string{"scale", "restart", "rollback", "delete", "edit", "apply", "create", "cordon", "uncordon", "drain", "helm-install", "helm-upgrade", "helm-rollback", "helm-uninstall"}

var proposalDefinition = proposalFor(proposalActions)

func availableActions(s inv.Scope, platform []string) []string {
	var actions []string
	for _, name := range proposalActions {
		switch name {
		case "cordon", "uncordon":
			if !s.ClusterWide && (s.Selection == nil || s.Selection.Kind != "Node" || s.Selection.APIVersion != "v1") {
				continue
			}
		case "helm-install", "helm-upgrade", "helm-rollback", "helm-uninstall":
			if !s.ClusterWide && s.Namespace == "" {
				continue
			}
		case "drain":
			if !s.ClusterWide {
				continue
			}
		}
		actions = append(actions, name)
	}
	return append(actions, platform...)
}

func proposalFor(actions []string) inv.Definition {
	return inv.Definition{
		Name:        proposalName,
		Description: "Propose one change alone. Give the full ordered plan, zero-based current step and reason. Use selected or an in-scope object reference. Supply replicas only for scale, optional revision only for rollback. Requires native review.",
		Schema: json.RawMessage(`{
		"type":"object","additionalProperties":false,
		"required":["goal","steps","current","reason","action","ref"],
		"properties":{
			"goal":{"type":"string","maxLength":512},
			"steps":{"type":"array","minItems":1,"maxItems":12,"items":{"type":"string","maxLength":256}},
			"current":{"type":"integer","minimum":0,"maximum":11},
			"reason":{"type":"string","maxLength":512},
			"action":{"type":"string","enum":` + actionEnum(actions) + `},
			"ref":{"type":"string","pattern":"^(new|project|release|selected|[a-f0-9]{32})$"},
 "apiVersion":{"type":"string"},"kind":{"type":"string"},"namespace":{"type":"string"},"name":{"type":"string"},
 "changes":{"type":"array","maxItems":16,"items":{"type":"object","additionalProperties":false,"required":["path","json"],"properties":{"path":{"type":"string"},"json":{"type":"string"}}}},
			"replicas":{"type":"integer","minimum":0,"maximum":2147483647},
			"revision":{"type":"integer","minimum":1}
		}
	}`),
	}

}

type Proposal struct {
	APIVersion, Kind, Name, Namespace string
	Changes                           []operation.SiftField
	Goal, Reason, Action, Ref         string
	Steps                             []string
	Current                           int
	Replicas                          *int32
	Revision                          *int64
}

var proposalRef = regexp.MustCompile(`^(selected|[a-f0-9]{32})$`)
var proposalID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
var commandText = regexp.MustCompile("(?i)[[:cntrl:]`$;|<>\\\\]|&&|://|www\\.|\\b(?:javascript:|file:|data:|kubectl|bash|zsh|powershell|curl|wget|sudo|sh|exec|oc|helm)\\s")

// Allow the product noun in prose while rejecting Helm commands.
var helmRelease = regexp.MustCompile(`(?i)\bhelm releases?\b`)

func summaryOK(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !commandText.MatchString(helmRelease.ReplaceAllString(s, "release")) && checkText(s) == nil
}

func parseProposal(c modelCall) (Proposal, error) {
	raw := c.Arguments
	if !isProposal(c.Name) || !proposalID.MatchString(c.ID) || checkText(c.ID) != nil || len(raw) > 8192 || safeJSON(raw, "", true) != nil || !json.Valid(raw) {
		return Proposal{}, invalidCall
	}
	// Decode by exact key. Struct unmarshalling alone folds case and accepts duplicate fields.
	var p Proposal
	var changes []json.RawMessage
	fields := map[string]any{"apiVersion": &p.APIVersion, "kind": &p.Kind, "name": &p.Name, "namespace": &p.Namespace, "changes": &changes, "goal": &p.Goal, "steps": &p.Steps, "current": &p.Current, "reason": &p.Reason, "ref": &p.Ref, "action": &p.Action, "replicas": &p.Replicas, "revision": &p.Revision}
	if c.Name == scaleName {
		fields = map[string]any{"ref": &p.Ref, "replicas": &p.Replicas}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if first, e := d.Token(); e != nil || first != json.Delim('{') {
		return Proposal{}, invalidCall
	}
	for d.More() {
		token, e := d.Token()
		k, ok := token.(string)
		var value json.RawMessage
		if e != nil || !ok || fields[k] == nil || d.Decode(&value) != nil {
			return Proposal{}, badFields
		}
		if string(value) == "null" || json.Unmarshal(value, fields[k]) != nil {
			if k == "replicas" {
				return Proposal{}, badCount
			}
			return Proposal{}, badFields
		}
		delete(fields, k)
	}
	if c.Name == scaleName {
		if !proposalRef.MatchString(p.Ref) {
			return Proposal{}, badRef
		}
		if p.Replicas == nil || *p.Replicas < 0 {
			return Proposal{}, badCount
		}
		p.Action = "scale"
		p.Goal = "Scale the workload"
		p.Steps = []string{"Change the desired replica count"}
		p.Reason = "Review the current and proposed replica counts before confirming."
		return p, nil
	}
	named := p.Action == "install-operator" || p.Action == "create-route" || p.Action == "request-project"
	if fields["current"] != nil || p.Current < 0 || p.Current >= len(p.Steps) || len(p.Steps) > 12 {
		return Proposal{}, badIndex
	}
	if !summaryOK(p.Goal, 512) || !summaryOK(p.Reason, 512) {
		return Proposal{}, badText
	}
	if p.Action != "create" && !named && !(p.Action == "delete-project" && p.Ref == "project") && p.HelmAction() == "" && !proposalRef.MatchString(p.Ref) {
		return Proposal{}, badRef
	}
	for _, s := range p.Steps {
		if !summaryOK(s, 256) {
			return Proposal{}, badText
		}
	}
	creating := p.Action == "create"
	for _, k := range []string{"apiVersion", "kind", "namespace", "name"} {
		if (fields[k] == nil) != (creating || (p.HelmAction() != "" || named) && (k == "name" || k == "namespace" && p.Action != "request-project")) {
			return Proposal{}, invalidCall
		}
	}
	if creating && (p.Ref != "new" || !versionName.MatchString(p.APIVersion) || !kindName.MatchString(p.Kind) || !resourceName.MatchString(p.Name) || p.Namespace != "" && !resourceName.MatchString(p.Namespace)) {
		return Proposal{}, invalidCall
	}
	if fields["changes"] == nil && !p.Configuration() {
		return Proposal{}, invalidCall
	}
	for _, item := range changes {
		var f operation.SiftField
		d := json.NewDecoder(bytes.NewReader(item))
		if tok, e := d.Token(); e != nil || tok != json.Delim('{') {
			return Proposal{}, invalidCall
		}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return Proposal{}, invalidCall
			}
			switch key {
			case "path":
				if f.Path != "" || d.Decode(&f.Path) != nil || !summaryOK(f.Path, 512) {
					return Proposal{}, invalidCall
				}
			case "json":
				if f.JSON != "" || d.Decode(&f.JSON) != nil || safeJSON([]byte(f.JSON), "", true) != nil || commandText.MatchString(f.JSON) {
					return Proposal{}, invalidCall
				}
			default:
				return Proposal{}, invalidCall
			}
		}
		p.Changes = append(p.Changes, f)
	}
	if operation.ValidateSiftFields(p.Changes) != nil || p.Kind == "Secret" && len(changes) > 0 {
		return Proposal{}, invalidCall
	}
	switch p.Action {
	case "helm-install", "helm-upgrade", "helm-rollback", "helm-uninstall":
		if p.Ref != "release" || len(p.Name) > 53 || !resourceName.MatchString(p.Name) || !resourceName.MatchString(p.Namespace) || len(p.Namespace) > 63 || strings.Contains(p.Namespace, ".") {
			return Proposal{}, invalidCall
		}
	case "request-project", "create-route", "install-operator":
		if p.Ref != "new" || !resourceName.MatchString(p.Name) || p.Action != "request-project" && !resourceName.MatchString(p.Namespace) {
			return Proposal{}, invalidCall
		}
	case "delete-project", "edit-route", "delete-route", "start-build", "rebuild", "cancel-build", "approve-plan", "remove-subscription", "remove-csv":
	case "scale":
		if p.Replicas == nil || *p.Replicas < 0 {
			return Proposal{}, badCount
		}
	case "rollback", "delete", "restart", "edit", "create", "apply", "cordon", "uncordon", "drain":
	default:
		return Proposal{}, invalidCall
	}
	if p.Replicas != nil && p.Action != "scale" || p.Revision != nil && (p.Action != "rollback" || *p.Revision < 1) {
		return Proposal{}, invalidCall
	}
	return p, nil
}

var versionName = regexp.MustCompile(`^([a-z0-9][a-z0-9.-]{0,252}/)?[a-z][a-z0-9]{0,62}$`)
var resourceName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
var kindName = regexp.MustCompile(`^[A-Za-z][a-zA-Z0-9]{0,127}$`)

func (p Proposal) Configuration() bool {
	return p.Action == "edit" || p.Action == "apply" || p.Action == "create"
}

func (p Proposal) Node() bool {
	return p.Action == "cordon" || p.Action == "uncordon" || p.Action == "drain"
}

func (p Proposal) HelmAction() string {
	switch p.Action {
	case "helm-install":
		return "install"
	case "helm-upgrade":
		return "upgrade"
	case "helm-rollback":
		return "rollback"
	case "helm-uninstall":
		return "uninstall"
	}
	return ""
}

func actionEnum(actions []string) string {
	data, _ := json.Marshal(actions)
	return string(data)
}
