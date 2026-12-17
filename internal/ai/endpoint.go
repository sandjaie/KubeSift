/*
Purpose: Validate credential destinations.
Used by: The native AI configuration service.
Responsibilities: Build canonical HTTPS catalog paths.
Important: Never follow provider links or insert user model IDs.
*/
package ai

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var providers = map[Provider]struct {
	name, base, suffix string
	auth               Auth
}{
	"claude":     {"Claude", "https://api.anthropic.com", "/v1/models", "apiKey"},
	"openai":     {"OpenAI", "https://api.openai.com", "/v1/models", "bearer"},
	"openrouter": {"OpenRouter", "https://openrouter.ai/api", "/v1/models/user", "bearer"},
}
var prefix = regexp.MustCompile("^[A-Za-z0-9._~/-]*$")
var numericLabel = regexp.MustCompile("^(?:[0-9]+|0x[0-9a-f]*)$")
var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func canonical(e Endpoint) (Endpoint, error) {
	d, ok := providers[e.Provider]
	if !ok || e.Auth != "apiKey" && e.Auth != "bearer" || len(e.BaseURL) > 2048 || strings.ContainsAny(e.BaseURL, "%?#\\") {
		return Endpoint{}, invalid
	}
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || !prefix.MatchString(u.Path) || strings.Contains(u.Path, "//") {
		return Endpoint{}, invalid
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) == nil {
		// Reject legacy IPv4 spellings that web views parse differently from Go.
		if numericLabel.MatchString(host[strings.LastIndexByte(host, '.')+1:]) {
			return Endpoint{}, invalid
		}
		for _, part := range strings.Split(host, ".") {
			if !label.MatchString(part) {
				return Endpoint{}, invalid
			}
		}
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return Endpoint{}, invalid
		}
		if n != 443 {
			host += ":" + port
		}
	}
	path := strings.TrimSuffix(u.Path, "/")
	for _, part := range strings.Split(path, "/") {
		if part == "." || part == ".." {
			return Endpoint{}, invalid
		}
	}
	e.BaseURL = "https://" + host + path
	if strings.HasSuffix(strings.ToLower(path), "/v1/models") || strings.HasSuffix(strings.ToLower(path), "/v1/models/user") || e.BaseURL == d.base && e.Auth != d.auth {
		return Endpoint{}, invalid
	}
	return e, nil
}
func CatalogURL(e Endpoint) (string, error) {
	v, err := canonical(e)
	if err != nil {
		return "", err
	}
	return v.BaseURL + providers[v.Provider].suffix, nil
}
