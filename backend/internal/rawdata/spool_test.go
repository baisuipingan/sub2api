package rawdata

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSpoolTestBatch(t *testing.T, s *spool, destination string) Batch {
	t.Helper()
	b, err := s.create(Config{Version: 1, RetentionHours: 24, Destination: destination})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			b.abort()
		}
	}()
	n, err := b.file.WriteString("{}")
	if err != nil {
		t.Fatal(err)
	}
	b.size += int64(n)
	b.Records = 1
	if err := b.prepare(); err != nil {
		t.Fatal(err)
	}
	if err := b.publish(); err != nil {
		t.Fatal(err)
	}
	return b.Batch
}

func TestSpoolDeletionIsRecoveredWithoutReopeningBatch(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := openSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.lock.Close() })
	batch := writeSpoolTestBatch(t, s, "")
	if err := s.remove(batch.ID); err != nil {
		t.Fatal(err)
	}
	if s.exists(batch.ID) || len(s.list()) != 0 {
		t.Fatal("deleted batch was still listed")
	}
	if _, err := os.Stat(filepath.Join(dir, batch.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published directory survived tombstoning: %v", err)
	}
	tombstone := filepath.Join(dir, batch.ID+deletedSuffix)
	if err := os.Remove(filepath.Join(tombstone, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if err := s.lock.Close(); err != nil {
		t.Fatal(err)
	}

	resumed, err := openSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resumed.lock.Close() }()
	if resumed.fault.Load() || len(resumed.list()) != 0 {
		t.Fatal("partly reaped tombstone changed availability or became visible")
	}
	if _, err := os.Stat(tombstone); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("startup did not reap tombstone: %v", err)
	}
	if bytes, _, _, _ := resumed.stats(); bytes != 0 {
		t.Fatalf("reaped tombstone still consumes the spool budget: %d", bytes)
	}
}

func TestSpoolExpirationHidesRetainedBatchUntilCleanup(t *testing.T) {
	s, err := openSpool(filepath.Join(t.TempDir(), "spool"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.lock.Close() }()
	batch := writeSpoolTestBatch(t, s, "")
	if _, _, err := s.retain(batch.ID); err != nil {
		t.Fatal(err)
	}
	batch.ExpiresAt = time.Now().Add(-time.Minute)
	s.items[batch.ID] = batch
	if len(s.list()) != 0 {
		t.Fatal("expired batch remained in administrator listing")
	}
	if _, err := s.open(batch.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired batch could be downloaded: %v", err)
	}
	bytes, _, pending, uploaded := s.stats()
	if bytes != batch.Bytes || pending != 0 || uploaded != 0 {
		t.Fatalf("physical usage or visible counts incorrect: %d %d %d", bytes, pending, uploaded)
	}
	s.expire(time.Now())
	if !s.exists(batch.ID) {
		t.Fatal("removed batch while an upload held a reference")
	}
	s.unretain(batch.ID)
	s.expire(time.Now())
	if s.exists(batch.ID) || len(s.tombstones) != 0 {
		t.Fatal("expired batch was not deleted when its reference was released")
	}
}

func TestSpoolRetainsExpiredBatchForCleanupRetryOnRenameFailure(t *testing.T) {
	s, err := openSpool(filepath.Join(t.TempDir(), "spool"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.lock.Close() }()
	batch := writeSpoolTestBatch(t, s, "")
	batch.ExpiresAt = time.Now().Add(-time.Minute)
	s.items[batch.ID] = batch
	blocking := filepath.Join(s.dir, batch.ID+deletedSuffix)
	if err := os.Mkdir(blocking, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocking, "marker"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	s.expire(time.Now())
	if !s.exists(batch.ID) || len(s.list()) != 0 || s.cleanupFailures.Load() != 1 {
		t.Fatal("failed cleanup lost accounting, restored visibility, or went uncounted")
	}
	if err := os.RemoveAll(blocking); err != nil {
		t.Fatal(err)
	}
	s.expire(time.Now())
	if s.exists(batch.ID) || len(s.tombstones) != 0 {
		t.Fatal("expired batch did not recover on the next cleanup tick")
	}
}

func TestSpoolKeepsPendingUploadsBeyondLocalRetention(t *testing.T) {
	s, err := openSpool(filepath.Join(t.TempDir(), "spool"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.lock.Close() }()
	batch := writeSpoolTestBatch(t, s, "s3")
	s.expire(batch.ExpiresAt.Add(time.Hour))
	if items := s.list(); len(items) != 1 || !items[0].ExpiresAt.IsZero() {
		t.Fatalf("pending upload lost or displayed a local expiry: %+v", items)
	}
	if ids := s.uploadable("s3"); len(ids) != 1 || ids[0] != batch.ID {
		t.Fatalf("pending batch unavailable for upload: %v", ids)
	}
}

func TestSpoolRecoversCleanupAfterConfirmedUpload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := openSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.lock.Close() })
	legacy := writeSpoolTestBatch(t, s, "s3")
	if err := writeSynced(filepath.Join(dir, legacy.ID, uploadedMarker), nil); err != nil {
		t.Fatal(err)
	}
	batch := writeSpoolTestBatch(t, s, "s3")
	if _, _, err := s.retain(batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.markUploaded(batch.ID); err != nil {
		t.Fatal(err)
	}
	s.expire(time.Now())
	if !s.exists(batch.ID) {
		t.Fatal("removed an archive still held by the upload worker")
	}
	if err := s.lock.Close(); err != nil {
		t.Fatal(err)
	}

	resumed, err := openSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resumed.lock.Close() }()
	if items := resumed.list(); len(items) != 1 || items[0].ID != legacy.ID || items[0].Status != "uploaded" {
		t.Fatalf("unexpected archives after restart: %+v", items)
	}
	if _, err := os.Stat(filepath.Join(dir, batch.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed upload did not free disk on restart: %v", err)
	}
}
