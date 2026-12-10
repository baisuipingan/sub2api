package rawdata

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func captureOne(manager *Manager) {
	call := manager.Begin(context.Background(), 12, 9, "test-request")
	sendAttempt(call, "openai", "gpt-6-astra", "{}", "{}")
	Finish(call)
}

func TestManualUploadBypassesPauseAndReportsProgress(t *testing.T) {
	started := make(chan string, 1)
	release := make(chan struct{})
	manager := testManager(t, t.TempDir(), func(ctx context.Context, destination, _, _, _ string) error {
		ReportUploadProgress(ctx, 0, 0)
		ReportUploadProgress(ctx, 0, 7)
		started <- destination
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	cfg.Destination = "bucket"
	cfg.PauseUpload = true
	manager.Configure(cfg)
	captureOne(manager)
	waitUntil(t, func() bool { return len(manager.Batches()) == 1 })
	batch := manager.Batches()[0]
	select {
	case <-started:
		t.Fatal("paused automatic upload started")
	case <-time.After(1500 * time.Millisecond):
	}

	if err := manager.RequestUpload(batch.ID); err != nil {
		t.Fatal(err)
	}
	if destination := <-started; destination != "bucket" {
		t.Fatalf("manual upload went to %q", destination)
	}
	waitUntil(t, func() bool {
		p := manager.Stats().Upload
		return p != nil && p.BatchID == batch.ID && p.Manual && p.SentBytes == 7 && p.TotalBytes == batch.Bytes
	})
	// Applying a paused configuration again does not cancel a manual upload.
	cfg.Version++
	manager.Configure(cfg)
	close(release)
	// The uploaded local copy may already have been cleaned up.
	waitUntil(t, func() bool { s := manager.Stats(); return s.Uploaded == 1 && s.Upload == nil })
	if err := manager.RequestUpload(batch.ID); !errors.Is(err, ErrBatchUploaded) && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second request: %v", err)
	}
}

func TestManualUploadSendsLocalBatchToCurrentDestination(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	calls := make(chan string, 2)
	manager := testManager(t, t.TempDir(), func(_ context.Context, destination, _, _, _ string) error {
		calls <- destination
		if fail.Load() {
			return errors.New("boom")
		}
		return nil
	})
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)
	captureOne(manager)
	waitUntil(t, func() bool { return len(manager.Batches()) == 1 })
	batch := manager.Batches()[0]
	if batch.Status != "local" {
		t.Fatalf("batch status %q, want local", batch.Status)
	}
	if err := manager.RequestUpload(batch.ID); !errors.Is(err, ErrUploadUnavailable) {
		t.Fatalf("upload without destination: %v", err)
	}

	cfg.Version++
	cfg.Destination = "bucket"
	cfg.PauseUpload = true
	manager.Configure(cfg)
	if err := manager.RequestUpload(batch.ID); err != nil {
		t.Fatal(err)
	}
	if destination := <-calls; destination != "bucket" {
		t.Fatalf("local batch went to %q", destination)
	}
	waitUntil(t, func() bool {
		s := manager.Stats()
		return s.UploadErrors[batch.ID] == "upload_failed" && s.LastUploadError != "" && s.Upload == nil
	})

	fail.Store(false)
	if err := manager.RequestUpload(batch.ID); err != nil {
		t.Fatal(err)
	}
	<-calls
	waitUntil(t, func() bool { s := manager.Stats(); return s.Uploaded == 1 && len(s.UploadErrors) == 0 })
}

func TestLostOpenBatchCountsEveryRecord(t *testing.T) {
	dir := t.TempDir()
	manager := testManager(t, dir, nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 10
	manager.Configure(cfg)
	for range 3 {
		captureOne(manager)
	}
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 3 })
	partials, err := filepath.Glob(filepath.Join(dir, "spool", "*.partial"))
	if err != nil || len(partials) != 1 {
		t.Fatalf("open batch directories: %v %v", partials, err)
	}
	// Sealing fails once the open batch directory is gone.
	if err := os.RemoveAll(partials[0]); err != nil {
		t.Fatal(err)
	}
	if manager.Flush(context.Background()) {
		t.Fatal("flush sealed a batch whose directory was removed")
	}
	if got := manager.Stats().Dropped["spool_write"]; got != 3 {
		t.Fatalf("dropped %d records, want 3", got)
	}
}
