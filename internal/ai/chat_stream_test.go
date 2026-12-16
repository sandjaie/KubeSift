/*
Purpose: Test fragmented streaming protocols.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Require complete text with explicit success markers.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"strings"
	"testing"
	"testing/iotest"
)

const claudeText = "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"π\"}}\n\n"
const claudeSuccess = claudeText + "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"
const openText = "data: {\"choices\":[{\"delta\":{\"content\":\"π\"},\"finish_reason\":\"stop\"}]}\n\n"
const openSuccess = openText + "data: {\"choices\":[],\"usage\":{}}\n\ndata: [DONE]\n\n"

func TestChatStream(t *testing.T) {
	for _, tc := range []struct {
		p    Provider
		body string
		ok   bool
	}{
		{"claude", claudeSuccess, true}, {"openai", openSuccess, true}, {"openrouter", openSuccess, true}, {"claude", claudeText, false}, {"openai", openText, false}, {"openai", "data: [DONE]\n\n", false}, {"openai", strings.Replace(openSuccess, "stop", "length", 1), false}, {"claude", strings.Replace(claudeSuccess, "text_delta", "input_json_delta", 1), false}, {"openai", strings.Replace(openSuccess, "\"content\"", "\"tool_calls\":[],\"content\"", 1), false}, {"openai", openText + "data: {\"error\":{}}\n\ndata: [DONE]\n\n", false}, {"openai", "data: bad\n\n" + openSuccess, false}, {"openai", "data: " + strings.Repeat("x", 131073) + "\n\n", false}} {
		out := ""
		reader := iotest.OneByteReader(strings.NewReader(": ping\r\n\r\n" + strings.ReplaceAll(tc.body, "\n", "\r\n")))
		e := decodeText(reader, tc.p, func(v string) error { out += v; return nil }, &modelReply{})
		if tc.ok != (e == nil) || tc.ok && out != "π" {
			t.Fatal(tc.p, tc.ok, e)
		}
	}
}
