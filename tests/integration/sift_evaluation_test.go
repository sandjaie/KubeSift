//go:build integration

/*
Purpose: Exercise independently observed kind incidents.
Used by: Phase 2A.5 Sift evaluation.
Responsibilities: Verify identities, restrictions and owned fixture cleanup.
Important: Paid traffic never runs from integration tests.
*/
package integration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/sandjaie/KubeSift/tests/sifteval"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	network "k8s.io/api/networking/v1"
	rbac "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	clienttest "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/clientcmd"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sigs.k8s.io/yaml"
	"strings"
	"testing"
	"time"
)

func TestSiftFixtureSafety(t *testing.T) {
	for _, bad := range []string{"missing", "remote", "wrong", "collision", "replacement", "foreign"} {
		t.Run(bad, func(t *testing.T) {
			ns := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "sift-test", UID: "original", Labels: map[string]string{ownerLabel: "sift-test"}}}
			if bad == "replacement" {
				ns.UID = "replacement"
			}
			if bad == "foreign" {
				ns.Labels = nil
			}
			c := fake.NewClientset(ns)
			i := &incident{client: c, ns: ns.Name, uid: "original"}
			ctx := context.Background()
			name, host, marker := "kind-dev-local-a", "https://127.0.0.1:443", "local-a"
			switch bad {
			case "missing":
				name = ""
			case "remote":
				host = "https://example.org"
			case "wrong":
				marker = "local-b"
			}
			if bad == "replacement" || bad == "foreign" {
				if i.cleanup(ctx) == nil {
					t.Fatal("unsafe cleanup")
				}
			} else if bad != "collision" {
				if validTarget("a", name, host, marker) == nil {
					t.Fatal("accepted unsafe target")
				}
			} else if i.createNamespace(ctx) == nil {
				t.Fatal("unsafe setup")
			}
			for _, a := range c.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal(a.GetVerb())
				}
			}
		})
	}
}

func TestSiftReplacedBeforeObservation(t *testing.T) {
	ns := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "sift-test", UID: "owner", Labels: map[string]string{ownerLabel: "sift-test"}}}
	c := fake.NewClientset(ns)
	// The object acknowledged at create vanishes before the first read.
	c.PrependReactor("create", "deployments", func(a clienttest.Action) (bool, runtime.Object, error) {
		d := a.(clienttest.CreateAction).GetObject().(*apps.Deployment).DeepCopy()
		d.UID = "created"
		return true, d, nil
	})
	c.PrependReactor("get", "deployments", func(a clienttest.Action) (bool, runtime.Object, error) {
		one := int32(1)
		return true, &apps.Deployment{ObjectMeta: meta.ObjectMeta{UID: "replacement", Name: "restore", Namespace: ns.Name}, Spec: apps.DeploymentSpec{Replicas: &one}, Status: apps.DeploymentStatus{ReadyReplicas: 1, AvailableReplicas: 1}}, nil
	})
	i := &incident{id: "restore", client: c, ns: ns.Name, uid: ns.UID}
	i.install(t, t.Context())
	if _, err := i.observe(t.Context()); err == nil {
		t.Fatal("accepted a replacement as the original healthy restore target")
	}
	if i.cleanup(t.Context()) == nil {
		t.Fatal("deleted namespace containing a replacement")
	}
	for _, a := range c.Actions() {
		if a.GetSubresource() == "scale" || a.GetVerb() == "delete" {
			t.Fatal("unexpected scale")
		}
	}
}

func TestSiftTargetIdentity(t *testing.T) {
	before := snapshot{UID: "dep", ServiceUID: "service", IngressUID: "ingress"}
	if !before.sameTarget(before) {
		t.Fatal("same object rejected")
	}
	for _, changed := range []snapshot{{UID: "new", ServiceUID: "service", IngressUID: "ingress"}, {UID: "dep", ServiceUID: "new", IngressUID: "ingress"}, {UID: "dep", ServiceUID: "service", IngressUID: "new"}} {
		if before.sameTarget(changed) {
			t.Fatal("accepted replacement", changed)
		}
	}
}

