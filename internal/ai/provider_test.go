/*
Purpose: Exercise provider-neutral rounds on both wire protocols.
Used by: KubeSift Ask AI.
Responsibilities: Check correlation, optional usage, ordering and screened output across endpoints.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/iotest"
)

func TestProviderRound(t *testing.T) {
	for _, ep := range []Endpoint{claude, {"claude", "https://gateway.invalid/team", "bearer"}, {"openai", providers["openai"].base, "bearer"}, {"openrouter", "https://gateway.invalid/router", "bearer"}} {
		a, e := adapterFor(ep.Provider)
		if e != nil {
			t.Fatal(e)
		}
		raw, count := agentPair, 2
		if ep.Provider == "claude" {
			raw, count = claudeCall, 1
		}
		decode := func(body string, mode roundMode) (modelReply, error) {
			g := outputGate{key: "local-only"}
			return a.decode(iotest.OneByteReader(strings.NewReader(body)), mode, g.push, func(string) error { t.Error("published intermediate prose"); return nil })
		}
		reply, e := decode(raw, roundTools)
		if e != nil || len(reply.Calls) != count || reply.Calls[0].ID != "first" || reply.Usage != nil || reply.Finish != "tool_calls" {
			t.Fatal(ep.Provider, e)
		}
		step := modelStep{}
		for _, c := range reply.Calls {
			step = append(step, modelResult{c, []byte(`{"items":[]}`)})
		}
		body, e := a.encode(ep, modelRound{Model: "example", System: "ask", Messages: []message{{"user", "hello"}}, Tools: []toolSpec{{"discover", "read", []byte(`{"type":"object","additionalProperties":false}`)}}, Steps: []modelStep{step}, Mode: roundFinal})
		if e != nil || !json.Valid(body.body) || strings.Count(string(body.body), "first") != 2 || strings.Contains(string(body.body), "local-only") {
			t.Fatal(e)
		}
		if r, e := decode(raw, roundFinal); e == nil || len(r.Calls) != 0 {
			t.Fatal("unsolicited final calls")
		}
		if r, e := decode(raw[:len(raw)-8], roundTools); e != incompleteAgent || len(r.Calls) != 0 {
			t.Fatal("partial batch", e)
		}
		direct := "data: " + `{"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":3}}` + "\n\ndata: [DONE]\n\n"
		if ep.Provider == "claude" {
			direct = strings.Replace(agentText, `"message_start"`, `"message_start","message":{"usage":{"input_tokens":4}}`, 1)
			direct = strings.Replace(direct, `"message_delta"`, `"message_delta","usage":{"output_tokens":3}`, 1)
		}
		r, e := decode(direct, roundTools)
		if e != nil || r.Text == "" || r.Usage == nil || r.Usage.Input != 4 || r.Usage.Output != 3 {
			t.Fatal(ep.Provider, r.Usage, e)
		}
	}
	a, _ := adapterFor("openai")
	g := outputGate{key: "local-only"}
	secret := `data: {"choices":[{"index":0,"delta":{"content":"local-"}}]}

data: {"choices":[{"index":0,"delta":{"content":"only"},"finish_reason":"stop"}]}

data: [DONE]

`
	if _, e := a.decode(strings.NewReader(secret), roundTools, g.push, nil); e != unsafeText {
		t.Fatal("split secret", e)
	}
}

func TestIncompleteUsage(t *testing.T) {
	u := usage(nil, []byte(`{"input_tokens":0}`))
	if u == nil || !u.HasInput || u.HasOutput {
		t.Fatal("invented output count")
	}
	u = usage(u, []byte(`{"output_tokens":1}`))
	if !u.HasInput || !u.HasOutput || u.Output != 1 {
		t.Fatal("lost incremental usage")
	}
}
