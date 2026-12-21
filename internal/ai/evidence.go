/*
Purpose: Keep inspection reuse and source checks local to an investigation.
Used by: The Sift tool loop.
Responsibilities: Reuse complete in-scope observations and flag explicit citation conflicts.
Important: A matching kind is not proof that the accompanying claim is true.
*/
package ai

import (
	"fmt"
	"regexp"
	"strings"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

type inspection struct {
	target  kube.ResourceRef
	section string
}

// Resolve references and validate the selection before consulting this map.
// Never reuse an approval, a name-only lookup, or a live diagnostic source.
func (w *agentWorker) reusable(r inv.Read, approved bool) bool {
	return !approved && r.Action == "inspect" && (r.Section == "overview" || r.Section == "relationships") &&
		r.Target.UID != "" && w.registry.sourceID(r.Action) == "native"
}

func (w *agentWorker) recordKind(id, kind string) {
	if id == "" || kind == "" {
		return
	}
	if w.kinds == nil {
		w.kinds = make(map[string]string)
	}
	w.kinds[id] = kind
}

func (w *agentWorker) remember(r inv.Read, result inv.Result, approved bool) {
	w.recordKind(result.ID, r.Target.Kind)
	if (r.Action == "inspect" || r.Action == "list") && w.registry.sourceID(r.Action) == "native" {
		w.network.record(r.Target.Kind, result)
	}
	// Later inspections can depend on the current Service selector and
	// newly observed Pod identities. Recompute those comparisons on demand.
	if r.Action == "inspect" && r.Target.Kind == "Service" && (r.Section == "overview" || r.Section == "relationships") {
		for k := range w.inspections {
			if k.target.Kind == "Service" || k.target.Kind == "Pod" || k.target.Kind == "EndpointSlice" {
				delete(w.inspections, k)
			}
		}
	}
	if r.Target.Kind == "Pod" && (r.Action == "list" || r.Action == "inspect") {
		for k := range w.inspections {
			if k.target.Kind == "EndpointSlice" {
				delete(w.inspections, k)
			}
		}
	}
	if w.reusable(r, approved) && !result.Partial && result.Gap == "" {
		if w.inspections == nil {
			w.inspections = make(map[inspection]string)
		}
		w.inspections[inspection{r.Target, r.Section}] = result.ID
	}
}

var citationGroup = regexp.MustCompile(`\[E[0-9]+\]([ \t]*\[E[0-9]+\])*`)
var kindWord = regexp.MustCompile(`\b[A-Z][A-Za-z0-9]*\b`)
var clauseBreak = regexp.MustCompile(`[;\n]|[.?!][ \t\r]+`)

// Check only explicit kinds observed during the run, in the clause directly
// before a group of citations. Do not infer a kind from arbitrary prose.
func citationConflict(answer string, kinds map[string]string) bool {
	known := make(map[string]string, len(kinds))
	for _, kind := range kinds {
		known[kind] = kind
	}
	start := 0
	for _, loc := range citationGroup.FindAllStringIndex(answer, -1) {
		// Citations may follow sentence punctuation. Keep dots inside names.
		clause := strings.TrimRight(answer[start:loc[0]], " \t\r\n.?!;")
		if boundaries := clauseBreak.FindAllStringIndex(clause, -1); len(boundaries) > 0 {
			clause = clause[boundaries[len(boundaries)-1][1]:]
		}
		start = loc[1]
		refs := citation.FindAllStringSubmatch(answer[loc[0]:loc[1]], -1)
		named, matched := false, false
		for _, word := range kindWord.FindAllString(clause, -1) {
			kind := known[word]
			if kind == "" {
				kind = known[strings.TrimSuffix(word, "s")]
			}
			if kind == "" {
				continue
			}
			named = true
			for _, ref := range refs {
				if kinds[ref[1]] == kind {
					matched = true
					break
				}
			}
		}
		if named && !matched {
			return true
		}
	}
	return false
}

// Keep the scope of the conclusion visible even for answers whose wording
// does not match a known overclaim. Only cite projected, per-object facts.
type networkEvidence struct {
	ingress, service, slice bool
	ports                   []string
	selector                string
}

func (n *networkEvidence) record(kind string, result inv.Result) {
	switch kind {
	case "Ingress":
		n.ingress = true
	case "Service":
		n.service = true
	case "EndpointSlice":
		n.slice = true
	default:
		return
	}
	// Incomplete reads still constrain traffic claims. Quote facts only from
	// a complete observation with a local evidence link.
	if result.Gap != "" || result.Partial || result.ID == "" {
		return
	}
	for _, item := range result.Items {
		if kind == "Service" && item["selectorKeys"] != nil {
			n.selector = result.ID
		}
		if len(n.ports) >= 4 {
			continue
		}
		port, ok := item["port"].(int32)
		if !ok || port < 1 || port > 65535 {
			continue
		}
		text := fmt.Sprintf("%s %d", kind, port)
		switch protocol := fmt.Sprint(item["protocol"]); protocol {
		case "TCP", "UDP", "SCTP":
			text += "/" + protocol
		}
		n.ports = append(n.ports, text+" ["+result.ID+"]")
	}
}

func (n networkEvidence) relevant() bool { return n.ingress && n.service || n.slice }

func (n networkEvidence) note() string {
	parts := []string{}
	if len(n.ports) > 0 {
		parts = append(parts, "Reported ports include "+strings.Join(n.ports, ", ")+".")
	}
	if n.selector != "" {
		parts = append(parts, "The selector count ["+n.selector+"] alone cannot confirm which Pods match.")
	}
	parts = append(parts, "Configuration and readiness cannot establish HTTP reachability or explain intermittent errors on their own.")
	return "\n\n" + strings.Join(parts, " ")
}

var uncertainTraffic = regexp.MustCompile(`\b(cannot|can.t|couldn.t|unable|whether|if|no evidence|not (?:verify|confirm|prove|establish|know))\b`)
var healthyTraffic = regexp.MustCompile(`(?i)\b(?:(?:traffic (?:path|chain|flow)|(?:request |routing )?path|routing|end.to.end traffic|http (?:traffic|reachability|requests?)) (?:is|are|looks|appears|seems) (?:currently |now |intact and |to be )*(?:healthy|working|successful|verified|confirmed)|traffic is (?:flowing|being routed|reaching)|requests are (?:succeeding|reaching))\b`)

func (n networkEvidence) overclaim(text string) bool {
	if !n.ingress && !n.slice && !n.service {
		return false
	}
	for _, clause := range clauseBreak.Split(strings.ToLower(strings.ReplaceAll(text, "**", "")), -1) {
		if loc := healthyTraffic.FindStringIndex(clause); loc != nil && !uncertainTraffic.MatchString(clause[:loc[0]]) {
			return true
		}
	}
	return false
}
