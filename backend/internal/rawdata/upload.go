package rawdata

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"time"
)

var (
	// ErrUploadUnavailable means this node has no current upload destination.
	ErrUploadUnavailable = errors.New("rawdata upload destination unavailable")
	// ErrUploadPaused means uploads are paused, manual ones included.
	ErrUploadPaused = errors.New("rawdata uploads paused")
	// ErrUploadRejected holds a file until the operator changes the configuration.
	ErrUploadRejected = errors.New("rawdata storage rejected upload")

	// errUploadInterrupted cancels an upload for a pause, suspension or
	// destination change. The file restarts from zero once uploads continue.
	errUploadInterrupted = errors.New("rawdata upload interrupted")
)

// UploadFailureError 携带面向日志与管理台展示的稳定上传错误码（如 s3_upload_http_503、s3_upload_timeout）。
type UploadFailureError struct {
	Code string
	Err  error
}

// Error 返回底层错误信息或错误码字符串。
func (e *UploadFailureError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

// Unwrap 返回被包装的原始错误。
func (e *UploadFailureError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// NewUploadFailureError 构造携带稳定错误码的上传失败错误；若 code 为空则直接返回原始错误。
func NewUploadFailureError(code string, err error) error {
	if code == "" {
		return err
	}
	return &UploadFailureError{Code: code, Err: err}
}

// UploadProgress describes the file this node is uploading right now.
type UploadProgress struct {
	FileID         string    `json:"file_id"`
	Manual         bool      `json:"manual"`
	SentBytes      int64     `json:"sent_bytes"`
	TotalBytes     int64     `json:"total_bytes"`
	BytesPerSecond int64     `json:"bytes_per_second"`
	StartedAt      time.Time `json:"started_at"`
}

type uploadProgressKey struct{}
type uploadResumedKey struct{}

// WithUploadProgress returns a context whose upload reports per-part progress to report.
func WithUploadProgress(ctx context.Context, report func(part int, sent int64)) context.Context {
	return context.WithValue(ctx, uploadProgressKey{}, report)
}

// WithUploadResumed 为上下文注入断点续传已跳过分片的基线回调，使总进度包含历史分片但不虚高实时速率。
func WithUploadResumed(ctx context.Context, report func(part int, sent int64)) context.Context {
	return context.WithValue(ctx, uploadResumedKey{}, report)
}

// ReportUploadProgress records how many bytes of one part of the current
// upload have been sent in that part's current attempt. A retried part reports
// from zero again, so a byte is never counted twice.
func ReportUploadProgress(ctx context.Context, part int, sent int64) {
	if report, ok := ctx.Value(uploadProgressKey{}).(func(int, int64)); ok && report != nil {
		report(part, sent)
	}
}

// ReportUploadResumed 上报断点续传时无需重传的已完成分片大小；若未注册续传回调，则退化为常规进度上报。
func ReportUploadResumed(ctx context.Context, part int, sent int64) {
	if report, ok := ctx.Value(uploadResumedKey{}).(func(int, int64)); ok && report != nil {
		report(part, sent)
		return
	}
	ReportUploadProgress(ctx, part, sent)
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
	fileID  string
	manual  bool
	total   int64
	started time.Time

	mu      sync.Mutex
	parts   map[int]int64
	sent    int64
	samples []progressSample
}

func newUploadProgress(fileID string, total int64, manual bool) *uploadProgress {
	now := time.Now()
	return &uploadProgress{fileID: fileID, manual: manual, total: total, started: now,
		parts: make(map[int]int64), samples: []progressSample{{at: now}}}
}

// seed 记录断点续传中已存在于远端的分片字节基线，同时抬升采样基线以保证实测速率仅统计本轮新上传字节。
func (p *uploadProgress) seed(part int, sent int64) {
	sent = max(sent, 0)
	p.mu.Lock()
	defer p.mu.Unlock()
	delta := sent - p.parts[part]
	p.sent += delta
	p.parts[part] = sent
	for i := range p.samples {
		p.samples[i].sent += delta
	}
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
	out := UploadProgress{FileID: p.fileID, Manual: p.manual, SentBytes: min(max(p.sent, 0), p.total),
		TotalBytes: p.total, StartedAt: p.started.UTC()}
	base := p.samples[0]
	if elapsed := now.Sub(base.at); elapsed >= time.Second/2 && p.sent > base.sent {
		out.BytesPerSecond = int64(float64(p.sent-base.sent) / elapsed.Seconds())
	}
	return out
}

// RequestUpload uploads one local file next. An open file is sealed as it is
// and the model's next record starts a new file. A file waiting out a retry
// backoff or rejected by the store loses that state and is tried at once.
func (m *Manager) RequestUpload(id string) error {
	if m == nil || m.spool == nil || m.closed.Load() {
		return ErrUploadUnavailable
	}
	if !m.spool.isOpen(id) && !m.spool.pending(id) {
		return os.ErrNotExist
	}
	cfg := m.config.Load()
	if m.upload == nil || cfg == nil || cfg.Destination == "" {
		return ErrUploadUnavailable
	}
	if cfg.PauseUpload {
		return ErrUploadPaused
	}
	if m.spool.isOpen(id) {
		if err := m.seal(id); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if !m.spool.pending(id) {
		return os.ErrNotExist
	}
	m.uploadMu.Lock()
	delete(m.retries, id)
	delete(m.uploadErrors, id)
	if m.uploadingBatch != id {
		m.manualUploads = slices.DeleteFunc(m.manualUploads, func(queued string) bool { return queued == id })
		m.manualUploads = slices.Insert(m.manualUploads, 0, id)
	}
	m.uploadMu.Unlock()
	signal(m.uploadWake)
	return nil
}

// seal asks the writer loop, which owns open files, to seal one now.
func (m *Manager) seal(id string) error {
	reply := make(chan error, 1)
	select {
	case m.sealCh <- sealRequest{id: id, reply: reply}:
	case <-m.captureDone:
		return ErrUploadUnavailable
	}
	return <-reply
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

func (m *Manager) requeueManualUpload(id string) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if !slices.Contains(m.manualUploads, id) {
		m.manualUploads = slices.Insert(m.manualUploads, 0, id)
	}
}

func (m *Manager) uploadSucceeded(id string) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	delete(m.uploadErrors, id)
	delete(m.retries, id)
	m.lastUploadError = ""
}

// uploadFailed keeps the reason for the overview. A rejected file waits for
// a configuration change; any other failure backs off.
func (m *Manager) uploadFailed(id, reason string, version int64, rejected bool) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	m.uploadErrors[id] = reason
	m.lastUploadError = reason
	state := m.retries[id]
	if rejected {
		state.rejectedVersion = version
	} else {
		state.later()
	}
	m.retries[id] = state
}

func (m *Manager) pruneUploadState() {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	for id := range m.uploadErrors {
		if !m.spool.exists(id) {
			delete(m.uploadErrors, id)
		}
	}
	for id := range m.retries {
		if !m.spool.exists(id) {
			delete(m.retries, id)
		}
	}
}

type retry struct {
	failures        int
	until           time.Time
	rejectedVersion int64
}

func (r *retry) later() {
	r.failures = min(6, r.failures+1)
	delay := time.Second << r.failures
	r.until = time.Now().Add(delay + rand.N(delay))
}

func (m *Manager) runUpload() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.uploadWake:
		case <-ticker.C:
		}
		// Manual requests go first, then the oldest sealed file. A file in
		// backoff or rejected under this version waits unless requested.
		for m.ctx.Err() == nil {
			cfg := m.config.Load()
			if !m.uploadReady(cfg) {
				break
			}
			id, manual := m.nextManualUpload()
			if !manual {
				if id = m.nextAutomaticUpload(cfg); id == "" {
					break
				}
			}
			err := m.uploadFile(id, cfg, manual)
			switch {
			case err == nil:
				m.spool.cleanup()
			case errors.Is(err, errUploadInterrupted) && manual:
				m.requeueManualUpload(id)
			}
		}
		m.pruneUploadState()
	}
}

