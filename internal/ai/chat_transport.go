/*
Purpose: Send one explicit HTTPS chat request.
Used by: KubeSift Ask AI.
Responsibilities: Enforce the configured protocol, timeouts and redirect policy.
Important: Keep credentials and conversation content out of diagnostics.
*/
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

var chatTimeout = errors.New("Chat timed out. Check the gateway or retry.")
var chatTransport = errors.New("Chat connection failed. Delivery is uncertain. Check your network before retrying.")

type activityReader struct {
	io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (a activityReader) Read(p []byte) (int, error) {
	n, e := a.Reader.Read(p)
	if n > 0 {
		a.timer.Reset(a.idle)
	}
	return n, e
}
func (s *Service) stream(parent context.Context, b binding, p prepared, key string, emit func(string) error) error {
	_, err := s.round(parent, b, p, key, roundText, emit)
	return err
}

func decodeResponse(src io.Reader, p Provider, mode roundMode, key string, emit func(string) error) (modelReply, error) {
	a, err := adapterFor(p)
	if err != nil {
		return modelReply{}, err
	}
	gate := outputGate{key: key}
	r, err := a.decode(src, mode, gate.push, emit)
	if err != nil {
		return modelReply{}, err
	}
	for _, c := range r.Calls {
		if !json.Valid(c.Arguments) {
			return modelReply{}, invalidCall
		}
		if checkText(c.ID) != nil || checkText(c.Name) != nil || key != "" && (strings.Contains(c.ID, key) || strings.Contains(c.Name, key)) || safeJSON(c.Arguments, key, true) != nil {
			return modelReply{}, unsafeText
		}
	}
	return r, nil
}

func safeRequest(p prepared, key string) bool {
	return len(p.body) <= maxRequest && validKey(key) && !strings.Contains(p.url, key) && safeJSON(p.body, key, true) == nil
}

func (s *Service) round(ctx context.Context, b binding, p prepared, key string, mode roundMode, emit func(string) error) (modelReply, error) {
	if !safeRequest(p, key) {
		return modelReply{}, unsafeText
	}
	var out modelReply
	err := s.streamWith(ctx, b, p, key, func(r io.Reader) error {
		var e error
		out, e = decodeResponse(r, b.endpoint.Provider, mode, key, emit)
		return e
	})
	if err != nil {
		return modelReply{}, err
	}
	return out, nil
}
func (s *Service) streamWith(parent context.Context, b binding, p prepared, key string, decode func(io.Reader) error) error {
	if !validKey(key) || strings.Contains(p.url, key) || bytes.Contains(p.body, []byte(key)) {
		return unsafeText
	}
	total, idle := s.chatTotal, s.chatIdle
	if total == 0 {
		total = 2 * time.Minute
	}
	if idle == 0 {
		idle = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, total)
	defer cancel()
	timer := time.AfterFunc(idle, cancel)
	defer timer.Stop()
	req, e := http.NewRequestWithContext(ctx, "POST", p.url, bytes.NewReader(p.body))
	if e != nil || req.URL.Scheme != "https" {
		return invalid
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if b.endpoint.Auth == "apiKey" {
		req.Header.Set("X-Api-Key", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if b.endpoint.Provider == "claude" {
		req.Header.Set("Anthropic-Version", "2023-06-01")
	}
	tr := s.transport
	if tr == nil {
		tr = &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
	}
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return chatTimeout
		}
		return chatTransport
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 401, 403:
		return errors.New("Access denied. Review the profile key and model permissions.")
	case 400, 404, 405, 422:
		if rejected := rejectedFeature(res.Body); rejected != nil {
			return rejected
		}
		return errors.New("Unsupported model or streaming endpoint. Check the model ID and gateway protocol.")
	case 429:
		return errors.New("Rate limited. Wait before retrying.")
	default:
		if res.StatusCode >= 500 {
			return errors.New("Provider unavailable. Retry later.")
		}
		return invalidStream
	}
	media, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if e != nil || media != "text/event-stream" {
		return invalidStream
	}
	e = decode(activityReader{res.Body, timer, idle})
	if ctx.Err() != nil {
		return chatTimeout
	}
	return e
}
