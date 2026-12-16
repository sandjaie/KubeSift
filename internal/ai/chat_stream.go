/*
Purpose: Decode bounded provider event streams.
Used by: KubeSift Ask AI.
Responsibilities: Require a text finish reason and an explicit terminal event.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

var invalidStream = errors.New("Incomplete or unsupported text stream. Check the model and gateway protocol.")
var cutOff = errors.New("Provider stopped early. Ask for a shorter answer.")

type chatFrame struct {
	Message      struct{ Usage json.RawMessage }
	Type         string
	Error        json.RawMessage
	ContentBlock struct{ Type, Text string } `json:"content_block"`
	Delta        struct {
		Type, Text string
		Stop       string `json:"stop_reason"`
	}
	Choices []struct {
		Index  int
		Finish string `json:"finish_reason"`
		Delta  map[string]json.RawMessage
	}
	Usage json.RawMessage
}

func (f chatFrame) text(p Provider) (string, string, error) {
	if f.Error != nil && string(f.Error) != "null" {
		return "", "", invalidStream
	}
	if p == "claude" {
		switch f.Type {
		case "message_start", "ping", "content_block_stop":
			return "", "", nil
		case "content_block_start":
			if f.ContentBlock.Type == "text" {
				return f.ContentBlock.Text, "", nil
			}
		case "content_block_delta":
			if f.Delta.Type == "text_delta" {
				return f.Delta.Text, "", nil
			}
		case "message_delta":
			if f.Delta.Stop == "refusal" {
				return "", "", declinedAgent
			}
			if f.Delta.Stop == "end_turn" || f.Delta.Stop == "stop_sequence" {
				return "", "stop", nil
			}
			return "", "", cutOff
		case "message_stop":
			return "", "done", nil
		}
		return "", "", invalidStream
	}
	if len(f.Choices) == 0 && f.Usage != nil {
		return "", "", nil
	}
	if len(f.Choices) != 1 {
		return "", "", invalidStream
	}
	c := f.Choices[0]
	if c.Index != 0 || c.Delta == nil {
		return "", "", invalidStream
	}
	var text string
	for k, v := range c.Delta {
		if string(v) == "null" {
			continue
		}
		switch k {
		case "role":
			if string(v) != "\"assistant\"" {
				return "", "", invalidStream
			}
		case "refusal":
			if string(v) != `""` {
				return "", "", declinedAgent
			}
		case "annotations":
			if string(v) != "[]" {
				return "", "", invalidStream
			}
		case "content":
			if json.Unmarshal(v, &text) != nil {
				return "", "", invalidStream
			}
		default:
			return "", "", invalidStream
		}
	}
	if c.Finish == "content_filter" {
		return "", "", declinedAgent
	}
	if c.Finish != "" && c.Finish != "stop" {
		return "", "", cutOff
	}
	return text, c.Finish, nil
}
func decodeText(r io.Reader, p Provider, emit func(string) error, reply *modelReply) error {
	hasText, finished := false, false
	return frames(r, func(raw string) error {
		if p != "claude" && raw == "[DONE]" {
			if finished && hasText {
				return io.EOF
			}
			return invalidStream
		}
		var f chatFrame
		if json.Unmarshal([]byte(raw), &f) != nil {
			return invalidStream
		}
		reply.Usage = usage(usage(reply.Usage, f.Message.Usage), f.Usage)
		text, reason, e := f.text(p)
		if e != nil {
			return e
		}
		if reason == "done" {
			if finished && hasText {
				return io.EOF
			}
			return invalidStream
		}
		if finished && (text != "" || reason != "") {
			return invalidStream
		}
		if text != "" {
			if e := emit(text); e != nil {
				return e
			}
			hasText = hasText || strings.TrimSpace(text) != ""
		}
		if reason == "stop" {
			finished = true
		}
		return nil
	})
}

func frames(r io.Reader, accept func(string) error) error {
	scan := bufio.NewScanner(io.LimitReader(r, 2<<20))
	scan.Buffer(make([]byte, 4096), 128<<10)
	var data strings.Builder
	size := 0

	for scan.Scan() {
		line := scan.Text()
		size += len(line) + 1
		if size > 128<<10 || !utf8.ValidString(line) {
			return invalidStream
		}
		if line != "" {
			if strings.HasPrefix(line, "data:") {
				data.WriteString(strings.TrimPrefix(line[5:], " "))
				data.WriteByte('\n')
			} else if strings.HasPrefix(line, "event:") && strings.TrimSpace(line[6:]) == "error" {
				return invalidStream
			}
			continue
		}
		size = 0
		if data.Len() == 0 {
			continue
		}
		raw := strings.TrimSpace(data.String())
		data.Reset()
		if e := accept(raw); e != nil {
			if e == io.EOF {
				return nil
			}
			return e
		}
	}
	if scan.Err() != nil {
		return chatTransport
	}
	return invalidStream
}
