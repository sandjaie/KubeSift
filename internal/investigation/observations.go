/*
Purpose: Collect bounded observations from existing readers.
Used by: KubeSift read-only investigations.
Responsibilities: Separate private log excerpts, pinned usage history and previously captured Helm summaries.
Important: Keep private data local and use explicit targets.
*/
package investigation

import (
	"context"
	"github.com/sandjaie/KubeSift/internal/helmreader"
	"github.com/sandjaie/KubeSift/internal/kube"
	"github.com/sandjaie/KubeSift/internal/model"
	"strings"
	"time"
)

type localEvent struct{ uid, text string }

func (s *Snapshot) AddEvent(v kube.ResourceEvent) bool {
	// Only the local index and whether the text just repeats a known
	// status may accompany the ordinary event metadata.
	i := eventItem(v)
	var entry localEvent
	if v.UID != "" && v.Message != "" && len(v.Message)+len(v.UID) <= 16384-s.LocalBytes() {
		entry = localEvent{v.UID, v.Message}
		i["excerptItem"] = len(s.events) + 1
		if code(strings.TrimPrefix(strings.TrimSpace(v.Message), "Error: ")) != "" {
			i["statusOnly"] = true
		}
	}
	if !s.add(i) {
		return false
	}
	// Preserve one-based positions even when the private text cannot fit.
	s.eventBytes += len(entry.text) + len(entry.uid)
	s.events = append(s.events, entry)
	return true
}
func (s Snapshot) LocalBytes() int { return len(s.Local) + s.eventBytes }
func (s Snapshot) Diagnostic(item int) (text, identity string, ok bool) {
	if s.Local != "" && item == 1 {
		return s.Local, "logs", true
	}
	if item > 0 && item <= len(s.events) {
		v := s.events[item-1]
		return v.text, v.uid, v.text != ""
	}
	return "", "", false
}

func (s *Snapshot) log(x kube.LogExcerpt) {
	s.Local = x.Text
	s.Result.Partial = x.Truncated
	s.add(item{"available": x.Lines > 0, "lines": x.Lines, "start": x.Start, "end": x.End, "truncated": x.Truncated})
}
func (b *Reader) helm(r Read, s *Snapshot) {
	p := r.Target
	if b.h != nil && p.Namespace != "" {
		for _, driver := range []string{"secret", "configmap"} {
			x, ok := b.h.CapturedStatus(helmreader.Scope{Connection: p.Connection, Namespace: p.Namespace, Driver: driver, ReleaseName: p.Name})
			if ok {
				s.Result.At = x.At
				i := item{"sameNameRelease": x.Name, "revision": x.Revision}
				i.status("status", x.Status)
				s.add(i)
				return
			}
		}
	}
	s.Result.Gap = "Open Helm to capture status for this release name."
}
func (a *Run) historyTime(preset string, now time.Time) time.Time {
	if preset == a.HistoryWindow && !a.HistoryEnd.IsZero() {
		return a.HistoryEnd
	}
	return now
}
func (b *Reader) observe(ctx context.Context, a *Run, r Read, s *Snapshot) error {
	p := r.Target
	if p.APIVersion != "v1" || p.Kind != "Pod" && p.Kind != "Node" {
		s.Result.Gap = "unsupported"
		return nil
	}
	if r.Action == "logs" {
		x, e := b.k.LogSnapshot(ctx, kube.LogRequest{Resource: p, Container: r.containerName, Previous: r.Previous, TailLines: int64(r.Lines)})
		if e != nil {
			return e
		}
		s.log(x)
		return nil
	}
	if p.UID == "" {
		if e := b.identity(ctx, &r); e != nil {
			return e
		}
		p = r.Target
		a.objects[r.Ref] = object{p, r.plural}
	}
	if r.Preset == "current" {
		u, e := b.k.ReadCurrentMetrics(ctx, kube.MetricsRequest{Connection: p.Connection, Targets: []kube.ResourceRef{p}})
		if e != nil {
			return e
		}
		if u.Problem != nil {
			return u.Problem
		}
		if len(u.Items) != 1 || u.Items[0].Resource != p {
			s.Result.Gap = "missing"
			return nil
		}
		v := u.Items[0]
		if v.Problem != nil {
			return v.Problem
		}
		if !v.CPUComplete || !v.MemoryComplete {
			s.Result.Gap = "missing"
		}
		s.add(item{"source": "metrics.k8s.io", "cpuMillicores": v.CPU.Amount, "memoryBytes": v.Memory.Amount, "sampled": v.SampledAt, "windowSeconds": v.WindowSeconds})
		return nil
	}
	if p.Kind == "Pod" && r.containerName == "" {
		s.Result.Gap = "Use a container token for Pod history"
		return nil
	}
	src, e := b.k.HistorySource(p.Connection)
	if e != nil {
		return e
	}
	if a.HistoryRevision != src.Revision {
		return ErrStale
	}
	if src.Revision == "" || src.Origin == "" {
		s.Result.Gap = "No configured history source"
		return nil
	}

	h, e := b.k.ReadHistoricalMetricsAt(ctx, kube.HistoryRequest{SourceID: src.Revision, Resource: p, Container: r.containerName, Preset: r.Preset}, a.historyTime(r.Preset, time.Now().UTC()))
	if e != nil {
		return e
	}
	if h.SourceID != a.HistoryRevision || h.Resource != p {
		return ErrStale
	}
	s.Result.At = time.Unix(h.FetchedAt, 0).UTC()
	for _, v := range []struct {
		unit   string
		metric kube.HistoryMetric
	}{{"cpuMillicores", h.CPU}, {"memoryBytes", h.Memory}} {
		m := v.metric
		if len(m.Points) == 0 {
			s.Result.Gap = "missing"
			continue
		}
		lo, hi := m.Points[0].Value, m.Points[0].Value
		for _, pt := range m.Points {
			lo = min(lo, pt.Value)
			hi = max(hi, pt.Value)
		}
		if m.Qualified || h.Step <= 0 || int64(len(m.Points)) < (h.End-h.EffectiveStart)/h.Step+1 {
			s.Result.Partial = true
		}
		s.add(item{"source": "configured history", "unit": v.unit, "min": lo, "max": hi, "latest": m.Points[len(m.Points)-1], "samples": len(m.Points), "start": h.EffectiveStart, "end": h.End})
	}
	return nil
}

// HistoryRevision reads local configuration only, including an absent source.
func (b *Reader) HistoryRevision(c model.ConnectionRef) (string, error) {
	src, err := b.k.HistorySource(c)
	return src.Revision, err
}
