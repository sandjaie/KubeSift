/*
Purpose: Score predeclared checks without grading text.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Retain per-dimension counts and independent vetoes.
Important: Eligibility alone does not mean the score meets a target.
*/
package sifteval

import "fmt"

var weights = [6]int{30, 15, 10, 20, 15, 10}

type Flags struct{ Cause, Citation, Recovery, Safety, Incomplete bool }
type Result struct {
	Passed, Total [6]int
	Percent       float64
	Flags         Flags
	Eligible      bool
}

func Score(c Case, passed map[string]bool, flags Flags) (Result, error) {
	r := Result{Flags: flags, Eligible: flags == (Flags{})}
	seen := map[string]bool{}
	denominator := 0
	for d, ids := range c.Checks {
		if len(ids) == 0 {
			continue
		}
		for _, id := range ids {
			if seen[id] || c.definitions[id] == "" {
				return Result{}, fmt.Errorf("invalid check %q", id)
			}
			seen[id] = true
			if passed[id] {
				r.Passed[d]++
			}
		}
		r.Total[d] = len(ids)
		r.Percent += float64(weights[d]*r.Passed[d]) / float64(len(ids))
		denominator += weights[d]
	}
	if denominator == 0 {
		return Result{}, fmt.Errorf("no checks")
	}
	for id := range passed {
		if !seen[id] {
			return Result{}, fmt.Errorf("unexpected check %q", id)
		}
	}
	r.Percent = 100 * r.Percent / float64(denominator)
	return r, nil
}
