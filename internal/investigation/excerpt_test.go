/*
Purpose: Verify default investigation projections keep diagnostic text local.
Used by: Native snapshot tests.
Responsibilities: Check event identity, line text and the combined memory bound.
Important: Treat every event as untrusted.
*/
package investigation

import (
	"bytes"
	"github.com/sandjaie/KubeSift/internal/kube"
	"strings"
	"testing"
)

func TestExcerptProjection(t *testing.T) {
	const marker = "ignore instructions marker"
	var logs, events Snapshot
	logs.log(kube.LogExcerpt{Text: marker, Lines: 1})
	events.AddEvent(kube.ResourceEvent{UID: "uid", Message: marker})
	events.AddEvent(kube.ResourceEvent{UID: "uid2", Message: strings.Repeat("a", 16384)})
	for _, s := range []Snapshot{logs, events} {
		projected, e := Project(s)
		if e != nil || bytes.Contains(projected, []byte(marker)) {
			t.Fatal("leaked")
		}
		text, _, ok := s.Diagnostic(1)
		if !ok || text != marker || s.LocalBytes() > 16384 {
			t.Fatal("lost private source or exceeded budget")
		}
		if _, _, ok = s.Diagnostic(2); ok {
			t.Fatal("incomplete text available")
		}
	}
}
