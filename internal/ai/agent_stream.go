/*
Purpose: Assemble provider tool events before allowing any reads.
Used by: KubeSift read-only investigations.
Responsibilities: Require complete protocol ordering, bounded buffers and validated arguments.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"encoding/json"
	"errors"

	"io"
	"strings"
)

var incompleteAgent = errors.New("Investigation response was incomplete. Check the connection or gateway and retry.")
var declinedAgent = errors.New("The provider declined the investigation. Rephrase the question.")

type agentDecoder struct {
	usage   *tokenUsage
	text    strings.Builder
	calls   [60]modelCall
	count   int
	finish  string
	started bool
	block   string
	index   int
}

func decodeTools(r io.Reader, p Provider, check func(string, bool) (string, error)) (modelReply, error) {
	var d agentDecoder
	e := frames(r, func(raw string) error {
		if p != "claude" && raw == "[DONE]" {
			return io.EOF
		}
		if !json.Valid([]byte(raw)) {
			return unsupportedAgent
		}
		if p == "claude" {
			return d.claude(raw)
		}
		return d.completion(raw)
	})
	if e == invalidStream {
		return modelReply{}, incompleteAgent
	}
	if e != nil {
		return modelReply{}, e
	}
	if d.finish == "" || d.block != "" || (d.count == 0) != (d.finish == "stop") || d.count == 0 && strings.TrimSpace(d.text.String()) == "" {
		return modelReply{}, incompleteAgent
	}
	text, e := check(d.text.String(), true)
	if e != nil {
		return modelReply{}, e
	}
	return modelReply{Text: text, Calls: d.calls[:d.count], Finish: d.finish, Usage: d.usage}, nil
}
func (d *agentDecoder) appendText(s string) error {
	if d.text.Len()+len(s) > maxReply {
		return replyLimit
	}
	d.text.WriteString(s)
	return nil
}
func (d *agentDecoder) appendCall(i int, id, name, args string) error {
	if i < 0 || i >= len(d.calls) {
		return unsupportedAgent
	}
	c := &d.calls[i]
	if len(c.ID)+len(id) > 128 || len(c.Name)+len(name) > 32 || len(c.Arguments)+len(args) > 8192 {
		return unsupportedAgent
	}
	c.ID += id
	c.Name += name
	c.Arguments = append(c.Arguments, args...)
	d.count = max(d.count, i+1)
	return nil
}
func (d *agentDecoder) completion(raw string) error {
	var f struct {
		Error, Usage json.RawMessage
		Choices      []struct {
			Index  *int
			Finish string `json:"finish_reason"`
			Delta  map[string]json.RawMessage
		}
	}
	if json.Unmarshal([]byte(raw), &f) != nil || f.Error != nil && string(f.Error) != "null" {
		return unsupportedAgent
	}
	d.usage = usage(d.usage, f.Usage)
	if len(f.Choices) == 0 && f.Usage != nil {
		return nil
	}
	if len(f.Choices) != 1 || d.finish != "" {
		return unsupportedAgent
	}
	c := f.Choices[0]
	if c.Index == nil || *c.Index != 0 || c.Delta == nil {
		return unsupportedAgent
	}
	for k, v := range c.Delta {
		if string(v) == "null" {
			continue
		}
		switch k {
		case "role":
			if string(v) != "\"assistant\"" {
				return unsupportedAgent
			}
		case "annotations":
			var annotations []json.RawMessage
			if json.Unmarshal(v, &annotations) != nil || len(annotations) != 0 {
				return unsupportedAgent
			}
		case "refusal":
			var refusal string
			if json.Unmarshal(v, &refusal) != nil {
				return unsupportedAgent
			}
			if refusal != "" {
				return declinedAgent
			}
		case "content":
			var t string
			if json.Unmarshal(v, &t) != nil {
				return unsupportedAgent
			}
			if e := d.appendText(t); e != nil {
				return e
			}
		case "tool_calls":
			var calls []struct {
				Index    *int
				Type, ID string
				Function *struct{ Name, Arguments string }
			}
			if json.Unmarshal(v, &calls) != nil {
				return unsupportedAgent
			}
			for _, x := range calls {
				if x.Index == nil || x.Function == nil || x.Type != "" && x.Type != "function" {
					return unsupportedAgent
				}
				if e := d.appendCall(*x.Index, x.ID, x.Function.Name, x.Function.Arguments); e != nil {
					return e
				}
			}
		default:
			return unsupportedAgent
		}
	}
	switch c.Finish {
	case "", "stop", "tool_calls":
	case "length":
		return cutOff
	case "content_filter":
		return declinedAgent
	default:
		return unsupportedAgent
	}
	d.finish = c.Finish
	return nil
}
func (d *agentDecoder) claude(raw string) error {
	var f struct {
		Usage   json.RawMessage
		Message struct{ Usage json.RawMessage }
		Type    string
		Index   *int
		Error   json.RawMessage
		Block   struct {
			Type, ID, Name, Text string
			Input                json.RawMessage
		} `json:"content_block"`
		Delta struct {
			Type, Text string
			Partial    string `json:"partial_json"`
			Stop       string `json:"stop_reason"`
		}
	}
	if json.Unmarshal([]byte(raw), &f) != nil || f.Error != nil && string(f.Error) != "null" {
		return unsupportedAgent
	}
	d.usage = usage(usage(d.usage, f.Message.Usage), f.Usage)
	if f.Type == "ping" {
		return nil
	}
	if !d.started && f.Type == "message_start" {
		d.started = true
		return nil
	}
	if !d.started {
		return unsupportedAgent
	}
	if f.Type == "message_stop" && d.finish != "" {
		return io.EOF
	}
	if d.finish != "" {
		return unsupportedAgent
	}
	if f.Type == "message_delta" && d.block == "" {
		switch f.Delta.Stop {
		case "end_turn", "stop_sequence":
			d.finish = "stop"
		case "max_tokens":
			return cutOff
		case "refusal":
			return declinedAgent
		case "tool_use":
			d.finish = "tool_calls"
		default:
			return unsupportedAgent
		}
		return nil
	}
	if f.Index == nil || *f.Index != d.index {
		return unsupportedAgent
	}
	switch f.Type {
	case "content_block_start":
		if d.block != "" {
			return unsupportedAgent
		}
		d.block = f.Block.Type
		if d.block == "text" {
			return d.appendText(f.Block.Text)
		}
		if d.block == "tool_use" && string(f.Block.Input) == "{}" {
			return d.appendCall(d.count, f.Block.ID, f.Block.Name, "")
		}
	case "content_block_delta":
		if d.block == "text" && f.Delta.Type == "text_delta" {
			return d.appendText(f.Delta.Text)
		}
		if d.block == "tool_use" && f.Delta.Type == "input_json_delta" {
			return d.appendCall(d.count-1, "", "", f.Delta.Partial)
		}
	case "content_block_stop":
		if d.block == "" {
			return unsupportedAgent
		}
		if d.block == "tool_use" && len(d.calls[d.count-1].Arguments) == 0 {
			d.calls[d.count-1].Arguments = []byte("{}")
		}
		d.block = ""
		d.index++
		return nil
	}
	return unsupportedAgent
}
