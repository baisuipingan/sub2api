package rawdata

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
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
	// maxJSONLBytes is the largest configured threshold. A complete line may cross it.
	maxJSONLBytes  int64 = 10_000_000_000
	deletedSuffix        = ".deleted"
	uploadedMarker       = "uploaded"
)

var errBatchInUse = errors.New("rawdata file in use")

// Batch is the on-disk manifest. The original local filename never changes:
// multipart checkpoints live next to it. Only the remote name uses UploadAt.
type Batch struct {
	ID           string         `json:"id"`
	Filename     string         `json:"filename"`
	DataDate     string         `json:"data_date,omitempty"`
	ObjectKey    string         `json:"object_key,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	SealedAt     time.Time      `json:"sealed_at,omitzero"`
	Records      int            `json:"records"`
	Bytes        int64          `json:"bytes"`
	Models       map[string]int `json:"models"`
	Status       string         `json:"status"`
	Checksum     string         `json:"checksum"`
	Version      int64          `json:"config_version"`
	NameOnUpload bool           `json:"name_on_upload,omitempty"`
	UploadAt     time.Time      `json:"upload_at,omitzero"`
}

func (b Batch) RemoteName() string {
	if !b.UploadAt.IsZero() {
		_, key := jsonlNames(b.model(), captureDate(b.UploadAt), b.UploadAt, b.ID)
		return key
	}
	if b.ObjectKey != "" {
		// 兼容升级前落盘的带 UUID 旧批次：恢复后上传对象存储时自动去掉 "-<uuid>" 后缀，统一交付无 UUID 路径。
		if b.ID != "" {
			suffix := "-" + b.ID + ".jsonl"
			if strings.HasSuffix(b.ObjectKey, suffix) {
				return strings.TrimSuffix(b.ObjectKey, suffix) + ".jsonl"
			}
		}
		return b.ObjectKey
	}
	return b.Filename
}

// model is the allowlist entry the file belongs to. Legacy files holding
// several models report "".
func (b Batch) model() string {
	if len(b.Models) == 1 {
		for model := range b.Models {
			return model
		}
	}
	return ""
}

// openFile describes a file that is still being written.
type openFile struct {
	id, model, filename, day string
	created                  time.Time
	records                  int
	bytes                    int64
}

type spool struct {
	dir                string
	lock               *os.File
	mu                 sync.Mutex
	items              map[string]Batch // sealed files until the local copy is removed
	refs               map[string]int
	tombstones         map[string]int64
	tombstonesNeedSync bool
	bytes              int64 // sealed files and removals in progress
	openSize           int64
	open               map[string]openFile
	lastUpload         map[string]time.Time // last reserved remote name per model, even after cleanup
	recovered          []*batchWriter       // open files found at startup
	fault              atomic.Bool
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
		open: make(map[string]openFile), lastUpload: make(map[string]time.Time),
	}
	if err := s.loadUploadTimes(); err != nil {
		_ = lock.Close()
		return nil, err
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
		if deletedID, deleted := strings.CutSuffix(name, deletedSuffix); deleted && validBatchID(deletedID) {
			// Cleanup may have been interrupted midway. Reserve capacity until
			// the remaining files are gone because their size is uncertain.
			reserved := maxJSONLBytes
			s.tombstones[deletedID] = reserved
			s.tombstonesNeedSync = true
			s.bytes += reserved
			continue
		}
		id, partial := strings.CutSuffix(name, ".partial")
		if !validBatchID(id) {
			continue
		}
		if partial {
			writer, err := s.recoverJSONL(id)
			if err != nil {
				s.fault.Store(true)
				continue
			}
			if writer != nil {
				s.recovered = append(s.recovered, writer)
			}
			continue
		}
		entry, err := s.load(id)
		if err != nil {
			// Keep evidence out of the upload queue. Disable writes when accounting
			// cannot establish the bytes used by a published file.
			s.fault.Store(true)
			continue
		}
		s.items[id] = entry
		s.bytes += entry.Bytes
		s.observeUpload(entry)
	}
	s.cleanup()
	return s, nil
}

func validBatchID(id string) bool {
	value, err := uuid.Parse(id)
	return err == nil && value.String() == id
}

// load reads a sealed file of this or an earlier version. Every file that is
// not confirmed uploaded is pending, whatever destination it was sealed for.
func (s *spool) load(id string) (Batch, error) {
	path := filepath.Join(s.dir, id)
	file, err := os.Open(filepath.Join(path, "manifest.json"))
	if err != nil {
		return Batch{}, err
	}
	defer func() { _ = file.Close() }()
	var batch Batch
	if err := json.NewDecoder(io.LimitReader(file, 256<<10)).Decode(&batch); err != nil {
		return Batch{}, err
	}
	if batch.SealedAt.IsZero() {
		if info, err := file.Stat(); err == nil {
			batch.SealedAt = info.ModTime()
		}
	}
	hash, err := hex.DecodeString(batch.Checksum)
	validName := batch.Filename == id+".json" || batch.Filename == id+".zip"
	if batch.ID != id || (!validName && !validJSONLBatch(batch, id)) ||
		(validName && batch.NameOnUpload) || (!batch.NameOnUpload && !batch.UploadAt.IsZero()) ||
		batch.Bytes <= 0 || batch.Records <= 0 || err != nil || len(hash) != sha256.Size {
		return Batch{}, errors.New("invalid Rawdata batch manifest")
	}
	info, err := os.Lstat(filepath.Join(path, batch.Filename))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != batch.Bytes {
		return Batch{}, errors.New("invalid Rawdata batch file")
	}
	if marker, err := os.Lstat(filepath.Join(path, uploadedMarker)); err == nil && marker.Mode().IsRegular() {
		// Confirmed uploads only wait for local cleanup.
		batch.Status = "uploaded"
		return batch, nil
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
	batch.Status = "pending"
	return batch, nil
}

// used reports sealed, open and not-yet-removed bytes for the disk limit.
func (s *spool) used() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bytes + s.openSize
}

func sortBatches(list []Batch) {
	slices.SortFunc(list, func(a, b Batch) int {
		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// files lists open files, pending sealed files oldest first, and disk usage.
func (s *spool) files() ([]openFile, []Batch, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	open := make([]openFile, 0, len(s.open))
	for _, file := range s.open {
		open = append(open, file)
	}
	pending := make([]Batch, 0, len(s.items))
	for _, batch := range s.items {
		if batch.Status == "pending" {
			pending = append(pending, batch)
		}
	}
	sortBatches(pending)
	return open, pending, s.bytes + s.openSize
}

// uploadable lists pending sealed files, oldest first.
func (s *spool) uploadable() []string {
	_, pending, _ := s.files()
	ids := make([]string, len(pending))
	for i, batch := range pending {
		ids[i] = batch.ID
	}
	return ids
}

func (s *spool) pending(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.items[id].Status == "pending"
}

func (s *spool) isOpen(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.open[id]
	return ok
}

func (s *spool) takeRecovered() []*batchWriter {
	s.mu.Lock()
	defer s.mu.Unlock()
	recovered := s.recovered
	s.recovered = nil
	slices.SortFunc(recovered, func(a, b *batchWriter) int {
		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return recovered
}

func (s *spool) retain(id string) (Batch, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.items[id]
	if !ok {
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

func (s *spool) tombstoneLocked(id string) error {
	batch, ok := s.items[id]
	if !ok {
		return os.ErrNotExist
	}
	if s.refs[id] > 0 {
		return errBatchInUse
	}
	if err := os.Rename(filepath.Join(s.dir, id), filepath.Join(s.dir, id+deletedSuffix)); err != nil {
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
		return err
	}
	s.tombstonesNeedSync = false
	return nil
}

// cleanup removes the local copies of confirmed uploads. A removal that
// fails keeps its bytes counted and is retried on the next call.
func (s *spool) cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, batch := range s.items {
		if batch.Status == "uploaded" {
			_ = s.tombstoneLocked(id)
		}
	}
	if err := s.syncTombstonesLocked(); err != nil {
		return
	}
	for id, size := range s.tombstones {
		if err := os.RemoveAll(filepath.Join(s.dir, id+deletedSuffix)); err != nil {
			continue
		}
		s.bytes -= size
		delete(s.tombstones, id)
	}
}

// markUploaded records that the store confirmed the complete object, so the
// local copy is removed and never uploaded again, also after a restart.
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
	if err := writeSynced(filepath.Join(dir, uploadedMarker), []byte("cleanup\n")); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := syncFolder(dir); err != nil {
		return err
	}
	batch.Status = "uploaded"
	s.items[id] = batch
	return nil
}

type batchWriter struct {
	Batch
	spool  *spool
	model  string
	dir    string
	file   *os.File
	size   int64
	digest hash.Hash
}

func (s *spool) create(cfg Config, model, day string) (*batchWriter, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	b := &batchWriter{spool: s, model: model, dir: filepath.Join(s.dir, id+".partial"), digest: sha256.New()}
	b.Batch = Batch{ID: id, DataDate: day, CreatedAt: now,
		Models: map[string]int{model: 0}, Status: "pending", Version: cfg.Version}
	b.Filename, b.ObjectKey = jsonlNames(model, day, now, id)
	if err := os.Mkdir(b.dir, 0700); err != nil {
		return nil, err
	}
	var err error
	b.file, err = os.OpenFile(filepath.Join(b.dir, b.Filename), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		b.abort()
		return nil, err
	}
	body, err := json.Marshal(b.Batch)
	if err == nil {
		err = writeSynced(filepath.Join(b.dir, "partial.json"), body)
	}
	if err == nil {
		err = syncFolder(b.dir)
	}
	if err == nil {
		err = syncFolder(s.dir)
	}
	if err != nil {
		b.abort()
		return nil, err
	}
	b.updateOpenUsage()
	return b, nil
}

var newline = []byte{'\n'}

// append writes one record as one line. A failed write may leave an
// incomplete line, which recovery cuts off.
func (b *batchWriter) append(delivery []byte) error {
	for _, part := range [][]byte{delivery, newline} {
		if _, err := b.file.Write(part); err != nil {
			return err
		}
		_, _ = b.digest.Write(part)
	}
	b.size += int64(len(delivery)) + 1
	b.Records++
	b.Models[b.model]++
	b.updateOpenUsage()
	return nil
}

func (b *batchWriter) updateOpenUsage() {
	s := b.spool
	s.mu.Lock()
	defer s.mu.Unlock()
	s.openSize += b.size - s.open[b.ID].bytes
	s.open[b.ID] = openFile{id: b.ID, model: b.model, filename: b.Filename, day: b.DataDate,
		created: b.CreatedAt, records: b.Records, bytes: b.size}
}

func (s *spool) forgetOpenLocked(id string) {
	s.openSize -= s.open[id].bytes
	delete(s.open, id)
}

func (b *batchWriter) prepare() error {
	if b.size <= 0 {
		return errors.New("rawdata JSONL file size out of range")
	}
	if info, err := b.file.Stat(); err != nil || info.Size() != b.size {
		return errors.New("rawdata JSONL size mismatch")
	}
	b.Bytes = b.size
	b.Checksum = hex.EncodeToString(b.digest.Sum(nil))
	if err := b.file.Sync(); err != nil {
		return err
	}
	if err := b.file.Close(); err != nil {
		return err
	}
	b.file = nil
	b.SealedAt = time.Now().UTC()
	// A sealed legacy manifest may already have remote parts. Only newly
	// sealed files (including recovered partials) opt into deferred naming.
	b.NameOnUpload = true
	body, err := json.Marshal(b.Batch)
	if err != nil {
		return err
	}
	return replaceSynced(b.dir, "manifest.json", body)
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

// park makes an open file durable without sealing it, so that writing
// continues after a restart, even on a later day.
func (b *batchWriter) park() {
	if b.file != nil {
		_ = b.file.Sync()
		_ = b.file.Close()
		b.file = nil
	}
}

// preservePartial keeps complete records recoverable after a disk write or
// final sync fails. Writing stops until a restart recovers the spool.
func (b *batchWriter) preservePartial() {
	if b.file != nil {
		_ = b.file.Close()
		b.file = nil
	}
	b.spool.fault.Store(true)
}

func (b *batchWriter) abort() {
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

// replaceSynced durably replaces dir/name, including a copy left behind by
// an interrupted earlier attempt.
func replaceSynced(dir, name string, data []byte) error {
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeSynced(tmp, data); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncFolder(dir)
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
