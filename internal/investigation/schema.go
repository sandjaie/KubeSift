/*
Purpose: Publish the five reviewed read inputs.
Used by: KubeSift Ask AI.
Responsibilities: Translate the native parser constraints into closed JSON schemas.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package investigation

import "encoding/json"

type Definition struct {
	Name, Description string
	Schema            json.RawMessage
}

var sections = []string{"overview", "events", "relationships", "helm"}
var presets = []string{"current", "1h", "6h", "24h"}

const maxLogLines = 100

// Definitions gives each turn its own descriptions and encoded schemas.
func Definitions() []Definition {
	defs := make([]Definition, 0, len(tools))
	for _, t := range tools {
		props := map[string]any{}
		for k, v := range t.Properties {
			field := map[string]any{"type": v}
			if v == "string" && k != "group" {
				field["minLength"] = 1
			}
			switch k {
			case "section":
				field["enum"] = sections
			case "preset":
				field["enum"] = presets
			case "lines":
				field["minimum"], field["maximum"] = 1, maxLogLines
			}
			props[k] = field
		}
		schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(t.Required) > 0 {
			schema["required"] = t.Required
		}
		data, _ := json.Marshal(schema)
		defs = append(defs, Definition{t.Name, t.Description, data})
	}
	return defs
}
