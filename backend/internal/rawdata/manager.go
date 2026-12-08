package rawdata

import (
	"context"
	"errors"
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
	Uploaded           int               `json:"uploaded"`
	LastUploadError    string            `json:"last_upload_error,omitempty"`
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
	stagedWait  atomic.Int32
	memory      atomic.Int64
	saved       atomic.Uint64
	drops       sync.Map
	queue       chan queuedRecord
	cancel      context.CancelFunc
	ctx         context.Context
	done        chan struct{}
	captureDone chan struct{}
	wake        chan struct{}
	flushCh     chan chan bool
	uploadWake  chan struct{}

	controlMu       sync.Mutex // serializes configuration installation and the batch commit
	drainAuthorized bool       // the capture lease was valid when admission closed
	submitMu        sync.RWMutex
	uploadMu        sync.Mutex
	uploadCancel    context.CancelFunc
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
		ctx: ctx, cancel: cancel, queue: make(chan queuedRecord, 64),
		done: make(chan struct{}), captureDone: make(chan struct{}), wake: make(chan struct{}, 1),
		flushCh:    make(chan chan bool, 1),
		uploadWake: make(chan struct{}, 1), upload: sink,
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
	if version.PauseUpload || current != nil && current.Destination != version.Destination {
		m.stopUpload()
	}
	signal(m.wake)
	signal(m.uploadWake)
}

func (m *Manager) Suspend() {
	if m != nil {
		m.controlMu.Lock()
		m.suspended.Store(true)
		m.controlMu.Unlock()
		m.stopUpload()
		signal(m.wake)
	}
}

func (m *Manager) stopUpload() {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if m.uploadCancel != nil {
		m.uploadCancel()
	}
}

func (m *Manager) accepts(version int64) bool {
	s := m.config.Load()
	return !m.closed.Load() && !m.suspended.Load() && s.valid() && s.Version == version
}

func (m *Manager) reserve(bytes int64) bool {
	if m.memory.Add(bytes) <= maxMemory {
		return true
	}
	m.memory.Add(-bytes)
	return false
}

func (m *Manager) release(record *record) {
	for _, a := range record.Attempts {
		clear(a.request.bytes)
		clear(a.response.bytes)
		a.request = payload{}
		a.response = payload{}
	}
	clear(record.secrets)
	record.secrets = nil
	m.memory.Add(-record.reserved)
	record.reserved = 0
}

func (m *Manager) drop(reason string) {
	v, ok := m.drops.Load(reason)
	if !ok {
		v, _ = m.drops.LoadOrStore(reason, new(atomic.Uint64))
	}
	if counter, ok := v.(*atomic.Uint64); ok {
		counter.Add(1)
	}
}

func (m *Manager) Stats() Stats {
	s := Stats{Ready: m.Ready(), Active: m.active.Load(), MemoryBytes: m.memory.Load(),
		QueueDepth: len(m.queue) + int(m.stagedWait.Load()), Saved: m.saved.Load(), Dropped: make(map[string]uint64)}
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
	if m.uploadError.Load() {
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
	if first {
		m.drainAuthorized = !m.suspended.Load() && m.config.Load().valid()
	}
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
	if !m.submitMu.TryRLock() {
		return false
	}
	defer m.submitMu.RUnlock()
	if m.closed.Load() {
		return false
	}
	select {
	case m.queue <- item:
		return true
	default:
		return false
	}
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
	var pending *queuedRecord
	queue := m.queue
	sealStale := func() {
		for model, writer := range open {
			if !m.accepts(writer.Version) || (writer.DataDate != "" && writer.DataDate != captureDate(time.Now())) {
				m.finishBatch(writer)
				delete(open, model)
			}
		}
	}
	retryPending := func() {
		if pending != nil && m.consume(open, pending) {
			pending = nil
			m.stagedWait.Store(0)
			queue = m.queue
		}
	}
	defer func() {
		for _, writer := range open {
			m.finishBatch(writer)
		}
		if pending != nil {
			m.drop("spool_full")
			m.release(&pending.record)
			m.stagedWait.Store(0)
		}
		for {
			select {
			case item := <-m.queue:
				m.release(&item.record)
			default:
				return
			}
		}
	}()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.wake:
			sealStale()
			m.spool.expire(time.Now())
			retryPending()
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
			retryPending()
		case item := <-queue:
			if !m.consume(open, &item) {
				pending = &item
				m.stagedWait.Store(1)
				queue = nil
			}
		}
	}
}

