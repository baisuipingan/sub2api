package rawdata

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	// New batches are kept below 100 MiB. The legacy ceiling is retained for
	// reading batches created before the limit was lowered.
	maxBatchBytes    = 100 << 20
	legacyBatchBytes = 256 << 20
	maxSpoolFiles    = 4096
	minFreeSpace     = 128 << 20
	deletedSuffix    = ".deleted"
	uploadedMarker   = "uploaded"
)

var ErrBatchInUse = errors.New("rawdata batch in use")

type Batch struct {
	ID          string         `json:"id"`
	Filename    string         `json:"filename"`
	CreatedAt   time.Time      `json:"created_at"`
	ExpiresAt   time.Time      `json:"expires_at,omitzero"`
	Records     int            `json:"records"`
	Bytes       int64          `json:"bytes"`
	Models      map[string]int `json:"models"`
	Status      string         `json:"status"`
	Checksum    string         `json:"checksum"`
	Destination string         `json:"-"`

	cleanupUploaded bool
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
	openRecords        int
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
			reserved := int64(legacyBatchBytes)
			s.tombstones[deletedID] = reserved
			s.tombstonesNeedSync = true
			s.bytes += reserved
			continue
		}
		if !validBatchID(id) {
			continue
		}
		if partial {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				_ = lock.Close()
				return nil, err
			}
			continue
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
	hash, err := hex.DecodeString(batch.Checksum)
	validName := batch.Filename == id+".json" || batch.Filename == id+".zip"
	if batch.ID != id || !validName || batch.Bytes <= 0 || batch.Bytes > legacyBatchBytes ||
		batch.Records <= 0 || batch.Records > 1000 || err != nil || len(hash) != sha256.Size {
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
	if length, err := io.Copy(digest, io.LimitReader(data, legacyBatchBytes+1)); err != nil || length != batch.Bytes || !bytes.Equal(hash, digest.Sum(nil)) {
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

func (s *spool) capacity(bytes int64, quotaGiB int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.fault.Load() && s.bytes+s.openSize+bytes <= int64(quotaGiB)<<30 && len(s.items)+len(s.tombstones) < maxSpoolFiles &&
		diskAvailable(s.dir, minFreeSpace+bytes)
}

func (s *spool) stats() (int64, int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var pending int
	for _, batch := range s.items {
		if batch.Status == "pending" {
			pending++
		}
	}
	return s.bytes + s.openSize, s.openRecords, pending, s.uploaded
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

func (s *spool) markUploaded(id string) error {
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

type batchWriter struct {
	manifest
	spool     *spool
	config    Config
	dir       string
	file      *os.File
	zipWriter *zip.Writer
	size      int64
}

func (s *spool) create(cfg Config) (*batchWriter, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	ext := ".json"
	if cfg.ArchiveFormat == "zip" {
		ext = ".zip"
	}
	b := &batchWriter{spool: s, config: cfg, dir: filepath.Join(s.dir, id+".partial")}
	// Older versions still need an expiry in the manifest if rolled back.
	// The current spool only enforces it for files outside the upload queue.
	b.manifest = manifest{Batch: Batch{ID: id, Filename: id + ext, CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(cfg.RetentionHours) * time.Hour), Models: make(map[string]int),
		Destination: cfg.Destination, Status: statusFor(cfg.Destination)}, Version: cfg.Version, Target: cfg.Destination}
	if err := os.Mkdir(b.dir, 0700); err != nil {
		return nil, err
	}
	var err error
	b.file, err = os.OpenFile(filepath.Join(b.dir, b.Filename), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		b.abort()
		return nil, err
	}
	if cfg.ArchiveFormat == "zip" {
		b.zipWriter = zip.NewWriter(b.file)
		b.size = 0
	} else {
		if _, err := io.WriteString(b.file, "["); err != nil {
			b.abort()
			return nil, err
		}
		b.size = 1
	}
	s.mu.Lock()
	s.openSize = b.size
	s.mu.Unlock()
	return b, nil
}

func (b *batchWriter) sameScope(next *snapshot) bool {
	return b.config.UserScope == next.UserScope && b.config.Destination == next.Destination &&
		b.config.ArchiveFormat == next.ArchiveFormat &&
		slices.Equal(b.config.GroupIDs, next.GroupIDs) && slices.Equal(b.config.UserIDs, next.UserIDs) &&
		slices.Equal(b.config.ModelAllowlist, next.ModelAllowlist)
}

func (b *batchWriter) prepare() error {
	if b.zipWriter != nil {
		if err := b.zipWriter.Close(); err != nil {
			return err
		}
		b.zipWriter = nil
		info, err := b.file.Stat()
		if err != nil {
			return err
		}
		if info.Size() <= 0 || info.Size() > maxBatchBytes {
			return errors.New("rawdata zip batch size out of range")
		}
		b.Bytes = info.Size()
	} else {
		if _, err := io.WriteString(b.file, "]\n"); err != nil {
			return err
		}
		b.Bytes = b.size + 2
	}
	if _, err := b.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	hash := sha256.New()
	size, err := io.Copy(hash, b.file)
	if err != nil || size != b.Bytes {
		return errors.New("rawdata batch checksum failed")
	}
	b.Checksum = hex.EncodeToString(hash.Sum(nil))
	if err := b.file.Sync(); err != nil {
		return err
	}
	if err := b.file.Close(); err != nil {
		return err
	}
	b.file = nil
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
	s.openSize = 0
	s.openRecords = 0
	return nil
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
	}
	b.spool.mu.Lock()
	b.spool.openSize = 0
	b.spool.openRecords = 0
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
