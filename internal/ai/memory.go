/*
Purpose: Choose checked historical exchanges for one conversation.
Used by: KubeSift Ask AI.
Responsibilities: Keep segment boundaries local and trim complete pairs to the encoded request limit.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"regexp"
	"slices"
	"strings"
)

type memoryKey [32]byte

func memoryKeyFor(b binding, model string, scope *inv.Scope, routes string) memoryKey {
	b.identity.SnapshotID = ""
	b.route.Revision = ""
	data, _ := json.Marshal([]any{b.identity, b.endpoint, b.route, model, scope, routes})
	return sha256.Sum256(data)
}

// Only the current segment is eligible. Accepting a change permanently retires the old one,
// including when the new request fails before the first transfer.
type memorySegment struct {
	key memoryKey
	ids map[string]bool
}

func (t *thread) acceptMemory(key memoryKey, id string, reset bool) {
	if reset || t.memory.ids == nil || t.memory.key != key {
		t.memory = memorySegment{key, map[string]bool{}}
	}
	t.memory.ids[id] = true
}
func (t *thread) excludeMemory(id string) {
	// A pending or declined excerpt is ineligible for replay, but a later
	// one-time grant in the same turn still retires its entire segment.
	if _, present := t.memory.ids[id]; present {
		clear(t.memory.ids)
	}
}

type replayWindow struct {
	Pairs   [][2]message
	Omitted int
	Reason  string
}

// Native resource, container and page references are 16 random bytes in hex.
// Omit a whole live exchange if either side echoes a handle. Keep the local
// transcript intact, including its links to the original evidence.
var replayHandle = regexp.MustCompile(`(?i)[0-9a-f]{32}`)
var replayCitation = regexp.MustCompile(`\[E[0-9]+\]|\bE[0-9]+\b`)

func (t *thread) echoesHandle(v Turn) bool {
	rec := t.records[v.RequestID]
	if rec == nil || (!replayHandle.MatchString(v.Answer) && !replayHandle.MatchString(v.Question)) {
		return false
	}
	// Look in the projection, not the Markdown, for token boundaries. A digest
	// in an unrelated question must not by itself make the exchange ineligible.
	for _, ev := range rec.evidence {
		for _, token := range replayHandle.FindAllString(ev.Body, -1) {
			if strings.Contains(v.Answer, token) || strings.Contains(v.Question, token) {
				return true
			}
		}
	}
	return false
}

func (t *thread) replay(key memoryKey, reset bool) replayWindow {
	var w replayWindow
	for i := len(t.Turns) - 1; i >= 0; i-- {
		v := t.Turns[i]
		switch {
		case reset:
			w.Reason = "Earlier messages excluded"
		case t.memory.key != key || !t.memory.ids[v.RequestID]:
			w.Reason = "Context changed or access was limited"
		case v.Status != "complete" || v.Answer == "":
			w.Reason = "Incomplete reply"
		case len(w.Pairs) >= 6:
			w.Reason = "Six recent exchanges"
		case v.Run != nil && t.echoesHandle(v):
			w.Reason = "Earlier exchange contained a read reference"
		default:
			label := "Historical answer"
			markers := citation
			if r := v.Run; r != nil {
				markers = replayCitation
				if r.Partial {
					label += " (incomplete coverage)"
				}
				if r.Unverified {
					label += " (unverified)"
				}
			}
			w.Pairs = append(w.Pairs, [2]message{{"user", markers.ReplaceAllString(v.Question, "")}, {"assistant", label + "\n" + markers.ReplaceAllString(v.Answer, "")}})
			continue
		}
		w.Omitted++
	}
	slices.Reverse(w.Pairs)
	return w
}

var requestLimit = errors.New("Shorten the question or narrow the scope to fit the 64 KiB request limit.")

func fitRound(a providerAdapter, ep Endpoint, r modelRound, w replayWindow) (prepared, replayWindow, error) {
	current := r.Messages
	for {
		r.Messages = make([]message, 0, len(current)+2*len(w.Pairs))
		for _, pair := range w.Pairs {
			r.Messages = append(r.Messages, pair[:]...)
		}
		r.Messages = append(r.Messages, current...)
		p, e := a.encode(ep, r)
		if e != nil {
			return prepared{}, w, e
		}
		if len(p.body) <= maxRequest {
			for _, pair := range w.Pairs {
				if checkText(pair[0].Content) != nil || checkText(pair[1].Content) != nil {
					return prepared{}, w, unsafeText
				}
			}
			if e = safeJSON(p.body, "", true); e != nil {
				return prepared{}, w, e
			}
			p.omitted = w.Omitted
			return p, w, nil
		}
		if len(w.Pairs) == 0 {
			return prepared{}, w, requestLimit
		}
		w.Pairs = w.Pairs[1:]
		w.Omitted++
		w.Reason = "Request size limit"
	}
}
