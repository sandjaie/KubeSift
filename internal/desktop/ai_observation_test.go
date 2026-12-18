/*
Purpose: Keep workload effects distinct from rollout readiness.
Used by: Sift desktop tests.
Responsibilities: Check counts, restart marker, reviewed template and deletion evidence.
Important: No raw workload fields may reach a provider.
*/
package desktop

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/sandjaie/KubeSift/internal/ai"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/operation"
)

func TestSiftObservation(t *testing.T) {
	body := `{"metadata":{"uid":"old"},"spec":{"replicas":2,"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"private"}}}},"status":{"readyReplicas":1}}`
	v := kube.ResourceDetail{ObjectJSON: body}
	result := operation.OperationResult{State: "accepted", Scale: &operation.ScaleResultData{Requested: 2}}
	o := workloadEffect(v, result, ai.Receipt{Action: "scale"})
	if o.Effect != "observed" || !strings.Contains(o.Detail, "ready 1") {
		t.Fatal(o)
	}
	result.Scale.Requested = 3
	if workloadEffect(v, result, ai.Receipt{Action: "scale"}).Effect != "contradicted" {
		t.Fatal("wrong count")
	}
	result.Restart = &operation.RestartResultData{RequestedAt: "private"}
	o = workloadEffect(v, result, ai.Receipt{Action: "restart"})
	if o.Effect != "observed" || strings.Contains(o.Detail, "private") {
		t.Fatal(o)
	}
	yaml, e := kube.RenderEditYAML([]byte(`{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"private"}}}`))
	if e != nil {
		t.Fatal(e)
	}
	o = workloadEffect(v, result, ai.Receipt{Action: "rollback", Template: sha256.Sum256([]byte(yaml))})
	if o.Effect != "observed" {
		t.Fatal(o)
	}
	for detail, effect := range map[string]string{"absent": "observed", "replaced": "observed", "terminating": "pending", "forbidden": "unverified", "unavailable": "unverified"} {
		got := deleteEffect(operation.DeleteObservation{State: detail})
		if got.Detail != detail || got.Effect != effect {
			t.Fatal(got)
		}
	}
}
