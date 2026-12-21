/*
Purpose: Bind reviewed read capabilities to a source for one turn.
Used by: KubeSift Ask AI.
Responsibilities: Admit complete batches and issue local evidence IDs without allowing model-directed routing.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/operation"
)

var invalidResult = errors.New("The read source returned an invalid result. Coverage is incomplete.")

type readSource interface {
	Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error)
}

type toolEntry struct {
	definition inv.Definition
	source     string
	reader     readSource
}

type toolRegistry struct {
	operator bool
	actions  []string
	entries  []toolEntry
	seen     map[string]bool
	sequence int
}

func nativeRegistry(access AgentAccess) *toolRegistry { return newRegistry("native", access) }

func newRegistry(id string, reader readSource) *toolRegistry {
	r := &toolRegistry{seen: make(map[string]bool)}
	if id != "" && reader != nil {
		for _, d := range inv.Definitions() {
			r.entries = append(r.entries, toolEntry{d, id, reader})
		}
	}
	return r
}

func (r *toolRegistry) definitions() []inv.Definition {
	var defs []inv.Definition
	for _, entry := range r.entries {
		d := entry.definition
		d.Schema = slices.Clone(d.Schema)
		defs = append(defs, d)
	}
	return defs
}

func (r *toolRegistry) entry(name string) toolEntry {
	for _, e := range r.entries {
		if e.definition.Name == name {
			return e
		}
	}
	return toolEntry{}
}
func (r *toolRegistry) sourceID(name string) string { return r.entry(name).source }

func (r *toolRegistry) routes() string {
	var key strings.Builder
	for _, e := range r.entries {
		fmt.Fprintf(&key, "%s=%s;", e.definition.Name, e.source)
	}
	if r.canPropose() {
		if slices.Contains(r.actionNames(), "scale") {
			key.WriteString("propose_scale=native;")
		}
		key.WriteString("propose_change=native:" + strings.Join(r.actionNames(), ",") + ";")
	}
	if r.nativeOnly() {
		key.WriteString("request_excerpt=native;")
	}
	return key.String()
}

func (r *toolRegistry) validate(calls []modelCall, remaining int) ([]inv.Read, error) {
	batch := make(map[string]bool, len(calls))
	reads := make([]inv.Read, 0, len(calls))
	for _, c := range calls {
		if r.seen[c.ID] || batch[c.ID] {
			return nil, repeatedCall
		}
		if r.sourceID(c.Name) == "" {
			return nil, invalidCall
		}
		read, err := inv.Parse(inv.Call(c))
		if err != nil {
			return nil, invalidCall
		}
		batch[c.ID] = true
		reads = append(reads, read)
	}
	if len(reads) > remaining {
		return nil, agentLimit
	}
	for id := range batch {
		r.seen[id] = true
	}
	return reads, nil
}

func (r *toolRegistry) execute(ctx context.Context, run *inv.Run, read inv.Read) (inv.Snapshot, error) {
	e := r.entry(read.Action)
	if e.reader == nil || ctx.Err() != nil {
		return inv.Snapshot{}, inv.ErrStale
	}
	s, err := e.reader.Read(ctx, run, read)
	if err != nil || ctx.Err() != nil {
		return inv.Snapshot{}, inv.ErrStale
	}
	if s.LocalBytes() > 16384 || len(s.Target) > 4096 || len(s.Result.Items) > 50 {
		return inv.Snapshot{}, unsafeText
	}
	// Native readers construct the reviewed fields locally. Other sources must
	// satisfy a closed result contract before any field enters a projection.
	if e.source != "native" {
		if s.Result.At.IsZero() || !inv.ValidAlternateResult(read.Action, s.Result) {
			return inv.Snapshot{}, invalidResult
		}
		if read.Action == "inspect" {
			target := strings.TrimPrefix(read.Target.Namespace+"/"+read.Target.Name, "/")
			if read.Target.Name == "" || s.Target != target {
				return inv.Snapshot{}, invalidResult
			}
		}
	}
	if s.Result.Gap != "" {
		s.Result.Partial = true
	}
	r.sequence++
	s.Result.ID = fmt.Sprintf("E%d", r.sequence)
	s.Result.Source = read.Action
	return s, nil
}

func (r *toolRegistry) fresh() *toolRegistry {
	return &toolRegistry{entries: r.entries, operator: r.operator, actions: slices.Clone(r.actions), seen: map[string]bool{}}
}

type batch struct {
	Excerpt  *excerptRequest
	Reads    []inv.Read
	Proposal *Proposal
}

func (r *toolRegistry) canPropose() bool {
	return r.operator && r.nativeOnly()
}
func (r *toolRegistry) nativeOnly() bool {
	if len(r.entries) == 0 {
		return false
	}
	for _, entry := range r.entries {
		if entry.source != "native" {
			return false
		}
	}
	return true
}

func (r *toolRegistry) admit(run *inv.Run, calls []modelCall, remaining int) (batch, error) {
	if len(calls) == 1 && calls[0].Name == excerptName && r.nativeOnly() {
		c := calls[0]
		if r.seen[c.ID] {
			return batch{}, repeatedCall
		}
		q, e := parseExcerpt(c)
		if e != nil {
			return batch{}, e
		}
		if remaining < 1 {
			return batch{}, agentLimit
		}
		r.seen[c.ID] = true
		return batch{Excerpt: &q}, nil
	}
	if len(calls) == 1 && isProposal(calls[0].Name) && r.canPropose() {
		c := calls[0]
		if r.seen[c.ID] {
			return batch{}, repeatedCall
		}
		p, e := parseProposal(c)
		if e == nil && !slices.Contains(r.actionNames(), p.Action) {
			return batch{}, invalidCall
		}
		if e != nil {
			return batch{}, e
		}
		if remaining < 1 {
			return batch{}, agentLimit
		}
		// Reject an unresolved scale before recording the call or replaying its
		// arguments. The review path rechecks the pinned identity on dispatch.
		if p.Action == "scale" {
			ref, err := run.ActionRef(p.Ref)
			if err != nil || !operation.SupportsWorkloadAction("scale", ref) {
				return batch{}, badScaleTarget
			}
		}
		r.seen[c.ID] = true
		return batch{Proposal: &p}, nil
	}
	// Decisions have no read entry. The read validator rejects mixed batches
	// without consuming any of their call IDs.
	reads, e := r.validate(calls, remaining)
	return batch{Reads: reads}, e
}

func (r *toolRegistry) actionNames() []string {
	if r.actions == nil {
		return proposalActions
	}
	return r.actions
}
