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
	require.EqualValues(t, 64<<20, rawdataS3PartSize)
	require.Equal(t, 2, rawdataS3PartConcurrency)

	const filename = "2026-12-08/gpt-6.2-sol/082251-uuid.jsonl"
	const testPartSize = 8 << 20
	filePath := filepath.Join(t.TempDir(), "large.jsonl")
	file, err := os.Create(filePath)
	require.NoError(t, err)
	// Keep more parts than the concurrency limit so the test proves the limit is reached.
	const size = max(int64(rawdataS3MultipartThreshold), int64(rawdataS3PartConcurrency+1)*testPartSize) + 31
	require.NoError(t, file.Truncate(size))
	// Use a sparse fixture with distinct markers in every part, including
	// the final short part, to catch incorrect section offsets.
	for offset := int64(0); offset < size; offset += testPartSize {
		_, err := file.WriteAt([]byte{byte(offset/testPartSize + 1)}, offset)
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
					offset := int64(part-1) * testPartSize
					hash := sha256.New()
					n, err := io.Copy(hash, r.Body)
					if fail && err != nil {
						// The rejected part cancels the other in-flight requests.
						return
					}
					require.NoError(t, err)
					require.Equal(t, min(int64(testPartSize), size-offset), n)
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
			store := &rawdataS3Store{client: client, bucket: "bucket", prefix: "raw", partSize: testPartSize}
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
				_, statErr := os.Stat(filePath + rawdataS3CheckpointSuffix)
				require.ErrorIs(t, statErr, os.ErrNotExist)
			} else {
				require.NoError(t, err)
				slices.Sort(parts)
				wantParts := make([]int, (size-1)/testPartSize+1)
				for i := range wantParts {
					wantParts[i] = i + 1
				}
				require.Equal(t, wantParts, parts)
				for _, part := range parts {
					offset := int64(part-1) * testPartSize
					expected := make([]byte, min(int64(testPartSize), size-offset))
					expected[0] = byte(part)
					require.Equal(t, sha256.Sum256(expected), partHashes[part])
				}
				require.True(t, completed)
				require.False(t, aborted)
				_, statErr := os.Stat(filePath + rawdataS3CheckpointSuffix)
				require.ErrorIs(t, statErr, os.ErrNotExist)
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

// 验证大文件分片上传遇到 HTTP 503 时保留远端任务与本地断点，续传时通过 ListParts 跳过已传分片。
func TestRawdataS3MultipartResumesAfter503(t *testing.T) {
	const filename = "2026-12-14/gpt-6-astra/resume.jsonl"
	const partSize = int64(16 << 20)
	const size = int64(rawdataS3MultipartThreshold) + (4 << 20) // 68 MiB -> 5 parts at 16 MiB
	filePath := filepath.Join(t.TempDir(), "resume.jsonl")
	f, err := os.Create(filePath)
	require.NoError(t, err)
	require.NoError(t, f.Truncate(size))
	require.NoError(t, f.Close())

	var mu sync.Mutex
	failPart3 := true
	createCalls := 0
	abortCalls := 0
	uploaded := make(map[int]int64)
	putCallsByPart := make(map[int]int)
	var completedParts []int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			createCalls++
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, "<InitiateMultipartUploadResult><UploadId>up-%d</UploadId></InitiateMultipartUploadResult>", createCalls)
		case r.Method == http.MethodGet && q.Has("uploadId"):
			w.Header().Set("Content-Type", "application/xml")
			var partsXML string
			for num, sz := range uploaded {
				partsXML += fmt.Sprintf(`<Part><PartNumber>%d</PartNumber><ETag>"etag-%d"</ETag><Size>%d</Size></Part>`, num, num, sz)
			}
			_, _ = fmt.Fprintf(w, "<ListPartsResult><IsTruncated>false</IsTruncated>%s</ListPartsResult>", partsXML)
		case r.Method == http.MethodPut:
			partNum, convErr := strconv.Atoi(q.Get("partNumber"))
			require.NoError(t, convErr)
			putCallsByPart[partNum]++
			n, _ := io.Copy(io.Discard, r.Body)
			if failPart3 && partNum == 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = fmt.Fprint(w, "<Error><Code>SlowDown</Code></Error>")
				return
			}
			uploaded[partNum] = n
			w.Header().Set("ETag", fmt.Sprintf("\"etag-%d\"", partNum))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && q.Has("uploadId"):
			var req struct {
				Parts []struct {
					Number int `xml:"PartNumber"`
				} `xml:"Part"`
			}
			require.NoError(t, xml.NewDecoder(r.Body).Decode(&req))
			for _, p := range req.Parts {
				completedParts = append(completedParts, p.Number)
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprint(w, "<CompleteMultipartUploadResult><ETag>done</ETag></CompleteMultipartUploadResult>")
		case r.Method == http.MethodDelete && q.Has("uploadId"):
			abortCalls++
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

	// 使用并发=1 确保分片 1、2 在分片 3 之前完成上传并落盘。
	store := &rawdataS3Store{
		client: client, endpoint: server.URL, bucket: "bucket", prefix: "raw",
		partSize: partSize, concurrency: 1,
	}

	err = store.Upload(t.Context(), filename, filePath, "sum-1")
	var failErr *rawdata.UploadFailureError
	require.ErrorAs(t, err, &failErr)
	require.Equal(t, "s3_upload_http_503", failErr.Code)

	mu.Lock()
	require.Equal(t, 1, createCalls)
	require.Equal(t, 0, abortCalls, "503 失败不得 Abort 已传分片")
	require.Equal(t, 1, putCallsByPart[1])
	require.Equal(t, 1, putCallsByPart[2])
	mu.Unlock()

	cp, cpErr := loadMultipartCheckpoint(filePath + rawdataS3CheckpointSuffix)
	require.NoError(t, cpErr)
	require.Equal(t, "up-1", cp.UploadID)
	require.Equal(t, "\"etag-1\"", cp.Parts[1])
	require.Equal(t, "\"etag-2\"", cp.Parts[2])

	// 恢复 S3 后二次调用 Upload，应通过 ListParts 跳过分片 1、2 且复用 up-1 完成合并。
	mu.Lock()
	failPart3 = false
	mu.Unlock()
	var resumed []int
	ctx := rawdata.WithUploadResumed(t.Context(), func(part int, sent int64) {
		resumed = append(resumed, part+1)
	})
	require.NoError(t, store.Upload(ctx, filename, filePath, "sum-1"))

	mu.Lock()
	require.Equal(t, 1, createCalls, "断点命中应复用原 UploadId")
	require.Equal(t, 1, putCallsByPart[1], "分片 1 不得重复上传")
	require.Equal(t, 1, putCallsByPart[2], "分片 2 不得重复上传")
	require.Equal(t, []int{1, 2, 3, 4, 5}, completedParts)
	mu.Unlock()
	require.ElementsMatch(t, []int{1, 2}, resumed)
	_, statErr := os.Stat(filePath + rawdataS3CheckpointSuffix)
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

// 验证只写凭据（ListParts 返回 403）和断点过期（NoSuchUpload 404）均能正确处理。
func TestRawdataS3MultipartCheckpointFallbacks(t *testing.T) {
	const filename = "2026-12-14/gpt-6-astra/fallback.jsonl"
	const partSize = int64(32 << 20)
	const size = int64(rawdataS3MultipartThreshold) + (4 << 20) // 68 MiB -> 3 parts at 32 MiB
	filePath := filepath.Join(t.TempDir(), "fallback.jsonl")
	f, err := os.Create(filePath)
	require.NoError(t, err)
	require.NoError(t, f.Truncate(size))
	require.NoError(t, f.Close())

	var mu sync.Mutex
	listStatus := http.StatusForbidden
	createCalls := 0
	var putParts []int
	var lastUploadID string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			createCalls++
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, "<InitiateMultipartUploadResult><UploadId>up-new-%d</UploadId></InitiateMultipartUploadResult>", createCalls)
		case r.Method == http.MethodGet && q.Has("uploadId"):
			w.WriteHeader(listStatus)
			if listStatus == http.StatusNotFound {
				_, _ = fmt.Fprint(w, "<Error><Code>NoSuchUpload</Code></Error>")
			} else {
				_, _ = fmt.Fprint(w, "<Error><Code>AccessDenied</Code></Error>")
			}
		case r.Method == http.MethodPut:
			partNum, _ := strconv.Atoi(q.Get("partNumber"))
			putParts = append(putParts, partNum)
			lastUploadID = q.Get("uploadId")
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("ETag", fmt.Sprintf("\"etag-%d\"", partNum))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && q.Has("uploadId"):
			lastUploadID = q.Get("uploadId")
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprint(w, "<CompleteMultipartUploadResult><ETag>done</ETag></CompleteMultipartUploadResult>")
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	client, err := newS3Client(t.Context(), s3ClientParams{
		Endpoint: server.URL, Region: "auto", AccessKeyID: "test", SecretAccessKey: "test",
		ForcePathStyle: true, HTTPClient: server.Client(),
	})
	require.NoError(t, err)
	store := &rawdataS3Store{
		client: client, endpoint: server.URL, bucket: "bucket", prefix: "raw", partSize: partSize,
	}

	// 场景 A：仅写权限（ListParts 返 403），依据本地记录的 Parts 跳过分片 1、2。
	require.NoError(t, saveMultipartCheckpoint(filePath+rawdataS3CheckpointSuffix, &rawdataMultipartCheckpoint{
		Endpoint: server.URL, Bucket: "bucket", Key: "raw/" + filename,
		Checksum: "sum-2", Size: size, PartSize: partSize, UploadID: "up-saved",
		Parts: map[int]string{1: "\"etag-1\"", 2: "\"etag-2\""},
	}))
	require.NoError(t, store.Upload(t.Context(), filename, filePath, "sum-2"))
	mu.Lock()
	require.Equal(t, 0, createCalls)
	require.Equal(t, []int{3}, putParts)
	require.Equal(t, "up-saved", lastUploadID)
	putParts = nil
	listStatus = http.StatusNotFound
	mu.Unlock()

	// 场景 B：服务端分片已过期（NoSuchUpload 404），应删除旧断点并重建 UploadId 上传全部分片。
	require.NoError(t, saveMultipartCheckpoint(filePath+rawdataS3CheckpointSuffix, &rawdataMultipartCheckpoint{
		Endpoint: server.URL, Bucket: "bucket", Key: "raw/" + filename,
		Checksum: "sum-2", Size: size, PartSize: partSize, UploadID: "up-expired",
		Parts: map[int]string{1: "\"etag-1\""},
	}))
	require.NoError(t, store.Upload(t.Context(), filename, filePath, "sum-2"))
	mu.Lock()
	require.Equal(t, 1, createCalls)
	slices.Sort(putParts)
	require.Equal(t, []int{1, 2, 3}, putParts)
	require.Equal(t, "up-new-1", lastUploadID)
	mu.Unlock()
}

