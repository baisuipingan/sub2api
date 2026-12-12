package rawdata

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureRejectsIncompleteStreamsAndPreservesCompleteBodies(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	// 1. 未完整结束的 SSE 仍按 incomplete 丢弃
	// 2. 完整的 SSE 请求（即便正文包含 sk-、图片 Base64 等内容）全部完整保留，脱敏交由下游服务处理
	for _, response := range []string{
		"data: {\"type\":\"response.completed\"}\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"sk-long-abcdefghij12345678\"}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]}}\n\n",
		"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]},\"image\":\"data:image/png;base64,iVBORw0KGgo=\"}\n\n",
	} {
		ctx := manager.Begin(context.Background(), 12, 9)
		attempt := Start(ctx, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
		attempt.Request([]byte(`{"input":"check task-management-service and sk-proj-sample"}`))
		attempt.RequestEnd()
		attempt.Response([]byte(response[:3]))
		attempt.Response([]byte(response[3:]))
		attempt.End(200, "closed")
		Finish(ctx)
	}
	waitUntil(t, func() bool { return manager.Overview().Dropped["incomplete"] == 1 && manager.written.Load() == 2 })
	if lines := spoolLines(t, manager)[testModel]; len(lines) != 2 {
		t.Fatalf("expected two archived calls in one file, got %d", len(lines))
	}
}

func TestCaptureDropsUpstreamErrorsAndKeepsFailoverSuccess(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())

	// 1. 纯 429 报错 -> 按 upstream_error 丢弃
	ctx1 := manager.Begin(context.Background(), 12, 9)
	a1 := Start(ctx1, "openai", "gpt-6-astra", "http_entity", "upstream_http_entity")
	a1.Request([]byte(`{"model":"gpt-6-astra"}`))
	a1.RequestEnd()
	a1.Response([]byte(`{"error":{"message":"rate limit"}}`))
	a1.End(429, "eof")
	Finish(ctx1)

	// 2. 传输层失败（Response 为空）-> 按 upstream_error 丢弃
	ctx2 := manager.Begin(context.Background(), 12, 9)
	a2 := Start(ctx2, "openai", "gpt-6-astra", "http_entity", "upstream_http_entity")
	a2.Request([]byte(`{"model":"gpt-6-astra"}`))
	a2.RequestEnd()
	a2.Fail("transport_error")
	Finish(ctx2)

	// 3. SSE 返回 response.failed -> 按 upstream_error 丢弃
	ctx3 := manager.Begin(context.Background(), 12, 9)
	a3 := Start(ctx3, "openai", "gpt-6-astra", "sse", "upstream_http_entity")
	a3.Request([]byte(`{"model":"gpt-6-astra","stream":true}`))
	a3.RequestEnd()
	a3.Response([]byte("data: {\"type\":\"response.failed\",\"error\":{\"message\":\"upstream boom\"}}\n\n"))
	a3.End(200, "closed")
	Finish(ctx3)

	// 4. 故障切换（第 1 次 502，第 2 次 200 成功）-> 仅保存成功的第 2 次
	ctx4 := manager.Begin(context.Background(), 12, 9)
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

	waitUntil(t, func() bool { return manager.Overview().Dropped["upstream_error"] == 3 && manager.written.Load() == 1 })
	var row deliveryRecord
	if err := json.Unmarshal(onlyLine(t, manager), &row); err != nil {
		t.Fatal(err)
	}
	if row.StatusCode != 200 || string(row.Request) != `{"model":"gpt-6-astra","ok":true}` || string(row.Response.Data) != `{"id":"resp_ok"}` {
		t.Fatalf("expected only the successful failover attempt, got %+v", row)
	}
}

func TestCollectorDoesNotAllocateWhenDisabledOrOutOfScope(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	ctx := context.Background()
	check := func() {
		if value := manager.Begin(ctx, 99, 99); value != ctx {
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
	cfg.SealBytes = 1
	manager.Configure(cfg)
	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 1)
	pending := modelFiles(t, manager.Overview(), testModel).Pending
	if len(pending) != 1 {
		t.Fatalf("expected one sealed file, got %+v", pending)
	}
	manager.Close()
	path := filepath.Join(dir, "spool", pending[0].ID, pending[0].Filename)
	file, err := os.OpenFile(path, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte("!"), 1); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	corrupt := New(filepath.Join(dir, "spool"), nil)
	t.Cleanup(corrupt.Close)
	if corrupt.Ready() || len(corrupt.Overview().Models) != 0 {
		t.Fatal("corrupt data was restarted as a valid file")
	}
}

func TestUnlistedModelsDoNotStartCaptures(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	for range 32 {
		call := manager.Begin(context.Background(), 12, 9)
		if Start(call, "openai", "unlisted", "http", "upstream") != nil {
			t.Fatal("unlisted model entered capture")
		}
		defer Finish(call)
	}
	if got := manager.active.Load(); got != 0 {
		t.Fatalf("unlisted calls started %d captures", got)
	}
	call := manager.Begin(context.Background(), 12, 9)
	attempt := Start(call, "openai", "gpt-6-astra", "http", "upstream")
	if attempt == nil || manager.active.Load() != 1 {
		t.Fatal("listed model did not start a capture")
	}
	Finish(call)
	if manager.active.Load() != 0 {
		t.Fatal("finished call remained active")
	}
}

func TestCaptureArchivesConcurrentCallsBeyondPreviousLimits(t *testing.T) {
	const concurrentCalls = 128
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())
	calls := make([]context.Context, concurrentCalls)
	for i := range calls {
		ctx := manager.Begin(t.Context(), 12, 9)
		calls[i] = ctx
		attempt := Start(ctx, "openai", "gpt-6-astra", "http", "upstream_http_entity")
		if attempt == nil {
			t.Fatalf("attempt %d was rejected", i+1)
		}
		attempt.Request([]byte(`{"input":"hello"}`))
		attempt.RequestEnd()
	}
	if manager.active.Load() != concurrentCalls || manager.memory.Load() <= 0 {
		t.Fatalf("expected %d active captures", concurrentCalls)
	}
	// Hold the writer so the test crosses the former 64-record queue limit.
	manager.spool.mu.Lock()
	for _, ctx := range calls {
		attempt := session(ctx).record.Attempts[0]
		attempt.Response([]byte("{}"))
		attempt.End(200, "eof")
		Finish(ctx)
	}
	manager.submitMu.Lock()
	queued := len(manager.queue)
	manager.submitMu.Unlock()
	manager.spool.mu.Unlock()
	if queued <= 64 {
		t.Fatalf("expected more than 64 records queued, got %d", queued)
	}
	waitWritten(t, manager, concurrentCalls)
	if o := manager.Overview(); manager.active.Load() != 0 || o.MemoryBytes != 0 || len(o.Dropped) != 0 {
		t.Fatalf("unexpected capture state: %+v", o)
	}
	if lines := spoolLines(t, manager)[testModel]; len(lines) != concurrentCalls {
		t.Fatalf("archived %d calls, want %d", len(lines), concurrentCalls)
	}
}

func BenchmarkCaptureAdmission(b *testing.B) {
	manager := New(filepath.Join(b.TempDir(), "spool"), nil)
	defer manager.Close()
	ctx := context.Background()
	b.Run("disabled", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.Begin(ctx, 12, 9)
		}
	})
	cfg := testConfig()
	cfg.ExcludedUserIDs = []int64{10}
	manager.Configure(cfg)
	b.Run("group_miss", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.Begin(ctx, 13, 9)
		}
	})
	b.Run("excluded_user", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			manager.Begin(ctx, 12, 10)
		}
	})
}
