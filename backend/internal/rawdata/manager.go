package rawdata

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type Uploader func(ctx context.Context, destination, filename, filePath, checksum string) error

type Stats struct {
	Ready              bool              `json:"ready"`
	Enabled            bool              `json:"enabled"`
	ConfigVersion      int64             `json:"config_version"`
	Active             int64             `json:"active"`
	MemoryBytes        int64             `json:"memory_bytes"`
	QueueDepth         int               `json:"queue_depth"`
	Saved              uint64            `json:"saved"`
	OpenRecords        int               `json:"open_records"`
	OpenRecordsByModel map[string]int    `json:"open_records_by_model,omitempty"`
	Dropped            map[string]uint64 `json:"dropped"`
	SpoolBytes         int64             `json:"spool_bytes"`
	CleanupFailures    uint64            `json:"cleanup_failures"`
	Pending            int               `json:"pending"`
	UploadingBatchID   string            `json:"uploading_batch_id,omitempty"`
	Uploaded           int               `json:"uploaded"`
	LastUploadError    string            `json:"last_upload_error,omitempty"`
	// Upload describes the batch this node is uploading right now.
	Upload *UploadProgress `json:"upload,omitempty"`
	// UploadQueue lists batches an operator asked to upload, in order.
	UploadQueue []string `json:"upload_queue,omitempty"`
	// UploadErrors holds the last failure reason per batch until it uploads.
	UploadErrors map[string]string `json:"upload_errors,omitempty"`
}

type queuedRecord struct {
	record record
	config Config
}

type Manager struct {
	config      atomic.Pointer[snapshot]
	suspended   atomic.Bool
	closed      atomic.Bool
	active      atomic.Int64
	memory      atomic.Int64
	saved       atomic.Uint64
	drops       sync.Map
	queue       []queuedRecord
	queueReady  chan struct{}
	cancel      context.CancelFunc
	ctx         context.Context
	done        chan struct{}
	captureDone chan struct{}
	wake        chan struct{}
	flushCh     chan chan bool
	uploadWake  chan struct{}

	controlMu      sync.Mutex // serializes configuration installation and the batch commit
	submitMu       sync.Mutex
	uploadMu       sync.Mutex
	uploadCancel   context.CancelFunc
	uploadingBatch string
	// The following are guarded by uploadMu.
	uploadingManual bool
	uploadProgress  *uploadProgress
	manualUploads   []string
	uploadErrors    map[string]string
	spool           *spool
	upload          Uploader
	uploadError     atomic.Bool
}

var defaultManager atomic.Pointer[Manager]

func Default() *Manager           { return defaultManager.Load() }
func SetDefault(manager *Manager) { defaultManager.Store(manager) }

func New(dir string, sink Uploader) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		ctx: ctx, cancel: cancel, queueReady: make(chan struct{}, 1),
		done: make(chan struct{}), captureDone: make(chan struct{}), wake: make(chan struct{}, 1),
		flushCh:    make(chan chan bool, 1),
		uploadWake: make(chan struct{}, 1), upload: sink, uploadErrors: make(map[string]string),
	}
	m.spool, _ = openSpool(dir)
	if m.spool == nil {
		close(m.captureDone)
		close(m.done)
		return m
	}
	var workers sync.WaitGroup
	workers.Go(func() {
		defer close(m.captureDone)
		m.run()
	})
	if sink != nil {
		workers.Go(m.runUpload)
	}
	go func() {
		workers.Wait()
		_ = m.spool.lock.Close()
		close(m.done)
	}()
	return m
}

func (m *Manager) Ready() bool {
	return m != nil && m.spool != nil && !m.closed.Load() && !m.spool.fault.Load()
}

func (m *Manager) Enabled() bool {
	return m.Ready() && !m.suspended.Load() && m.config.Load().valid()
}

