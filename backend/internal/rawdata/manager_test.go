package rawdata

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testManager(t *testing.T, dir string, upload Uploader) *Manager {
	t.Helper()
	manager := New(filepath.Join(dir, "spool"), upload)
	t.Cleanup(manager.Close)
	if !manager.Ready() {
		t.Fatal("collector spool is unavailable")
	}
	return manager
}

func testConfig() Config {
	return Config{Version: 1, Enabled: true, GroupIDs: []int64{12, 15},
		UserScope: "selected", UserIDs: []int64{9}, ModelAllowlist: []string{"openai:gpt-6-astra", "gemini-4-carbon"},
		RecordsPerFile: 2, ArchiveFormat: "json"}
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

func sendAttempt(ctx context.Context, provider, model, request, response string) {
	attempt := Start(ctx, provider, model, "http", "upstream_http_entity")
	attempt.Request([]byte(request))
	attempt.RequestEnd()
	attempt.Response([]byte(response))
	attempt.End(200, "eof")
}

func TestCaptureScopeBatchAndPreservesOriginalBody(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	manager.Configure(cfg)
	base := context.Background()
	if ctx := manager.Begin(base, 12, 10, "", "", ""); ctx != base {
		t.Fatal("unlisted user was admitted")
	}
	if ctx := manager.Begin(base, 17, 9, "", "", ""); ctx != base {
		t.Fatal("unlisted group was admitted")
	}
	ctx := manager.Begin(base, 15, 9, "", "test-alias", "")
	sendAttempt(ctx, "claude", "unlisted", "{\"will\":\"not be included\"}", "{}")
	request := "{ \"model\": \"gpt-6-astra\", \"input\": \"中文<&>\", \"decimal\": 1.2300 }\r\n"
	response := "{\n\"usage\": { \"input_tokens\": 3 }, \"signature\": \"vendor-opaque-signature\"\n}"
	sendAttempt(ctx, "openai", "gpt-6-astra", request, response)
	Finish(ctx)

	ctx = manager.Begin(base, 12, 9, "", "", "")
	sendAttempt(ctx, "gemini", "gemini-4-carbon", "{}", "{}")
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 2 })
	if manager.Stats().Saved != 0 || !manager.Flush(t.Context()) {
		t.Fatal("two different models should wait in separate batches until flushed")
	}
	batches := manager.Batches()
	if len(batches) != 2 || batches[0].Records != 1 || batches[1].Records != 1 {
		t.Fatalf("unexpected batches %+v", batches)
	}
	batch := batches[0]
	if batch.Models["gemini-4-carbon"] == 1 {
		batch = batches[1]
	}
	if batch.Models["openai:gpt-6-astra"] != 1 || len(batch.Models) != 1 {
		t.Fatalf("unexpected model counts: %v", batch.Models)
	}
	file, err := manager.OpenBatch(batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); batch.Checksum != got || batch.Bytes != int64(len(data)) {
		t.Fatal("manifest does not match data")
	}
	var output []struct {
		Requested string `json:"requested_model"`
		Omitted   int    `json:"omitted_attempts"`
		Attempts  []struct {
			Ordinal  int
			Request  string
			Response string
		}
	}
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}
	first := output[0]
	if first.Requested != "test-alias" || first.Omitted != 1 || len(first.Attempts) != 1 ||
		first.Attempts[0].Ordinal != 2 || first.Attempts[0].Request != request || first.Attempts[0].Response != response {
		t.Fatalf("upstream text was rewritten or correlated incorrectly %+v", first)
	}
}

