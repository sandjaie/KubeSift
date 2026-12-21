/*
Purpose: Verify request boundaries across supported adapters.
Used by: Investigation regression tests.
Responsibilities: Assert exact result pairing and no conversation or native identity replay.
Important: Keep private data local and use explicit targets.
*/
package ai

import (
	inv "github.com/sandjaie/KubeSift/internal/investigation"
	"github.com/sandjaie/KubeSift/internal/model"
	"strings"
	"testing"
)

func TestAgentWire(t *testing.T) {
	q := Investigation{Scope: inv.Scope{Connection: model.ConnectionRef{ID: "private", Generation: 1}, Namespace: "shop"}, Model: "example", Question: "Which deployments are failing?"}
	for provider, d := range providers {
		b := binding{endpoint: Endpoint{provider, "https://fixture.invalid/gateway", d.auth}}
		step := modelStep{{modelCall{"second", "discover", []byte("{}")}, []byte(`{"evidence":"E1"}`)}}
		p, e := agentRequest(b, q, nativeRegistry(&agentFixtureAccess{}), []modelStep{step}, 7)
		if e != nil || strings.Contains(string(p.body), "private") || strings.Count(string(p.body), "second") != 2 || !strings.Contains(p.url, "/gateway/v1/") {
			t.Fatal(e, string(p.body))
		}
		if !strings.Contains(string(p.body), "use the read-only tools") || !strings.Contains(string(p.body), "kubectl") || strings.Contains(string(p.body), "text-only chat") {
			t.Fatal("live status questions must direct the model to obtain evidence through approved tools")
		}
		final, err := agentRequest(b, q, nativeRegistry(&agentFixtureAccess{}), []modelStep{step}, 0)
		choice := `"tool_choice":"none"`
		if provider == "claude" {
			choice = `"tool_choice":{"type":"none"}`
		}
		if err != nil || !strings.Contains(string(final.body), choice) || !strings.Contains(string(final.body), "E1") || strings.Contains(string(p.body), "tool_choice") {
			t.Fatal("wrong final request", provider, err)
		}
		step[0].Body = nil
		if _, e = agentRequest(b, q, nativeRegistry(&agentFixtureAccess{}), []modelStep{step}, 7); e == nil {
			t.Fatal("unpaired")
		}
	}
}

func TestAgentLastRead(t *testing.T) {
	q := Investigation{Scope: inv.Scope{Connection: model.ConnectionRef{ID: "private", Generation: 1}, Namespace: "shop"}, Model: "example", Question: "Which deployments are failing?"}
	d := providers["openai"]
	for _, url := range []string{d.base, "https://fixture.invalid/gateway"} {
		b := binding{endpoint: Endpoint{"openai", url, d.auth}}
		for _, remaining := range []int{2, 1, 0} {
			p, err := agentRequest(b, q, nativeRegistry(&agentFixtureAccess{}), nil, remaining)
			single := strings.Contains(string(p.body), `"parallel_tool_calls":false`)
			if err != nil || single != (remaining == 1 && url == d.base) {
				t.Fatal(url, remaining, err)
			}
		}
	}
}

func agentRequest(b binding, q Investigation, reg *toolRegistry, steps []modelStep, remaining int) (prepared, error) {
	a, e := adapterFor(b.endpoint.Provider)
	if e != nil {
		return prepared{}, e
	}
	r, e := liveRound(q, reg, steps, remaining)
	if e != nil {
		return prepared{}, e
	}
	p, _, e := fitRound(a, b.endpoint, r, replayWindow{})
	return p, e
}

func TestSiftFindingTools(t *testing.T) {
	q := Investigation{Scope: inv.Scope{Connection: model.ConnectionRef{ID: "local", Generation: 1}, Namespace: "shop"}, Model: "example", Question: "check"}
	r, e := liveRound(q, nativeRegistry(&agentFixtureAccess{}), nil, 8)
	if e != nil {
		t.Fatal(e)
	}
	for _, hint := range []string{"discovery.k8s.io", "EndpointSlice", "name prefix", "reachability", "resource token"} {
		if !strings.Contains(r.System, hint) {
			t.Errorf("missing %s", hint)
		}
	}
	for _, d := range inv.Definitions() {
		if d.Name == "list" && !strings.Contains(string(d.Schema), "pattern") {
			t.Error("literal plural allowed by list schema")
		}
		if d.Name == "inspect" && (!strings.Contains(string(d.Schema), `"then"`) || !strings.Contains(string(d.Schema), `"else"`)) {
			t.Error("ambiguous ref and name accepted by inspect schema")
		}
	}
}
