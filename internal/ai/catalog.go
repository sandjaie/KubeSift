/*
Purpose: Parse bounded provider model listings.
Used by: The native AI configuration service.
Responsibilities: Deduplicate exact IDs and reject unsafe fields and cursors.
Important: Never return provider payloads or credentials.
*/
package ai

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Catalog struct {
	Models    []Model `json:"models"`
	Truncated bool    `json:"truncated"`
}

var malformed = errors.New("Invalid model catalog. Enter a model ID manually.")

type page struct {
	Data   []json.RawMessage `json:"data"`
	More   bool              `json:"has_more"`
	Cursor string            `json:"last_id"`
}

func (c *Catalog) parse(b []byte, p Provider, key string, seen map[string]bool) (string, error) {
	var list page
	if !utf8.Valid(b) || json.Unmarshal(b, &list) != nil || list.Data == nil {
		return "", malformed
	}
	for _, raw := range list.Data {
		var row struct {
			ID, Name string
			Display  string `json:"display_name"`
		}
		if json.Unmarshal(raw, &row) != nil || !modelOK(row.ID) || strings.Contains(row.ID, key) {
			c.Truncated = true
			continue
		}
		name := ""
		switch p {
		case "claude":
			name = row.Display
		case "openrouter":
			name = row.Name
		}
		if name != "" && (!textOK(name, 256) || strings.Contains(name, key)) {
			c.Truncated = true
			continue
		}
		if seen[row.ID] {
			continue
		}
		if len(c.Models) >= 1000 {
			c.Truncated = true
			return "", nil
		}
		seen[row.ID] = true
		c.Models = append(c.Models, Model{row.ID, name})
	}
	if p != "claude" || !list.More {
		return "", nil
	}
	if !modelOK(list.Cursor) || strings.Contains(list.Cursor, key) || len(c.Models) >= 1000 {
		c.Truncated = true
		return "", nil
	}
	return list.Cursor, nil
}