func (m *Manager) Configure(cfg Config) {
	if m == nil || m.closed.Load() {
		return
	}
	next, err := NormalizeConfig(cfg)
	if err != nil {
		m.Suspend()
		return
	}
	version := &snapshot{Config: next, groups: make(map[int64]struct{}, len(cfg.GroupIDs)),
		users: make(map[int64]struct{}, len(cfg.UserIDs)), models: make(map[string]struct{}, len(next.ModelAllowlist))}
	for _, id := range cfg.GroupIDs {
		version.groups[id] = struct{}{}
	}
	for _, id := range cfg.UserIDs {
		version.users[id] = struct{}{}
	}
	for _, name := range next.ModelAllowlist {
		version.models[name] = struct{}{}
	}
	if next.StaleAfter > 0 {
		version.until = time.Now().Add(next.StaleAfter)
	}
	m.controlMu.Lock()
	current := m.config.Load()
	if m.closed.Load() || current != nil && version.Version < current.Version {
		m.controlMu.Unlock()
		return
	}
	if current != nil && version.Version == current.Version {
		refresh := *current
		refresh.until = version.until
		version = &refresh
	}
	m.config.Store(version)
	m.suspended.Store(false)
	m.controlMu.Unlock()
	switch {
	case current != nil && current.Destination != version.Destination:
		// Manual requests were made for the previous destination.
		m.stopUpload(true)
		m.clearManualUploads()
	case version.PauseUpload:
		// Pausing only governs automatic uploads; a manual upload keeps going.
		m.stopUpload(false)
	}
	signal(m.wake)
	signal(m.uploadWake)
}

func (m *Manager) Suspend() {
	if m != nil {
		m.controlMu.Lock()
		m.suspended.Store(true)
		m.controlMu.Unlock()
		m.stopUpload(true)
		signal(m.wake)
	}
}

func (m *Manager) stopUpload(includeManual bool) {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if m.uploadCancel != nil && (includeManual || !m.uploadingManual) {
		m.uploadCancel()
	}
}

func (m *Manager) accepts(version int64) bool {
	s := m.config.Load()
	return !m.closed.Load() && !m.suspended.Load() && s.valid() && s.Version == version
}

func (m *Manager) release(record *record) {
	for _, a := range record.Attempts {
		clear(a.request.bytes)
		clear(a.response.bytes)
		a.request = payload{}
		a.response = payload{}
	}
	m.releaseMemory(record.reserved)
	record.reserved = 0
}

// reserveMemory atomically claims bytes so concurrent captures and the encode
// worker cannot all pass a limit check against the same available space.
func (m *Manager) reserveMemory(size, limit int64) bool {
	if size <= 0 {
		return size == 0
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	for {
		used := m.memory.Load()
		if used > maxInt64-size || limit > 0 && (used > limit || size > limit-used) {
			return false
		}
		if m.memory.CompareAndSwap(used, used+size) {
			return true
		}
	}
}

func (m *Manager) releaseMemory(size int64) {
	if size > 0 {
		m.memory.Add(-size)
	}
}

func (m *Manager) drop(reason string) { m.dropRecords(reason, 1) }

// dropRecords counts lost records. Drop counters are in records, so losing an
// open batch adds every record it held, not one event.
func (m *Manager) dropRecords(reason string, records int) {
	if records <= 0 {
		return
	}
	v, ok := m.drops.Load(reason)
	if !ok {
		v, _ = m.drops.LoadOrStore(reason, new(atomic.Uint64))
	}
	if counter, ok := v.(*atomic.Uint64); ok {
		counter.Add(uint64(records))
	}
}

func (m *Manager) Stats() Stats {
	s := Stats{Ready: m.Ready(), Active: m.active.Load(), MemoryBytes: m.memory.Load(),
		QueueDepth: m.queueDepth(), Saved: m.saved.Load(), Dropped: make(map[string]uint64)}
	if cfg := m.config.Load(); cfg != nil {
		s.ConfigVersion = cfg.Version
		s.Enabled = s.Ready && m.accepts(cfg.Version)
	}
	m.drops.Range(func(key, count any) bool {
		reason, reasonOK := key.(string)
		counter, counterOK := count.(*atomic.Uint64)
		if reasonOK && counterOK {
			s.Dropped[reason] = counter.Load()
		}
		return true
	})
	if m.spool != nil {
		s.SpoolBytes, s.OpenRecords, s.Pending, s.Uploaded, s.OpenRecordsByModel = m.spool.stats()
		s.CleanupFailures = m.spool.cleanupFailures.Load()
	}
	m.uploadMu.Lock()
	s.UploadingBatchID = m.uploadingBatch
	if m.uploadProgress != nil {
		progress := m.uploadProgress.snapshot()
		s.Upload = &progress
	}
	s.UploadQueue = slices.Clone(m.manualUploads)
	if len(m.uploadErrors) > 0 {
		s.UploadErrors = maps.Clone(m.uploadErrors)
	}
	m.uploadMu.Unlock()
	if m.uploadError.Load() || len(s.UploadErrors) > 0 {
		s.LastUploadError = "upload_failed"
	}
	return s
}

func (m *Manager) Batches() []Batch {
	if m.spool == nil {
		return []Batch{}
	}
	return m.spool.list()
}

// Batch 按 ID 查询本地未过期的批次元数据。
func (m *Manager) Batch(id string) (Batch, bool) {
	if m == nil || m.spool == nil {
		return Batch{}, false
	}
	return m.spool.get(id)
}

func (m *Manager) OpenBatch(id string) (*os.File, error) {
	if m.spool == nil {
		return nil, os.ErrNotExist
	}
	return m.spool.open(id)
}

func (m *Manager) DeleteBatch(id string) error {
	if m.spool == nil {
		return os.ErrNotExist
	}
	return m.spool.remove(id)
}

// Flush 手动将当前正在攒包且非空的批次立即封存，供下载或上传。
func (m *Manager) Flush(ctx context.Context) bool {
	if m == nil || m.spool == nil || m.closed.Load() {
		return false
	}
	reply := make(chan bool, 1)
	select {
	case m.flushCh <- reply:
	case <-m.done:
		return false
	case <-ctx.Done():
		return false
	}
	select {
	case ok := <-reply:
		return ok
	case <-m.done:
		return false
	case <-ctx.Done():
		return false
	}
}

func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.controlMu.Lock()
	first := !m.closed.Swap(true)
	m.controlMu.Unlock()
	if first {
		m.submitMu.Lock()
		m.cancel()
		m.submitMu.Unlock()
	}
	// Multiple open files may take time to hash and sync. The upload worker
	// has an independent grace period after all local batches are durable.
	<-m.captureDone
	select {
	case <-m.done:
	case <-time.After(2 * time.Second):
	}
}

