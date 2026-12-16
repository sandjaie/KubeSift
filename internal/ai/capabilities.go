/*
Purpose: Track capabilities observed in this session.
Used by: KubeSift read-only investigations.
Responsibilities: Keep evidence separate for each exact model, gateway, authentication method and profile revision.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	"encoding/json"
	"errors"
	"io"
)

type Capabilities struct {
	Text       string `json:"text"`
	Streaming  string `json:"streaming"`
	Tools      string `json:"tools"`
	Multiple   string `json:"multiple"`
	Structured string `json:"structured"`
}
type capabilityKey struct {
	Endpoint
	profile, revision, model string
}
type capabilityCache map[capabilityKey]Capabilities

func keyFor(b binding, model string) capabilityKey {
	return capabilityKey{b.endpoint, b.route.ProfileID, b.route.ProfileRevision, model}
}
func (m capabilityCache) lookup(b binding, model string) Capabilities {
	if c, ok := m[keyFor(b, model)]; ok {
		return c
	}
	return Capabilities{"unknown", "unknown", "unknown", "unknown", "unknown"}
}

var noTools = errors.New("This model rejected tool calls. Use Text only or choose a tool-capable model.")
var noStream = errors.New("This model rejected streaming. Choose a streaming model.")

func rejectedFeature(body io.Reader) error {
	var res struct{ Error struct{ Code, Param string } }
	data, err := io.ReadAll(io.LimitReader(body, 4097))
	if err == nil && len(data) <= 4096 && json.Unmarshal(data, &res) == nil && res.Error.Code == "unsupported_parameter" {
		switch res.Error.Param {
		case "tools":
			return noTools
		case "stream":
			return noStream
		case "tool_choice", "parallel_tool_calls":
			return errors.New("The endpoint rejected the " + res.Error.Param + " setting. Check the gateway or provider configuration.")
		}
	}
	return nil
}

// The conversation lock protects this session cache. A failed connection proves nothing.
func (m capabilityCache) observe(b binding, model string, calls int, err error) {
	c := m.lookup(b, model)
	switch err {
	case noTools:
		c.Tools = "unsupported"
	case noStream:
		c.Streaming = "unsupported"
	case nil:
		c.Streaming = "supported"
		if calls == 0 {
			c.Text = "supported"
		} else {
			c.Tools = "supported"
		}
		if calls > 1 {
			c.Multiple = "supported"
		}
	default:
		return
	}
	k := keyFor(b, model)
	if _, ok := m[k]; !ok && len(m) >= 256 {
		for old := range m {
			delete(m, old)
			break
		}
	}
	m[k] = c
}
