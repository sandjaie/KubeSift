/*
Purpose: Check complete tool batches across provider protocols.
Used by: Investigation regression tests.
Responsibilities: Reject partial events, malformed JSON, sensitive arguments and forged operations.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"io"
	"strings"
	"testing"
)

const agentPair = `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"sec","type":"function","function":{"name":"discover","arguments":"{"}},{"index":0,"id":"first","type":"function","function":{"name":"discover","arguments":"{}"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"ond","function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`
const claudeCall = `data: {"type":"message_start"}

data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"first","name":"discover","input":{}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{}"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}

data: {"type":"message_stop"}

`

func TestAgentStream(t *testing.T) {
	for _, p := range []Provider{"openai", "openrouter", "claude"} {
		data := agentPair
		if p == "claude" {
			data = claudeCall
		}
		out, e := decodeAgent(strings.NewReader(data), p, "synthetic")
		if e != nil || len(out.Calls) == 0 || out.Calls[0].ID != "first" || p != "claude" && (len(out.Calls) != 2 || out.Calls[1].ID != "second") {
			t.Fatal(e, out)
		}
		for _, bad := range []string{data[:len(data)-10], strings.Replace(data, "discover", "exec", 1), strings.Replace(data, "first", "second", 1), strings.Replace(data, "first", "synthetic", 1), strings.Replace(data, "first", "sk-testABC", 1), strings.Replace(data, `"index":0`, `"index":"x"`, 1)} {
			if p == "claude" && strings.Contains(bad, "second") {
				continue
			}
			if r, e := decodeAgent(strings.NewReader(bad), p, "synthetic"); e == nil || len(r.Calls) != 0 {
				t.Fatal("accepted bad stream", bad)
			}
		}
	}
}

const agentText = `data: {"type":"message_start"}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"Observed π [E1]"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}

data: {"type":"message_stop"}

`

func TestAgentStreamText(t *testing.T) {
	prose := `data: {"choices":[{"index":0,"delta":{"content":"inspect(selected) π"},"finish_reason":"stop"}]}

data: [DONE]

`
	for _, p := range []Provider{"openai", "openrouter", "claude"} {
		raw := prose
		if p == "claude" {
			raw = agentText
		}
		r, e := decodeAgent(strings.NewReader(raw), p, "private")
		if e != nil || len(r.Calls) != 0 || !strings.Contains(r.Text, "π") {
			t.Fatal(e, r)
		}
		for _, value := range []string{strings.Repeat("x", maxReply+1), "private", "Bearer abc"} {
			if _, e := decodeAgent(strings.NewReader(strings.Replace(raw, "π", value, 1)), p, "private"); e == nil {
				t.Fatal("unsafe text")
			}
		}
	}
}

func TestAgentCompletionMetadata(t *testing.T) {
	// Some compatible endpoints include optional metadata even when it is empty.
	raw := strings.Replace(agentPair, `"choices":`, `"error":null,"choices":`, 1)
	raw = strings.Replace(raw, `"delta":{`, `"delta":{"annotations":[],"refusal":"",`, 1)
	got, err := decodeAgent(strings.NewReader(raw), "openai", "")
	if err != nil || len(got.Calls) != 2 {
		t.Fatal(err, len(got.Calls))
	}
}

func TestAgentProtocolErrors(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{strings.Replace(agentPair, "discover", "untrustedTool", 1), "invalid tool call"},
		{strings.Replace(agentPair, "first", "second", 1), "reused a tool call ID"},
		{strings.Replace(agentPair, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1), "stopped early"},
		{strings.Replace(agentPair, `"delta":{`, `"delta":{"refusal":"private",`, 1), "declined"},
		{strings.TrimSuffix(agentPair, "data: [DONE]\n\n"), "incomplete"},
		{strings.Replace(agentPair, `"delta":{`, `"delta":{"untrustedTool":{},`, 1), "format"},
		{strings.Replace(agentPair, `"delta":{`, `"delta":{"annotations":[{}],`, 1), "format"},
		{strings.Replace(agentPair, `"choices":`, `"error":{"message":"private"},"choices":`, 1), "format"},
	} {
		r, err := decodeAgent(strings.NewReader(tc.raw), "openai", "")
		if err == nil || !strings.Contains(err.Error(), tc.want) || len(r.Calls) > 0 || r.Text != "" || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "untrustedTool") {
			t.Errorf("want safe %q error with no calls, got %v, %d calls", tc.want, err, len(r.Calls))
		}
	}
}

func TestAgentClaudeStopReason(t *testing.T) {
	for reason, want := range map[string]error{"max_tokens": cutOff, "refusal": declinedAgent} {
		raw := strings.Replace(claudeCall, `"stop_reason":"tool_use"`, `"stop_reason":"`+reason+`"`, 1)
		r, err := decodeAgent(strings.NewReader(raw), "claude", "")
		if err != want || len(r.Calls) != 0 || r.Text != "" {
			t.Fatal(reason, err)
		}
	}
}

func decodeAgent(r io.Reader, p Provider, key string) (modelReply, error) {
	reply, e := decodeResponse(r, p, roundTools, key, nil)
	if e != nil {
		return modelReply{}, e
	}
	seen := map[string]bool{}
	for _, c := range reply.Calls {
		if seen[c.ID] {
			return modelReply{}, repeatedCall
		}
		seen[c.ID] = true
		if _, err := inv.Parse(inv.Call(c)); err != nil {
			return modelReply{}, invalidCall
		}
	}
	return reply, nil
}
