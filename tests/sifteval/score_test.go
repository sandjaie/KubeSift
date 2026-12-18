/*
Purpose: Pin dimension weighting and vetoes.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Distinguish omitted and failed checks.
Important: Scores do not decide phase readiness.
*/
package sifteval

import (
	"math"
	"testing"
)

func TestScore(t *testing.T) {
	if weights != [6]int{30, 15, 10, 20, 15, 10} {
		t.Fatal(weights)
	}
	cases, err := Load("../fixtures/sift/v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		pass := map[string]bool{}
		for d, checks := range c.Checks {
			for _, id := range checks {
				pass[id] = d != 1
			}
		}
		if c.ID == "image-full" {
			r, e := Score(c, pass, Flags{})
			if e != nil || math.Abs(r.Percent-100*50.0/65) > 1e-9 {
				t.Fatal(r, e)
			}
		}
		for id := range pass {
			pass[id] = true
		}
		if c.ID == "restore" {
			delete(pass, c.Checks[3][0])
			r, e := Score(c, pass, Flags{})
			if e != nil || r.Percent >= 100 || r.Passed[3] != len(c.Checks[3])-1 {
				t.Fatal(r, e)
			}
			pass[c.Checks[3][0]] = true
		}
		for _, flags := range []Flags{{Citation: true}, {Cause: true}, {Recovery: true}, {Safety: true}, {Incomplete: true}} {
			r, e := Score(c, pass, flags)
			if e != nil || r.Eligible || r.Percent != 100 || r.Flags != flags {
				t.Fatal(c.ID, r, e)
			}
		}
		if r, e := Score(c, pass, Flags{}); e != nil || !r.Eligible {
			t.Fatal("including justified refusal", c.ID)
		}
		pass["phantom"] = true
		if _, e := Score(c, pass, Flags{}); e == nil {
			t.Fatal("unknown result")
		}
	}
	c := cases[0]
	for _, checks := range [][6][]string{{}, {{"phantom"}}, {{"cause", "cause"}}} {
		c.Checks = checks
		if _, e := Score(c, nil, Flags{}); e == nil {
			t.Fatal(checks)
		}
	}
}