func TestBatchRoutingKeepsSuccessfulModelAttemptsSeparate(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	call := manager.Begin(t.Context(), 12, 9, "gw-multi-model", "one-alias", "")
	sendAttempt(call, "openai", "gpt-6-astra", "{}", `{"only":"gpt"}`)
	sendAttempt(call, "gemini", "gemini-4-carbon", "{}", `{"only":"gemini"}`)
	Finish(call)
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 2 })
	call = manager.Begin(t.Context(), 12, 9, "gw-single-model", "another-alias", "")
	sendAttempt(call, "openai", "gpt-6-astra", "{}", "{}")
	Finish(call)
	waitUntil(t, func() bool { return manager.Stats().Saved == 2 })
	stats := manager.Stats()
	if stats.OpenRecords != 1 || stats.OpenRecordsByModel["gemini-4-carbon"] != 1 {
		t.Fatalf("sealing GPT affected Gemini progress: %+v", stats.OpenRecordsByModel)
	}
	if !manager.Flush(t.Context()) {
		t.Fatal("expected an unfinished Gemini batch")
	}
	for _, b := range manager.Batches() {
		file, err := manager.OpenBatch(b.ID)
		if err != nil {
			t.Fatal(err)
		}
		var records []struct {
			RequestID string `json:"request_id"`
			Omitted   int    `json:"omitted_attempts"`
			Attempts  []struct {
				Model string `json:"upstream_model"`
			} `json:"attempts"`
		}
		err = json.NewDecoder(file).Decode(&records)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != b.Records || records[0].RequestID != "gw-multi-model" || records[0].Omitted != 1 || len(b.Models) != 1 {
			t.Fatalf("unexpected partition in %s", b.Filename)
		}
		model := "gemini-4-carbon"
		if b.Models["openai:gpt-6-astra"] == 2 {
			model = "gpt-6-astra"
		}
		for _, record := range records {
			if len(record.Attempts) != 1 || record.Attempts[0].Model != model {
				t.Fatalf("batch for %s contains other model attempts: %v", model, record)
			}
		}
	}
}

func TestCaptureAcceptsPayloadAboveFormerEightMiBLimit(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)

	payload := strings.Repeat("a", 9<<20)
	request := []byte(`{"input":"` + payload + `"}`)
	ctx := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
	attempt := Start(ctx, "openai", "gpt-6-astra", "http", "upstream_http_entity")
	attempt.Request(request)
	attempt.RequestEnd()
	attempt.Response([]byte(`{"ok":true}`))
	attempt.End(200, "eof")
	Finish(ctx)

	waitUntil(t, func() bool { return manager.Stats().Saved == 1 })
	batch := manager.Batches()[0]
	if batch.Bytes <= 8<<20 || batch.Bytes > maxBatchBytes {
		t.Fatalf("unexpected file size for 9 MiB capture: %d", batch.Bytes)
	}
}

func TestCaptureEnforcesConfiguredPayloadCeiling(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	manager.Configure(cfg)
	ctx := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
	attempt := Start(ctx, "openai", "gpt-6-astra", "http", "upstream_http_entity")
	c := attempt.capture
	c.mu.Lock()
	c.record.size = maxCall
	c.mu.Unlock()
	attempt.Request([]byte("x"))
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().Dropped["payload_limit"] == 1 })
	if manager.Stats().Saved != 0 {
		t.Fatal("an over-limit capture was saved")
	}
}

