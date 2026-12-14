/*
Purpose: Test profile and gateway policy.
Used by: Phase 2A.1 regression tests.
Responsibilities: Cover canonical paths, bounds and generated names.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import (
	"strings"
	"testing"
)

var claude = Endpoint{"claude", "https://api.anthropic.com", "apiKey"}

func profile(name string) Profile { return Profile{Name: name, Endpoint: claude, Model: "team/model"} }
func TestNormalizeProfile(t *testing.T) {
	list := []Profile{profile("Claude"), profile("claude 2")}
	p, e := NormalizeProfile(profile(""), list)
	if e != nil || p.Name != "Claude 3" {
		t.Fatal("numbering")
	}
	for _, bad := range []string{" CLAUDE ", "  ", "a\n", strings.Repeat("n", 81)} {
		if _, err := NormalizeProfile(profile(bad), list); err == nil {
			t.Error("accepted invalid name")
		}
	}
}
func TestProfileBounds(t *testing.T) {
	p := profile(strings.Repeat("n", 80))
	p.Model = strings.Repeat("m", 256)
	list := make([]Profile, 32)
	list[31].ID = "last"
	if _, err := NormalizeProfile(p, list); err == nil {
		t.Fatal("accepted 33")
	}
	p.ID = "last"
	if _, err := NormalizeProfile(p, list); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{p.Model + "x", "a b", "a\t", ""} {
		p.Model = bad
		if _, err := NormalizeProfile(p, list); err == nil {
			t.Error("invalid model")
		}
	}
	if !validKey(strings.Repeat("x", 8192)) || validKey(strings.Repeat("x", 8193)) || validKey("x\r") || validKey("") {
		t.Fatal("credential limit")
	}
}
func TestEndpoint(t *testing.T) {
	e := Endpoint{"claude", "https://gateway.invalid/team/", "bearer"}
	for _, base := range []string{e.BaseURL, "HTTPS://Gateway.INVALID:443/team"} {
		e.BaseURL = base
		if got, err := CatalogURL(e); err != nil || got != "https://gateway.invalid/team/v1/models" {
			t.Fatal(got, err)
		}
	}
	e.BaseURL = "https://gateway.invalid:8443/t"
	if got, _ := CatalogURL(e); got != "https://gateway.invalid:8443/t/v1/models" {
		t.Fatal(got)
	}
	for _, bad := range []string{"https://foo.123", "https://010.0.0.1", "https://192.168.2.999", "https://0x7f000001", "http://host", "https://", "https://x:y@host", "https://host?a", "https://host#", "https://host/..", "https://host/a%2fb", "https://host/%252e", "https://host/v1/models", "https://host/v1/models/user/", "https://host/a\\b", "https://host:99999", claude.BaseURL, "https://host/" + strings.Repeat("x", 2049)} {
		e.BaseURL = bad
		if _, err := CatalogURL(e); err == nil {
			t.Error("accepted", bad[:min(len(bad), 35)])
		}
	}
}
