/*
Purpose: Select bounded diagnostic text from a private native capture.
Used by: The Sift excerpt review and each subsequent provider submission.
Responsibilities: Screen the complete source and bind the displayed bytes to one run.
Important: Never infer permission from a read or an action.
*/
package ai

import (
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

type ExcerptPreview struct {
	Unavailable bool   `json:"unavailable,omitempty"`
	EventItems  []int  `json:"eventItems,omitempty"`
	ID          string `json:"id"`
	Evidence    string `json:"evidence"`
	Source      string `json:"source"`
	Target      string `json:"target"`
	At          string `json:"at"`
	Model       string `json:"model"`
	Destination string `json:"destination"`
	Item        int    `json:"item"`
	First       int    `json:"first"`
	Last        int    `json:"last"`
	Lines       int    `json:"lines"`
	Text        string `json:"text"`
	Truncated   bool   `json:"truncated"`
}

type excerptSource struct {
	snapshot inv.Snapshot
	target   kube.ResourceRef
}

type excerptGrant struct {
	preview           ExcerptPreview
	source, displayed [32]byte
}

var bearerContinuation = regexp.MustCompile(`(?i)\bbearer[ \t]*$`)
var ambiguousCredential = regexp.MustCompile(`(?i)(-----BEGIN|-----END|\bstringData["']?\s*:|[=:]\s*["']?[|>]?[-+]?\s*$|\\$)`)
var timestampPrefix = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\S+\s+`)

// Replace entire credential lines, including the second line of a split
// bearer value. Never attempt to infer where a key or multiline scalar ends.
func screenExcerpt(source string, first, last int) (ExcerptPreview, error) {
	var p ExcerptPreview
	if len(source) > 16384 || !utf8.ValidString(source) || first < 1 || last < first || secretKind.MatchString(source) && dataField.MatchString(source) || strings.Contains(source, "-----BEGIN") || strings.Contains(source, "-----END") {
		return p, unsafeText
	}
	source = strings.ReplaceAll(source, "\r\n", "\n")
	for _, r := range source {
		if unicode.IsControl(r) && r != '\n' && r != '\t' || unicode.Is(unicode.Cf, r) {
			return p, unsafeText
		}
	}
	lines := strings.Split(strings.TrimSuffix(source, "\n"), "\n")
	if first > len(lines) {
		return p, reviewAgain
	}
	continued := false
	for i, line := range lines {
		clean := strings.TrimSpace(timestampPrefix.ReplaceAllString(line, ""))
		split := bearerContinuation.MatchString(clean)
		if continued && (clean == "" || split) {
			return p, unsafeText
		}
		if !continued && !split && !credentialPattern.MatchString(clean) {
			if unsafeTail.MatchString(clean) {
				return p, unsafeText
			}
			continue
		}
		if strings.ContainsAny(clean, "|>#") || ambiguousCredential.MatchString(clean) || strings.Count(clean, "\"")%2 == 1 || strings.Count(clean, "'")%2 == 1 {
			return p, unsafeText
		}
		lines[i] = "[redacted]"
		continued = split
	}
	if continued {
		return p, unsafeText
	}
	last = min(len(lines), last)
	end := min(last, first+19)
	text := strings.Join(lines[first-1:end], "\n")
	p.Truncated = end < last || len(text) > 4096
	if len(text) > 4096 {
		text = text[:4096]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	if strings.TrimSpace(text) == "" || checkText(text) != nil || unsafeTail.MatchString(text) {
		return ExcerptPreview{}, unsafeText
	}
	p.First, p.Last, p.Lines, p.Text = first, last, len(lines), text
	return p, nil
}

func (w *agentWorker) selectExcerpt(r *record, evidence string, item, first, last int) (excerptGrant, error) {
	s, ok := r.sources[evidence]
	ev := r.evidence[evidence]
	text, identity, found := s.snapshot.Diagnostic(item)
	if !ok || !found || ev.ID != evidence || s.snapshot.Result.ID != evidence || ev.Target != s.snapshot.Target || s.snapshot.Local != ev.Local || len(r.steps) == 0 {
		return excerptGrant{}, reviewAgain
	}
	p, e := screenExcerpt(text, first, last)
	if e != nil {
		return excerptGrant{}, e
	}
	p.Item, p.Evidence, p.Source, p.Target, p.At = item, evidence, ev.Source, ev.Target, ev.At
	// Only sibling events from this immutable capture are eligible. The
	// selected item is always screened again before issuing its own ID.
	if s.snapshot.Local == "" {
		for i := range s.snapshot.Result.Items {
			source, _, ok := s.snapshot.Diagnostic(i + 1)
			if !ok {
				continue
			}
			if _, err := screenExcerpt(source, 1, 20); err == nil {
				p.EventItems = append(p.EventItems, i+1)
			}
		}
	}
	p.Model, p.Destination = w.q.Model, r.steps[0].Destination
	p.Truncated = p.Truncated || ev.Partial
	raw, e := json.Marshal([]any{w.q.ThreadID, w.id, w.q.Scope, w.b.route, w.b.endpoint, s.target, identity, text, p})
	if e != nil {
		return excerptGrant{}, reviewAgain
	}
	return excerptGrant{p, sha256.Sum256(raw), sha256.Sum256([]byte(p.Text))}, nil
}