func TestRawdataS3ProbeDistinguishesListFailure(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		denied bool
	}{
		{http.StatusForbidden, "AccessDenied", true},
		{http.StatusForbidden, "SignatureDoesNotMatch", false},
		{http.StatusForbidden, "InvalidAccessKeyId", false},
		{http.StatusBadRequest, "ExpiredToken", false},
		{http.StatusNotFound, "NoSuchBucket", false},
		{http.StatusRequestTimeout, "RequestTimeout", false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut || r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>Not available</Message></Error>", tc.code)
			}))
			defer server.Close()
			client, err := newS3Client(t.Context(), s3ClientParams{Endpoint: server.URL, Region: "us-east-1", AccessKeyID: "test", SecretAccessKey: "test", ForcePathStyle: true, HTTPClient: server.Client()})
			require.NoError(t, err)
			store := &rawdataS3Store{client: client, bucket: "test-bucket", prefix: "raw"}
			caps := store.ProbeCapabilities(t.Context())
			require.False(t, caps.CanList)
			require.Equal(t, tc.denied, caps.Checked)
			_, _, err = store.List(t.Context(), "", 5, nil)
			require.Error(t, err)
			if tc.denied {
				require.ErrorIs(t, err, service.ErrRawdataS3Forbidden)
			} else {
				require.NotErrorIs(t, err, service.ErrRawdataS3Forbidden)
			}
			caps, err = store.Test(t.Context())
			require.NoError(t, err)
			require.True(t, caps.CanWrite)
			require.False(t, caps.CanList)
			require.Equal(t, tc.denied, caps.Checked)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			require.False(t, store.ProbeCapabilities(ctx).Checked)
		})
	}
}