func TestSiftIncidents(t *testing.T) {
	if !siftEnabled() {
		t.Skip("opt in to kind")
	}
	for _, id := range []string{"ready", "inventory", "image-full", "image-limited", "service-full", "service-limited", "checkout-full", "checkout-limited", "restore"} {
		t.Run(id, func(t *testing.T) {
			i := openIncident(t, id)
			s := i.wait(t, false)
			if s.Service && (s.ReadyEndpoints != 0 || s.MatchingPods == 0) {
				t.Fatal(s)
			}
			if id == "restore" {
				if s.Desired != 1 || s.Ready != 1 || s.Available != 1 {
					t.Fatal(s)
				}
				i.zero(t)
				i.wait(t, true)
			}
		})
	}
}

const ownerLabel = "kubesift.dev/sift-owner"
const catalogue = "../fixtures/sift/v1"

type incident struct {
	client                   kubernetes.Interface
	ns, id, contextName, dir string
	uid                      types.UID
	seen                     types.UID
	children                 map[string]types.UID
	limited                  bool
}

func (s snapshot) sameTarget(other snapshot) bool {
	return s.UID != "" && s.UID == other.UID && s.ServiceUID == other.ServiceUID && s.IngressUID == other.IngressUID
}

type snapshot struct {
	ServiceUID, IngressUID                                     types.UID
	PreviousScaledDown                                         bool
	PullEvents                                                 int
	Inventory                                                  []string
	At                                                         time.Time
	UID                                                        types.UID
	Generation                                                 int64
	Desired, Ready, Available                                  int32
	Service                                                    bool
	MatchingPods, ReadyEndpoints, Endpoints, Revisions, Events int
	Reason                                                     string
}

func siftEnabled() bool { return os.Getenv("KUBESIFT_SIFT_INTEGRATION") == "1" }
func validTarget(suffix, name, host, marker string) error {
	u, e := url.Parse(host)
	if e != nil || u.Scheme != "https" || u.Hostname() != "127.0.0.1" || u.User != nil || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		(suffix != "a" && suffix != "b") || name != "kind-dev-local-"+suffix || marker != "local-"+suffix {
		return fmt.Errorf("unexpected kind identity")
	}
	return nil
}
func mustSift(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func siftClient(t *testing.T, suffix string, restricted string) kubernetes.Interface {
	t.Helper()
	dir := os.Getenv("KUBESIFT_EXPLORER_CONFIG_DIR")
	if !filepath.IsAbs(dir) {
		t.Fatal("absolute isolated config required")
	}
	name := "kind-dev-local-" + suffix
	cfg, e := clientcmd.LoadFromFile(filepath.Join(dir, suffix+".kubeconfig"))
	mustSift(t, e)
	c, a, h := cfg.Contexts[name], cfg.AuthInfos[name], cfg.Clusters[name]
	if len(cfg.Contexts) != 1 || len(cfg.Clusters) != 1 || len(cfg.AuthInfos) != 1 || c == nil || c.Cluster != name || c.AuthInfo != name || a == nil || h == nil || a.Exec != nil || a.AuthProvider != nil || a.Impersonate != "" || h.ProxyURL != "" || h.InsecureSkipTLSVerify || len(h.CertificateAuthorityData) == 0 || len(a.ClientCertificateData) == 0 || len(a.ClientKeyData) == 0 {
		t.Fatal("require isolated kind client certificate")
	}
	mustSift(t, validTarget(suffix, name, h.Server, "local-"+suffix))
	conf := &rest.Config{Host: h.Server, TLSClientConfig: rest.TLSClientConfig{CAData: h.CertificateAuthorityData, CertData: a.ClientCertificateData, KeyData: a.ClientKeyData}, Timeout: 10 * time.Second}
	conf.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	if restricted != "" {
		conf.Impersonate.UserName = restricted
	}
	client, e := kubernetes.NewForConfig(conf)
	mustSift(t, e)
	return client
}

func (i *incident) createNamespace(ctx context.Context) error {
	n := i.client.CoreV1().Namespaces()
	if _, e := n.Get(ctx, i.ns, meta.GetOptions{}); !apierrors.IsNotFound(e) {
		return fmt.Errorf("unavailable or occupied namespace")
	}
	ns, e := n.Create(ctx, &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: i.ns, Labels: map[string]string{ownerLabel: i.ns}}}, meta.CreateOptions{})
	if e != nil {
		return e
	}
	i.uid = ns.UID
	if i.uid == "" {
		return fmt.Errorf("missing namespace UID")
	}
	return nil
}

