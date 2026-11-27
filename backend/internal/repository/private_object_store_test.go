package repository

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPrivateObjectStoreProbeDistinguishesPublicAndSignedReads(t *testing.T) {
	for _, tc := range []struct {
		name        string
		public      bool
		signed      bool
		wantFailure string
	}{
		{name: "private object reachable by signed URL", signed: true},
		{name: "anonymous access", public: true, signed: true, wantFailure: "without authorization"},
		{name: "invalid signed URL", wantFailure: "HTTP 403"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const content = "private storage check"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				signed := r.URL.Query().Get("X-Amz-Signature") != ""
				if (signed && tc.signed) || (!signed && tc.public) {
					_, _ = w.Write([]byte(content))
					return
				}
				w.WriteHeader(http.StatusForbidden)
			}))
			defer server.Close()

			ctx := context.Background()
			cfg := &config.ImageStorageConfig{
				Endpoint: server.URL, Region: "us-east-1", Bucket: "private",
				AccessKeyID: "test", SecretAccessKey: "test", ForcePathStyle: true,
			}
			storage, err := NewPrivateObjectStoreFactory()(ctx, cfg)
			require.NoError(t, err)
			privateStore, ok := storage.(*privateS3Store)
			require.True(t, ok, "expected a private S3 store")
			signedURL, err := storage.PresignGet(ctx, "file", time.Minute)
			require.NoError(t, err)
			err = privateStore.VerifyPrivateRead(ctx, "file", signedURL, []byte(content))
			if tc.wantFailure != "" {
				require.ErrorContains(t, err, tc.wantFailure)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