func (m *Manager) submit(item queuedRecord) bool {
	m.submitMu.Lock()
	defer m.submitMu.Unlock()
	if m.closed.Load() {
		return false
	}
	m.queue = append(m.queue, item)
	signal(m.queueReady)
	return true
}

func (m *Manager) dequeue() (queuedRecord, bool) {
	m.submitMu.Lock()
	defer m.submitMu.Unlock()
	if len(m.queue) == 0 {
		return queuedRecord{}, false
	}
	item := m.queue[0]
	m.queue[0] = queuedRecord{}
	m.queue = m.queue[1:]
	if len(m.queue) == 0 {
		m.queue = nil
	} else {
		signal(m.queueReady)
	}
	return item, true
}

func (m *Manager) queueDepth() int {
	m.submitMu.Lock()
	defer m.submitMu.Unlock()
	return len(m.queue)
}

func signal(channel chan struct{}) {
	select {
	case channel <- struct{}{}:
	default:
	}
}

func (m *Manager) run() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	open := make(map[string]*batchWriter)
	sealStale := func() {
		for model, writer := range open {
			if !m.accepts(writer.Version) || (writer.DataDate != "" && writer.DataDate != captureDate(time.Now())) {
				m.finishBatch(writer)
				delete(open, model)
			}
		}
	}
	defer func() {
		for {
			item, ok := m.dequeue()
			if !ok {
				break
			}
			m.consume(open, &item)
		}
		for _, writer := range open {
			m.finishBatch(writer)
		}
	}()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.wake:
			sealStale()
			m.spool.expire(time.Now())
		case reply := <-m.flushCh:
			ok := len(open) > 0
			for model, writer := range open {
				if !m.finishBatch(writer) {
					ok = false
				}
				delete(open, model)
			}
			reply <- ok
		case <-ticker.C:
			sealStale()
			m.spool.expire(time.Now())
		case <-m.queueReady:
			if item, ok := m.dequeue(); ok {
				m.consume(open, &item)
			}
		}
	}
}

