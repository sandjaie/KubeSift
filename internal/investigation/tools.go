/*
Purpose: Define the five model-facing read capabilities.
Used by: KubeSift read-only investigations.
Responsibilities: Validate the complete argument object before resolving any local references.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/sandjaie/KubeSift/internal/kube"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type Call struct {
	ID, Name  string
	Arguments json.RawMessage
}
type Read struct {
	Action, Group, Version, Resource, Namespace, NamePrefix, Page, Ref, Section, Name, Container, Preset string
	Lines                                                                                                int
	Previous                                                                                             bool
	Target                                                                                               kube.ResourceRef
	descriptor                                                                                           kube.APIResourceDescriptor
	plural, containerName                                                                                string
}
type toolSpec struct {
	Name, Description string
	Properties        map[string]string
	Required          []string
}

var tools = []toolSpec{
	{"discover", "Omit both fields to list groups. Supply group and version (empty group for core v1) to obtain resource tokens.", map[string]string{"group": "string", "version": "string"}, nil},
	{"list", "Use a discovered resource token. Namespace defaults to reviewed namespace. Repeat the filter with page token for more.", map[string]string{"resource": "string", "namespace": "string", "namePrefix": "string", "page": "string"}, []string{"resource"}},
	{"inspect", "Choose one format: ref alone (selected or returned token), OR a discovered resource token plus name and optional namespace. Never add a name or namespace to ref. Sections: overview, events, relationships, helm.", map[string]string{"ref": "string", "section": "string", "resource": "string", "namespace": "string", "name": "string"}, nil},
	{"logs", "Use Pod ref and one opaque container token from overview. Metadata only. Supply previous and 1 to 100 lines.", map[string]string{"ref": "string", "container": "string", "previous": "boolean", "lines": "integer"}, []string{"ref", "container", "previous", "lines"}},
	{"metrics", "Use Pod or Node ref for current, container token or Node ref for history 1h, 6h or 24h.", map[string]string{"ref": "string", "preset": "string"}, []string{"ref", "preset"}},
}
var ErrInvalid = errors.New("Invalid investigation read.")
var nameRE = regexp.MustCompile("^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$")
var objectSegment = regexp.MustCompile("^[A-Za-z0-9_:][-A-Za-z0-9._:]*$")

func objectNameOK(version, kind, name string) bool {
	if len(name) > 253 || !objectSegment.MatchString(name) {
		return false
	}
	if version == "image.openshift.io/v1" && kind == "ImageStreamTag" {
		stream, tag, ok := strings.Cut(name, ":")
		return ok && nameOK(stream) && tag != "" && !strings.Contains(tag, ":")
	}
	if version == "rbac.authorization.k8s.io/v1" {
		switch kind {
		case "Role", "RoleBinding", "ClusterRole", "ClusterRoleBinding":
			return true
		}
	}
	if version == "apiregistration.k8s.io/v1" && kind == "APIService" && strings.HasSuffix(name, ".") {
		return len(name) <= 64 && nameOK(strings.TrimSuffix(name, "."))
	}
	return nameOK(name)
}

var resourceToken = regexp.MustCompile("^[a-f0-9]{32}$")
var partRE = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
var kindRE = regexp.MustCompile("^[A-Za-z][A-Za-z0-9]*$")

func nameOK(s string) bool { return len(s) <= 253 && nameRE.MatchString(s) }
func Parse(c Call) (Read, error) {
	var r Read
	if len(c.ID) > 128 || !partRE.MatchString(c.ID) || len(c.Arguments) > 8192 || !utf8.Valid(c.Arguments) {
		return r, ErrInvalid
	}
	var tool toolSpec
	for _, v := range tools {
		if v.Name == c.Name {
			tool = v
		}
	}
	if tool.Name == "" {
		return r, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(c.Arguments))
	if start, e := d.Token(); e != nil || start != json.Delim('{') {
		return r, ErrInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		key, e := d.Token()
		k, ok := key.(string)
		if e != nil || !ok || seen[k] || tool.Properties[k] == "" {
			return r, ErrInvalid
		}
		seen[k] = true
		v, e := d.Token()
		if e != nil {
			return r, ErrInvalid
		}
		switch tool.Properties[k] {
		case "string":
			s, ok := v.(string)
			if !ok || len(s) > 253 || s == "" && k != "group" {
				return r, ErrInvalid
			}
			switch k {
			case "resource":
				if !resourceToken.MatchString(s) {
					return r, ErrInvalid
				}
			case "name":
				if !objectSegment.MatchString(s) {
					return r, ErrInvalid
				}
			case "namespace", "group":
				if s != "" && !nameOK(s) {
					return r, ErrInvalid
				}
			case "namePrefix":
				if !objectSegment.MatchString(s + "x") {
					return r, ErrInvalid
				}
			default:
				if !partRE.MatchString(s) {
					return r, ErrInvalid
				}
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return r, ErrInvalid
			}
		case "integer":
			if _, ok := v.(float64); !ok {
				return r, ErrInvalid
			}
		}
	}
	for _, k := range tool.Required {
		if !seen[k] {
			return r, ErrInvalid
		}
	}
	if _, e := d.Token(); e != nil {
		return r, ErrInvalid
	}
	if _, e := d.Token(); e != io.EOF || json.Unmarshal(c.Arguments, &r) != nil {
		return r, ErrInvalid
	}
	r.Action = c.Name
	switch r.Action {
	case "discover":
		if r.Group != "" && r.Version == "" || r.Version != "" && !nameOK(r.Version) {
			return r, ErrInvalid
		}
	case "inspect":
		if r.Ref != "" && (r.Resource != "" || r.Name != "" || r.Namespace != "") || r.Ref == "" && (r.Resource == "" || r.Name == "") {
			return r, ErrInvalid
		}
		if r.Section == "" {
			r.Section = "overview"
		}
		if !slices.Contains(sections, r.Section) {
			return r, ErrInvalid
		}
	case "logs":
		if r.Lines < 1 || r.Lines > maxLogLines {
			return r, ErrInvalid
		}
	case "metrics":
		if !slices.Contains(presets, r.Preset) {
			return r, ErrInvalid
		}

	}
	return r, nil
}
