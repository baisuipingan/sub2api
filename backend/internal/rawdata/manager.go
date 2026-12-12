package rawdata

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Uploader stores the sealed file at filePath as filename under destination.
type Uploader func(ctx context.Context, destination, filename, filePath, checksum string) error

type queuedRecord struct {
	record record
	config Config
}

// openKey identifies the one open file of a model for a capture day.
type openKey struct{ model, day string }

type sealRequest struct {
	id    string
	reply chan error
}

var errSealFailed = errors.New("rawdata file could not be sealed")

type Manager struct {
	config      atomic.Pointer[snapshot]
	suspended   atomic.Bool
	closed      atomic.Bool
	active      atomic.Int64
	memory      atomic.Int64
	written     atomic.Uint64
	drops       sync.Map
	since       time.Time
	queue       []queuedRecord
	queueReady  chan struct{}
	cancel      context.CancelFunc
	ctx         context.Context
	done        chan struct{}
	captureDone chan struct{}
	wake        chan struct{}
	sealCh      chan sealRequest
	uploadWake  chan struct{}

	controlMu sync.Mutex // serializes configuration installation and shutdown
	submitMu  sync.Mutex
	uploadMu  sync.Mutex
	// The following are guarded by uploadMu.
	uploadCancel    context.CancelCauseFunc
	uploadingBatch  string
	uploadingManual bool
	uploadProgress  *uploadProgress
	manualUploads   []string
	uploadErrors    map[string]string
	retries         map[string]retry
	lastUploadError string

	spool  *spool
	upload Uploader
}

var defaultManager atomic.Pointer[Manager]

func Default() *Manager           { return defaultManager.Load() }
func SetDefault(manager *Manager) { defaultManager.Store(manager) }

func New(dir string, sink Uploader) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		ctx: ctx, cancel: cancel, since: time.Now().UTC(), queueReady: make(chan struct{}, 1),
		done: make(chan struct{}), captureDone: make(chan struct{}), wake: make(chan struct{}, 1),
		sealCh: make(chan sealRequest), uploadWake: make(chan struct{}, 1), upload: sink,
		uploadErrors: make(map[string]string), retries: make(map[string]retry),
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

// Configure installs a configuration. It never seals an open file: a scope,
// limit, destination or pause change only affects what is captured and
// uploaded from now on.
func (m *Manager) Configure(cfg Config) {
	if m == nil || m.closed.Load() {
		return
	}
	next, err := NormalizeConfig(cfg)
	if err != nil {
		m.Suspend()
		return
	}
	version := &snapshot{Config: next, groups: make(map[int64]struct{}, len(next.GroupIDs)),
		excluded: make(map[int64]struct{}, len(next.ExcludedUserIDs)), models: make(map[string]struct{}, len(next.ModelAllowlist))}
	for _, id := range next.GroupIDs {
		version.groups[id] = struct{}{}
	}
	for _, id := range next.ExcludedUserIDs {
		version.excluded[id] = struct{}{}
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
	retarget := current != nil && current.Destination != version.Destination
	if retarget {
		// Every pending file starts again from zero at the new destination.
		m.uploadMu.Lock()
		clear(m.retries)
		clear(m.uploadErrors)
		m.lastUploadError = ""
		m.uploadMu.Unlock()
	}
	if retarget || version.PauseUpload {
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

// stopUpload cancels the in-flight upload; its file restarts from zero once
// uploads can continue.
func (m *Manager) stopUpload() {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	if m.uploadCancel != nil {
		m.uploadCancel(errUploadInterrupted)
	}
}

func (m *Manager) current() Config {
	if s := m.config.Load(); s != nil {
		return s.Config
	}
	return Config{}
}

// limits returns the current memory, disk and seal limits in bytes.
func (m *Manager) limits() (memory, disk, seal int64) {
	cfg := m.current()
	memory, disk, seal = cfg.MemoryLimitBytes, cfg.DiskLimitBytes, cfg.SealBytes
	if memory == 0 {
		memory = DefaultMemoryLimitGB * BytesPerGB
	}
	if disk == 0 {
		disk = DefaultDiskLimitGB * BytesPerGB
	}
	if seal == 0 {
		seal = DefaultSealSizeGB * BytesPerGB
	}
	return memory, disk, seal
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

// drop counts one lost record under reason.
func (m *Manager) drop(reason string) {
	v, ok := m.drops.Load(reason)
	if !ok {
		v, _ = m.drops.LoadOrStore(reason, new(atomic.Uint64))
	}
	if counter, ok := v.(*atomic.Uint64); ok {
		counter.Add(1)
	}
}

func (m *Manager) dropped() map[string]uint64 {
	out := make(map[string]uint64)
	m.drops.Range(func(key, count any) bool {
		reason, reasonOK := key.(string)
		counter, counterOK := count.(*atomic.Uint64)
		if reasonOK && counterOK {
			out[reason] = counter.Load()
		}
		return true
	})
	return out
}

// Close drains queued records and makes open files durable without sealing
// them. The upload worker has a short grace period after that.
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

func signal(channel chan struct{}) {
	select {
	case channel <- struct{}{}:
	default:
	}
}

// run owns every open file. A file is sealed only when it reaches the seal
// size, when its day ends, or when an operator uploads it now.
func (m *Manager) run() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	open := make(map[openKey]*batchWriter)
	for _, writer := range m.spool.takeRecovered() {
		key := openKey{model: writer.model, day: writer.DataDate}
		if open[key] != nil {
			m.finishBatch(writer)
			continue
		}
		open[key] = writer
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
			writer.park()
		}
	}()
	m.sealDue(open)
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.wake:
			m.sealDue(open)
		case <-ticker.C:
			m.sealDue(open)
			m.spool.cleanup()
		case request := <-m.sealCh:
			request.reply <- m.sealByID(open, request.id)
		case <-m.queueReady:
			if item, ok := m.dequeue(); ok {
				m.consume(open, &item)
			}
		}
	}
}

