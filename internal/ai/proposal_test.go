/*
Purpose: Check proposal admission across streaming providers.
Used by: Sift regression tests.
Responsibilities: Reject mixed and incomplete batches before dispatch.
Important: Use synthetic model replies only.
*/
package ai

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/kube"
)

func checkoutRef(s inv.Scope) *kube.ResourceRef {
	return &kube.ResourceRef{Connection: s.Connection, APIVersion: "apps/v1", Kind: "Deployment", Namespace: s.Namespace, Name: "checkout", UID: "original"}
}

const scaleArgs = `{"goal":"Restore checkout","steps":["Scale checkout","Check available replicas"],"current":0,"reason":"Two replicas requested","action":"scale","ref":"selected","replicas":2}`

func proposalStream(p Provider, args string, mixed bool) string {
	var out strings.Builder
	calls := []modelCall{{"change", "propose_change", []byte(args)}}
	if mixed {
		calls = append([]modelCall{{"read", "discover", []byte("{}")}}, calls...)
	}
	if p == "claude" {
		out.WriteString("data: {\"type\":\"message_start\"}\n\n")
	}
	for i, c := range calls {
		if p == "claude" {
			fmt.Fprintf(&out, "data: "+`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":%q,"name":%q,"input":{}}}`+"\n\n", i, c.ID, c.Name)
		}
		n := len(c.Arguments) / 2
		for _, part := range []string{string(c.Arguments[:n]), string(c.Arguments[n:])} {
			raw, _ := json.Marshal(part)
			if p == "claude" {
				fmt.Fprintf(&out, "data: "+`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`+"\n\n", i, raw)
			} else {
				fmt.Fprintf(&out, "data: "+`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":%q,"function":{"name":%q,"arguments":%s}}]}}]}`+"\n\n", i, c.ID, c.Name, raw)
				c.ID, c.Name = "", ""
			}
		}
		if p == "claude" {
			fmt.Fprintf(&out, "data: "+`{"type":"content_block_stop","index":%d}`+"\n\n", i)
		}
	}
	if p == "claude" {
		out.WriteString(claudeCall[strings.Index(claudeCall, `data: {"type":"message_delta"`):])
	} else {
		out.WriteString(`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
	}
	return out.String()
}

func TestOperatorBatch(t *testing.T) {
	_, _, f, q := agentFixture(t)
	q.Scope.Selection = checkoutRef(q.Scope)
	run := inv.NewRun(q.Scope)
	reg := nativeRegistry(f)
	original := reg.routes()
	reg.operator = true
	if reg.fresh().routes() == original || reg.fresh().routes() != reg.routes() {
		t.Fatal("operator capability was not pinned")
	}
	for _, p := range []Provider{"claude", "openai", "openrouter"} {
		t.Run(string(p), func(t *testing.T) {
			r := reg.fresh()
			admit := func(raw string, mode roundMode) (batch, error) {
				reply, e := decodeResponse(strings.NewReader(raw), p, mode, "synthetic", nil)
				if e != nil {
					return batch{}, e
				}
				return r.admit(run, reply.Calls, 8)
			}
			valid := proposalStream(p, scaleArgs, false)
			for _, raw := range []string{proposalStream(p, scaleArgs, true), valid[:len(valid)-12], proposalStream(p, scaleArgs+"x", false), proposalStream(p, strings.Repeat(" ", 8192)+scaleArgs, false)} {
				if got, e := admit(raw, roundTools); e == nil || len(got.Reads) != 0 || got.Proposal != nil || len(r.seen) != 0 {
					t.Fatal("invalid batch admitted or consumed an ID", e)
				}
			}
			if _, e := admit(valid, roundFinal); e == nil {
				t.Fatal("proposal on final round")
			}
			got, e := admit(valid, roundTools)
			if e != nil || len(got.Reads) != 0 || got.Proposal == nil || *got.Proposal.Replicas != 2 {
				t.Fatal("single decision", e)
			}
			if _, e := admit(valid, roundTools); e != repeatedCall {
				t.Fatal("reused ID", e)
			}
			if f.reads.Load() != 0 {
				t.Fatal("unexpected dispatch")
			}
		})
	}
	for _, r := range []*toolRegistry{reg, nativeRegistry(f), newRegistry("fixture", f)} {
		for _, remaining := range []int{0, 1} {
			round, e := liveRound(q, r, nil, remaining)
			if e != nil {
				t.Fatal(e)
			}
			found := false
			for _, tool := range round.Tools {
				if tool.Name == "propose_change" {
					found = true
				}
			}
			if found != (remaining == 1 && r == reg) {
				t.Fatal("wrong tool availability")
			}
		}
	}
	for _, bad := range []string{`"replicas":-1`, `"replicas":null`, `"replicas":1,"replicas":2`, `"replicas":1,"Goal":"new"`, `"replicas":1,"approved":true`, `"revision":1`, `"replicas":1,"current":0`} {
		if _, e := parseProposal(modelCall{"id", "propose_change", []byte(strings.Replace(scaleArgs, `"replicas":2`, bad, 1))}); e == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"kubectl delete pods", "curl https://example.org", "Bearer example", "$(sh)", ""} {
		if _, e := parseProposal(modelCall{"id", "propose_change", []byte(strings.Replace(scaleArgs, "Restore checkout", bad, 1))}); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestSiftConfigurationProposal(t *testing.T) {
	edit := strings.Replace(scaleArgs, `"scale","ref":"selected","replicas":2`, `"edit","ref":"selected","changes":[{"path":"/spec/image","json":"\"demo:v2\""}]`, 1)
	create := strings.Replace(edit, `"edit","ref":"selected"`, `"create","ref":"new","kind":"Widget","apiVersion":"review.test/v1","name":"demo","namespace":"shop"`, 1)
	for i, text := range []string{edit, create, strings.Replace(edit, "edit", "apply", 1), strings.Replace(edit, "/spec/image", "/metadata/uid", 1), strings.Replace(edit, "/spec/image", "/status", 1), strings.Replace(edit, "/spec/image", "/spec/../status", 1), strings.Replace(create, "shop", "../shop", 1), strings.Replace(create, "Widget", "Secret", 1)} {
		_, e := parseProposal(modelCall{"id", proposalName, []byte(text)})
		if (i < 3) != (e == nil) {
			t.Errorf("case %d: %v", i, e)
		}
	}
}

func TestSiftHelmRoutes(t *testing.T) {
	r := nativeRegistry(&agentFixtureAccess{})
	r.operator = true
	for _, name := range []string{"cordon", "uncordon", "drain", "helm-install", "helm-upgrade", "helm-rollback", "helm-uninstall"} {
		if !strings.Contains(r.fresh().routes(), name) {
			t.Errorf("missing frozen action %s", name)
		}
	}
}

func TestSingleScaleContract(t *testing.T) {
	_, _, f, q := agentFixture(t)
	q.Scope.Selection = checkoutRef(q.Scope)
	run := inv.NewRun(q.Scope)
	reg := nativeRegistry(f)
	reg.operator = true
	call := modelCall{"scale1", scaleName, []byte(`{"ref":"selected","replicas":0}`)}
	for _, bad := range []string{`"replicas":"2"`, `"replicas":-1`, `"replicas":null`, `"replicas":2.5`, `"replicas":2147483648`, `"replicas":1,"replicas":2`, `"replicas":2,"approved":true`, `"replicas":2,"namespace":"other"`, `"replicas":2,"current":0`, `"Replicas":2`, `"ref":"other"`} {
		if _, err := parseProposal(modelCall{"bad", scaleName, []byte(`{"ref":"selected",` + bad + "}")}); err == nil {
			t.Error(bad)
		}
	}
	for _, r := range []*toolRegistry{reg, nativeRegistry(f), newRegistry("fixture", f), reg.fresh()} {
		if r != reg && r.operator {
			r.actions = []string{"restart"}
		}
		for _, remaining := range []int{0, 1} {
			round, err := liveRound(q, r, nil, remaining)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, tool := range round.Tools {
				if tool.Name == scaleName {
					found = true
				}
			}
			if found != (r == reg && remaining == 1) {
				t.Fatal("unexpected scale capability")
			}
			if !found {
				if _, e := r.admit(run, []modelCall{call}, remaining); e == nil {
					t.Fatal("accepted unavailable scale")
				}
			}
		}
	}
	if _, err := reg.admit(run, []modelCall{call, {"read", "discover", []byte("{}")}}, 3); err == nil {
		t.Fatal("mixed actions")
	}
	batch, err := reg.admit(run, []modelCall{call}, 1)
	if err != nil || batch.Proposal.Action != "scale" || *batch.Proposal.Replicas != 0 || f.reads.Load() != 0 {
		t.Fatal(batch, err)
	}
	if _, err := reg.admit(run, []modelCall{call}, 1); err != repeatedCall {
		t.Fatal(err)
	}
}
