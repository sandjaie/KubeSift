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
)

const proposalName = "propose_change"

var proposalDefinition = inv.Definition{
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
			"action":{"type":"string","enum":["scale","restart","rollback","delete"]},
			"ref":{"type":"string","pattern":"^(selected|[a-f0-9]{32})$"},
			"replicas":{"type":"integer","minimum":0,"maximum":2147483647},
			"revision":{"type":"integer","minimum":1}
		}
	}`),
}

type Proposal struct {
	Goal, Reason, Action, Ref string
	Steps                     []string
	Current                   int
	Replicas                  *int32
	Revision                  *int64
}

var proposalRef = regexp.MustCompile(`^(selected|[a-f0-9]{32})$`)
var proposalID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
var commandText = regexp.MustCompile("(?i)[[:cntrl:]`$;|<>\\\\]|&&|://|www\\.|\\b(?:javascript:|file:|data:|kubectl|bash|zsh|powershell|curl|wget|sudo|sh|exec|oc|helm)\\s")

func summaryOK(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !commandText.MatchString(s) && checkText(s) == nil
}

func parseProposal(c modelCall) (Proposal, error) {
	raw := c.Arguments
	if c.Name != proposalName || !proposalID.MatchString(c.ID) || checkText(c.ID) != nil || len(raw) > 8192 || safeJSON(raw, "", true) != nil || !json.Valid(raw) {
		return Proposal{}, invalidCall
	}
	// Decode by exact key. Struct unmarshalling alone folds case and accepts duplicate fields.
	var p Proposal
	fields := map[string]any{"goal": &p.Goal, "steps": &p.Steps, "current": &p.Current, "reason": &p.Reason, "ref": &p.Ref, "action": &p.Action, "replicas": &p.Replicas, "revision": &p.Revision}
	d := json.NewDecoder(bytes.NewReader(raw))
	if first, e := d.Token(); e != nil || first != json.Delim('{') {
		return Proposal{}, invalidCall
	}
	for d.More() {
		token, e := d.Token()
		k, ok := token.(string)
		var value json.RawMessage
		if e != nil || !ok || fields[k] == nil || d.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, fields[k]) != nil {
			return Proposal{}, invalidCall
		}
		delete(fields, k)
	}
	if fields["current"] != nil || p.Current < 0 || p.Current >= len(p.Steps) || len(p.Steps) > 12 || !summaryOK(p.Goal, 512) || !summaryOK(p.Reason, 512) || !proposalRef.MatchString(p.Ref) {
		return Proposal{}, invalidCall
	}
	for _, s := range p.Steps {
		if !summaryOK(s, 256) {
			return Proposal{}, invalidCall
		}
	}
	switch p.Action {
	case "scale":
		if p.Replicas == nil || *p.Replicas < 0 {
			return Proposal{}, invalidCall
		}
	case "rollback", "delete", "restart":
	default:
		return Proposal{}, invalidCall
	}
	if p.Replicas != nil && p.Action != "scale" || p.Revision != nil && (p.Action != "rollback" || *p.Revision < 1) {
		return Proposal{}, invalidCall
	}
	return p, nil
}
