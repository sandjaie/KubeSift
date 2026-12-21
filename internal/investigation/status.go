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

func (i item) protocol(protocol core.Protocol) {
	switch protocol {
	case core.ProtocolTCP, core.ProtocolUDP, core.ProtocolSCTP:
		i["protocol"] = protocol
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
	if port.Name != "" && len(port.Name) <= 15 && nameOK(port.Name) {
		i["servicePort"] = port.Name
	} else if port.Number > 0 && port.Number <= 65535 {
		i["servicePort"] = port.Number
	}
	return s.add(i)
}

func (a *Run) sameServiceNamespace(p kube.ResourceRef) bool {
	return a.inspectedService.UID != "" && a.inspectedService.Namespace == p.Namespace && a.Scope.covers(p) && a.Scope.covers(a.inspectedService)
}

func (a *Run) serviceStatus(s *Snapshot, p kube.ResourceRef, raw string) error {
	switch p.Kind {
	case "Ingress":
		var obj networking.Ingress
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ErrInvalid
		}
		if !s.add(item{"classSpecified": obj.Spec.IngressClassName != nil, "reportedAddresses": len(obj.Status.LoadBalancer.Ingress)}) {
			return nil
		}
		before := len(s.Result.Items)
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
		if len(s.Result.Items) == before {
			s.Result.Gap = "unavailable backend"
		}
	case "Pod":
		if p.APIVersion != "v1" || !a.sameServiceNamespace(p) || len(a.serviceSelector) == 0 {
			return nil
		}
		var pod struct {
			Metadata struct{ Labels map[string]string }
		}
		if json.Unmarshal([]byte(raw), &pod) != nil {
			return ErrInvalid
		}
		matches := true
		for key, value := range a.serviceSelector {
			if got, ok := pod.Metadata.Labels[key]; !ok || got != value {
				matches = false
				break
			}
		}
		s.add(item{"serviceName": a.inspectedService.Name, "matchesServiceSelector": matches})
	case "Service":
		var obj core.Service
		if json.Unmarshal([]byte(raw), &obj) != nil {
			return ErrInvalid
		}
		if p.APIVersion != "v1" {
			return ErrInvalid
		}
		if a.Scope.covers(p) {
			a.inspectedService = p
			a.serviceSelector = obj.Spec.Selector
		}
		s.add(item{"selectorKeys": len(obj.Spec.Selector)})
		for _, port := range obj.Spec.Ports {
			i := item{"port": port.Port}
			if port.Name != "" && len(port.Name) <= 15 && nameOK(port.Name) {
				i["portName"] = port.Name
			}
			i.protocol(port.Protocol)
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
		summary := item{"endpoints": len(obj.Endpoints), "readyEndpoints": ready, "unknownReadiness": unknown}
		// Compare the association locally. Never project arbitrary labels or addresses.
		if a.sameServiceNamespace(p) && obj.Labels[discovery.LabelServiceName] == a.inspectedService.Name {
			summary["serviceName"] = a.inspectedService.Name
			for _, owner := range obj.OwnerReferences {
				if owner.Kind == "Service" && owner.APIVersion == "v1" && owner.Name == a.inspectedService.Name && owner.UID != "" {
					summary["serviceOwnerMatches"] = string(owner.UID) == a.inspectedService.UID
				}
			}
		}
		if !s.add(summary) {
			return nil
		}
		for _, port := range obj.Ports {
			if port.Port == nil || *port.Port < 1 || *port.Port > 65535 {
				continue
			}
			i := item{"port": *port.Port}
			if port.Protocol != nil {
				i.protocol(*port.Protocol)
			}
			if port.Name != nil && nameOK(*port.Name) && len(*port.Name) <= 15 {
				i["portName"] = *port.Name
			}
			if !s.add(i) {
				return nil
			}
		}
		for _, ep := range obj.Endpoints {
			x := ep.TargetRef
			if x == nil || x.Kind != "Pod" || x.APIVersion != "" && x.APIVersion != "v1" || x.Namespace != p.Namespace || !nameOK(x.Name) || !a.Scope.covers(p) {
				continue
			}
			i := item{"pod": x.Name}
			if ep.Conditions.Ready != nil {
				i["ready"] = *ep.Conditions.Ready
			}
			if ep.Conditions.Serving != nil {
				i["serving"] = *ep.Conditions.Serving
			}
			if ep.Conditions.Terminating != nil {
				i["terminating"] = *ep.Conditions.Terminating
			}
			if uid := a.observedPods[[2]string{p.Namespace, x.Name}]; uid != "" && x.UID != "" {
				i["podUIDMatches"] = uid == string(x.UID)
			}
			if !s.add(i) {
				break
			}
		}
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
