package rawdata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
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
		RecordsPerFile: 2}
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
	waitUntil(t, func() bool { return manager.Stats().Saved == 2 })
	batches := manager.Batches()
	if len(batches) != 1 || batches[0].Records != 2 || batches[0].Models["gemini-4-carbon"] != 1 {
		t.Fatalf("unexpected batches %+v", batches)
	}
	file, err := manager.OpenBatch(batches[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); batches[0].Checksum != got || batches[0].Bytes != int64(len(data)) {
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

func TestCaptureRejectsCredentialsAndIncompleteStreams(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	for _, tc := range []struct{ response, reason, secret string }{
		{"data: {\"type\":\"response.completed\"}\n", "incomplete", ""},
		{"data: {\"type\":\"response.output_text.delta\",\"delta\":\"sk-long-\"}\n\n" +
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"abcdefghij12345678\"}\n\n" +
			"data: {\"type\":\"response.completed\"}\n\n", "credential_detected", ""},
		{"data: {\"type\":\"response.completed\",\"text\":\"private-key\\u002d12345\"}\n\n", "credential_detected", "private-key-12345"},
	} {
		ctx := manager.Begin(context.Background(), 12, 9, "", "", tc.secret)
		attempt := Start(ctx, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
		attempt.Request([]byte("{}"))
		attempt.RequestEnd()
		attempt.Response([]byte(tc.response[:3]))
		attempt.Response([]byte(tc.response[3:]))
		attempt.End(200, "closed")
		Finish(ctx)
	}
	waitUntil(t, func() bool {
		dropped := manager.Stats().Dropped
		return dropped["credential_detected"] == 2 && dropped["incomplete"] == 1
	})
	if len(manager.Batches()) != 0 {
		t.Fatal("excluded samples were sealed")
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
