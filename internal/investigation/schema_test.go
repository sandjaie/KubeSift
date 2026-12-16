/*
Purpose: Check published input schemas against the native parser.
Used by: KubeSift Ask AI.
Responsibilities: Exercise closed shapes, bounds and per-caller ownership.
Important: Keep credentials and local evidence out of provider requests and diagnostics.
*/
package investigation_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	inv "github.com/sandjaie/KubeSift/internal/investigation"
)

func TestDefinitions(t *testing.T) {
	defs := inv.Definitions()
	var names []string
	for _, d := range defs {
		names = append(names, d.Name)
		var schema struct {
			AdditionalProperties *bool
			Required             []string
			Properties           map[string]struct {
				Minimum, Maximum, MinLength int
				Enum                        []string
			}
		}
		if json.Unmarshal(d.Schema, &schema) != nil || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
			t.Fatal(d.Name)
		}
		if _, err := inv.Parse(inv.Call{ID: "id", Name: d.Name, Arguments: []byte(`{"unknown":true}`)}); err == nil {
			t.Fatal("open input", d.Name)
		}
		switch d.Name {
		case "discover":
			if schema.Properties["group"].MinLength != 0 || schema.Properties["version"].MinLength != 1 {
				t.Fatal(d.Name)
			}
		case "list":
			if !slices.Equal(schema.Required, []string{"resource"}) {
				t.Fatal(d.Name)
			}
		case "inspect":
			if !slices.Equal(schema.Properties["section"].Enum, []string{"overview", "events", "relationships", "helm"}) {
				t.Fatal(d.Name)
			}
		case "metrics":
			if !slices.Equal(schema.Properties["preset"].Enum, []string{"current", "1h", "6h", "24h"}) {
				t.Fatal(d.Name)
			}
		case "logs":
			lines := schema.Properties["lines"]
			if lines.Minimum != 1 || lines.Maximum != 100 || !slices.Equal(schema.Required, []string{"ref", "container", "previous", "lines"}) {
				t.Fatal(d.Name)
			}
		}
	}
	if strings.Join(names, ",") != "discover,list,inspect,logs,metrics" {
		t.Fatal(names)
	}
	defs[0].Schema[0] = '!'
	defs[1].Name = "changed"
	fresh := inv.Definitions()
	if !json.Valid(fresh[0].Schema) || fresh[1].Name != "list" {
		t.Fatal("shared definitions")
	}
	for _, tc := range []struct {
		name, args string
		ok         bool
	}{
		{"discover", `{"group":"","version":"v1"}`, true},
		{"list", `{}`, false},
		{"logs", `{"ref":"selected","container":"c","lines":10}`, false},
		{"logs", `{"ref":"selected","container":"c","lines":100,"previous":false}`, true},
		{"logs", `{"ref":"selected","container":"c","lines":101,"previous":true}`, false},
		{"metrics", `{"ref":"selected","preset":"2h"}`, false},
		{"inspect", `{"ref":"selected","section":"helm"}`, true},
	} {
		if _, err := inv.Parse(inv.Call{ID: "id", Name: tc.name, Arguments: []byte(tc.args)}); (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}
