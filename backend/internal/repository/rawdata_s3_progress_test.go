package repository

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/stretchr/testify/require"
)

// Progress counts only bytes the transport sends, and a retried attempt
// starts again from zero instead of adding to the previous attempt.
func TestRawdataS3UploadReportsTransportProgress(t *testing.T) {
	const filename = "sample.json"
	const size = 1 << 20
	filePath := filepath.Join(t.TempDir(), filename)
	require.NoError(t, os.WriteFile(filePath, bytes.Repeat([]byte("x"), size), 0600))
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprint(w, "<Error><Code>SlowDown</Code></Error>")
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: server.URL, Region: "auto", AccessKeyID: "test", SecretAccessKey: "test", ForcePathStyle: true,
		HTTPClient: &http.Client{Transport: rawdataProgressTransport{base: server.Client().Transport}},
	})
	require.NoError(t, err)
	store := &rawdataS3Store{client: client, bucket: "bucket", prefix: "raw"}

	var mu sync.Mutex
	var reports []int64
	ctx := rawdata.WithUploadProgress(t.Context(), func(part int, sent int64) {
		mu.Lock()
		defer mu.Unlock()
		require.Equal(t, 0, part)
		reports = append(reports, sent)
	})
	require.NoError(t, store.Upload(ctx, filename, filePath, "checksum"))
	require.EqualValues(t, 2, attempts.Load())

	mu.Lock()
	defer mu.Unlock()
	starts := 0
	for _, sent := range reports {
		require.LessOrEqual(t, sent, int64(size))
		if sent == 0 {
			starts++
		}
	}
	require.Equal(t, 2, starts, "each attempt restarts its part at zero")
	require.Greater(t, len(reports), 4, "progress is reported while bytes are sent")
	require.Equal(t, int64(size), reports[len(reports)-1])
}
