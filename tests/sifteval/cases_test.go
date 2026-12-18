/*
Purpose: Check coverage and frozen live slots.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Require complete pairs without double counting.
Important: No model calls.
*/
package sifteval

import "testing"

func TestCatalogue(t *testing.T) {
	cases, err := Load("../fixtures/sift/v1")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	pairs := map[string]int{}
	order := map[int]bool{}
	primary := 0
	for _, c := range cases {
		if ids[c.ID] || c.Question == "" || c.Outcome == "" {
			t.Fatal(c.ID)
		}
		ids[c.ID] = true
		if c.Family != "" {
			pairs[c.Family]++
		}
		if c.Primary {
			primary++
		}
		if c.Order > 0 {
			if order[c.Order] {
				t.Fatal("duplicate slot")
			}
			order[c.Order] = true
		}
	}
	if len(pairs) != 8 || primary != 6 || len(order) != 9 {
		t.Fatal(pairs, primary, order)
	}
	for k, n := range pairs {
		if n != 2 || !ids[k+"-full"] || !ids[k+"-limited"] {
			t.Fatal(k)
		}
	}
}
