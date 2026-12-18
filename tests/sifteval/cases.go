/*
Purpose: Join the frozen catalogue to its private grading key.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Resolve each observation exactly once.
Important: Only Question and reviewed follow-ups belong in model inputs.
*/
package sifteval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Case struct {
	ID, Family, Depth, Scope, Question, Mode, Restriction, Rubric string
	Level, Order                                                  int
	Followups                                                     []string
	Checks                                                        [6][]string
	Primary                                                       bool
	Observation
	definitions map[string]string
}

type Observation struct{ Facts, Outcome, Remedy, Recovery string }

func Load(dir string) ([]Case, error) {
	var cases []Case
	var key []struct {
		ID string
		Observation
	}
	var checks map[string]string
	for name, dst := range map[string]any{"cases": &cases, "checks": &checks, "observations": &key} {
		data, e := os.ReadFile(filepath.Join(dir, name+".json"))
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(data, dst); e != nil {
			return nil, e
		}
	}
	facts := map[string]Observation{}
	for _, o := range key {
		if _, dup := facts[o.ID]; dup {
			return nil, fmt.Errorf("duplicate observation %s", o.ID)
		}
		facts[o.ID] = o.Observation
	}
	for i := range cases {
		c := &cases[i]
		c.Observation = facts[c.ID]
		delete(facts, c.ID)
		if c.ID == "" || c.Outcome == "" || c.Question == "" || c.Rubric != "v1" {
			return nil, fmt.Errorf("invalid or repeated case %q", c.ID)
		}
		c.Primary = c.Order >= 3 && c.Order <= 8
		c.definitions = checks
		if _, err := Score(*c, nil, Flags{}); err != nil {
			return nil, err
		}
	}
	if len(facts) != 0 || len(cases) != 19 {
		return nil, fmt.Errorf("incomplete v1 catalogue")
	}
	return cases, nil
}