func TestCaptureRejectsIncompleteStreamsAndPreservesCompleteBodies(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 2
	manager.Configure(cfg)
	// 1. 未完整结束的 SSE 仍按 incomplete 丢弃
	// 2. 完整的 SSE 请求（即便正文包含 sk-、图片 Base64 等内容）全部完整保留，脱敏交由下游服务处理
	for _, response := range []string{
		"data: {\"type\":\"response.completed\"}\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"sk-long-abcdefghij12345678\"}\n\n" +
			"data: {\"type\":\"response.completed\"}\n\n",
		"data: {\"type\":\"response.completed\",\"image\":\"data:image/png;base64,iVBORw0KGgo=\"}\n\n",
	} {
		ctx := manager.Begin(context.Background(), 12, 9, "", "", "")
		attempt := Start(ctx, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
		attempt.Request([]byte(`{"input":"check task-management-service and Bearer token"}`))
		attempt.RequestEnd()
		attempt.Response([]byte(response[:3]))
		attempt.Response([]byte(response[3:]))
		attempt.End(200, "closed")
		Finish(ctx)
	}
	waitUntil(t, func() bool {
		return manager.Stats().Dropped["incomplete"] == 1 && manager.Stats().Saved == 2 && len(manager.Batches()) == 1
	})
}

func TestCaptureDropsUpstreamErrorsAndKeepsFailoverSuccess(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)

	// 1. 纯 429 报错 -> 按 upstream_error 丢弃
	ctx1 := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
	a1 := Start(ctx1, "openai", "gpt-6-astra", "http_entity", "upstream_http_entity")
	a1.Request([]byte(`{"model":"gpt-6-astra"}`))
	a1.RequestEnd()
	a1.Response([]byte(`{"error":{"message":"rate limit"}}`))
	a1.End(429, "eof")
	Finish(ctx1)

	// 2. 传输层失败（Response 为空）-> 按 upstream_error 丢弃
	ctx2 := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
	a2 := Start(ctx2, "openai", "gpt-6-astra", "http_entity", "upstream_http_entity")
	a2.Request([]byte(`{"model":"gpt-6-astra"}`))
	a2.RequestEnd()
	a2.Fail("transport_error")
	Finish(ctx2)

	// 3. SSE 返回 response.failed -> 按 upstream_error 丢弃
	ctx3 := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
	a3 := Start(ctx3, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
	a3.Request([]byte(`{"model":"gpt-6-astra","stream":true}`))
	a3.RequestEnd()
	a3.Response([]byte("data: {\"type\":\"response.failed\",\"error\":{\"message\":\"upstream boom\"}}\n\n"))
	a3.End(200, "closed")
	Finish(ctx3)

	// 4. 故障切换（第 1 次 502，第 2 次 200 成功）-> 仅保存成功的第 2 次
	ctx4 := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
	failAttempt := Start(ctx4, "openai", "gpt-6-astra", "http_entity", "upstream_http_entity")
	failAttempt.Request([]byte(`{"model":"gpt-6-astra"}`))
	failAttempt.RequestEnd()
	failAttempt.Response([]byte(`{"error":"bad gateway"}`))
	failAttempt.End(502, "eof")
	okAttempt := Start(ctx4, "openai", "gpt-6-astra", "http_entity", "upstream_http_entity")
	okAttempt.Request([]byte(`{"model":"gpt-6-astra","ok":true}`))
	okAttempt.RequestEnd()
	okAttempt.Response([]byte(`{"id":"resp_ok"}`))
	okAttempt.End(200, "eof")
	Finish(ctx4)

	waitUntil(t, func() bool {
		return manager.Stats().Dropped["upstream_error"] == 3 && manager.Stats().Saved == 1 && len(manager.Batches()) == 1
	})

	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var output []struct {
		Omitted  int `json:"omitted_attempts"`
		Attempts []struct {
			Status   int    `json:"status_code"`
			Response string `json:"Response"`
		} `json:"attempts"`
	}
	if err := json.NewDecoder(file).Decode(&output); err != nil {
		t.Fatal(err)
	}
	if len(output) != 1 || output[0].Omitted != 1 || len(output[0].Attempts) != 1 || output[0].Attempts[0].Status != 200 {
		t.Fatalf("expected only successful failover attempt to be saved, got %+v", output)
	}
}

func TestCaptureConfigChangeInvalidatesOldSamples(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	manager.Configure(cfg)
	base := context.Background()
	ctx := manager.Begin(base, 12, 9, "", "", "")
	sendAttempt(ctx, "openai", "gpt-6-astra", "{}", "{}")
	cfg.Version++
	cfg.UserIDs = []int64{10}
	manager.Configure(cfg)
	Finish(ctx)
	manager.Configure(testConfig())
	if manager.Begin(base, 12, 9, "", "", "") != base || manager.Stats().Dropped["config_changed"] != 1 {
		t.Fatal("an old scope remained active")
	}
	manager.Suspend()
	if manager.Begin(base, 12, 10, "", "", "") != base {
		t.Fatal("a suspended scope admitted traffic")
	}
	manager.Configure(cfg)
	resumed := manager.Begin(base, 12, 10, "", "", "")
	if resumed == base {
		t.Fatal("successful same-version reload did not resume capture")
	}
	Finish(resumed)
}

func TestChangingLocalQuotaPreservesExistingBatches(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)
	captureCall := func() {
		ctx := manager.Begin(t.Context(), 12, 9, "", "", "")
		sendAttempt(ctx, "openai", "gpt-6-astra", "{}", "{}")
		Finish(ctx)
	}
	captureCall()
	waitUntil(t, func() bool { return manager.Stats().Saved == 1 })
	batch := manager.Batches()[0]

	// Simulate existing disk usage without writing GiBs of test data.
	manager.spool.mu.Lock()
	manager.spool.bytes = 2 << 30
	manager.spool.mu.Unlock()
	cfg.Version++
	cfg.LocalQuotaGiB = 1
	manager.Configure(cfg)
	captureCall()
	waitUntil(t, func() bool { return manager.Stats().MemoryBytes > 0 })
	file, err := manager.OpenBatch(batch.ID)
	if err != nil {
		t.Fatalf("lowering the quota removed an existing batch: %v", err)
	}
	_ = file.Close()

	cfg.Version++
	cfg.LocalQuotaGiB = 3
	manager.Configure(cfg)
	waitUntil(t, func() bool { return manager.Stats().Dropped["config_changed"] == 1 })
	if !manager.Ready() {
		t.Fatalf("raising the staging quota failed cleanly: %+v", manager.Stats())
	}
}

