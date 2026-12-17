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

func TestChatAmbiguousBoundary(t *testing.T) {
	for _, suffix := range []string{"\n", "  ", "\r\n```", "\tmore", "\u0060."} {
		prefix := strings.Repeat("safe ", 8)
		reply := prefix + "synthetic-pri" + suffix
		for split := len(prefix); split <= len(reply); split++ {
			g := outputGate{key: sentinel}
			first, e := g.push(reply[:split], false)
			next, err := g.push(reply[split:], true)
			if e == nil && err == nil || strings.Contains(first+next, "synthetic") {
				t.Fatal("ambiguous fragment escaped", split)
			}
		}
	}
}
func TestChatEnvCredential(t *testing.T) {
	for _, bad := range []string{"TEAM_API_KEY=abc-private", "DB_PASSWORD=abc-private", "AWS_SESSION_TOKEN=abc-private"} {
		if checkText(bad) == nil {
			t.Fatal("missed assignment")
		}
		if _, e := buildRequest(binding{endpoint: claude}, "m", "next", []Turn{{Question: bad, Answer: "ok", Status: "complete"}}, Hints{}); e != unsafeText {
			t.Fatal("replay")
		}
		var g outputGate
		g.push(strings.Repeat("safe ", 8)+bad[:6], false)
		if out, e := g.push(bad[6:], true); out != "" || e != unsafeText {
			t.Fatal("stream")
		}
	}
}