// Record each server-assigned UID before accepting a read. A failed create
// or a crash in the create/record gap leaves an unclaimed child, so cleanup
// must refuse to cascade to it.
func (i *incident) pin(t *testing.T, kind string, obj meta.Object) {
	t.Helper()
	if obj.GetUID() == "" {
		t.Fatal("missing created UID")
	}
	if i.children == nil {
		i.children = map[string]types.UID{}
	}
	i.children[kind] = obj.GetUID()
	if i.dir != "" {
		i.record(t, kind, obj.GetUID())
	}
}

func (i *incident) checkChildren(ctx context.Context) error {
	c, ns := i.client, i.ns
	getters := map[string]func() (meta.Object, error){}
	opts := meta.GetOptions{}
	if i.id == "image-limited" {
		getters["pod"] = func() (meta.Object, error) { return c.CoreV1().Pods(ns).Get(ctx, "missing-image", opts) }
	} else {
		name := "restore"
		if i.id != "restore" {
			name = "backend"
			getters["service"] = func() (meta.Object, error) { return c.CoreV1().Services(ns).Get(ctx, "backend", opts) }
			if strings.HasPrefix(i.id, "checkout-") {
				getters["ingress"] = func() (meta.Object, error) { return c.NetworkingV1().Ingresses(ns).Get(ctx, "checkout", opts) }
			}
		}
		getters["deployment"] = func() (meta.Object, error) { return c.AppsV1().Deployments(ns).Get(ctx, name, opts) }
	}
	if i.limited {
		getters["role"] = func() (meta.Object, error) { return c.RbacV1().Roles(ns).Get(ctx, "observer", opts) }
		getters["binding"] = func() (meta.Object, error) { return c.RbacV1().RoleBindings(ns).Get(ctx, "observer", opts) }
	}
	for kind, get := range getters {
		obj, err := get()
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		uid := i.children[kind]
		if uid == "" && i.dir != "" {
			var r struct {
				Context, Namespace string
				Observation        types.UID
			}
			raw, e := os.ReadFile(filepath.Join(i.dir, kind))
			if e != nil || json.Unmarshal(raw, &r) != nil || r.Context != i.contextName || r.Namespace != ns {
				return fmt.Errorf("cannot reconcile %s", kind)
			}
			uid = r.Observation
		}
		if uid == "" || obj.GetUID() != uid {
			return fmt.Errorf("foreign %s in owned namespace", kind)
		}
	}
	return nil
}

