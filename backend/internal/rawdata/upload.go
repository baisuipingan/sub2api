package rawdata

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"time"
)

var (
	// ErrUploadUnavailable means this node has no active, current upload destination.
	ErrUploadUnavailable = errors.New("rawdata upload destination unavailable")
	// ErrBatchUploaded means the object store already confirmed the batch.
	ErrBatchUploaded = errors.New("rawdata batch already uploaded")
)

// UploadProgress describes the batch this node is uploading right now.
type UploadProgress struct {
	BatchID        string    `json:"batch_id"`
	Manual         bool      `json:"manual"`
	SentBytes      int64     `json:"sent_bytes"`
	TotalBytes     int64     `json:"total_bytes"`
	BytesPerSecond int64     `json:"bytes_per_second"`
	StartedAt      time.Time `json:"started_at"`
}

type uploadProgressKey struct{}

// WithUploadProgress returns a context whose upload reports per-part progress to report.
func WithUploadProgress(ctx context.Context, report func(part int, sent int64)) context.Context {
	return context.WithValue(ctx, uploadProgressKey{}, report)
}

// ReportUploadProgress records how many bytes of one part of the current
// upload have been sent in that part's current attempt. A retried part reports
// from zero again, so a byte is never counted twice.
func ReportUploadProgress(ctx context.Context, part int, sent int64) {
	if report, ok := ctx.Value(uploadProgressKey{}).(func(int, int64)); ok && report != nil {
		report(part, sent)
	}
}

const (
	progressSampleEvery = 250 * time.Millisecond
	// The speed is the average over roughly the last few seconds, so it
	// follows the current rate and falls when the transfer stalls.
	progressRateWindow = 3 * time.Second
)

type progressSample struct {
	at   time.Time
	sent int64
}

type uploadProgress struct {
	batchID string
	manual  bool
	total   int64
	started time.Time

	mu      sync.Mutex
	parts   map[int]int64
	sent    int64
	samples []progressSample
}

func newUploadProgress(batchID string, total int64, manual bool) *uploadProgress {
	now := time.Now()
	return &uploadProgress{batchID: batchID, manual: manual, total: total, started: now,
		parts: make(map[int]int64), samples: []progressSample{{at: now}}}
}

func (p *uploadProgress) set(part int, sent int64) {
	sent = max(sent, 0)
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent += sent - p.parts[part]
	p.parts[part] = sent
	if now.Sub(p.samples[len(p.samples)-1].at) < progressSampleEvery {
		return
	}
	p.samples = append(p.samples, progressSample{at: now, sent: p.sent})
	// Keep the newest sample that is at least one window old as the baseline.
	drop := 0
	for drop < len(p.samples)-2 && now.Sub(p.samples[drop+1].at) >= progressRateWindow {
		drop++
	}
	if drop > 0 {
		p.samples = append(p.samples[:0], p.samples[drop:]...)
	}
}

func (p *uploadProgress) snapshot() UploadProgress {
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	out := UploadProgress{BatchID: p.batchID, Manual: p.manual, SentBytes: min(max(p.sent, 0), p.total),
		TotalBytes: p.total, StartedAt: p.started.UTC()}
	base := p.samples[0]
	if elapsed := now.Sub(base.at); elapsed >= time.Second/2 && p.sent > base.sent {
		out.BytesPerSecond = int64(float64(p.sent-base.sent) / elapsed.Seconds())
	}
	return out
}

// RequestUpload queues one local batch for upload to the current destination,
// ahead of automatic uploads. It works while automatic uploads are paused, for
// batches waiting out a retry backoff, and for batches captured in local mode
// or for an earlier destination.
func (m *Manager) RequestUpload(id string) error {
	if m == nil || m.spool == nil || m.upload == nil || m.closed.Load() {
		return ErrUploadUnavailable
	}
	batch, ok := m.spool.get(id)
	if !ok {
		return os.ErrNotExist
	}
	if batch.Status == "uploaded" {
		return ErrBatchUploaded
	}
	if !m.uploadReady(m.config.Load()) {
		return ErrUploadUnavailable
	}
	m.uploadMu.Lock()
	if m.uploadingBatch != id && !slices.Contains(m.manualUploads, id) {
		m.manualUploads = append(m.manualUploads, id)
	}
	delete(m.uploadErrors, id)
	m.uploadMu.Unlock()
	signal(m.uploadWake)
	return nil
}

func (m *Manager) nextManualUpload() (string, bool) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if len(m.manualUploads) == 0 {
		return "", false
	}
	id := m.manualUploads[0]
	m.manualUploads = slices.Delete(m.manualUploads, 0, 1)
	return id, true
}

// requeueManualUpload puts a request back when uploads paused before it
// started, unless the destination it was made for is gone.
func (m *Manager) requeueManualUpload(id, destination string) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if cfg := m.config.Load(); cfg == nil || cfg.Destination != destination || slices.Contains(m.manualUploads, id) {
		return
	}
	m.manualUploads = slices.Insert(m.manualUploads, 0, id)
}

func (m *Manager) clearManualUploads() {
	m.uploadMu.Lock()
	m.manualUploads = nil
	m.uploadMu.Unlock()
}

func (m *Manager) setUploadError(id, reason string) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if reason == "" {
		delete(m.uploadErrors, id)
	} else {
		m.uploadErrors[id] = reason
	}
}

func (m *Manager) pruneUploadErrors() {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	for id := range m.uploadErrors {
		if !m.spool.exists(id) {
			delete(m.uploadErrors, id)
		}
	}
}