func (m *Manager) consume(open map[string]*batchWriter, item *queuedRecord) {
	defer m.release(&item.record)
	var encodedBytes int64
	defer func() {
		m.releaseMemory(encodedBytes)
	}()
	// A queued record was fully captured under its own version's scope, so it
	// is written even if capture has since been suspended, disabled, its lease
	// has lapsed, or a newer configuration applies. Those states only stop new
	// captures and uploads.
	if m.spool.fault.Load() {
		m.drop("spool_write")
		return
	}
	entry := item.record
	if reason := validateRecord(&entry); reason != "" {
		m.drop(reason)
		return
	}
	if item.config.ArchiveFormat == "jsonl" {
		// Each gateway call contributes its last complete successful attempt.
		entry.Attempts = entry.Attempts[len(entry.Attempts)-1:]
	}
	groups := make(map[string][]*Attempt)
	for _, attempt := range entry.Attempts {
		groups[attempt.batchModel] = append(groups[attempt.batchModel], attempt)
	}
	keys := make([]string, 0, len(groups))
	for model := range groups {
		keys = append(keys, model)
	}
	slices.Sort(keys)
	for _, model := range keys {
		part := entry
		part.Attempts = groups[model]
		part.Model = part.Attempts[0].Model
		part.Omitted += len(entry.Attempts) - len(groups[model])
		var delivery []byte
		var size int64
		var err error
		limit, day, overhead := int64(maxBatchBytes), "", int64(3)
		if item.config.ArchiveFormat == "jsonl" {
			limit, day, overhead = item.config.SealBytes, captureDate(part.Started), 1
			if limit <= 0 {
				limit = maxJSONLBytes
			}
			attempt := part.Attempts[0]
			// Reserve before encoding. The bound covers JSON escape expansion,
			// assembled responses, event framing, and the final JSONL line.
			reservation := estimateDeliveryBytes(attempt)
			if !m.reserveMemory(reservation, item.config.MemoryLimitBytes) {
				m.drop("memory_limit")
				return
			}
			encodedBytes += reservation
			delivery, err = encodeDelivery(&part, attempt)
			if err != nil {
				m.drop("response_assembly")
				return
			}
			size = int64(len(delivery))
			if size > reservation {
				if !m.reserveMemory(size-reservation, item.config.MemoryLimitBytes) {
					m.drop("memory_limit")
					return
				}
			} else {
				m.releaseMemory(reservation - size)
			}
			encodedBytes = size
		} else {
			size, err = measureRecord(&part)
		}
		if err != nil {
			m.drop("spool_write")
			return
		}
		if diskLimit := item.config.DiskLimitBytes; diskLimit > 0 && m.spool.used()+size+overhead > diskLimit {
			m.drop("disk_limit")
			return
		}
		writer := open[model]
		if writer != nil && (writer.Version != item.config.Version || writer.DataDate != day ||
			!writer.fits(size+overhead, limit)) {
			m.finishBatch(writer)
			delete(open, model)
			writer = nil
		}
		if writer == nil {
			var err error
			writer, err = m.spool.create(item.config, model, day)
			if err != nil {
				m.drop("spool_write")
				return
			}
			open[model] = writer
		}
		if err := writer.append(&part, size, delivery); err != nil {
			// The batch's earlier records are lost along with this one.
			m.dropRecords("spool_write", writer.Records+1)
			if item.config.ArchiveFormat == "jsonl" {
				writer.preservePartial()
			} else {
				writer.abort()
			}
			delete(open, model)
			return
		}
		if writer.size >= limit || (day != "" && day != captureDate(time.Now())) ||
			(day == "" && writer.Records >= item.config.RecordsPerFile) {
			m.finishBatch(writer)
			delete(open, model)
		}
	}
}

func (m *Manager) finishBatch(writer *batchWriter) bool {
	if err := writer.prepare(); err != nil {
		if writer.config.ArchiveFormat == "jsonl" {
			writer.preservePartial()
		} else {
			writer.abort()
		}
		m.dropRecords("spool_write", writer.Records)
		return false
	}
	// An open batch is always sealed under the configuration it was captured
	// with. A scope change, suspension, disabled capture or lapsed lease only
	// governs what is captured and uploaded from now on; the sealed batch keeps
	// its original destination and uploads once that destination is active.
	m.controlMu.Lock()
	err := writer.publish()
	m.controlMu.Unlock()
	if err != nil {
		writer.abort()
		m.dropRecords("spool_write", writer.Records)
		return false
	}
	m.saved.Add(uint64(writer.Records))
	signal(m.uploadWake)
	return true
}

func (m *Manager) runUpload() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	retries := make(map[string]retry)
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.uploadWake:
		case <-ticker.C:
		}
		// Manual requests go first, one batch at a time, then automatic uploads.
		// A batch in backoff or rejected for this version is skipped automatically
		// but can still be uploaded manually.
		for m.ctx.Err() == nil {
			cfg := m.config.Load()
			if !m.uploadReady(cfg) {
				break
			}
			id, manual := m.nextManualUpload()
			if !manual {
				if id = m.nextAutomaticUpload(cfg, retries); id == "" {
					break
				}
			}
			err := m.uploadBatch(id, cfg, manual)
			if errors.Is(err, errUploadPaused) {
				if manual {
					m.requeueManualUpload(id, cfg.Destination)
				}
				break
			}
			if m.ctx.Err() != nil {
				break
			}
			if err == nil || errors.Is(err, os.ErrNotExist) && !m.spool.exists(id) {
				delete(retries, id)
				m.spool.expire(time.Now())
				signal(m.wake)
				continue
			}
			state := retries[id]
			if errors.Is(err, ErrUploadRejected) {
				state.rejectedVersion = cfg.Version
			} else {
				state.later()
			}
			retries[id] = state
		}
		for id := range retries {
			if !m.spool.exists(id) {
				delete(retries, id)
			}
		}
		m.pruneUploadErrors()
		m.uploadError.Store(len(retries) != 0)
	}
}