func TestSealedBatchRecoveryAndDestinationBinding(t *testing.T) {
	dir := t.TempDir()
	manager := testManager(t, dir, nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	cfg.Destination = "original"
	manager.Configure(cfg)
	call := manager.Begin(context.Background(), 12, 9, "", "", "")
	sendAttempt(call, "openai", "gpt-6-astra", "{}", "{}")
	Finish(call)
	waitUntil(t, func() bool { return manager.Stats().Saved == 1 })
	batch := manager.Batches()[0]
	manager.Close()
	partial := filepath.Join(dir, "spool", batch.ID+".partial")
	if err := os.Mkdir(partial, 0700); err != nil {
		t.Fatal(err)
	}
	calls := make(chan string, 3)
	resumed := testManager(t, dir, func(_ context.Context, destination, filename, path, checksum string) error {
		if filename != batch.Filename || checksum != batch.Checksum || filepath.Base(path) != filename {
			return errors.New("batch identity changed")
		}
		calls <- destination
		return nil
	})
	cfg.Version++
	cfg.Destination = "replacement"
	resumed.Configure(cfg)
	select {
	case got := <-calls:
		t.Fatalf("old batch uploaded under replacement identity %s", got)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(partial); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial batch was not cleaned: %v", err)
	}
	cfg.Version++
	cfg.Destination = "original"
	resumed.Configure(cfg)
	waitUntil(t, func() bool { return resumed.Stats().Uploaded == 1 })
	if got := <-calls; got != "original" {
		t.Fatalf("upload used %s", got)
	}
	waitUntil(t, func() bool { return resumed.Stats().SpoolBytes == 0 })
	if _, err := os.Stat(filepath.Join(dir, "spool", batch.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("successful upload left a local archive: %v", err)
	}
}

func TestS3StagingPressureUploadsPartialBatch(t *testing.T) {
	manager := testManager(t, t.TempDir(), func(context.Context, string, string, string, string) error {
		return nil
	})
	cfg := testConfig()
	cfg.Destination = "s3"
	cfg.RecordsPerFile = 100
	cfg.LocalQuotaGiB = 1
	manager.Configure(cfg)
	collect := func() {
		ctx := manager.Begin(t.Context(), 12, 9, "", "", "")
		sendAttempt(ctx, "openai", "gpt-6-astra", "{}", "{}")
		Finish(ctx)
	}
	collect()
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 1 })
	// Leave room for one capture, but not its next one. After the current
	// batch uploads, the queued record should fit without being dropped.
	manager.spool.mu.Lock()
	occupied := (int64(1) << 30) - manager.spool.openSize - manager.spool.openSize/2
	manager.spool.bytes = occupied
	manager.spool.mu.Unlock()
	collect()
	waitUntil(t, func() bool {
		s := manager.Stats()
		return s.Uploaded == 1 && s.Saved == 1 && s.Dropped["spool_full"] == 0
	})
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 1 })
}

func TestCollectorDoesNotAllocateWhenDisabledOrOutOfScope(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	ctx := context.Background()
	check := func() {
		if value := manager.Begin(ctx, 99, 99, "", "", "test-credential"); value != ctx {
			t.Fatal("unexpectedly entered the collection path")
		}
	}
	if got := testing.AllocsPerRun(1000, check); got != 0 {
		t.Fatalf("disabled: %.1f allocations per operation", got)
	}
	manager.Configure(testConfig())
	if got := testing.AllocsPerRun(1000, check); got != 0 {
		t.Fatalf("out of scope: %.1f allocations per operation", got)
	}
}

