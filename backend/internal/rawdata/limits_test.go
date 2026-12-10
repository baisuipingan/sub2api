package rawdata

import (
	"bytes"
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

func TestNormalizeConfigCaptureLimits(t *testing.T) {
	cfg, err := NormalizeConfig(Config{})
	if err != nil || cfg.MemoryLimitBytes != 5_000_000_000 || cfg.DiskLimitBytes != 30_000_000_000 || cfg.SealBytes != maxJSONLBytes {
		t.Fatalf("unexpected default limits: %+v %v", cfg, err)
	}
	for _, bad := range []Config{
		{SealBytes: maxJSONLBytes + 1},
		{DiskLimitBytes: 2, SealBytes: 3},
		{MemoryLimitBytes: -1},
	} {
		if _, err := NormalizeConfig(bad); err == nil {
			t.Fatalf("invalid limits accepted: %+v", bad)
		}
	}
}

func TestMemoryLimitDropsCaptureOnly(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat, cfg.MemoryLimitBytes = "jsonl", 1
	manager.Configure(cfg)
	ctx := manager.Begin(context.Background(), 12, 9, "")
	if !Active(ctx) {
		t.Fatal("capture did not start")
	}
	sendAttempt(ctx, "gemini", "gemini-4-carbon", "{}", "{}")
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().Dropped["memory_limit"] == 1 })
	if stats := manager.Stats(); stats.MemoryBytes != 0 || stats.Saved != 0 || stats.OpenRecords != 0 {
		t.Fatalf("memory-limited capture left state behind: %+v", stats)
	}
}

func TestDiskLimitDropsRecordBeforeWriting(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat, cfg.DiskLimitBytes, cfg.SealBytes = "jsonl", 1, 1
	manager.Configure(cfg)
	ctx := manager.Begin(context.Background(), 12, 9, "")
	sendAttempt(ctx, "gemini", "gemini-4-carbon", "{}", "{}")
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().Dropped["disk_limit"] == 1 })
	if stats := manager.Stats(); stats.SpoolBytes != 0 || stats.OpenRecords != 0 || len(manager.Batches()) != 0 {
		t.Fatalf("disk-limited record was written: %+v", stats)
	}
}

func TestConfiguredSealSizeSealsFiles(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat, cfg.SealBytes = "jsonl", 1
	manager.Configure(cfg)
	for range 2 {
		ctx := manager.Begin(context.Background(), 12, 9, "")
		sendAttempt(ctx, "gemini", "gemini-4-carbon", "{}", "{}")
		Finish(ctx)
	}
	waitUntil(t, func() bool { return len(manager.Batches()) == 2 })
	if stats := manager.Stats(); stats.OpenRecords != 0 || stats.Saved != 2 {
		t.Fatalf("records were not sealed at the configured size: %+v", stats)
	}
}

func TestRequestIDComesOnlyFromClient(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	// The gateway's own correlation ID in the context is not client data.
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "gateway-generated")
	ctx = manager.Begin(ctx, 12, 9, "")
	if id := session(ctx).record.RequestID; id != "" {
		t.Fatalf("gateway ID leaked into the record: %q", id)
	}
	Finish(ctx)

	attempt := &Attempt{Protocol: "http", Status: 200, request: payload{bytes: []byte(`{"model":"m"}`)}, response: payload{bytes: []byte(`{"id":"r"}`)}}
	line, err := encodeDelivery(&record{}, attempt)
	if err != nil || bytes.Contains(line, []byte(`"request_id"`)) {
		t.Fatalf("missing client ID must be omitted: %s %v", line, err)
	}
	if !bytes.Contains(line, []byte(`"status_code":200`)) || bytes.Contains(line, []byte(`"stream_events"`)) {
		t.Fatalf("http delivery must keep status_code and omit stream_events: %s", line)
	}
	line, err = encodeDelivery(&record{RequestID: "client-abc"}, attempt)
	if err != nil || !bytes.Contains(line, []byte(`"request_id":"client-abc"`)) {
		t.Fatalf("client ID must be delivered: %s %v", line, err)
	}
}
