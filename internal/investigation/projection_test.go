/*
Purpose: Keep local excerpts out of provider results.
Used by: Investigation regression tests.
Responsibilities: Test the byte boundary and safe event codes.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"github.com/sandjaie/KubeSift/internal/kube"
	"strings"
	"testing"
)

func TestAgentProjection(t *testing.T) {
	s := Snapshot{Local: "private", Target: "private", Result: Result{Items: []item{eventItem(kube.ResourceEvent{Message: "private", Reason: "private", Type: "Warning"})}}}
	raw, e := Project(s)
	if e != nil || strings.Contains(string(raw), "private") {
		t.Fatal(e, string(raw))
	}
	s.Result.Items[0]["name"] = strings.Repeat("x", 8192)
	if _, e := Project(s); e == nil {
		t.Fatal("oversize")
	}
}
