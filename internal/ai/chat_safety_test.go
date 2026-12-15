/*
Purpose: Test sensitive content filters.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Split unsafe examples across every boundary.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"strings"
	"testing"
)

func TestChatSafety(t *testing.T) {
	for _, bad := range []string{"Bearer abc-private", "sk-ant-1234567", "API_KEY=abc-private", "-----BEGIN RSA PRIVATE KEY-----", "token: abc-private", "client-key-data: abc-private", "kind: Secret\ndata:\n  a: abc-private", "{\"stringData\":{\"a\":\"abc-private\"},\"kind\":\"Secret\"}"} {
		if e := checkText(bad); e == nil || strings.Contains(e.Error(), "abc-private") {
			t.Fatal("unsafe input")
		}
		for i := 0; i <= len(bad); i++ {
			var g outputGate
			a, e := g.push(bad[:i], false)
			if e == nil {
				b, e := g.push(bad[i:], true)
				if e == nil || strings.Contains(a+b, "abc-private") {
					t.Fatal("unsafe split", i)
				}
			}
		}
	}
	for _, safe := range []string{"kind: Secret\nmetadata:\n  name: sample", "replicas: 2", "safe tail"} {
		var g outputGate
		out, e := g.push(safe, true)
		if out != safe || e != nil {
			t.Fatal(e)
		}
	}
}
func TestChatSafetyProgress(t *testing.T) {
	g := outputGate{key: sentinel}
	a, e := g.push("Check the Events panel before looking at logs. synthetic-", false)
	if e != nil || !strings.Contains(a, "Events") || strings.Contains(a, "synthetic") {
		t.Fatal("safe progress")
	}
	if _, e = g.push("private", true); e == nil {
		t.Fatal("split key")
	}
}

func TestChatSafetyAmbiguousTail(t *testing.T) {
	for _, tail := range []string{"-----BEGIN RSA PRI", "safe\nsynthetic-pri", "sk-ant-", "Bearer "} {
		g := outputGate{key: sentinel}
		out, e := g.push(tail, true)
		if e == nil || out != "" {
			t.Fatal("released ambiguous suffix")
		}
	}
}
