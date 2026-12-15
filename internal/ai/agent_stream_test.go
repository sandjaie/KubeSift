/*
Purpose: Check complete tool batches across provider protocols.
Used by: Investigation regression tests.
Responsibilities: Reject partial events, malformed JSON, sensitive arguments and forged operations.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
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
