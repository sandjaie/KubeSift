/*
Purpose: Apply bounded suggestions to temporary native YAML drafts.
Used by: The Sift configuration bridge and local outcome checks.
Responsibilities: Protect identity, preserve exact JSON values and compare reviewed projections.
Important: Never return a local document or its fingerprint to the provider.
*/
package operation

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"

	"github.com/sandjaie/KubeSift/internal/kube"
)

type SiftField struct {
	Path string
	JSON string
}

var invalidSuggestion = errors.New("The suggested field cannot be applied to this local draft. Check the target and request a revised plan.")

func (f SiftField) path() ([]string, error) {
	if !strings.HasPrefix(f.Path, "/") || len(f.Path) > 512 || len(f.JSON) > 4096 || !json.Valid([]byte(f.JSON)) {
		return nil, invalidSuggestion
	}
	keys := strings.Split(f.Path[1:], "/")
	if len(keys) > 16 {
		return nil, invalidSuggestion
	}
	for i, k := range keys {
		if k == "" || k == "." || k == ".." || strings.Contains(strings.NewReplacer("~0", "", "~1", "").Replace(k), "~") {
			return nil, invalidSuggestion
		}
		keys[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(k)
	}
	switch keys[0] {
	case "apiVersion", "kind", "status", "stringData":
		return nil, invalidSuggestion
	case "metadata":
		if len(keys) < 3 || keys[1] != "annotations" && keys[1] != "labels" {
			return nil, invalidSuggestion
		}
	}
	return keys, nil
}

func ValidateSiftFields(changes []SiftField) error {
	if len(changes) > 16 {
		return invalidSuggestion
	}
	for i, f := range changes {
		if _, e := f.path(); e != nil {
			return e
		}
		for _, prev := range changes[:i] {
			if strings.HasPrefix(f.Path+"/", prev.Path+"/") || strings.HasPrefix(prev.Path+"/", f.Path+"/") {
				return invalidSuggestion
			}
		}
	}
	return nil
}

func SiftYAML(ref kube.ResourceRef, original string, changes []SiftField) (string, error) {
	if ValidateSiftFields(changes) != nil || ref.Kind == "Secret" && len(changes) > 0 {
		return "", invalidSuggestion
	}
	var root map[string]any
	if original == "" {
		meta := map[string]any{"name": ref.Name}
		if ref.Namespace != "" {
			meta["namespace"] = ref.Namespace
		}
		root = map[string]any{"apiVersion": ref.APIVersion, "kind": ref.Kind, "metadata": meta}
	} else {
		var err error
		root, err = parseEditYAML(original)
		if err != nil {
			return "", err
		}
	}
	for _, change := range changes {
		keys, _ := change.path()
		value, err := parseEditYAML(`{"v":` + change.JSON + `}`)
		if err != nil {
			return "", invalidSuggestion
		}
		var node any = root
		for i, k := range keys {
			last := i == len(keys)-1
			switch m := node.(type) {
			case map[string]any:
				if last {
					m[k] = value["v"]
					continue
				}
				if _, ok := m[k]; !ok {
					if _, e := strconv.Atoi(keys[i+1]); e == nil {
						return "", invalidSuggestion
					}
					m[k] = map[string]any{}
				}
				node = m[k]
			case []any:
				idx, e := strconv.Atoi(k)
				if e != nil || idx < 0 || idx >= len(m) || strconv.Itoa(idx) != k {
					return "", invalidSuggestion
				}
				if last {
					m[idx] = value["v"]
				} else {
					node = m[idx]
				}
			default:
				return "", invalidSuggestion
			}
		}
	}
	return renderEdit(root)
}

func CheckSiftCreateIdentity(r kube.ResourceRef, req CreateRequest) error {
	if req.Namespace != r.Namespace || req.Resource != "" {
		return invalidSuggestion
	}
	_, version, kind, name, e := parseCreateDocument(req.YAML, r.Namespace)
	if e != nil {
		return e
	}
	if kind != r.Kind || version != r.APIVersion || name != r.Name {
		return invalidSuggestion
	}
	return nil
}

// Compare the admitted document, excluding status and server bookkeeping.
// A controller rewrite makes this conservative comparison inconclusive.
func SiftFingerprint(yaml string) ([32]byte, error) {
	obj, e := parseEditYAML(yaml)
	if e != nil {
		return [32]byte{}, e
	}
	raw, e := json.Marshal(obj)
	if e != nil {
		return [32]byte{}, e
	}
	return siftFingerprint(raw)
}
func siftFingerprint(raw []byte) ([32]byte, error) {
	obj, e := applyProjection(raw)
	if e != nil {
		return [32]byte{}, e
	}
	delete(obj, "status")
	data, e := json.Marshal(obj)
	return sha256.Sum256(data), e
}
func ownershipFingerprint(raw []byte, version string) [32]byte {
	fields := managedApplyFields(raw, version)
	if fields.incomplete || fields.self.Empty() {
		return [32]byte{}
	}
	return sha256.Sum256([]byte(fields.self.String() + "\x00" + fields.self.Intersection(fields.others).String()))
}
func (a ApplyReview) SiftOwnership() [32]byte { return a.siftOwnership }
func SiftMatches(capture kube.EditCapture, digest, ownership [32]byte, apply bool) bool {
	actual, e := siftFingerprint(capture.ObjectJSON)
	if e != nil || actual != digest {
		return false
	}
	return !apply || ownership != ([32]byte{}) && ownershipFingerprint(capture.ObjectJSON, capture.Target.Ref().APIVersion) == ownership
}

// Compare the normalized local document with admission before retaining the
// server fingerprint. Only a full edit expresses removal by omission here.
// Sparse Apply also checks the admitted manager field set on the fresh read.
func SiftAdmittedIntent(before, desired, server string) bool {
	if desired == server {
		return true
	}
	want, e := parseEditYAML(desired)
	if e != nil {
		return false
	}
	got, e := parseEditYAML(server)
	if e != nil {
		return false
	}
	var old map[string]any
	if before != "" {
		old, e = parseEditYAML(before)
		if e != nil {
			return false
		}
	}
	return matchesIntent(old, want, got)
}

func matchesIntent(before, want, got map[string]any) bool {
	for key := range before {
		if _, kept := want[key]; !kept {
			if _, restored := got[key]; restored {
				return false
			}
		}
	}
	for key, value := range want {
		actual, present := got[key]
		if !present {
			return false
		}
		if fields, ok := value.(map[string]any); ok {
			prior, _ := before[key].(map[string]any)
			current, ok := actual.(map[string]any)
			if !ok || !matchesIntent(prior, fields, current) {
				return false
			}
		} else if !reflect.DeepEqual(value, actual) {
			return false
		}
	}
	return true
}
