/*
Purpose: Capture a short non-following Pod log excerpt for local inspection.
Used by: KubeSift read-only investigations.
Responsibilities: Bound both lines and bytes, and discard output on cancellation or identity changes.
Important: Keep private data local and use explicit targets.
*/
package kube

import (
	"context"
	"github.com/sandjaie/KubeSift/internal/model"
	"io"
	core "k8s.io/api/core/v1"
	"strings"
	"time"
)

type LogExcerpt struct {
	Text       string
	Lines      int
	Start, End *time.Time
	Truncated  bool
}

func (s *Service) LogSnapshot(parent context.Context, r LogRequest) (LogExcerpt, error) {
	var empty LogExcerpt
	if r.Follow || r.Resource.Kind != "Pod" || r.Resource.APIVersion != "v1" || r.TailLines < 1 || r.TailLines > 100 || r.Container == "" {
		return empty, model.Fail("invalid", "Choose one Pod container and 1–100 lines")
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	if e := s.validateLog(ctx, r); e != nil {
		return empty, e
	}
	client, e := s.streamClient(ctx, r.Resource.Connection)
	if e != nil {
		return empty, e
	}
	const limit = 16 << 10
	n := int64(limit + 1)
	stream, e := client.CoreV1().Pods(r.Resource.Namespace).GetLogs(r.Resource.Name, &core.PodLogOptions{Container: r.Container, Previous: r.Previous, TailLines: &r.TailLines, Timestamps: true, LimitBytes: &n}).Stream(ctx)
	if e != nil {
		return empty, safeError(ctx, e)
	}
	defer stream.Close()
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	defer stop()
	data, e := io.ReadAll(io.LimitReader(stream, n))
	if e != nil {
		return empty, safeError(ctx, e)
	}
	if e = s.validateLog(ctx, r); e != nil {
		return empty, e
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	x := LogExcerpt{Truncated: len(data) > limit}
	text := strings.ToValidUTF8(string(data[:min(len(data), limit)]), "?")
	for text != "" {
		if x.Lines >= int(r.TailLines) {
			x.Truncated = true
			break
		}
		line, rest, found := strings.Cut(text, "\n")
		text = rest
		x.Lines++
		x.Text += line
		if found {
			x.Text += "\n"
		}
		stamp, _, _ := strings.Cut(line, " ")
		if t, e := time.Parse(time.RFC3339Nano, stamp); e == nil {
			if x.Start == nil {
				x.Start = &t
			}
			x.End = &t
		}
	}
	return x, nil
}