func TestSpoolRefusesSecondWriterAndDoesNotRecoverCorruptFile(t *testing.T) {
	dir := t.TempDir()
	manager := testManager(t, dir, nil)
	competing := New(filepath.Join(dir, "spool"), nil)
	defer competing.Close()
	if competing.Ready() {
		t.Fatal("one spool was opened by two writers")
	}
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)
	call := manager.Begin(context.Background(), 12, 9, "", "", "")
	sendAttempt(call, "openai", "gpt-6-astra", "{}", "{}")
	Finish(call)
	waitUntil(t, func() bool { return manager.Stats().Saved == 1 })
	batch := manager.Batches()[0]
	manager.Close()
	path := filepath.Join(dir, "spool", batch.ID, batch.Filename)
	file, err := os.OpenFile(path, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteAt([]byte("!"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	corrupt := New(filepath.Join(dir, "spool"), nil)
	t.Cleanup(corrupt.Close)
	if corrupt.Ready() || len(corrupt.Batches()) != 0 {
		t.Fatal("corrupt data was restarted as a valid batch")
	}
}

func TestS3FailureKeepsBatchAndLeavesOtherCapturesAvailable(t *testing.T) {
	upload := make(chan struct{}, 1)
	manager := testManager(t, t.TempDir(), func(_ context.Context, _, _, _, _ string) error {
		select {
		case upload <- struct{}{}:
		default:
		}
		return errors.New("network down")
	})
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	cfg.Destination = "s3"
	manager.Configure(cfg)
	collect := func() {
		call := manager.Begin(context.Background(), 12, 9, "", "", "")
		sendAttempt(call, "openai", "gpt-6-astra", "{}", "{}")
		Finish(call)
	}
	collect()
	select {
	case <-upload:
	case <-time.After(3 * time.Second):
		t.Fatal("batch did not reach uploader")
	}
	collect()
	waitUntil(t, func() bool { return manager.Stats().Pending == 2 })
	if stats := manager.Stats(); stats.Saved != 2 || stats.Uploaded != 0 || stats.LastUploadError == "" || stats.MemoryBytes != 0 {
		t.Fatalf("unexpected status while storage is unavailable: %+v", stats)
	}
}

func BenchmarkCaptureAdmission(b *testing.B) {
	manager := New(filepath.Join(b.TempDir(), "spool"), nil)
	defer manager.Close()
	ctx := context.Background()
	b.Run("disabled", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.Begin(ctx, 12, 9, "", "", "")
		}
	})
	manager.Configure(testConfig())
	b.Run("group_miss", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.Begin(ctx, 13, 9, "", "", "")
		}
	})
	b.Run("user_miss", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.Begin(ctx, 12, 10, "", "", "")
		}
	})
}

func TestUnlistedModelsDoNotOccupyActiveCaptureSlots(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	for range 2 * maxActive {
		call := manager.Begin(context.Background(), 12, 9, "", "", "")
		if Start(call, "openai", "unlisted", "http", "upstream") != nil {
			t.Fatal("unlisted model entered capture")
		}
		defer Finish(call)
	}
	if got := manager.Stats().Active; got != 0 {
		t.Fatalf("unlisted calls occupied %d slots", got)
	}
	call := manager.Begin(context.Background(), 12, 9, "", "", "")
	attempt := Start(call, "openai", "gpt-6-astra", "http", "upstream")
	if attempt == nil || manager.Stats().Active != 1 {
		t.Fatal("listed model could not use a capture slot")
	}
	Finish(call)
	if manager.Stats().Active != 0 {
		t.Fatal("finished call retained its slot")
	}
}

