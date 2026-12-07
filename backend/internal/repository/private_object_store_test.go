package repository

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/require"
)

func TestPrivateObjectStoreWritesHTMLAsAttachment(t *testing.T) {
	const name = "网页.html"
	const content = "<!doctype html><title>示例</title>"
	type observed struct{ contentType, disposition, body string }
	requests := make(chan observed, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- observed{r.Header.Get("Content-Type"), r.Header.Get("Content-Disposition"), string(body)}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	ctx := context.Background()
	store, err := NewPrivateObjectStoreFactory()(ctx, &config.ImageStorageConfig{
		Endpoint: server.URL, Region: "us-east-1", Bucket: "private",
		AccessKeyID: "test", SecretAccessKey: "test", ForcePathStyle: true,
	})
	require.NoError(t, err)
	writer, ok := store.(service.PrivateObjectAttachmentWriter)
	require.True(t, ok)
	require.NoError(t, writer.PutAttachment(ctx, "file", name, []byte(content)))
	request := <-requests
	require.Equal(t, "application/octet-stream", request.contentType)
	disposition, params, err := mime.ParseMediaType(request.disposition)
	require.NoError(t, err)
	require.Equal(t, "attachment", disposition)
	require.Equal(t, name, params["filename"])
	require.Equal(t, content, request.body)
}

func TestPrivateObjectStoreProbeDistinguishesPublicAndSignedReads(t *testing.T) {
	for _, tc := range []struct {
		name        string
		public      bool
		signed      bool
		endpoint    string
		badRequest  string
		wantFailure string
	}{
		{name: "private object reachable by signed URL", signed: true},
		{name: "anonymous access", public: true, signed: true, wantFailure: "without authorization"},
		{name: "invalid signed URL", wantFailure: "HTTP 403"},
		{name: "private R2 object", signed: true, endpoint: "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com", badRequest: "Authorization"},
		{name: "private R2 EU object", signed: true, endpoint: "https://0123456789abcdef0123456789abcdef.eu.r2.cloudflarestorage.com", badRequest: "Authorization"},
		{name: "R2 signed read still required", endpoint: "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com", badRequest: "Authorization", wantFailure: "HTTP 403"},
		{name: "unrelated R2 error", signed: true, endpoint: "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com", badRequest: "Invalid key", wantFailure: "anonymous storage read could not be verified"},
		{name: "unrelated endpoint", signed: true, endpoint: "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com.example.org", badRequest: "Authorization", wantFailure: "anonymous storage read could not be verified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const content = "private storage check"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				signed := r.URL.Query().Get("X-Amz-Signature") != ""
				if (signed && tc.signed) || (!signed && tc.public) {
					_, _ = w.Write([]byte(content))
					return
				}
				if !signed && tc.badRequest != "" {
					w.Header().Set("Content-Type", "application/xml")
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte("<Error><Code>InvalidArgument</Code><Message>" + tc.badRequest + "</Message></Error>"))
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
			if tc.endpoint != "" {
				privateStore.client = s3.New(privateStore.client.Options(), func(options *s3.Options) {
					options.BaseEndpoint = aws.String(tc.endpoint)
					options.HTTPClient = privateObjectProbeTestClient{server: server}
				})
			}
			signedURL, err := storage.PresignGet(ctx, "file", time.Minute)
			require.NoError(t, err)
			if tc.endpoint != "" {
				signedURL = strings.Replace(signedURL, tc.endpoint, server.URL, 1)
			}
			err = privateStore.VerifyPrivateRead(ctx, "file", signedURL, []byte(content))
			if tc.wantFailure != "" {
				require.ErrorContains(t, err, tc.wantFailure)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

type privateObjectProbeTestClient struct {
	server *httptest.Server
}

func (c privateObjectProbeTestClient) Do(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	local.URL.Scheme = "http"
	local.URL.Host = c.server.Listener.Addr().String()
	return c.server.Client().Do(local)
}
