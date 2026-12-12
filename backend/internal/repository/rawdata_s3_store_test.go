package repository

import (
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/stretchr/testify/require"
)

func TestRawdataS3NestedJSONLKeys(t *testing.T) {
	const filename = "2026-12-08/gpt-6.2~3Asol/082251-uuid.jsonl"
	const legacy = "6ca5a9f5-7596-4dba-a02a-2f0f21564d08.zip"
	for _, invalid := range []string{
		"", "../escape.zip", "/fake.zip", "2026-02-30/model/file.jsonl",
		"2026-12-08/../file.jsonl", "2026-12-08/model/../file.jsonl",
		"2026-12-08//file.jsonl", "2026-12-08/model/.jsonl",
		"2026-12-08/model/file.zip", "2026-12-08/model/file%2f.jsonl",
		"2026-12-08/model/file\\.jsonl", "2026-12-08/model/file\n.jsonl",
		".probe/ignore.json", "file.jsonl",
	} {
		require.False(t, validRawdataS3Filename(invalid), invalid)
	}
	require.True(t, validRawdataS3Filename(filename))
	require.True(t, validRawdataS3Filename(legacy))
	require.True(t, validRawdataS3Filename("sample.json"))

	const basePath = "/bucket/raw/capture/"
	var mu sync.Mutex
	var putKey, putType, deleteKey, putBody string
	const listing = `<?xml version="1.0"?><ListBucketResult>%s%s</ListBucketResult>`
	const entry = `<Contents><Key>%s</Key><Size>123</Size><LastModified>%s</LastModified></Contents>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			require.Equal(t, "raw/capture/", r.URL.Query().Get("prefix"))
			w.Header().Set("Content-Type", "application/xml")
			if r.URL.Query().Get("continuation-token") == "" {
				_, _ = fmt.Fprintf(w, listing, "<IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken>",
					fmt.Sprintf(entry, "raw/capture/"+legacy, "2026-12-07T02:00:00Z")+
						fmt.Sprintf(entry, "raw/capture/old.json", "2026-12-07T01:00:00Z"))
			} else {
				_, _ = fmt.Fprintf(w, listing, "<IsTruncated>false</IsTruncated>",
					fmt.Sprintf(entry, "raw/capture/"+filename, "2026-12-08T02:00:00Z")+
						fmt.Sprintf(entry, "other.zip", "2026-12-10T01:00:00Z")+
						fmt.Sprintf(entry, "raw/capture/.probe/internal.json", "2026-12-10T01:00:00Z")+
						fmt.Sprintf(entry, "raw/capture/2026-12-08/model/../file.jsonl", "2026-12-10T01:00:00Z"))
			}
		case http.MethodPut:
			payload, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			putKey, putType, putBody = r.URL.Path, r.Header.Get("Content-Type"), string(payload)
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			deleteKey = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: server.URL, Region: "auto", AccessKeyID: "test", SecretAccessKey: "test",
		ForcePathStyle: true, HTTPClient: server.Client(),
	})
	require.NoError(t, err)
	store := &rawdataS3Store{client: client, bucket: "bucket", prefix: "raw/capture"}
	file := filepath.Join(t.TempDir(), "sample.jsonl")
	payload := []byte("{\"Request\":{},\"Response\":{}}\n")
	require.NoError(t, os.WriteFile(file, payload, 0600))
	checksum := fmt.Sprintf("%x", sha256.Sum256(payload))
	require.NoError(t, store.Upload(t.Context(), filename, file, checksum))
	require.ErrorIs(t, store.Upload(t.Context(), "../escape.zip", file, checksum), rawdata.ErrUploadRejected)
	items, _, err := store.List(t.Context(), "", 2, nil)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, filename, items[0].Filename)
	require.Equal(t, "raw/capture/"+filename, items[0].Key)
	require.Equal(t, legacy, items[1].Filename)
	require.NoError(t, store.Delete(t.Context(), filename))
	require.Error(t, store.Delete(t.Context(), "2026-12-08/model/../file.jsonl"))
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, basePath+filename, putKey)
	require.Equal(t, "application/x-ndjson", putType)
	require.Equal(t, string(payload), putBody)
	require.Equal(t, basePath+filename, deleteKey)
}

func TestRawdataS3DownloadSignsOnlyReadableArchive(t *testing.T) {
	const filename = "2026-12-09/gpt-6.2-sol/archive.jsonl"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("unexpected storage request %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/bucket/raw/" + filename:
			w.WriteHeader(http.StatusOK)
		case "/bucket/raw/no-access.json":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: server.URL, Region: "auto", AccessKeyID: "test", SecretAccessKey: "test",
		ForcePathStyle: true, HTTPClient: server.Client(),
	})
	require.NoError(t, err)
	store := &rawdataS3Store{client: client, bucket: "bucket", prefix: "raw"}
	link, err := store.DownloadURL(t.Context(), filename)
	require.NoError(t, err)
	parsed, err := url.Parse(link)
	require.NoError(t, err)
	require.Equal(t, "/bucket/raw/"+filename, parsed.Path)
	require.Equal(t, "attachment; filename=archive.jsonl", parsed.Query().Get("response-content-disposition"))
	require.Equal(t, "private, no-store", parsed.Query().Get("response-cache-control"))
	require.Equal(t, "300", parsed.Query().Get("X-Amz-Expires"))
	require.NotEmpty(t, parsed.Query().Get("X-Amz-Signature"))
	_, err = store.DownloadURL(t.Context(), "no-access.json")
	require.ErrorIs(t, err, service.ErrRawdataS3Forbidden)
	for _, name := range []string{"missing.json", "../outside.zip"} {
		_, err = store.DownloadURL(t.Context(), name)
		require.ErrorIs(t, err, service.ErrRawdataS3ObjectNotFound)
	}
}

func TestRawdataS3MultipartJSONL(t *testing.T) {
	const filename = "2026-12-08/gpt-6.2-sol/082251-uuid.jsonl"
	filePath := filepath.Join(t.TempDir(), "large.jsonl")
	file, err := os.Create(filePath)
	require.NoError(t, err)
	// Keep more parts than the concurrency limit so the test proves the limit is reached.
	const size = max(int64(rawdataS3MultipartThreshold), int64(rawdataS3PartConcurrency+1)*rawdataS3PartSize) + 31
	require.NoError(t, file.Truncate(size))
	// Use a sparse fixture with distinct markers in every part, including
	// the final short part, to catch incorrect section offsets.
	for offset := int64(0); offset < size; offset += rawdataS3PartSize {
		_, err := file.WriteAt([]byte{byte(offset/rawdataS3PartSize + 1)}, offset)
		require.NoError(t, err)
	}
	expectedHash := sha256.New()
	_, err = io.Copy(expectedHash, file)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	checksum := fmt.Sprintf("%x", expectedHash.Sum(nil))
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail=%v", fail), func(t *testing.T) {
			type completedPart struct {
				Number int    `xml:"PartNumber"`
				ETag   string `xml:"ETag"`
			}
			var mu sync.Mutex
			var parts []int
			partHashes := make(map[int][32]byte)
			allowFirstParts := make(chan struct{})
			firstPartsStarted := 0
			var started, completed, aborted bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				require.Equal(t, "/bucket/raw/"+filename, r.URL.Path)
				q := r.URL.Query()
				if r.Method == http.MethodPost && q.Has("uploads") {
					started = true
					require.Equal(t, checksum, r.Header.Get("X-Amz-Meta-Sha256"))
					require.Equal(t, "application/x-ndjson", r.Header.Get("Content-Type"))
					w.Header().Set("Content-Type", "application/xml")
					_, _ = fmt.Fprint(w, "<InitiateMultipartUploadResult><UploadId>upload-id</UploadId></InitiateMultipartUploadResult>")
					return
				}
				require.Equal(t, "upload-id", q.Get("uploadId"))
				switch r.Method {
				case http.MethodPut:
					part, err := strconv.Atoi(q.Get("partNumber"))
					require.NoError(t, err)
					parts = append(parts, part)
					if !fail && part <= rawdataS3PartConcurrency {
						firstPartsStarted++
						if firstPartsStarted == rawdataS3PartConcurrency {
							close(allowFirstParts)
						}
						mu.Unlock()
						select {
						case <-allowFirstParts:
						case <-r.Context().Done():
							mu.Lock()
							return
						}
						mu.Lock()
					}
					if fail && part == 2 {
						_, _ = io.Copy(io.Discard, r.Body)
						w.WriteHeader(http.StatusForbidden)
						_, _ = fmt.Fprint(w, "<Error><Code>AccessDenied</Code></Error>")
						return
					}
					offset := int64(part-1) * rawdataS3PartSize
					hash := sha256.New()
					n, err := io.Copy(hash, r.Body)
					if fail && err != nil {
						// The rejected part cancels the other in-flight requests.
						return
					}
					require.NoError(t, err)
					require.Equal(t, min(int64(rawdataS3PartSize), size-offset), n)
					partHashes[part] = [32]byte(hash.Sum(nil))
					w.Header().Set("ETag", fmt.Sprintf("\"etag-%d\"", part))
					w.WriteHeader(http.StatusOK)
				case http.MethodPost:
					var result struct {
						Parts []completedPart `xml:"Part"`
					}
					require.NoError(t, xml.NewDecoder(r.Body).Decode(&result))
					require.Equal(t, len(parts), len(result.Parts))
					for i, part := range result.Parts {
						require.Equal(t, i+1, part.Number)
						require.Equal(t, fmt.Sprintf("\"etag-%d\"", i+1), part.ETag)
					}
					completed = true
					w.Header().Set("Content-Type", "application/xml")
					_, _ = fmt.Fprint(w, "<CompleteMultipartUploadResult><ETag>full-etag</ETag></CompleteMultipartUploadResult>")
				case http.MethodDelete:
					aborted = true
					w.WriteHeader(http.StatusNoContent)
				default:
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			client, err := newS3Client(t.Context(), s3ClientParams{
				Endpoint: server.URL, Region: "auto", AccessKeyID: "test", SecretAccessKey: "test",
				ForcePathStyle: true, HTTPClient: server.Client(),
			})
			require.NoError(t, err)
			store := &rawdataS3Store{client: client, bucket: "bucket", prefix: "raw"}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			err = store.Upload(ctx, filename, filePath, checksum)
			mu.Lock()
			defer mu.Unlock()
			require.True(t, started)
			if fail {
				require.ErrorIs(t, err, rawdata.ErrUploadRejected)
				require.Contains(t, parts, 2)
				require.False(t, completed)
				require.True(t, aborted)
			} else {
				require.NoError(t, err)
				slices.Sort(parts)
				wantParts := make([]int, (size-1)/rawdataS3PartSize+1)
				for i := range wantParts {
					wantParts[i] = i + 1
				}
				require.Equal(t, wantParts, parts)
				for _, part := range parts {
					offset := int64(part-1) * rawdataS3PartSize
					expected := make([]byte, min(int64(rawdataS3PartSize), size-offset))
					expected[0] = byte(part)
					require.Equal(t, sha256.Sum256(expected), partHashes[part])
				}
				require.True(t, completed)
				require.False(t, aborted)
			}
		})
	}
}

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
		if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>`))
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
	caps, err := store.Test(t.Context())
	require.NoError(t, err)
	require.True(t, caps.Checked)
	require.True(t, caps.CanDelete)
	require.True(t, caps.CanList)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, requests, 5)
	want := request{http.MethodPut, "/rawdata-bucket/gateway/capture/" + filename, "application/json", checksum, body}
	require.Equal(t, want, requests[0])
	require.Equal(t, want, requests[1])
	probePut, probeDelete, probeList := requests[2], requests[3], requests[4]
	require.Equal(t, http.MethodPut, probePut.method)
	require.Regexp(t, "^/rawdata-bucket/gateway/capture/\\.probe/[a-f0-9-]{36}\\.json$", probePut.path)
	require.JSONEq(t, `{"probe":"sub2api-rawdata"}`, string(probePut.body))
	require.Empty(t, probePut.checksum)
	require.Equal(t, http.MethodDelete, probeDelete.method)
	require.Equal(t, probePut.path, probeDelete.path)
	require.Equal(t, http.MethodGet, probeList.method)
}

