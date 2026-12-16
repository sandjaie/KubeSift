/*
Purpose: Project typed status and declared backend links for investigations.
Used by: KubeSift read-only investigations.
Responsibilities: Share only bounded quantities, replica counts, ports and readiness observations.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"encoding/json"
	"github.com/sandjaie/KubeSift/internal/kube"
	autoscaling "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	networking "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func (i item) resources(prefix string, values core.ResourceList) {
	for _, key := range []core.ResourceName{core.ResourceCPU, core.ResourceMemory} {
		if q, ok := values[key]; ok && q.Sign() >= 0 {
			i[prefix+string(key)] = q.String()
		}
	}
}
func (i item) port(p intstr.IntOrString) {
	if p.Type == intstr.Int && p.IntVal > 0 && p.IntVal <= 65535 {
		i["targetPort"] = p.IntVal
	}
	if p.Type == intstr.String && len(p.StrVal) <= 15 && nameOK(p.StrVal) {
		i["targetPort"] = p.StrVal
	}
}

func (a *Run) backend(s *Snapshot, p kube.ResourceRef, b networking.IngressBackend) bool {
	if b.Service == nil || !nameOK(b.Service.Name) {
		s.Result.Gap = "unavailable backend"
		return true
	}
	ref := kube.ResourceRef{Connection: p.Connection, Kind: "Service", APIVersion: "v1", Namespace: p.Namespace, Name: b.Service.Name}
	i := item{"relatedKind": "Service", "ref": a.resource(ref, "services")}
	if !a.Scope.covers(ref) {
		return s.add(i)
	}
	i["name"] = ref.Name
	port := b.Service.Port
	if port.Name != "" {
		i.port(intstr.FromString(port.Name))
	} else {
		i.port(intstr.FromInt32(port.Number))
	}
	return s.add(i)
}

func (a *Run) serviceStatus(s *Snapshot, p kube.ResourceRef, raw string) error {
	switch p.Kind {
	case "Ingress":
		var obj networking.Ingress
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ErrInvalid
		}
		if obj.Spec.DefaultBackend != nil && !a.backend(s, p, *obj.Spec.DefaultBackend) {
			return nil
		}
		for _, rule := range obj.Spec.Rules {
			if rule.HTTP != nil {
				for _, path := range rule.HTTP.Paths {
					if !a.backend(s, p, path.Backend) {
						return nil
					}
				}
			}
		}
		if len(s.Result.Items) == 1 {
			s.Result.Gap = "unavailable backend"
		}
	case "Service":
		var obj core.Service
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ErrInvalid
		}
		for _, port := range obj.Spec.Ports {
			i := item{"port": port.Port}
			i.port(port.TargetPort)
			if !s.add(i) {
				break
			}
		}
	case "EndpointSlice":
		var obj discovery.EndpointSlice
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ErrInvalid
		}
		ready, unknown := 0, 0
		for _, ep := range obj.Endpoints {
			if ep.Conditions.Ready == nil {
				unknown++
			} else if *ep.Conditions.Ready {
				ready++
			}
		}
		s.add(item{"endpoints": len(obj.Endpoints), "readyEndpoints": ready, "unknownReadiness": unknown})
	case "HorizontalPodAutoscaler":
		var obj autoscaling.HorizontalPodAutoscaler
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ErrInvalid
		}
		i := item{"maxReplicas": obj.Spec.MaxReplicas, "currentReplicas": obj.Status.CurrentReplicas, "desiredReplicas": obj.Status.DesiredReplicas}
		i.count("minReplicas", obj.Spec.MinReplicas)
		if !s.add(i) {
			return nil
		}
		if len(obj.Status.CurrentMetrics) == 0 || len(obj.Spec.Metrics) == 0 {
			s.Result.Gap = "missing autoscaling metrics"
		}
		for _, m := range obj.Spec.Metrics {
			r := m.Resource
			if r == nil || (r.Name != core.ResourceCPU && r.Name != core.ResourceMemory) {
				s.Result.Gap = "unsupported autoscaling metric"
				continue
			}
			i := item{"resource": r.Name}
			i.count("targetUtilizationPercent", r.Target.AverageUtilization)
			if r.Target.AverageValue != nil {
				i["targetAverage"] = r.Target.AverageValue.String()
			}
			if !s.add(i) {
				return nil
			}
		}
		for _, m := range obj.Status.CurrentMetrics {
			r := m.Resource
			if r == nil || (r.Name != core.ResourceCPU && r.Name != core.ResourceMemory) {
				s.Result.Gap = "unsupported autoscaling metric"
				continue
			}
			i := item{"resource": r.Name}
			i.count("currentUtilizationPercent", r.Current.AverageUtilization)
			if r.Current.AverageValue != nil {
				i["currentAverage"] = r.Current.AverageValue.String()
			}
			if !s.add(i) {
				return nil
			}
		}
	}
	return nil
}