// consume returns false when the record is intact but temporarily cannot fit
// in local staging. The worker retains it for retry after a sealed upload or
// retention cleanup releases disk space. Shared capture memory bounds backlog.
func (m *Manager) consume(open map[string]*batchWriter, item *queuedRecord) bool {
	if !m.accepts(item.config.Version) {
		m.drop("config_changed")
		m.release(&item.record)
		return true
	}
	entry := item.record
	if reason := validateRecord(&entry); reason != "" {
		m.drop(reason)
		m.release(&item.record)
		return true
	}
	groups := make(map[string][]*Attempt)
	for _, attempt := range entry.Attempts {
		groups[attempt.batchModel] = append(groups[attempt.batchModel], attempt)
	}
	type modelRecord struct {
		model    string
		entry    *record
		size     int64
		limit    int64
		day      string
		overhead int64
	}
	prepared := make([]modelRecord, 0, len(groups))
	keys := make([]string, 0, len(groups))
	for model := range groups {
		keys = append(keys, model)
	}
	slices.Sort(keys)
	var totalBytes int64
	newFiles := 0
	for _, model := range keys {
		part := entry
		part.Attempts = groups[model]
		part.Omitted += len(entry.Attempts) - len(groups[model])
		size, err := measureRecord(&part)
		limit, day, overhead := int64(maxBatchBytes), "", int64(3)
		if item.config.ArchiveFormat == "jsonl" {
			limit, day, overhead = maxJSONLBytes, captureDate(part.Started), 1
		}
		if err != nil || size+overhead > limit {
			m.drop("file_item_limit")
			m.release(&item.record)
			return true
		}
		writer := open[model]
		if writer == nil || writer.Version != item.config.Version || writer.DataDate != day ||
			!writer.fits(size+overhead, limit) {
			newFiles++
		}
		totalBytes += size + overhead
		prepared = append(prepared, modelRecord{model: model, entry: &part, size: size, limit: limit, day: day, overhead: overhead})
	}
	if !m.spool.capacity(totalBytes, item.config.LocalQuotaGiB, newFiles) {
		for key, writer := range open {
			if writer.Destination != "" {
				m.finishBatch(writer)
				delete(open, key)
			}
		}
		return false
	}
	for _, record := range prepared {
		writer := open[record.model]
		if writer != nil && (writer.Version != item.config.Version || writer.DataDate != record.day ||
			!writer.fits(record.size+record.overhead, record.limit)) {
			m.finishBatch(writer)
			delete(open, record.model)
			writer = nil
		}
		if writer == nil {
			var err error
			writer, err = m.spool.create(item.config, record.model, record.day)
			if err != nil {
				m.drop("spool_write")
				m.release(&item.record)
				return true
			}
			open[record.model] = writer
		}
		if err := writer.append(record.entry, record.size); err != nil {
			m.drop("spool_write")
			if item.config.ArchiveFormat == "jsonl" {
				writer.preservePartial()
			} else {
				writer.abort()
			}
			delete(open, record.model)
			m.release(&item.record)
			return true
		}
		if writer.size >= record.limit || (record.day != "" && record.day != captureDate(time.Now())) ||
			(record.day == "" && writer.Records >= item.config.RecordsPerFile) {
			m.finishBatch(writer)
			delete(open, record.model)
		}
	}
	m.release(&item.record)
	return true
}

func (m *Manager) finishBatch(writer *batchWriter) bool {
	if err := writer.prepare(); err != nil {
		if writer.config.ArchiveFormat == "jsonl" {
			writer.preservePartial()
		} else {
			writer.abort()
		}
		m.drop("spool_write")
		return false
	}
	m.controlMu.Lock()
	var allowed bool
	if m.closed.Load() {
		cur := m.config.Load()
		allowed = m.drainAuthorized && !m.suspended.Load() && cur != nil &&
			(cur.Version == writer.Version || (cur.Version > writer.Version && writer.sameScope(cur)))
	} else {
		allowed = m.accepts(writer.Version)
		if !allowed {
			next := m.config.Load()
			allowed = !m.suspended.Load() && !m.closed.Load() && next != nil && next.Version > writer.Version &&
				(next.until.IsZero() || time.Now().Before(next.until)) && writer.sameScope(next)
		}
	}
	var err error
	if allowed {
		err = writer.publish()
	}
	m.controlMu.Unlock()
	if !allowed || err != nil {
		writer.abort()
		if err != nil {
			m.drop("spool_write")
		} else {
			m.drop("config_changed")
		}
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
		cfg := m.config.Load()
		if cfg == nil || cfg.PauseUpload || cfg.Destination == "" || m.suspended.Load() ||
			!cfg.until.IsZero() && time.Now().After(cfg.until) {
			continue
		}
		for _, id := range m.spool.uploadable(cfg.Destination) {
			state := retries[id]
			if state.rejectedVersion == cfg.Version || time.Now().Before(state.until) {
				continue
			}
			err := m.uploadBatch(id, cfg)
			if errors.Is(err, errUploadPaused) || m.ctx.Err() != nil {
				break
			}
			if err == nil || errors.Is(err, os.ErrNotExist) {
				delete(retries, id)
				m.spool.expire(time.Now())
				signal(m.wake)
				continue
			}
			m.uploadError.Store(true)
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
		m.uploadError.Store(len(retries) != 0)
	}
}

type retry struct {
	failures        int
	until           time.Time
	rejectedVersion int64
}

// ErrUploadRejected holds a batch until the operator updates its destination configuration.
var ErrUploadRejected = errors.New("rawdata storage rejected upload")

var errUploadPaused = errors.New("rawdata uploads paused")

func (m *Manager) uploadBatch(id string, cfg *snapshot) error {
	batch, dataPath, err := m.spool.retain(id)
	if err != nil {
		return err
	}
	defer m.spool.unretain(id)
	m.uploadMu.Lock()
	current := m.config.Load()
	if current == nil || current.PauseUpload || current.Destination != cfg.Destination ||
		m.suspended.Load() || !current.until.IsZero() && time.Now().After(current.until) {
		m.uploadMu.Unlock()
		return errUploadPaused
	}
	// Large multipart uploads need enough time on slower uplinks.
	ctx, cancel := context.WithTimeout(m.ctx, 6*time.Hour)
	m.uploadCancel = cancel
	m.uploadMu.Unlock()
	defer func() {
		cancel()
		m.uploadMu.Lock()
		m.uploadCancel = nil
		m.uploadMu.Unlock()
	}()
	if err := m.upload(ctx, batch.Destination, batch.RemoteName(), dataPath, batch.Checksum); err != nil {
		return err
	}
	return m.spool.markUploaded(id)
}
