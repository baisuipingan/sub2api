package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Multipart uploads must use one HTTP/1.1 connection per part: over HTTP/2 all
// parts share a single connection and were measured ~6x slower against nginx.
func TestRawdataS3StoreUsesHTTP1PerPartConnections(t *testing.T) {
	store, err := NewRawdataS3Store(t.Context(), service.RawdataS3Config{
		Endpoint: "https://s3.example.com", Region: "us-east-1", Bucket: "bucket",
		AccessKeyID: "test", SecretAccessKey: "test", ForcePathStyle: true,
	})
	require.NoError(t, err)
	s3Store, ok := store.(*rawdataS3Store)
	require.True(t, ok)
	transport := s3Store.transport
	require.False(t, transport.ForceAttemptHTTP2)
	require.NotNil(t, transport.TLSNextProto, "non-nil empty TLSNextProto disables HTTP/2 negotiation")
	require.Empty(t, transport.TLSNextProto)
	require.Equal(t, rawdataS3PartConcurrency, transport.MaxIdleConnsPerHost)
	require.GreaterOrEqual(t, transport.MaxIdleConns, rawdataS3PartConcurrency)
	require.Equal(t, rawdataS3PartConcurrency, s3Store.concurrency)

	// 验证自定义并发度会同步生效到连接池和分片并发上限。
	customStore, err := NewRawdataS3Store(t.Context(), service.RawdataS3Config{
		Endpoint: "https://s3.example.com", Region: "us-east-1", Bucket: "bucket",
		AccessKeyID: "test", SecretAccessKey: "test", ForcePathStyle: true,
		UploadConcurrency: 6,
	})
	require.NoError(t, err)
	customS3, ok := customStore.(*rawdataS3Store)
	require.True(t, ok)
	require.Equal(t, 6, customS3.concurrency)
	require.Equal(t, 6, customS3.transport.MaxIdleConnsPerHost)
	require.GreaterOrEqual(t, customS3.transport.MaxIdleConns, 6)
}