func (m *Manager) uploadReady(cfg *snapshot) bool {
	return m.upload != nil && cfg != nil && cfg.Destination != "" && !cfg.PauseUpload && !m.suspended.Load() &&
		(cfg.until.IsZero() || !time.Now().After(cfg.until))
}

func (m *Manager) nextAutomaticUpload(cfg *snapshot) string {
	ids := m.spool.uploadable()
	now := time.Now()
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	for _, id := range ids {
		if state := m.retries[id]; state.rejectedVersion != cfg.Version && !now.Before(state.until) {
			return id
		}
	}
	return ""
}

// uploadFile uploads one sealed file to the current destination. The local
// copy is removed only after the store confirmed the complete object.
func (m *Manager) uploadFile(id string, cfg *snapshot, manual bool) error {
	batch, dataPath, err := m.spool.retain(id)
	if err != nil {
		return err
	}
	defer m.spool.unretain(id)
	if batch.Status != "pending" {
		return nil
	}
	base, cancel := context.WithCancelCause(m.ctx)
	// Large multipart uploads need enough time on slower uplinks.
	ctx, stop := context.WithTimeout(base, 6*time.Hour)
	defer stop()
	m.uploadMu.Lock()
	if current := m.config.Load(); !m.uploadReady(current) || current.Destination != cfg.Destination {
		m.uploadMu.Unlock()
		cancel(nil)
		return errUploadInterrupted
	}
	m.uploadCancel, m.uploadingBatch, m.uploadingManual = cancel, id, manual
	m.uploadMu.Unlock()
	defer func() {
		cancel(nil)
		m.uploadMu.Lock()
		m.uploadCancel, m.uploadingBatch, m.uploadingManual, m.uploadProgress = nil, "", false, nil
		m.uploadMu.Unlock()
	}()
	// Pin the key only once a first upload can actually start. Waits in
	// the queue, including a pause over midnight, do not choose the date.
	if batch.NameOnUpload && batch.UploadAt.IsZero() {
		batch, err = m.spool.assignUploadTime(ctx, batch)
		if err != nil {
			if errors.Is(context.Cause(base), errUploadInterrupted) {
				return errUploadInterrupted
			}
			if m.ctx.Err() == nil {
				m.uploadFailed(id, "upload_name_failed", cfg.Version, false)
			}
			return err
		}
	}
	progress := newUploadProgress(id, batch.Bytes, manual)
	ctx = WithUploadResumed(WithUploadProgress(ctx, progress.set), progress.seed)
	m.uploadMu.Lock()
	m.uploadProgress = progress
	m.uploadMu.Unlock()
	started := progress.started
	slog.Info("rawdata.upload_started", "file_id", id, "bytes", batch.Bytes, "manual", manual,
		"sealed_age_ms", max(0, started.Sub(batch.SealedAt)).Milliseconds())
	if err := m.upload(ctx, cfg.Destination, batch.RemoteName(), dataPath, batch.Checksum); err != nil {
		if errors.Is(context.Cause(base), errUploadInterrupted) {
			slog.Info("rawdata.upload_interrupted", "file_id", id, "manual", manual)
			return errUploadInterrupted
		}
		if m.ctx.Err() != nil {
			return err
		}
		reason := "upload_failed"
		var failureErr *UploadFailureError
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			reason = "deadline"
		case errors.Is(err, ErrUploadRejected):
			reason = "store_rejected"
		case errors.Is(ctx.Err(), context.Canceled):
			reason = "cancelled"
		case errors.As(err, &failureErr) && failureErr.Code != "":
			reason = failureErr.Code
		}
		slog.Warn("rawdata.upload_failed", "file_id", id, "bytes", batch.Bytes, "manual", manual,
			"duration_ms", time.Since(started).Milliseconds(), "reason", reason)
		m.uploadFailed(id, reason, cfg.Version, errors.Is(err, ErrUploadRejected))
		return err
	}
	if err := m.spool.markUploaded(id); err != nil {
		slog.Warn("rawdata.upload_confirmation_failed", "file_id", id)
		m.uploadFailed(id, "confirmation_failed", cfg.Version, false)
		return err
	}
	m.uploadSucceeded(id)
	slog.Info("rawdata.upload_completed", "file_id", id, "bytes", batch.Bytes, "duration_ms", time.Since(started).Milliseconds())
	return nil
}
