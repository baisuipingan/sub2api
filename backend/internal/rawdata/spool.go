package rawdata

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	// Archive sizes are rotation thresholds. A larger record gets its own file.
	maxBatchBytes        = 100 << 20
	maxJSONLBytes  int64 = 10_000_000_000
	deletedSuffix        = ".deleted"
	uploadedMarker       = "uploaded"
)

var ErrBatchInUse = errors.New("rawdata batch in use")

type Batch struct {
	ID          string         `json:"id"`
	Filename    string         `json:"filename"`
	DataDate    string         `json:"data_date,omitempty"`
	ObjectKey   string         `json:"object_key,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	SealedAt    time.Time      `json:"sealed_at,omitzero"`
	ExpiresAt   time.Time      `json:"expires_at,omitzero"`
	Records     int            `json:"records"`
	Bytes       int64          `json:"bytes"`
	Models      map[string]int `json:"models"`
	Status      string         `json:"status"`
	Checksum    string         `json:"checksum"`
	Destination string         `json:"-"`

	cleanupUploaded bool
}

func (b Batch) RemoteName() string {
	if b.ObjectKey != "" {
		return b.ObjectKey
	}
	return b.Filename
}

func (b Batch) expired(now time.Time) bool {
	return b.Status != "pending" && !now.Before(b.ExpiresAt)
}

func (b Batch) public() Batch {
	if b.Status == "pending" {
		b.ExpiresAt = time.Time{}
	}
	b.Models = maps.Clone(b.Models)
	return b
}

type manifest struct {
	Batch
	Target  string `json:"destination,omitempty"`
	Version int64  `json:"config_version"`
}

type openBatchUsage struct {
	model   string
	bytes   int64
	records int
}

type spool struct {
	dir                string
	lock               *os.File
	mu                 sync.Mutex
	items              map[string]Batch
	refs               map[string]int
	tombstones         map[string]int64
	tombstonesNeedSync bool
	bytes              int64
	openSize           int64
	activeBatches      map[string]openBatchUsage
	uploaded           int
	fault              atomic.Bool
	cleanupFailures    atomic.Uint64
}

func openSpool(dir string) (*spool, error) {
	if dir == "" {
		return nil, errors.New("rawdata directory required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("rawdata directory must be private")
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockSpool(lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	s := &spool{
		dir: dir, lock: lock, items: make(map[string]Batch),
		refs: make(map[string]int), tombstones: make(map[string]int64),
		activeBatches: make(map[string]openBatchUsage),
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	for _, file := range files {
		name := file.Name()
		if !file.IsDir() {
			continue
		}
		id, partial := strings.CutSuffix(name, ".partial")
		if deletedID, deleted := strings.CutSuffix(name, deletedSuffix); deleted && validBatchID(deletedID) {
			// Cleanup may have been interrupted midway. Reserve capacity until
			// the remaining files are gone because their size is uncertain.
			reserved := maxJSONLBytes
			s.tombstones[deletedID] = reserved
			s.tombstonesNeedSync = true
			s.bytes += reserved
			continue
		}
		if !validBatchID(id) {
			continue
		}
		if partial {
			if err := s.recoverJSONL(id); err != nil {
				s.fault.Store(true)
				continue
			}
			if _, alreadyLoaded := s.items[id]; alreadyLoaded {
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, id)); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		entry, err := s.load(id)
		if err != nil {
			// Keep evidence out of the download/upload index. Disable writes when
			// accounting cannot establish the bytes used by a published file.
			s.fault.Store(true)
			continue
		}
		s.items[id] = entry
		s.bytes += entry.Bytes
	}
	s.expire(time.Now())
	return s, nil
}

func validBatchID(id string) bool {
	value, err := uuid.Parse(id)
	return err == nil && value.String() == id
}

func (s *spool) load(id string) (Batch, error) {
	path := filepath.Join(s.dir, id)
	file, err := os.Open(filepath.Join(path, "manifest.json"))
	if err != nil {
		return Batch{}, err
	}
	defer func() { _ = file.Close() }()
	var entry manifest
	if err := json.NewDecoder(io.LimitReader(file, 256<<10)).Decode(&entry); err != nil {
		return Batch{}, err
	}
	batch := entry.Batch
	if batch.SealedAt.IsZero() {
		if info, err := file.Stat(); err == nil {
			batch.SealedAt = info.ModTime()
		}
	}
	hash, err := hex.DecodeString(batch.Checksum)
	validName := batch.Filename == id+".json" || batch.Filename == id+".zip"
	if batch.ID != id || (!validName && !validJSONLBatch(batch, id)) ||
		batch.Bytes <= 0 || batch.Records <= 0 || err != nil || len(hash) != sha256.Size {
		return Batch{}, errors.New("invalid Rawdata batch manifest")
	}
	info, err := os.Lstat(filepath.Join(path, batch.Filename))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != batch.Bytes {
		return Batch{}, errors.New("invalid Rawdata batch file")
	}
	data, err := os.Open(filepath.Join(path, batch.Filename))
	if err != nil {
		return Batch{}, err
	}
	defer func() { _ = data.Close() }()
	digest := sha256.New()
	if length, err := io.Copy(digest, data); err != nil || length != batch.Bytes || !bytes.Equal(hash, digest.Sum(nil)) {
		return Batch{}, errors.New("rawdata batch checksum mismatch")
	}
	batch.Destination = entry.Target
	batch.Status = statusFor(batch.Destination)
	if marker, err := os.Lstat(filepath.Join(path, uploadedMarker)); err == nil && marker.Mode().IsRegular() && batch.Destination != "" {
		batch.Status = "uploaded"
		// The previous version wrote an empty marker and kept the local copy.
		batch.cleanupUploaded = marker.Size() > 0
	}
	return batch, nil
}

func statusFor(destination string) string {
	if destination != "" {
		return "pending"
	}
	return "local"
}

func (s *spool) stats() (int64, int, int, int, map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var pending int
	for _, batch := range s.items {
		if batch.Status == "pending" {
			pending++
		}
	}
	openRecords := 0
	byModel := make(map[string]int, len(s.activeBatches))
	for _, usage := range s.activeBatches {
		if usage.records > 0 {
			byModel[usage.model] += usage.records
			openRecords += usage.records
		}
	}
	return s.bytes + s.openSize, openRecords, pending, s.uploaded, byModel
}

// used reports sealed, pending, open and not-yet-removed bytes for the disk limit.
func (s *spool) used() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bytes + s.openSize
}

func (s *spool) list() []Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Batch, 0, len(s.items))
	now := time.Now()
	for _, item := range s.items {
		if item.expired(now) {
			continue
		}
		out = append(out, item.public())
	}
	slices.SortFunc(out, func(a, b Batch) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

func (s *spool) get(id string) (Batch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok || item.expired(time.Now()) {
		return Batch{}, false
	}
	return item.public(), true
}

func (s *spool) open(id string) (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.items[id]
	if !ok || batch.expired(time.Now()) {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(s.dir, batch.ID, batch.Filename))
}

func (s *spool) retain(id string) (Batch, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.items[id]
	if !ok || batch.expired(time.Now()) {
		return Batch{}, "", os.ErrNotExist
	}
	s.refs[id]++
	return batch, filepath.Join(s.dir, batch.ID, batch.Filename), nil
}

func (s *spool) unretain(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs[id] <= 1 {
		delete(s.refs, id)
		return
	}
	s.refs[id]--
}

func (s *spool) exists(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.items[id]
	return ok
}

func (s *spool) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, pending := s.tombstones[id]; !pending {
		if err := s.tombstoneLocked(id); err != nil {
			return err
		}
	}
	return s.syncTombstonesLocked()
}

func (s *spool) tombstoneLocked(id string) error {
	batch, ok := s.items[id]
	if !ok {
		return os.ErrNotExist
	}
	if s.refs[id] > 0 {
		return ErrBatchInUse
	}
	if err := os.Rename(filepath.Join(s.dir, id), filepath.Join(s.dir, id+deletedSuffix)); err != nil {
		s.cleanupFailures.Add(1)
		return err
	}
	delete(s.items, id)
	s.tombstones[id] = batch.Bytes
	s.tombstonesNeedSync = true
	return nil
}

func (s *spool) syncTombstonesLocked() error {
	if !s.tombstonesNeedSync {
		return nil
	}
	if err := syncFolder(s.dir); err != nil {
		s.cleanupFailures.Add(1)
		return err
	}
	s.tombstonesNeedSync = false
	return nil
}

func (s *spool) expire(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, batch := range s.items {
		if batch.cleanupUploaded || batch.expired(now) {
			_ = s.tombstoneLocked(id)
		}
	}
	if err := s.syncTombstonesLocked(); err != nil {
		return
	}
	for id, size := range s.tombstones {
		if err := os.RemoveAll(filepath.Join(s.dir, id+deletedSuffix)); err != nil {
			s.cleanupFailures.Add(1)
			continue
		}
		s.bytes -= size
		delete(s.tombstones, id)
	}
}

func (s *spool) uploadable(destination string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0)
	for id, batch := range s.items {
		if batch.Destination == destination && batch.Status == "pending" {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return s.items[a].CreatedAt.Compare(s.items[b].CreatedAt) })
	return ids
}

func (s *spool) markUploaded(id, destination string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.items[id]
	if !ok {
		return os.ErrNotExist
	}
	if batch.Status == "uploaded" {
		return nil
	}
	dir := filepath.Join(s.dir, id)
	// Manual uploads (and destination changes) must persist the storage target
	// that actually received the object; otherwise recovery treats local-mode
	// batches as never uploaded because Destination stays empty.
	if destination != "" && batch.Destination != destination {
		if err := rewriteManifestDestination(dir, destination); err != nil {
			return err
		}
		batch.Destination = destination
	}
	// Keep the marker name compatible with older versions so a rollback
	// also recognizes confirmed uploads.
	if err := writeSynced(filepath.Join(dir, uploadedMarker), []byte("cleanup\n")); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := syncFolder(dir); err != nil {
		return err
	}
	batch.Status = "uploaded"
	batch.cleanupUploaded = true
	s.items[id] = batch
	s.uploaded++
	return nil
}

func rewriteManifestDestination(dir, destination string) error {
	path := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var entry manifest
	if err := json.Unmarshal(raw, &entry); err != nil {
		return err
	}
	if entry.Target == destination {
		return nil
	}
	entry.Target = destination
	body, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "upload.manifest")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeSynced(tmp, body); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncFolder(dir)
}

type batchWriter struct {
	manifest
	spool     *spool
	config    Config
	model     string
	dir       string
	file      *os.File
	zipWriter *zip.Writer
	zipEntry  *zipEntryDeflater
	size      int64
	digest    hash.Hash
}

func (b *batchWriter) fits(size, limit int64) bool {
	return size <= limit-b.size
}

func (s *spool) create(cfg Config, model string, day ...string) (*batchWriter, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	ext := ".json"
	if cfg.ArchiveFormat == "zip" {
		ext = ".zip"
	}
	b := &batchWriter{spool: s, config: cfg, model: model, dir: filepath.Join(s.dir, id+".partial")}
	// Older versions still need an expiry in the manifest if rolled back.
	// The current spool only enforces it for files outside the upload queue.
	b.manifest = manifest{Batch: Batch{ID: id, Filename: id + ext, CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(cfg.RetentionHours) * time.Hour), Models: make(map[string]int),
		Destination: cfg.Destination, Status: statusFor(cfg.Destination)}, Version: cfg.Version, Target: cfg.Destination}
	if cfg.ArchiveFormat == "jsonl" {
		b.digest = sha256.New()
		b.DataDate = captureDate(now)
		if len(day) > 0 {
			b.DataDate = day[0]
		}
		b.Models[model] = 0
		b.Filename, b.ObjectKey = jsonlNames(model, b.DataDate, now, id)
	}
	if err := os.Mkdir(b.dir, 0700); err != nil {
		return nil, err
	}
	var err error
	b.file, err = os.OpenFile(filepath.Join(b.dir, b.Filename), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		b.abort()
		return nil, err
	}
	switch cfg.ArchiveFormat {
	case "jsonl":
		body, err := json.Marshal(b.manifest)
		if err != nil {
			b.abort()
			return nil, err
		}
		if err := writeSynced(filepath.Join(b.dir, "partial.json"), body); err != nil {
			b.abort()
			return nil, err
		}
		if err := syncFolder(b.dir); err != nil {
			b.abort()
			return nil, err
		}
		if err := syncFolder(s.dir); err != nil {
			b.abort()
			return nil, err
		}
	case "zip":
		b.zipWriter = zip.NewWriter(b.file)
		b.zipWriter.RegisterCompressor(zip.Deflate, b.newZipEntry)
	case "json":
		if _, err := io.WriteString(b.file, "["); err != nil {
			b.abort()
			return nil, err
		}
		b.size = 1
	default:
		b.abort()
		return nil, errors.New("unsupported Rawdata archive format")
	}
	b.updateOpenUsage()
	return b, nil
}

func (b *batchWriter) updateOpenUsage() {
	s := b.spool
	s.mu.Lock()
	defer s.mu.Unlock()
	s.openSize += b.size - s.activeBatches[b.ID].bytes
	s.activeBatches[b.ID] = openBatchUsage{model: b.model, bytes: b.size, records: b.Records}
}

func (s *spool) forgetOpenLocked(id string) {
	s.openSize -= s.activeBatches[id].bytes
	delete(s.activeBatches, id)
}

func (b *batchWriter) prepare() error {
	if b.config.ArchiveFormat == "jsonl" {
		b.Bytes = b.size
		if b.Bytes <= 0 {
			return errors.New("rawdata JSONL batch size out of range")
		}
	} else if b.zipWriter != nil {
		if err := b.zipWriter.Close(); err != nil {
			return err
		}
		b.zipWriter = nil
		info, err := b.file.Stat()
		if err != nil {
			return err
		}
		if info.Size() <= 0 {
			return errors.New("rawdata zip batch size out of range")
		}
		b.Bytes = info.Size()
	} else {
		if _, err := io.WriteString(b.file, "]\n"); err != nil {
			return err
		}
		b.Bytes = b.size + 2
	}
	if b.digest == nil {
		if _, err := b.file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		digest := sha256.New()
		size, err := io.Copy(digest, b.file)
		if err != nil || size != b.Bytes {
			return errors.New("rawdata batch checksum failed")
		}
		b.Checksum = hex.EncodeToString(digest.Sum(nil))
	} else {
		info, err := b.file.Stat()
		if err != nil || info.Size() != b.Bytes {
			return errors.New("rawdata JSONL size mismatch")
		}
		b.Checksum = hex.EncodeToString(b.digest.Sum(nil))
	}
	if err := b.file.Sync(); err != nil {
		return err
	}
	if err := b.file.Close(); err != nil {
		return err
	}
	b.file = nil
	b.SealedAt = time.Now().UTC()
	data, err := json.Marshal(b.manifest)
	if err != nil {
		return err
	}
	if err := writeSynced(filepath.Join(b.dir, "manifest.json"), data); err != nil {
		return err
	}
	return syncFolder(b.dir)
}

func (b *batchWriter) publish() error {
	s := b.spool
	s.mu.Lock()
	defer s.mu.Unlock()
	final := filepath.Join(s.dir, b.ID)
	if err := os.Rename(b.dir, final); err != nil {
		return err
	}
	if err := syncFolder(s.dir); err != nil {
		if rollbackErr := os.Rename(final, b.dir); rollbackErr != nil {
			s.fault.Store(true)
		}
		return err
	}
	s.items[b.ID] = b.Batch
	s.bytes += b.Bytes
	s.forgetOpenLocked(b.ID)
	return nil
}

// Keep complete JSONL records recoverable if a disk write or final sync fails.
func (b *batchWriter) preservePartial() {
	if b.file != nil {
		_ = b.file.Close()
		b.file = nil
	}
	b.spool.fault.Store(true)
}

func (b *batchWriter) abort() {
	if b.zipWriter != nil {
		_ = b.zipWriter.Close()
		b.zipWriter = nil
	}
	if b.file != nil {
		_ = b.file.Close()
		b.file = nil
	}
	if err := os.RemoveAll(b.dir); err != nil {
		b.spool.fault.Store(true)
		return
	}
	b.spool.mu.Lock()
	b.spool.forgetOpenLocked(b.ID)
	b.spool.mu.Unlock()
}

func writeSynced(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func syncFolder(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync rawdata directory: %w", err)
	}
	return nil
}

func (r *retry) later() {
	r.failures = min(6, r.failures+1)
	delay := time.Second << r.failures
	r.until = time.Now().Add(delay + rand.N(delay))
}