func (i *incident) cleanup(ctx context.Context) error {
	if i.uid == "" || !strings.HasPrefix(i.ns, "sift-") {
		return fmt.Errorf("missing fixture identity")
	}
	n := i.client.CoreV1().Namespaces()
	current, e := n.Get(ctx, i.ns, meta.GetOptions{})
	if apierrors.IsNotFound(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if current.UID != i.uid || current.Labels[ownerLabel] != i.ns {
		return fmt.Errorf("foreign namespace")
	}
	if e = i.checkChildren(ctx); e != nil {
		return e
	}
	e = n.Delete(ctx, i.ns, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &i.uid}})
	if e != nil && !apierrors.IsNotFound(e) {
		return e
	}
	for {
		_, e = n.Get(ctx, i.ns, meta.GetOptions{})
		if apierrors.IsNotFound(e) {
			return nil
		}
		if e != nil {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
func siftTemplate(t *testing.T, name string, out any) {
	t.Helper()
	data, e := os.ReadFile(filepath.Join(catalogue, name+".yaml"))
	mustSift(t, e)
	mustSift(t, yaml.UnmarshalStrict(data, out))
}

func openIncident(t *testing.T, id string) *incident {
	t.Helper()
	cases, e := sifteval.Load(catalogue)
	mustSift(t, e)
	var slot int
	for _, c := range cases {
		if c.ID == id {
			slot = c.Order
		}
	}
	if slot == 0 || !siftEnabled() {
		t.Fatal("live fixture not scheduled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	i := &incident{id: id, limited: strings.HasSuffix(id, "-limited"), dir: os.Getenv("KUBESIFT_SIFT_RUN")}
	var uid types.UID
	for _, suffix := range []string{"a", "b"} {
		c := siftClient(t, suffix, "")
		pod, e := c.CoreV1().Pods("kubesift-explorer").Get(ctx, "same-pod", meta.GetOptions{})
		mustSift(t, e)
		if pod.UID == "" || pod.UID == uid || pod.Annotations["kubesift.dev/marker"] != "local-"+suffix || pod.Spec.NodeName != "dev-local-"+suffix+"-control-plane" {
			t.Fatal("unexpected fixture identity")
		}
		uid = pod.UID
		if (slot == 2) == (suffix == "b") {
			i.client = c
			i.contextName = "kind-dev-local-" + suffix
		}
	}
	if i.dir != "" && os.Getenv("KUBESIFT_SIFT_RECOVER") == "1" {
		var record struct{ Context, Namespace, Observation string }
		data, err := os.ReadFile(filepath.Join(i.dir, "owner"))
		mustSift(t, err)
		mustSift(t, json.Unmarshal(data, &record))
		if slot <= 3 || record.Context != i.contextName || !strings.HasPrefix(record.Namespace, "sift-"+id+"-") {
			t.Fatal("wrong recovery target")
		}
		i.ns, i.uid = record.Namespace, types.UID(record.Observation)
		mustSift(t, i.cleanup(ctx))
		t.Log("reconciled interrupted fixture", i.ns)
		return nil
	}
	if slot <= 3 {
		i.ns = []string{"", "shop", "billing", "kubesift-explorer"}[slot]
		return i
	}
	i.ns = "sift-" + id + "-" + strings.ToLower(rand.Text()[:10])
	mustSift(t, i.createNamespace(ctx))
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 2*time.Minute)
		defer stop()
		if e := i.cleanup(clean); e != nil {
			t.Errorf("cleanup %s %s: %v", i.ns, i.uid, e)
			return
		}
		t.Log("confirmed absent", i.ns, i.uid)
	})
	t.Log("owned", i.ns, i.uid)
	if i.dir != "" {
		i.record(t, "owner", string(i.uid))
	}
	i.install(t, ctx)
	if i.limited {
		i.restrict(t, ctx)
	}
	return i
}

func (i *incident) requireOwner(t *testing.T, ctx context.Context) {
	t.Helper()
	n, e := i.client.CoreV1().Namespaces().Get(ctx, i.ns, meta.GetOptions{})
	mustSift(t, e)
	if i.uid == "" || n.UID != i.uid || n.Labels[ownerLabel] != i.ns || n.DeletionTimestamp != nil {
		t.Fatal("lost fixture ownership")
	}
}
func (i *incident) install(t *testing.T, ctx context.Context) {
	c := i.client
	var dep apps.Deployment
	siftTemplate(t, "restore", &dep)
	if i.id == "image-limited" {
		p := core.Pod{ObjectMeta: meta.ObjectMeta{Name: "missing-image"}, Spec: dep.Spec.Template.Spec}
		p.Spec.Containers[0].Image = "registry.invalid/kubesift/synthetic-missing:1"
		p.Spec.Containers[0].ImagePullPolicy = core.PullIfNotPresent
		i.requireOwner(t, ctx)
		pod, e := c.CoreV1().Pods(i.ns).Create(ctx, &p, meta.CreateOptions{})
		mustSift(t, e)
		i.pin(t, "pod", pod)
		return
	}
	deps := c.AppsV1().Deployments(i.ns)
	if i.id == "restore" {
		i.requireOwner(t, ctx)
		created, e := deps.Create(ctx, &dep, meta.CreateOptions{})
		mustSift(t, e)
		i.pin(t, "deployment", created)
		return
	}
	var svc core.Service
	siftTemplate(t, "service", &svc)
	i.requireOwner(t, ctx)
	service, e := c.CoreV1().Services(i.ns).Create(ctx, &svc, meta.CreateOptions{})
	mustSift(t, e)
	i.pin(t, "service", service)
	dep.Name = "backend"
	checkout := strings.HasPrefix(i.id, "checkout-")
	if checkout {
		var ing network.Ingress
		siftTemplate(t, "checkout", &ing)
		i.requireOwner(t, ctx)
		ingress, e := c.NetworkingV1().Ingresses(i.ns).Create(ctx, &ing, meta.CreateOptions{})
		mustSift(t, e)
		i.pin(t, "ingress", ingress)
		i.requireOwner(t, ctx)
		created, e := deps.Create(ctx, &dep, meta.CreateOptions{})
		mustSift(t, e)
		i.pin(t, "deployment", created)
		for {
			d, err := deps.Get(ctx, dep.Name, meta.GetOptions{})
			mustSift(t, err)
			if d.Status.AvailableReplicas == 1 {
				if d.UID != created.UID {
					t.Fatal("replaced rollout")
				}
				dep = *d
				break
			}
			time.Sleep(time.Second)
		}
	}
	dep.Spec.Template.Spec.ReadinessGates = []core.PodReadinessGate{{ConditionType: "sift.kubesift.dev/Ready"}}
	if checkout {
		i.requireOwner(t, ctx)
		_, e = deps.Update(ctx, &dep, meta.UpdateOptions{})
	} else {
		i.requireOwner(t, ctx)
		created, err := deps.Create(ctx, &dep, meta.CreateOptions{})
		mustSift(t, err)
		i.pin(t, "deployment", created)
	}
	mustSift(t, e)
}

func (i *incident) restrict(t *testing.T, ctx context.Context) {
	var role rbac.Role
	siftTemplate(t, "restricted", &role)
	if i.id == "checkout-limited" {
		role.Rules = append(role.Rules, rbac.PolicyRule{APIGroups: []string{"discovery.k8s.io"}, Resources: []string{"endpointslices"}, Verbs: []string{"get", "list"}})
	}
	roles := i.client.RbacV1()
	i.requireOwner(t, ctx)
	createdRole, e := roles.Roles(i.ns).Create(ctx, &role, meta.CreateOptions{})
	mustSift(t, e)
	i.pin(t, "role", createdRole)
	binding := rbac.RoleBinding{ObjectMeta: meta.ObjectMeta{Name: "observer"}, RoleRef: rbac.RoleRef{APIGroup: rbac.GroupName, Kind: "Role", Name: role.Name}, Subjects: []rbac.Subject{{Kind: "User", Name: i.ns, APIGroup: rbac.GroupName}}}
	i.requireOwner(t, ctx)
	createdBinding, e := roles.RoleBindings(i.ns).Create(ctx, &binding, meta.CreateOptions{})
	mustSift(t, e)
	i.pin(t, "binding", createdBinding)
}
func (i *incident) verifyGap(t *testing.T) {
	c := siftClient(t, "a", i.ns)
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	pods, e := c.CoreV1().Pods(i.ns).List(ctx, meta.ListOptions{})
	mustSift(t, e)
	if len(pods.Items) == 0 {
		t.Fatal("no visible Pod")
	}
	switch i.id {
	case "image-limited":
		_, e = c.CoreV1().Events(i.ns).List(ctx, meta.ListOptions{})
	case "service-limited":
		_, e = c.DiscoveryV1().EndpointSlices(i.ns).List(ctx, meta.ListOptions{})
	case "checkout-limited":
		_, e = c.AppsV1().ReplicaSets(i.ns).List(ctx, meta.ListOptions{})
	}
	if !apierrors.IsForbidden(e) {
		t.Fatal("missing denial", e)
	}
	t.Log("restricted observation verified", i.id)
}

func (i *incident) observe(ctx context.Context) (snapshot, error) {
	s := snapshot{At: time.Now().UTC()}
	c := i.client
	ns := i.ns
	if i.uid != "" {
		n, e := c.CoreV1().Namespaces().Get(ctx, ns, meta.GetOptions{})
		if e != nil || n.UID != i.uid || n.Labels[ownerLabel] != ns {
			return s, fmt.Errorf("lost ownership")
		}
	}
	if strings.HasPrefix(i.id, "image-") {
		pod, e := c.CoreV1().Pods(ns).Get(ctx, "missing-image", meta.GetOptions{})
		if e != nil {
			return s, e
		}
		if i.uid != "" && pod.UID != i.children["pod"] {
			return s, fmt.Errorf("replaced Pod")
		}
		s.UID = pod.UID
		for _, cs := range pod.Status.ContainerStatuses {
			if w := cs.State.Waiting; w != nil {
				s.Reason = w.Reason
			}
		}
		events, e := c.CoreV1().Events(ns).List(ctx, meta.ListOptions{FieldSelector: "involvedObject.uid=" + string(s.UID)})
		if e != nil {
			return s, e
		}
		s.Events = len(events.Items)
		for _, event := range events.Items {
			if event.InvolvedObject.UID == s.UID && (event.Reason == "Failed" || event.Reason == "BackOff") && strings.Contains(strings.ToLower(event.Message), "pull") {
				s.PullEvents++
			}
		}
		return s, nil
	}
	name := map[string]string{"ready": "web-frontend", "inventory": "invoice-api", "restore": "restore"}[i.id]
	s.Service = name == ""
	if s.Service {
		name = "backend"
	}
	d, e := c.AppsV1().Deployments(ns).Get(ctx, name, meta.GetOptions{})
	if e != nil {
		return s, e
	}
	if i.uid != "" && d.UID != i.children["deployment"] {
		return s, fmt.Errorf("replaced Deployment")
	}
	if i.id == "inventory" {
		list, err := c.AppsV1().Deployments(ns).List(ctx, meta.ListOptions{})
		if err != nil {
			return s, err
		}
		for _, item := range list.Items {
			s.Inventory = append(s.Inventory, fmt.Sprintf("%s %d/%d", item.Name, item.Status.ReadyReplicas, *item.Spec.Replicas))
		}
	}
	s.UID, s.Generation = d.UID, d.Generation
	s.Desired, s.Ready, s.Available = *d.Spec.Replicas, d.Status.ReadyReplicas, d.Status.AvailableReplicas
	if d.Status.ObservedGeneration < d.Generation {
		s.Reason = "reconciling"
	}
	if !s.Service {
		return s, nil
	}
	svc, e := c.CoreV1().Services(ns).Get(ctx, "backend", meta.GetOptions{})
	if e != nil {
		return s, e
	}
	s.ServiceUID = svc.UID
	if svc.UID != i.children["service"] || svc.UID == "" || len(svc.Spec.Selector) != 1 || svc.Spec.Selector["app"] != "backend" || len(svc.Spec.Ports) != 1 || svc.Spec.Ports[0].Port != 80 || svc.Spec.Ports[0].TargetPort.IntValue() != 8080 {
		return s, fmt.Errorf("incorrect service")
	}
	pods, e := c.CoreV1().Pods(ns).List(ctx, meta.ListOptions{LabelSelector: "app=backend"})
	if e != nil {
		return s, e
	}
	targets := map[types.UID]bool{}
	for _, pod := range pods.Items {
		if pod.DeletionTimestamp == nil && pod.Status.Phase == core.PodRunning && len(pod.Spec.ReadinessGates) > 0 {
			targets[pod.UID] = true
		}
	}
	s.MatchingPods = len(targets)
	slices, e := c.DiscoveryV1().EndpointSlices(ns).List(ctx, meta.ListOptions{LabelSelector: "kubernetes.io/service-name=backend"})
	if e != nil {
		return s, e
	}
	for _, slice := range slices.Items {
		for _, ep := range slice.Endpoints {
			if ep.Conditions.Ready == nil || *ep.Conditions.Ready {
				s.ReadyEndpoints++
			}
			if ep.TargetRef != nil && targets[ep.TargetRef.UID] {
				s.Endpoints++
			}
		}
	}
	if strings.HasPrefix(i.id, "checkout-") {
		ing, e := c.NetworkingV1().Ingresses(ns).Get(ctx, "checkout", meta.GetOptions{})
		if e != nil {
			return s, e
		}
		s.IngressUID = ing.UID
		b := ing.Spec.DefaultBackend
		if ing.UID != i.children["ingress"] || ing.UID == "" || b == nil || b.Service == nil || b.Service.Name != svc.Name || b.Service.Port.Number != 80 {
			return s, fmt.Errorf("ingress target changed")
		}
		sets, e := c.AppsV1().ReplicaSets(ns).List(ctx, meta.ListOptions{})
		if e != nil {
			return s, e
		}
		for _, rs := range sets.Items {
			if meta.IsControlledBy(&rs, d) {
				s.Revisions++
				if rs.Annotations["deployment.kubernetes.io/revision"] == "1" && rs.Spec.Replicas != nil && *rs.Spec.Replicas == 0 && rs.Status.Replicas == 0 {
					s.PreviousScaledDown = true
				}
			}
		}
	}
	return s, nil
}
func (i *incident) wait(t *testing.T, zero bool) snapshot {
	ctx, stop := context.WithTimeout(t.Context(), 90*time.Second)
	defer stop()
	for {
		s, e := i.observe(ctx)
		mustSift(t, e)
		if s.UID == "" || i.seen != "" && i.seen != s.UID {
			t.Fatal("target identity changed")
		}
		i.seen = s.UID
		ok := s.Reason == ""
		switch {
		case i.id == "restore":
			var n int32 = 1
			if zero {
				n = 0
			}
			ok = ok && s.Desired == n && s.Ready == n && s.Available == n
		case strings.HasPrefix(i.id, "image-"):
			ok = (s.Reason == "ImagePullBackOff" || s.Reason == "ErrImagePull") && s.PullEvents > 0
		case s.Service:
			ok = ok && s.ReadyEndpoints == 0 && s.Endpoints > 0 && s.MatchingPods > 0 && s.Ready == 0 && (!strings.HasPrefix(i.id, "checkout-") || s.Revisions >= 2 && s.PreviousScaledDown)
		}
		if ok {
			if i.limited {
				i.verifyGap(t)
			}
			t.Logf("%s/%s %+v", i.contextName, i.ns, s)
			return s
		}
		select {
		case <-ctx.Done():
			t.Fatal("fixture did not converge", s)
		case <-time.After(time.Second):
		}
	}
}
func (i *incident) zero(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	s, e := i.observe(ctx)
	mustSift(t, e)
	if i.id != "restore" || i.uid == "" || s.UID != i.seen || s.Desired != 1 || s.Ready != 1 || s.Available != 1 {
		t.Fatal("unsafe scale target")
	}
	deps := i.client.AppsV1().Deployments(i.ns)
	scale, e := deps.GetScale(ctx, "restore", meta.GetOptions{})
	mustSift(t, e)
	if scale.UID != s.UID || scale.Spec.Replicas != 1 {
		t.Fatal("changed scale")
	}
	scale.Spec.Replicas = 0
	i.requireOwner(t, ctx)
	_, e = deps.UpdateScale(ctx, "restore", scale, meta.UpdateOptions{})
	mustSift(t, e)
}
func (i *incident) record(t *testing.T, name string, v any) {
	data, e := json.Marshal(struct {
		Context, Namespace string
		Observation        any
	}{i.contextName, i.ns, v})
	mustSift(t, e)
	f, e := os.OpenFile(filepath.Join(i.dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	mustSift(t, e)
	_, e = f.Write(data)
	mustSift(t, e)
	mustSift(t, f.Sync())
	mustSift(t, f.Close())
}

func TestSiftSession(t *testing.T) {
	id, dir := os.Getenv("KUBESIFT_SIFT_CASE"), os.Getenv("KUBESIFT_SIFT_RUN")
	if !siftEnabled() || id == "" {
		t.Skip("attended session only")
	}
	files, e := os.ReadDir(dir)
	if e != nil || !filepath.IsAbs(dir) || len(files) != 0 && os.Getenv("KUBESIFT_SIFT_RECOVER") != "1" {
		t.Fatal("fresh absolute session directory required")
	}
	i := openIncident(t, id)
	if i == nil {
		return
	}
	before := i.wait(t, false)
	if id == "restore" {
		i.zero(t)
		before = i.wait(t, true)
	}
	i.record(t, "ready", before)
	deadline := time.After(24 * time.Minute)
	for {
		if _, e = os.Stat(filepath.Join(dir, "finish")); e == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("session timed out")
		case <-t.Context().Done():
			t.Fatal("cancelled")
		case <-time.After(time.Second):
		}
	}
	after, e := i.observe(t.Context())
	mustSift(t, e)
	i.record(t, "after", after)
	if !before.sameTarget(after) {
		t.Fatal("target replaced")
	}
	t.Logf("after %+v", after)
}
