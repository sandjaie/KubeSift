/*
Purpose: Keep dedicated operation safeguards in Sift configuration reviews.
Used by: Sift edit, create and server-side apply preparation.
Responsibilities: Check local intent and the effective admitted object before issuing a token.
Important: Manual editors do not select this policy. Sparse Apply omissions are resolved by the server.
*/
package operation

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/sandjaie/KubeSift/internal/kube"
)

var ErrSeparateReview = errors.New("This draft includes a change that needs a dedicated operation. Keep the draft and review that change separately.")

func CheckSiftDiff(target kube.ResourceRef, before, after []byte, creating bool) error {
	return checkSiftJSON(target, before, after, creating, false)
}

func checkSiftJSON(target kube.ResourceRef, before, after []byte, creating, sparse bool) error {
	decode := func(raw []byte) (map[string]any, error) {
		if len(raw) > editLimit || !json.Valid(raw) {
			return nil, invalidEditYAML()
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var obj map[string]any
		if decoder.Decode(&obj) != nil || obj == nil {
			return nil, invalidEditYAML()
		}
		return obj, nil
	}
	var original map[string]any
	if !creating {
		var err error
		original, err = decode(before)
		if err != nil {
			return err
		}
	}
	desired, err := decode(after)
	if err != nil {
		return err
	}
	return checkSiftObjects(target, original, desired, creating, sparse)
}

func checkSiftObjects(target kube.ResourceRef, before, after map[string]any, creating, sparse bool) error {
	changed := func(path ...string) bool {
		var old, newValue any = before, after
		var found, had bool
		for _, key := range path {
			a, _ := old.(map[string]any)
			b, ok := newValue.(map[string]any)
			if !ok {
				return true
			}
			old, had = a[key]
			newValue, found = b[key]
			if !found && sparse {
				return false
			}
			if !found {
				newValue = map[string]any{}
			}
		}
		return had != found || found && !reflect.DeepEqual(old, newValue)
	}
	group, _, ok := strings.Cut(target.APIVersion, "/")
	if !ok {
		group = ""
	}
	switch group + "/" + target.Kind {
	case "apps/Deployment", "apps/StatefulSet", "apps/DaemonSet":
		if !creating && target.Kind != "DaemonSet" && changed("spec", "replicas") {
			return ErrSeparateReview
		}
		if changed("spec", "template", "metadata", "annotations", "kubectl.kubernetes.io/restartedAt") {
			return ErrSeparateReview
		}
	case "/Node":
		if creating || changed("spec", "unschedulable") {
			return ErrSeparateReview
		}
	case "/Secret", "/ConfigMap":
		if strings.HasPrefix(target.Name, "sh.helm.release.v1.") || helmStorage(before) || helmStorage(after) {
			return ErrSeparateReview
		}
	case "project.openshift.io/Project", "project.openshift.io/ProjectRequest", "route.openshift.io/Route":
		return ErrSeparateReview
	case "build.openshift.io/Build", "build.openshift.io/BuildRequest":
		if creating || changed("status", "cancelled") {
			return ErrSeparateReview
		}
	case "operators.coreos.com/InstallPlan":
		if creating || changed("spec", "approved") {
			return ErrSeparateReview
		}
	case "operators.coreos.com/Subscription", "operators.coreos.com/ClusterServiceVersion":
		if creating || changed("spec") {
			return ErrSeparateReview
		}
	}
	return nil
}

func helmStorage(obj map[string]any) bool {
	metadata, _ := obj["metadata"].(map[string]any)
	labels, _ := metadata["labels"].(map[string]any)
	name, _ := metadata["name"].(string)
	return obj["type"] == "helm.sh/release.v1" || labels["owner"] == "helm" || strings.HasPrefix(name, "sh.helm.release.v1.")
}
