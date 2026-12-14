package rawdata

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 验证断点续传基线只推高总已传字节而不把历史已传部分算成当前瞬间传输速率。
func TestUploadProgressSeedKeepsRateBaselineClean(t *testing.T) {
	p := newUploadProgress("file-1", 100<<20, false)
	p.seed(0, 64<<20)

	snap := p.snapshot()
	require.Equal(t, int64(64<<20), snap.SentBytes)
	require.Zero(t, snap.BytesPerSecond)

	// 模拟经过 1 秒后再通过 HTTP 发送第 2 个分片，速率应只反映新增字节而非 64MiB 基线。
	p.mu.Lock()
	p.samples[0].at = time.Now().Add(-1 * time.Second)
	p.mu.Unlock()
	p.set(1, 10<<20)

	snap = p.snapshot()
	require.Equal(t, int64(74<<20), snap.SentBytes)
	require.InDelta(t, float64(10<<20), float64(snap.BytesPerSecond), float64(3<<20))
}

// 验证 UploadFailureError 携带的细分错误码（如 s3_upload_http_503）能正确记录并透传到 Overview。
func TestUploadFailureErrorPropagatesDetailedReasonToOverview(t *testing.T) {
	dir := t.TempDir()
	upload := func(ctx context.Context, destination, name, path, checksum string) error {
		return NewUploadFailureError("s3_upload_http_503", errors.New("service unavailable"))
	}
	manager := testManager(t, dir, upload)
	cfg := testConfig()
	cfg.Destination = "bucket-a"
	manager.Configure(cfg)

	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 1)
	writing := modelFiles(t, manager.Overview(), testModel).Writing
	require.NotNil(t, writing)
	require.NoError(t, manager.RequestUpload(writing.ID))

	waitUntil(t, func() bool {
		return manager.Overview().LastUploadError == "s3_upload_http_503"
	})
	pending := modelFiles(t, manager.Overview(), testModel).Pending
	require.Len(t, pending, 1)
	require.Equal(t, "s3_upload_http_503", pending[0].Error)
	require.Equal(t, "retry_wait", pending[0].State)
}