func TestRawdataS3ListDeleteAndWriteOnlyCapabilities(t *testing.T) {
	// 1. 模拟只写桶：List 与 Delete 均返回 403 AccessDenied
	writeOnlyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code><Message>Access Denied</Message></Error>`))
	}))
	defer writeOnlyServer.Close()

	woClient, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: writeOnlyServer.URL, Region: "us-east-1", AccessKeyID: "writer", SecretAccessKey: "secret",
		ForcePathStyle: true, HTTPClient: writeOnlyServer.Client(),
	})
	require.NoError(t, err)
	woStore := &rawdataS3Store{client: woClient, bucket: "bucket", prefix: "raw"}

	caps := woStore.ProbeCapabilities(t.Context())
	require.True(t, caps.Checked)
	require.False(t, caps.CanList)
	require.False(t, caps.CanDelete)
	require.ErrorIs(t, woStore.Delete(t.Context(), "batch-1.zip"), service.ErrRawdataS3Forbidden)
	require.Error(t, woStore.Delete(t.Context(), "../escape.zip"))

	// 2. 模拟具备完整权限的桶：List 过滤 .probe/ 且按时间倒序，Delete 成功
	var deletedPaths []string
	fullServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult>
  <IsTruncated>false</IsTruncated>
  <Contents><Key>raw/.probe/ignore.json</Key><Size>12</Size><LastModified>2026-12-07T02:00:00Z</LastModified></Contents>
  <Contents><Key>raw/older.json</Key><Size>100</Size><LastModified>2026-12-07T01:00:00Z</LastModified></Contents>
  <Contents><Key>raw/newer.zip</Key><Size>2048</Size><LastModified>2026-12-07T03:00:00Z</LastModified></Contents>
</ListBucketResult>`))
		case http.MethodDelete:
			deletedPaths = append(deletedPaths, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer fullServer.Close()

	fullClient, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: fullServer.URL, Region: "us-east-1", AccessKeyID: "admin", SecretAccessKey: "secret",
		ForcePathStyle: true, HTTPClient: fullServer.Client(),
	})
	require.NoError(t, err)
	fullStore := &rawdataS3Store{client: fullClient, bucket: "bucket", prefix: "raw"}

	fullCaps := fullStore.ProbeCapabilities(t.Context())
	require.True(t, fullCaps.CanList)
	require.True(t, fullCaps.CanDelete)

	items, _, err := fullStore.List(t.Context(), "", 50, nil)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "newer.zip", items[0].Filename)
	require.Equal(t, int64(2048), items[0].Bytes)
	require.Equal(t, "older.json", items[1].Filename)

	require.NoError(t, fullStore.Delete(t.Context(), "newer.zip"))
	require.Contains(t, deletedPaths, "/bucket/raw/newer.zip")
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
