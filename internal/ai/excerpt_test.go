/*
Purpose: Check exact diagnostic previews before consent.
Used by: Sift privacy regression tests.
Responsibilities: Exercise full-source screening, byte and line boundaries.
Important: Values are synthetic.
*/
package ai

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExcerptBounds(t *testing.T) {
	for _, n := range []int{19, 20, 21, 4095, 4096, 4097} {
		source, last := strings.Repeat("a", n), 1
		if n < 100 {
			source, last = strings.Repeat("a\r\n", n-1)+"a", n
		}
		p, e := screenExcerpt(source, 1, last)
		if e != nil || len(p.Text) > 4096 || strings.Count(p.Text, "\n")+1 != min(20, last) || p.Truncated != (n == 21 || n == 4097) || strings.Contains(p.Text, "\r") {
			t.Fatal(n, e, len(p.Text))
		}
	}
	p, e := screenExcerpt(strings.Repeat("a", 4095)+"🐈", 1, 1)
	if e != nil || !utf8.ValidString(p.Text) || len(p.Text) != 4095 || !p.Truncated {
		t.Fatal(e)
	}
	for _, source := range []string{"Bearer\nmarker\nok", "ok\nBearer marker\nok", "ok\npassword=marker\nok", "Bearer\n2026-01-01T01:01:01Z marker\nok"} {
		p, e = screenExcerpt(source, 2, 3)
		if e != nil || strings.Contains(p.Text, "marker") || !strings.Contains(p.Text, "ok") {
			t.Fatal("redaction", e)
		}
	}
	for _, source := range []string{"ok\nBearer ", "ok\npassword:", "ok\n-----BEGIN PRIVATE KEY-----\nmarker", "ok\nkind: Secret\ndata: marker", "ok\npassword: |\n  marker", "ok\npassword=\"multi\nline\"", "ok\nsk-", "ok\n\xff"} {
		if _, e = screenExcerpt(source, 1, 1); e == nil {
			t.Error("incomplete credential or unsafe source allowed")
		}
	}
}

func TestExcerptBlockScalars(t *testing.T) {
	for _, header := range []string{"password: # local value", "password: |2-", "password: | # comment", "password: >+3", "token: !!str |2", "authorization: >- # note"} {
		if _, e := screenExcerpt(header+"\n  private-marker", 2, 2); e == nil {
			t.Errorf("accepted ambiguous header %s", header)
		}
	}
}
