/*
Purpose: Translate checked turns to and from provider protocols.
Used by: KubeSift Ask AI.
Responsibilities: Keep provider-specific payloads, call correlation and usage outside conversation policy.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package ai

import (
	"encoding/json"
	"io"
	"strings"
)

type roundMode uint8

const (
	roundText roundMode = iota
	roundTools
	roundFinal
)

type toolSpec struct {
	Name, Description string
	Schema            json.RawMessage
}

type modelCall struct {
	ID, Name  string
	Arguments json.RawMessage
}

// A result cannot carry a different ID from its call.
type modelResult struct {
	Call modelCall
	Body json.RawMessage
}
type modelStep []modelResult
type modelRound struct {
	Model, System string
	Messages      []message
	Tools         []toolSpec
	Steps         []modelStep
	Remaining     int
	Mode          roundMode
}
type tokenUsage struct {
	Input, Output       int
	HasInput, HasOutput bool
}
type modelReply struct {
	Text   string
	Calls  []modelCall
	Finish string
	Usage  *tokenUsage
}

type providerAdapter interface {
	encode(Endpoint, modelRound) (prepared, error)
	decode(io.Reader, roundMode, func(string, bool) (string, error), func(string) error) (modelReply, error)
}

type codec struct{ provider Provider }

func adapterFor(p Provider) (providerAdapter, error) {
	switch p {
	case "claude", "openai", "openrouter":
		return codec{p}, nil
	default:
		return nil, invalid
	}
}

// The caller fits whole exchanges to the encoded byte budget before dispatch.
func (a codec) encode(endpoint Endpoint, r modelRound) (prepared, error) {
	ep, err := canonical(endpoint)
	if err != nil || ep.Provider != a.provider {
		return prepared{}, invalid
	}
	if r.Mode == roundText && (len(r.Tools) > 0 || len(r.Steps) > 0) {
		return prepared{}, unsupportedAgent
	}
	claude := a.provider == "claude"
	body := wire{"model": r.Model, "stream": true}
	suffix := "/v1/chat/completions"
	var msgs, tools []wire
	if claude {
		suffix = "/v1/messages"
		body["system"], body["max_tokens"] = r.System, 2048
	} else {
		msgs = append(msgs, wire{"role": "system", "content": r.System})
	}
	for _, m := range r.Messages {
		msgs = append(msgs, wire{"role": m.Role, "content": m.Content})
	}
	if r.Mode == roundFinal {
		if claude {
			body["tool_choice"] = wire{"type": "none"}
		} else {
			body["tool_choice"] = "none"
		}
	} else if r.Mode == roundTools && r.Remaining == 1 && a.provider == "openai" && ep.BaseURL == providers["openai"].base {
		body["parallel_tool_calls"] = false
	}
	for _, t := range r.Tools {
		f := wire{"name": t.Name, "description": t.Description}
		if claude {
			f["input_schema"] = t.Schema
			tools = append(tools, f)
		} else {
			f["parameters"] = t.Schema
			tools = append(tools, wire{"type": "function", "function": f})
		}
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	for _, step := range r.Steps {
		var calls, results []wire
		for _, pair := range step {
			c := pair.Call
			if !json.Valid(pair.Body) || !json.Valid(c.Arguments) {
				return prepared{}, invalidCall
			}
			if claude {
				calls = append(calls, wire{"type": "tool_use", "id": c.ID, "name": c.Name, "input": c.Arguments})
				results = append(results, wire{"type": "tool_result", "tool_use_id": c.ID, "content": string(pair.Body)})
			} else {
				calls = append(calls, wire{"type": "function", "id": c.ID, "function": wire{"name": c.Name, "arguments": string(c.Arguments)}})
				results = append(results, wire{"role": "tool", "tool_call_id": c.ID, "content": string(pair.Body)})
			}
		}
		if claude {
			msgs = append(msgs, wire{"role": "assistant", "content": calls}, wire{"role": "user", "content": results})
		} else {
			msgs = append(msgs, wire{"role": "assistant", "tool_calls": calls})
			msgs = append(msgs, results...)
		}
	}
	body["messages"] = msgs
	data, err := json.Marshal(body)
	if err != nil {
		return prepared{}, unsupportedAgent
	}
	return prepared{url: ep.BaseURL + suffix, body: data}, nil
}

func (a codec) decode(src io.Reader, mode roundMode, check func(string, bool) (string, error), emit func(string) error) (modelReply, error) {
	if mode != roundText {
		r, e := decodeTools(src, a.provider, check)
		if mode == roundFinal && len(r.Calls) > 0 {
			return modelReply{}, agentLimit
		}
		return r, e
	}
	var text strings.Builder
	var reply modelReply
	publish := func(chunk string, final bool) error {
		safe, err := check(chunk, final)
		if err != nil || safe == "" {
			return err
		}
		text.WriteString(safe)
		if emit != nil {
			return emit(safe)
		}
		return nil
	}
	err := decodeText(src, a.provider, func(chunk string) error { return publish(chunk, false) }, &reply)
	if err == nil || err == invalidStream || err == chatTransport {
		if e := publish("", true); e != nil {
			return modelReply{}, e
		}
	}
	if err != nil {
		return modelReply{}, err
	}
	reply.Text, reply.Finish = text.String(), "stop"
	return reply, nil
}

// Messages can report the input and output counts in separate events.
func usage(previous *tokenUsage, raw json.RawMessage) *tokenUsage {
	if len(raw) == 0 {
		return previous
	}
	var v struct {
		Input      *int `json:"input_tokens"`
		Output     *int `json:"output_tokens"`
		Prompt     *int `json:"prompt_tokens"`
		Completion *int `json:"completion_tokens"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return previous
	}
	if v.Prompt != nil {
		v.Input = v.Prompt
	}
	if v.Completion != nil {
		v.Output = v.Completion
	}
	if v.Input == nil && v.Output == nil {
		return previous
	}
	if previous == nil {
		previous = &tokenUsage{}
	}
	if v.Input != nil {
		previous.Input, previous.HasInput = *v.Input, true
	}
	if v.Output != nil {
		previous.Output, previous.HasOutput = *v.Output, true
	}
	return previous
}
