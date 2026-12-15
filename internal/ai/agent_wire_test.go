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
		step := agentStep{agentReply{"private", []inv.Call{{ID: "second", Name: "discover", Arguments: []byte("{}")}}}, []inv.Result{{ID: "E1"}}}
		p, e := agentRequest(b, q, []agentStep{step})
		if e != nil || strings.Contains(string(p.body), "private") || strings.Count(string(p.body), "second") != 2 || !strings.Contains(p.url, "/gateway/v1/") {
			t.Fatal(e, string(p.body))
		}
		if !strings.Contains(string(p.body), "use the read-only tools") || !strings.Contains(string(p.body), "kubectl") || strings.Contains(string(p.body), "text-only chat") {
			t.Fatal("live status questions must direct the model to obtain evidence through approved tools")
		}
		step.Results = nil
		if _, e = agentRequest(b, q, []agentStep{step}); e == nil {
			t.Fatal("unpaired")
		}
	}
}
