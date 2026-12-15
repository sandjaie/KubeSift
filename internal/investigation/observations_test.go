/*
Purpose: Check local-only observations.
Used by: Investigation regression tests.
Responsibilities: Exercise unavailable sources and private log text.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"github.com/sandjaie/KubeSift/internal/kube"
	"strings"
	"testing"
)

func TestAgentObservations(t *testing.T) {
	b, a := fixture(t)
	s := Snapshot{}
	s.log(kube.LogExcerpt{Text: "private", Lines: 2, Truncated: true})
	p, _ := Project(s)
	if strings.Contains(string(p), "private") || s.Local != "private" || !s.Result.Partial {
		t.Fatal(s)
	}
	for _, r := range []Read{{Action: "metrics", Ref: "selected", Preset: "1h"}, {Action: "metrics", Ref: "selected", Preset: "current"}, {Action: "inspect", Ref: "selected", Section: "helm"}} {
		s = readFixture(t, b, a, r)
		if s.Result.Gap == "" || !s.Result.Partial {
			t.Fatal(s)
		}
	}
}
