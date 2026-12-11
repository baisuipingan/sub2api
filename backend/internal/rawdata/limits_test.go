package rawdata

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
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
	ctx := manager.Begin(context.Background(), 12, 9)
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
	ctx := manager.Begin(context.Background(), 12, 9)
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
		ctx := manager.Begin(context.Background(), 12, 9)
		sendAttempt(ctx, "gemini", "gemini-4-carbon", "{}", "{}")
		Finish(ctx)
	}
	waitUntil(t, func() bool { return len(manager.Batches()) == 2 })
	if stats := manager.Stats(); stats.OpenRecords != 0 || stats.Saved != 2 {
		t.Fatalf("records were not sealed at the configured size: %+v", stats)
	}
}

func TestJSONLDeliveryMemoryLimitCountsEncodedLine(t *testing.T) {
	request := `{"model":"gpt-6-astra"}`
	delta := strings.Repeat("<&>", 4_000)
	body := "data: " + strings.Join([]string{
		`{"type":"response.output_text.delta","delta":"` + delta + `"}`,
		`{"type":"response.completed","response":{"model":"gpt-6-astra","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`,
		`[DONE]`,
	}, "\r\n\r\ndata: ") + "\r\n\r\n"

	probe := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat = "jsonl"
	cfg.MemoryLimitBytes = 50 << 20
	probe.Configure(cfg)
	ctx := probe.Begin(context.Background(), 12, 9)
	attempt := Start(ctx, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
	attempt.Request([]byte(request))
	attempt.RequestEnd()
	attempt.Response([]byte(body))
	attempt.End(200, "closed")
	line, err := encodeDelivery(&session(ctx).record, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if estimate := estimateDeliveryBytes(attempt); estimate < int64(len(line)) {
		t.Fatalf("delivery estimate %d is below encoded line size %d", estimate, len(line))
	}
	reserved := probe.Stats().MemoryBytes
	if reserved == 0 {
		t.Fatal("expected capture to reserve stream bytes")
	}
	Finish(ctx)
	waitUntil(t, func() bool { return probe.Stats().MemoryBytes == 0 })

	// Capture fits, but its pre-encode reservation beside the raw payloads must
	// trip the memory budget before assembly starts.
	manager := testManager(t, t.TempDir(), nil)
	cfg.MemoryLimitBytes = reserved + 2048
	manager.Configure(cfg)
	ctx = manager.Begin(context.Background(), 12, 9)
	attempt = Start(ctx, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
	attempt.Request([]byte(request))
	attempt.RequestEnd()
	attempt.Response([]byte(body))
	attempt.End(200, "closed")
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().Dropped["memory_limit"] == 1 })
	if stats := manager.Stats(); stats.Saved != 0 || stats.OpenRecords != 0 || stats.MemoryBytes != 0 || len(manager.Batches()) != 0 {
		t.Fatalf("encoded delivery bypassed memory limit: %+v batches=%d", stats, len(manager.Batches()))
	}
}

func TestConcurrentMemoryReservationsRespectLimit(t *testing.T) {
	manager := &Manager{}
	const (
		workers = 64
		limit   = int64(10)
	)
	start := make(chan struct{})
	results := make(chan bool, workers)
	var group sync.WaitGroup
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results <- manager.reserveMemory(1, limit)
		}()
	}
	close(start)
	group.Wait()
	close(results)
	var reserved int64
	for ok := range results {
		if ok {
			reserved++
		}
	}
	if reserved != limit || manager.memory.Load() != limit {
		t.Fatalf("reserved %d bytes, memory reports %d, want %d", reserved, manager.memory.Load(), limit)
	}
	manager.releaseMemory(reserved)
	if got := manager.memory.Load(); got != 0 {
		t.Fatalf("memory after releasing reservations: %d", got)
	}
}

func TestHTTPDeliveryIncludesStatusAndOmitsStreamEvents(t *testing.T) {
	attempt := &Attempt{Protocol: "http", Status: 200, request: payload{bytes: []byte(`{"model":"m"}`)}, response: payload{bytes: []byte(`{"id":"r"}`)}}
	line, err := encodeDelivery(&record{}, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(line, []byte(`"status_code":200`)) || bytes.Contains(line, []byte(`"stream_events"`)) {
		t.Fatalf("http delivery must keep status_code and omit stream_events: %s", line)
	}
}