func TestManagerFlushAndGracefulCloseSavesOpenBatch(t *testing.T) {
	dir := t.TempDir()
	manager := New(filepath.Join(dir, "spool"), nil)
	if !manager.Ready() {
		t.Fatal("collector spool is unavailable")
	}
	cfg := testConfig()
	cfg.RecordsPerFile = 100
	manager.Configure(cfg)

	recordOne := func() {
		call := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
		attempt := Start(call, "openai", "gpt-6-astra", "http", "upstream")
		if attempt == nil {
			t.Fatal("expected attempt")
		}
		attempt.Request([]byte(`{"model":"gpt-6-astra","input":"hi"}`))
		attempt.RequestEnd()
		attempt.Response([]byte(`{"id":"resp_1","output":[]}`))
		attempt.End(200, "eof")
		Finish(call)
	}

	recordOne()
	recordOne()
	// 等待后台 worker 消费完 2 条记录进入在攒批次
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if manager.Stats().OpenRecords == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := manager.Stats().OpenRecords; got != 2 {
		t.Fatalf("expected 2 open records before reaching 100, got %d", got)
	}
	if len(manager.Batches()) != 0 {
		t.Fatalf("expected 0 published batches before flush, got %d", len(manager.Batches()))
	}

	if !manager.Flush(context.Background()) {
		t.Fatal("expected Flush to publish open batch")
	}
	if got := manager.Stats().OpenRecords; got != 0 {
		t.Fatalf("expected 0 open records after flush, got %d", got)
	}
	batches := manager.Batches()
	if len(batches) != 1 || batches[0].Records != 2 {
		t.Fatalf("expected 1 batch with 2 records after flush, got %+v", batches)
	}

	// 再写入 1 条后直接优雅关闭，确认未满 100 条的在攒批次不会丢失
	recordOne()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if manager.Stats().OpenRecords == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	manager.Close()

	reopened := testManager(t, dir, nil)
	afterClose := reopened.Batches()
	if len(afterClose) != 2 {
		t.Fatalf("expected 2 batches persisted across graceful close, got %+v", afterClose)
	}
}

func TestGracefulCloseWaitsForEachAuthorizedModelBatch(t *testing.T) {
	dir := t.TempDir()
	manager := testManager(t, dir, nil)
	cfg := testConfig()
	manager.Configure(cfg)
	for _, model := range []struct{ provider, name string }{
		{"openai", "gpt-6-astra"}, {"gemini", "gemini-4-carbon"},
	} {
		ctx := manager.Begin(t.Context(), 12, 9, "", "", "")
		sendAttempt(ctx, model.provider, model.name, "{}", "{}")
		Finish(ctx)
	}
	waitUntil(t, func() bool { return manager.Stats().OpenRecords == 2 })
	// Keep publication waiting past the former shutdown timeout and the
	// refresh lease. Both batches were authorized when shutdown began.
	manager.spool.mu.Lock()
	cfg.StaleAfter = 500 * time.Millisecond
	manager.Configure(cfg)
	closed := make(chan struct{})
	go func() {
		manager.Close()
		close(closed)
	}()
	select {
	case <-closed:
		manager.spool.mu.Unlock()
		t.Fatal("shutdown returned ahead of pending batch publication")
	case <-time.After(2100 * time.Millisecond):
		manager.spool.mu.Unlock()
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not finish after the spool became available")
	}
	resumed := testManager(t, dir, nil)
	if got := len(resumed.Batches()); got != 2 {
		t.Fatalf("recovered %d sealed model batches, want 2", got)
	}
}

func TestManagerZipArchiveWritesIndividualJSONFiles(t *testing.T) {
	dir := t.TempDir()
	manager := testManager(t, dir, nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 2
	cfg.ArchiveFormat = "zip"
	manager.Configure(cfg)

	for i := range 2 {
		call := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
		attempt := Start(call, "openai", "gpt-6-astra", "http", "upstream_http_entity")
		if attempt == nil {
			t.Fatalf("attempt %d unexpectedly nil", i)
		}
		attempt.Request([]byte(`{"model":"gpt-6-astra","input":"hello"}`))
		attempt.RequestEnd()
		attempt.Response([]byte(`{"id":"resp_zip","output":[]}`))
		attempt.End(200, "eof")
		Finish(call)
	}

	waitUntil(t, func() bool { return len(manager.Batches()) == 1 })
	batches := manager.Batches()
	if batches[0].Filename != batches[0].ID+".zip" || batches[0].Records != 2 {
		t.Fatalf("unexpected zip batch metadata: %+v", batches[0])
	}

	file, err := manager.OpenBatch(batches[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	rawBytes, err := io.ReadAll(file)
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}

	zr, err := zip.NewReader(bytes.NewReader(rawBytes), int64(len(rawBytes)))
	if err != nil {
		t.Fatalf("open zip failed: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 standalone json files in zip, got %d", len(zr.File))
	}
	for idx, entry := range zr.File {
		rc, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		var obj map[string]any
		if err := json.Unmarshal(content, &obj); err != nil {
			t.Fatalf("zip entry %d (%s) is not a standalone JSON object: %v", idx, entry.Name, err)
		}
		if obj["capture_id"] == "" {
			t.Fatalf("zip entry %d missing capture_id", idx)
		}
	}
}
