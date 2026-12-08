package rawdata

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJSONLByModelAndDay(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat = "jsonl"
	cfg.RecordsPerFile = 1 // The former record threshold must not close JSONL.
	manager.Configure(cfg)
	yesterday := time.Now().Add(-24 * time.Hour)
	for _, tc := range []struct {
		provider, model string
		started         time.Time
	}{
		{"openai", "gpt-6-astra", yesterday},
		{"openai", "gpt-6-astra", time.Now()},
		{"gemini", "gemini-4-carbon", time.Now()},
		{"openai", "gpt-6-astra", time.Now()},
	} {
		ctx := manager.Begin(t.Context(), 12, 9, "gateway-request", tc.model, "")
		c := session(ctx)
		c.mu.Lock()
		c.record.Started = tc.started
		c.mu.Unlock()
		sendAttempt(ctx, tc.provider, tc.model, "{ \"input\": \"中文\" }", "{\n \"id\": \"test\"\n}")
		Finish(ctx)
	}
	waitUntil(t, func() bool {
		s := manager.Stats()
		return s.Saved == 1 && s.OpenRecords == 3
	})
	if !manager.Flush(t.Context()) {
		t.Fatal("failed to seal daily model files")
	}
	if batches := manager.Batches(); len(batches) != 3 {
		t.Fatalf("got %d archives, want 3", len(batches))
	}
	for _, batch := range manager.Batches() {
		if !validJSONLBatch(batch, batch.ID) || !strings.HasPrefix(batch.RemoteName(), batch.DataDate+"/") {
			t.Fatalf("invalid daily archive: %+v", batch)
		}
		file, err := manager.OpenBatch(batch.ID)
		if err != nil {
			t.Fatal(err)
		}
		scanner := bufio.NewScanner(file)
		n := 0
		for scanner.Scan() {
			var row struct {
				RequestID string                               `json:"request_id"`
				Attempts  []struct{ Request, Response string } `json:"attempts"`
			}
			err := json.Unmarshal(scanner.Bytes(), &row)
			if err != nil || row.RequestID != "gateway-request" || len(row.Attempts) != 1 || row.Attempts[0].Response != "{\n \"id\": \"test\"\n}" {
				t.Fatalf("invalid JSONL row: %v", err)
			}
			n++
		}
		_ = file.Close()
		if scanner.Err() != nil || n != batch.Records {
			t.Fatalf("wrong JSONL record count: %d, %v", n, scanner.Err())
		}
	}
}

func TestJSONLRecoverCompleteLines(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := openSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.ArchiveFormat = "jsonl"
	cfg.Destination = "s3"
	writer, err := s.create(cfg, "openai:gpt-6-astra")
	if err != nil {
		t.Fatal(err)
	}
	content := "{\"request_id\":\"first\"}\n{\"request_id\":\"second\"}\n"
	if _, err := writer.file.WriteString(content + "{\"unfinished"); err != nil {
		t.Fatal(err)
	}
	if err := writer.file.Close(); err != nil {
		t.Fatal(err)
	}
	_ = s.lock.Close()
	recovered, err := openSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recovered.lock.Close() }()
	if batches := recovered.list(); len(batches) != 1 || batches[0].Records != 2 || batches[0].Bytes != int64(len(content)) || batches[0].Status != "pending" {
		t.Fatalf("unexpected recovered batches: %+v", batches)
	}
	file, err := recovered.open(writer.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	got, err := os.ReadFile(file.Name())
	if err != nil || string(got) != content {
		t.Fatal("recovered content changed")
	}
}

func TestJSONLUploadUsesStableDailyPath(t *testing.T) {
	path := make(chan string, 1)
	manager := testManager(t, t.TempDir(), func(_ context.Context, _, filename, localPath, _ string) error {
		if filepath.Base(filename) != filepath.Base(localPath) {
			return errors.New("name mismatch")
		}
		path <- filename
		return nil
	})
	cfg := testConfig()
	cfg.ArchiveFormat, cfg.Destination = "jsonl", "s3"
	manager.Configure(cfg)
	ctx := manager.Begin(t.Context(), 12, 9, "", "", "")
	sendAttempt(ctx, "gemini", "gemini-4-carbon", "{}", "{}")
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 1 })
	if !manager.Flush(t.Context()) {
		t.Fatal("seal failed")
	}
	waitUntil(t, func() bool { return manager.Stats().Uploaded == 1 && manager.Stats().SpoolBytes == 0 })
	got := <-path
	if !strings.HasPrefix(got, captureDate(time.Now())+"/gemini-4-carbon/gemini-4-carbon-") || !strings.HasSuffix(got, ".jsonl") {
		t.Fatalf("unexpected S3 object key: %s", got)
	}
}

func TestJSONLRollBeforeTenGB(t *testing.T) {
	// Verify the exact decimal limit, including the final newline.
	if maxJSONLBytes != 10_000_000_000 {
		t.Fatal("JSONL size limit must use decimal GB")
	}
	writer := &batchWriter{size: maxJSONLBytes - 100}
	if !writer.fits(100, maxJSONLBytes) || writer.fits(101, maxJSONLBytes) {
		t.Fatal("file must roll before exceeding the limit")
	}
}