func (m *Manager) uploadReady(cfg *snapshot) bool {
	return cfg != nil && cfg.Destination != "" && !m.suspended.Load() &&
		(cfg.until.IsZero() || !time.Now().After(cfg.until))
}

func (m *Manager) nextAutomaticUpload(cfg *snapshot, retries map[string]retry) string {
	if cfg.PauseUpload {
		return ""
	}
	now := time.Now()
	for _, id := range m.spool.uploadable(cfg.Destination) {
		if state := retries[id]; state.rejectedVersion != cfg.Version && !now.Before(state.until) {
			return id
		}
	}
	return ""
}

type retry struct {
	failures        int
	until           time.Time
	rejectedVersion int64
}

// ErrUploadRejected holds a batch until the operator updates its destination configuration.
var ErrUploadRejected = errors.New("rawdata storage rejected upload")

var errUploadPaused = errors.New("rawdata uploads paused")

// uploadBatch uploads one batch. An automatic upload goes to the batch's own
// destination. A manual upload goes to the current destination, so it also
// covers batches captured in local mode or for an earlier destination, and it
// ignores the automatic-upload pause.
func (m *Manager) uploadBatch(id string, cfg *snapshot, manual bool) error {
	batch, dataPath, err := m.spool.retain(id)
	if err != nil {
		return err
	}
	defer m.spool.unretain(id)
	if batch.Status == "uploaded" {
		return nil
	}
	destination := batch.Destination
	if manual {
		destination = cfg.Destination
	}
	m.uploadMu.Lock()
	current := m.config.Load()
	if !m.uploadReady(current) || current.Destination != cfg.Destination || destination != current.Destination ||
		!manual && current.PauseUpload {
		m.uploadMu.Unlock()
		return errUploadPaused
	}
	progress := newUploadProgress(id, batch.Bytes, manual)
	// Large multipart uploads need enough time on slower uplinks.
	ctx, cancel := context.WithTimeout(WithUploadProgress(m.ctx, progress.set), 6*time.Hour)
	m.uploadCancel = cancel
	m.uploadingBatch = id
	m.uploadingManual = manual
	m.uploadProgress = progress
	m.uploadMu.Unlock()
	defer func() {
		cancel()
		m.uploadMu.Lock()
		m.uploadCancel = nil
		m.uploadingBatch = ""
		m.uploadingManual = false
		m.uploadProgress = nil
		m.uploadMu.Unlock()
	}()
	started := time.Now()
	queueAge := max(time.Duration(0), started.Sub(batch.SealedAt))
	slog.Info("rawdata.upload_started", "batch_id", id, "bytes", batch.Bytes, "manual", manual,
		"sealed_age_ms", queueAge.Milliseconds())
	if err := m.upload(ctx, destination, batch.RemoteName(), dataPath, batch.Checksum); err != nil {
		reason := "upload_failed"
		switch {
		case m.ctx.Err() != nil || errors.Is(ctx.Err(), context.Canceled):
			reason = "cancelled"
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			reason = "deadline"
		case errors.Is(err, ErrUploadRejected):
			reason = "store_rejected"
		}
		slog.Warn("rawdata.upload_failed", "batch_id", id, "bytes", batch.Bytes, "manual", manual,
			"duration_ms", time.Since(started).Milliseconds(), "reason", reason)
		// An automatic upload cancelled by a pause resumes on its own; a
		// cancelled manual upload has to be requested again, so show it.
		if reason != "cancelled" || manual {
			m.setUploadError(id, reason)
		}
		return err
	}
	if err := m.spool.markUploaded(id, destination); err != nil {
		slog.Warn("rawdata.upload_confirmation_failed", "batch_id", id)
		m.setUploadError(id, "confirmation_failed")
		return err
	}
	m.setUploadError(id, "")
	slog.Info("rawdata.upload_completed", "batch_id", id, "bytes", batch.Bytes, "duration_ms", time.Since(started).Milliseconds())
	return nil
}
