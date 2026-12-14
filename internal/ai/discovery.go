/*
Purpose: Handle explicitly requested model discovery.
Used by: The native AI configuration service.
Responsibilities: Bind the selected key, deadline and page limits to one HTTPS endpoint.
Important: No inference, cluster evidence, redirects or automatic fallback.
*/
package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type DiscoveryRequest struct {
	ExpectedRevision  string    `json:"expectedRevision"`
	ProfileID         string    `json:"profileID"`
	Endpoint          Endpoint  `json:"endpoint"`
	DraftKey          string    `json:"draftKey"`
	ConfirmedEndpoint *Endpoint `json:"confirmedEndpoint"`
}

func (s *Service) Discover(parent context.Context, q DiscoveryRequest) (Catalog, error) {
	timeout := s.timeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	endpoint, err := canonical(q.Endpoint)
	if err != nil {
		return Catalog{}, invalid
	}
	if endpoint.BaseURL != providers[endpoint.Provider].base || q.ConfirmedEndpoint != nil {
		if q.ConfirmedEndpoint == nil {
			return Catalog{}, invalid
		}
		confirmed, e := canonical(*q.ConfirmedEndpoint)
		if e != nil || confirmed != endpoint {
			return Catalog{}, invalid
		}
	}
	base, _ := CatalogURL(endpoint)
	key := q.DraftKey
	if key == "" {
		key, err = s.saved(ctx, q.ExpectedRevision, q.ProfileID, endpoint)
		if err != nil {
			return Catalog{}, err
		}
	} else {
		c, e := s.snapshot(ctx)
		if e != nil {
			return Catalog{}, e
		}
		if c.Revision != q.ExpectedRevision || q.ProfileID != "" && c.index(q.ProfileID) < 0 {
			return Catalog{}, stale
		}
	}
	if !validKey(key) || strings.Contains(base, key) {
		return Catalog{}, invalid
	}
	transport := s.transport
	if transport == nil {
		transport = &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	out := Catalog{Models: []Model{}}
	seen, cursors := map[string]bool{}, map[string]bool{}
	dest := base
	remaining := int64(4 << 20)
	for n := 1; n <= 5; n++ {
		if ctx.Err() != nil {
			return Catalog{}, networkError(ctx)
		}
		req, e := http.NewRequestWithContext(ctx, "GET", dest, nil)
		if e != nil {
			return Catalog{}, invalid
		}
		if endpoint.Auth == "apiKey" {
			req.Header.Set("x-api-key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if endpoint.Provider == "claude" {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		b, e := fetch(&client, req, remaining)
		if e != nil {
			return Catalog{}, e
		}
		remaining -= int64(len(b))
		cursor, e := out.parse(b, endpoint.Provider, key, seen)
		if e != nil {
			return Catalog{}, e
		}
		if cursor == "" {
			break
		}
		if n == 5 || cursors[cursor] || remaining == 0 {
			out.Truncated = true
			break
		}
		cursors[cursor] = true
		dest = base + "?after_id=" + url.QueryEscape(cursor)
	}
	c, e := s.snapshot(ctx)
	if ctx.Err() != nil {
		return Catalog{}, networkError(ctx)
	}
	if e != nil || c.Revision != q.ExpectedRevision {
		return Catalog{}, stale
	}
	return out, nil
}
func networkError(ctx context.Context) error {
	switch ctx.Err() {
	case context.Canceled:
		return errors.New("Discovery cancelled.")
	case context.DeadlineExceeded:
		return errors.New("Discovery timed out. Retry or enter a model ID.")
	}
	return errors.New("Catalog unreachable. Check your network or enter a model ID.")
}
func fetch(client *http.Client, req *http.Request, limit int64) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, networkError(req.Context())
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 401:
		return nil, errors.New("Credential rejected. Check or replace the API key.")
	case 403:
		return nil, errors.New("Model listing denied. Enter a model ID manually.")
	case 429:
		return nil, errors.New("Rate limited. Retry later or enter a model ID.")
	case 404, 405:
		return nil, errors.New("Model listing unavailable. Enter a model ID manually.")
	default:
		return nil, errors.New("Catalog request failed. Check the endpoint or enter a model ID.")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, networkError(req.Context())
	}
	if int64(len(b)) > limit {
		return nil, malformed
	}
	return b, nil
}
