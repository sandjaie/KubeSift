/*
Purpose: Exercise the same read contract with two isolated sources.
Used by: KubeSift Ask AI.
Responsibilities: Reject incomplete batches and keep routes, evidence IDs and cancellation local.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

type simulatedSource struct {
	*agentFixtureAccess
	result  string
	failure error
}

func (s *simulatedSource) Read(ctx context.Context, run *inv.Run, r inv.Read) (inv.Snapshot, error) {
	s.reads.Add(1)
	snap := inv.Snapshot{Local: "local-only"}
	if s.failure != nil {
		return snap, s.failure
	}
	if r.Action == "inspect" {
		snap.Target = strings.TrimPrefix(r.Target.Namespace+"/"+r.Target.Name, "/")
	}
	dec := json.NewDecoder(strings.NewReader(s.result))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snap.Result); err != nil || dec.Decode(new(any)) != io.EOF {
		return snap, invalidResult
	}
	return snap, nil
}

func TestRegistryBatch(t *testing.T) {
	_, _, f, q := agentFixture(t)
	registry := nativeRegistry(f)
	first := modelCall{"one", "discover", []byte("{}")}
	for _, bad := range []modelCall{first, {"two", "shell", []byte("{}")}, {"two", "list", []byte(`{"source":"changed"}`)}, {"two", "inspect", []byte(`{"ref":"../outside"}`)}} {
		if reads, e := registry.validate([]modelCall{first, bad}, 8); e == nil || len(reads) != 0 {
			t.Fatal(bad)
		}
	}
	reads, e := registry.validate([]modelCall{first}, 1)
	if e != nil || len(reads) != 1 {
		t.Fatal(e)
	}
	if _, e = registry.validate([]modelCall{first}, 7); e != repeatedCall {
		t.Fatal(e)
	}
	if f.reads.Load() != 0 {
		t.Fatal("unexpected source call")
	}
	if _, e = inv.NewRun(q.Scope).Check(inv.Read{Action: "inspect", Ref: "unknown"}); e == nil {
		t.Fatal("unknown reference")
	}
}

func TestRegistrySource(t *testing.T) {
	_, _, native, q := agentFixture(t)
	q.Scope.Selection = &kube.ResourceRef{APIVersion: "v1", Kind: "Pod", Namespace: "shop", Name: "pod", UID: "uid", Connection: q.Scope.Connection}
	alt := &simulatedSource{agentFixtureAccess: &agentFixtureAccess{}, result: `{"at":"2026-12-16T09:00:00Z","evidence":"E999","items":[]}`}
	for _, src := range []struct {
		id     string
		reader readSource
	}{{"native", native}, {"fixture", alt}} {
		reg := newRegistry(src.id, src.reader)
		run := inv.NewRun(q.Scope)
		calls := []modelCall{{"a", "discover", []byte("{}")}, {"b", "inspect", []byte(`{"ref":"selected"}`)}}
		reads, e := reg.validate(calls, 8)
		if e != nil {
			t.Fatal(e)
		}
		for i, r := range reads {
			d, e := run.Check(r)
			if e != nil || d.NeedsApproval {
				t.Fatal(e)
			}
			if i == 1 && src.id == "fixture" {
				alt.result = `{"at":"2026-12-16T09:00:00Z","source":"forged","evidence":"E999","items":[{"reason":"OOMKilled"}]}`
			}
			snap, e := reg.execute(t.Context(), run, d.Read)
			if e != nil || snap.Result.ID != []string{"E1", "E2"}[i] || !strings.Contains(snap.Result.Source, r.Action) || reg.sourceID(r.Action) != src.id {
				t.Fatal(snap.Result, e)
			}
			if src.id == "fixture" && (snap.Result.At.IsZero() || i == 1 && snap.Target != "shop/pod") {
				t.Error("missing source metadata")
			}
			data, err := inv.Project(snap)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "local-only") || strings.Contains(string(data), "forged") {
				t.Fatal("disclosure")
			}
		}
	}
	if native.reads.Load() != 2 || alt.reads.Load() != 2 {
		t.Fatal("source switched")
	}
	reg := newRegistry("fixture", alt)
	run := inv.NewRun(q.Scope)
	for _, raw := range []string{`{"kind":"forged","items":[],"at":"2026-12-16T09:00:00Z"}`, `{"command":"unsafe","items":[],"at":"2026-12-16T09:00:00Z"}`, `{"items":[]}`, `{"at":"2026-12-16T09:00:00Z","items":[{"command":"unsafe"}]}`, `{"at":"2026-12-16T09:00:00Z","items":[{"reason":"free text"}]}`, `{"at":"2026-12-16T09:00:00Z","items":[{"reason":"` + strings.Repeat("x", 8200) + `"}]}`} {
		alt.result = raw
		read := inv.Read{Action: "inspect", Target: *q.Scope.Selection}
		if _, e := reg.execute(t.Context(), run, read); e == nil {
			t.Fatal("open result")
		}
	}
	alt.result = `{"items":[],"at":"2026-12-16T09:00:00Z"}`
	if _, e := reg.execute(t.Context(), run, inv.Read{Action: "inspect"}); e != invalidResult {
		t.Fatal("missing target")
	}
	alt.failure = errors.New("local-only")
	if _, e := reg.execute(t.Context(), run, inv.Read{Action: "inspect"}); e == nil || strings.Contains(e.Error(), "local-only") {
		t.Fatal("source failure")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	before := alt.reads.Load()
	if _, e := reg.execute(ctx, run, inv.Read{Action: "discover"}); e == nil || alt.reads.Load() != before || native.reads.Load() != 2 {
		t.Fatal("cancelled or fallback read")
	}
}
