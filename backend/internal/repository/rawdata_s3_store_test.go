package repository

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/stretchr/testify/require"
)

func TestRawdataS3AddressPolicy(t *testing.T) {
	for _, tc := range []struct {
		address        string
		privateAllowed bool
		allowed        bool
	}{
		{"1.1.1.1", false, true},
		{"2606:4700:4700::1111", false, true},
		{"10.0.0.1", false, false},
		{"10.0.0.1", true, true},
		{"fd00::10", false, false},
		{"fd00::10", true, true},
		{"127.0.0.1", true, false},
		{"::1", true, false},
		{"169.254.169.254", true, false},
		{"100.100.100.200", true, false},
	} {
		require.Equal(t, tc.allowed, rawdataS3AddressAllowed(netip.MustParseAddr(tc.address), tc.privateAllowed), tc.address, tc.privateAllowed)
	}
}

func TestRawdataS3UploadsSealedBytesAndProbesPrefix(t *testing.T) {
	type request struct {
		method      string
		path        string
		contentType string
		checksum    string
		body        []byte
	}
	var mu sync.Mutex
	var requests []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, request{r.Method, r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("X-Amz-Meta-Sha256"), body})
		mu.Unlock()
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: server.URL, Region: "us-east-1", AccessKeyID: "test", SecretAccessKey: "test",
		ForcePathStyle: true, HTTPClient: server.Client(),
	})
	require.NoError(t, err)
	store := &rawdataS3Store{client: client, bucket: "rawdata-bucket", prefix: "gateway/capture"}

	const filename = "6ca5a9f5-7596-4dba-a02a-2f0f21564d08.json"
	body := []byte("{\"Request\":\"raw bytes\",\"Response\":\"原文\"}\n")
	filePath := filepath.Join(t.TempDir(), filename)
	require.NoError(t, os.WriteFile(filePath, body, 0600))
	checksum := fmt.Sprintf("%x", sha256.Sum256(body))
	require.NoError(t, store.Upload(t.Context(), filename, filePath, checksum))
	require.NoError(t, store.Upload(t.Context(), filename, filePath, checksum))
	require.NoError(t, store.Test(t.Context()))

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, requests, 4)
	want := request{http.MethodPut, "/rawdata-bucket/gateway/capture/" + filename, "application/json", checksum, body}
	require.Equal(t, want, requests[0])
	require.Equal(t, want, requests[1])
	probePut, probeDelete := requests[2], requests[3]
	require.Equal(t, http.MethodPut, probePut.method)
	require.Regexp(t, "^/rawdata-bucket/gateway/capture/\\.probe/[a-f0-9-]{36}\\.json$", probePut.path)
	require.JSONEq(t, `{"probe":"sub2api-rawdata"}`, string(probePut.body))
	require.Empty(t, probePut.checksum)
	require.Equal(t, http.MethodDelete, probeDelete.method)
	require.Equal(t, probePut.path, probeDelete.path)
}

func TestRawdataS3UploadRetryClassification(t *testing.T) {
	for _, tc := range []struct {
		status   int
		code     string
		rejected bool
	}{
		{http.StatusBadRequest, "InvalidArgument", true},
		{http.StatusUnauthorized, "InvalidAccessKeyId", true},
		{http.StatusForbidden, "AccessDenied", true},
		{http.StatusNotFound, "NoSuchBucket", true},
		{http.StatusBadRequest, "RequestTimeout", false},
		{http.StatusBadRequest, "OperationAborted", false},
		{http.StatusTooManyRequests, "Throttling", false},
		{http.StatusServiceUnavailable, "SlowDown", false},
	} {
		err := &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: tc.status}},
			Err:      &smithy.GenericAPIError{Code: tc.code},
		}
		require.Equal(t, tc.rejected, rawdataS3UploadRejected(err), tc.code)
	}
}