// sealDue seals files whose day has ended or that reached a lowered seal size.
func (m *Manager) sealDue(open map[openKey]*batchWriter) {
	day := today()
	_, _, sealAt := m.limits()
	for key, writer := range open {
		if key.day != day || writer.size >= sealAt {
			m.finishBatch(writer)
			delete(open, key)
		}
	}
}

func (m *Manager) sealByID(open map[openKey]*batchWriter, id string) error {
	for key, writer := range open {
		if writer.ID == id {
			delete(open, key)
			if !m.finishBatch(writer) {
				return errSealFailed
			}
			return nil
		}
	}
	return os.ErrNotExist
}

func (m *Manager) consume(open map[openKey]*batchWriter, item *queuedRecord) {
	defer m.release(&item.record)
	var encoded int64
	defer func() { m.releaseMemory(encoded) }()
	// A queued record was fully captured under its own version's scope, so it
	// is written even if capture has since been suspended, disabled or
	// reconfigured. Those states only stop new captures and uploads.
	if m.spool.fault.Load() {
		m.drop("spool_write")
		return
	}
	entry := item.record
	if reason := validateRecord(&entry); reason != "" {
		m.drop(reason)
		return
	}
	// Each gateway call contributes its last complete successful attempt.
	attempt := entry.Attempts[len(entry.Attempts)-1]
	entry.Attempts = entry.Attempts[len(entry.Attempts)-1:]
	entry.Model = attempt.Model
	// Reserve before encoding. The bound covers JSON escape expansion,
	// assembled responses, event framing, and the final JSONL line.
	reservation := estimateDeliveryBytes(attempt)
	if !m.reserveMemory(reservation, item.config.MemoryLimitBytes) {
		m.drop("memory_limit")
		return
	}
	encoded = reservation
	delivery, err := encodeDelivery(&entry, attempt)
	if err != nil {
		m.drop("response_assembly")
		return
	}
	if size := int64(len(delivery)); size > reservation {
		if !m.reserveMemory(size-reservation, item.config.MemoryLimitBytes) {
			m.drop("memory_limit")
			return
		}
		encoded = size
	} else {
		m.releaseMemory(reservation - size)
		encoded = size
	}
	line := int64(len(delivery)) + 1
	if limit := item.config.DiskLimitBytes; limit > 0 && m.spool.used()+line > limit {
		m.drop("disk_limit")
		return
	}
	_, _, sealAt := m.limits()
	key := openKey{model: attempt.batchModel, day: captureDate(entry.Started)}
	writer := open[key]
	if writer != nil && !writer.fits(line, sealAt) {
		m.finishBatch(writer)
		delete(open, key)
		writer = nil
	}
	if writer == nil {
		if writer, err = m.spool.create(m.current(), key.model, key.day); err != nil {
			m.drop("spool_write")
			return
		}
		open[key] = writer
	}
	if err := writer.append(delivery); err != nil {
		// Earlier complete lines stay in the partial file and recover on restart.
		m.drop("spool_write")
		writer.preservePartial()
		delete(open, key)
		return
	}
	if writer.size >= sealAt || key.day != today() {
		m.finishBatch(writer)
		delete(open, key)
	}
	// Count the record only after its file reached its final state for this
	// write, so anyone who observes the count also observes the seal.
	m.written.Add(1)
}

// finishBatch seals an open file and queues it for upload. On failure the
// complete lines stay in the partial file for recovery after a restart.
func (m *Manager) finishBatch(writer *batchWriter) bool {
	err := writer.prepare()
	if err == nil {
		err = writer.publish()
	}
	if err != nil {
		slog.Warn("rawdata.seal_failed", "file_id", writer.ID, "error", err)
		writer.preservePartial()
		return false
	}
	signal(m.uploadWake)
	return true
}
