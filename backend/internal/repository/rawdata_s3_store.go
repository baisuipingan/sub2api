package repository

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

const (
	rawdataS3MultipartThreshold = 64 << 20
	rawdataS3PartSize           = 64 << 20
	rawdataS3MinPartSize        = 5 << 20
	rawdataS3PartConcurrency    = rawdata.DefaultUploadConcurrency
	rawdataS3MaxParts           = 10_000
	rawdataS3MaxKeyBytes        = 1024
	rawdataS3RetryMaxAttempts   = 8
	rawdataS3RetryMaxBackoff    = 30 * time.Second
	rawdataS3CheckpointSuffix   = ".s3upload.json"
)

type rawdataS3Store struct {
	client      *s3.Client
	transport   *http.Transport
	endpoint    string
	bucket      string
	prefix      string
	partSize    int64 // 非零时覆盖默认分片大小，仅供测试构造小分片场景
	concurrency int   // 非零时覆盖默认并发度，仅供测试校验并发上限
}

// newRawdataS3Retryer 为 10GB 级分片上传构造自适应限流重试器，遇 503/SlowDown 时跨分片协程自动降频并指数退避。
func newRawdataS3Retryer() aws.Retryer {
	return retry.NewAdaptiveMode(func(o *retry.AdaptiveModeOptions) {
		o.StandardOptions = append(o.StandardOptions, func(so *retry.StandardOptions) {
			so.MaxAttempts = rawdataS3RetryMaxAttempts
			so.MaxBackoff = rawdataS3RetryMaxBackoff
		})
	})
}

func NewRawdataS3Store(ctx context.Context, cfg service.RawdataS3Config) (service.RawdataObjectStore, error) {
	// 解析管理员配置的上传并发数（越界或未设时回退安全默认值 2），并使连接池大小与之匹配。
	concurrency := rawdataS3PartConcurrency
	if cfg.UploadConcurrency >= 1 && cfg.UploadConcurrency <= rawdata.MaxUploadConcurrency {
		concurrency = cfg.UploadConcurrency
	}
	transport := &http.Transport{
		DialContext: rawdataS3Dial,
		// Use HTTP/1.1 so each part gets its own TCP connection. Over HTTP/2 all
		// parts share one stream window and measured ~6x slower against nginx.
		ForceAttemptHTTP2:   false,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		MaxIdleConns:        concurrency,
		MaxIdleConnsPerHost: concurrency,
		IdleConnTimeout:     45 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
		// Allow the object store to verify uploaded bytes before responding.
		ResponseHeaderTimeout: 120 * time.Second,
	}
	httpClient := &http.Client{
		Transport:     rawdataProgressTransport{base: transport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	client, err := newS3Client(ctx, s3ClientParams{
		Endpoint: cfg.Endpoint, Region: cfg.Region, AccessKeyID: cfg.AccessKeyID,
		SecretAccessKey: cfg.SecretAccessKey, ForcePathStyle: cfg.ForcePathStyle,
		HTTPClient: httpClient, IgnoreConfiguredEndpoint: true, Retryer: newRawdataS3Retryer,
	})
	if err != nil {
		return nil, err
	}
	return &rawdataS3Store{
		client: client, transport: transport, endpoint: cfg.Endpoint, bucket: cfg.Bucket, prefix: cfg.Prefix,
		concurrency: concurrency,
	}, nil
}

func (s *rawdataS3Store) Close() {
	s.transport.CloseIdleConnections()
}

type rawdataS3Part struct {
	index  int
	length int64
}

type rawdataS3PartKey struct{}

// withRawdataS3Part marks a request as carrying one part of a batch upload.
func withRawdataS3Part(ctx context.Context, index int, length int64) context.Context {
	return context.WithValue(ctx, rawdataS3PartKey{}, rawdataS3Part{index: index, length: length})
}

// rawdataProgressTransport counts upload bytes as the HTTP transport sends
// them. The SDK reads a body earlier to sign or checksum it; only the reads
// made here go to the network. Each attempt restarts its part from zero, so a
// retried part is not counted twice.
type rawdataProgressTransport struct {
	base http.RoundTripper
}

func (t rawdataProgressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	part, ok := req.Context().Value(rawdataS3PartKey{}).(rawdataS3Part)
	if !ok || req.Body == nil || req.Body == http.NoBody {
		return t.base.RoundTrip(req)
	}
	rawdata.ReportUploadProgress(req.Context(), part.index, 0)
	counted := req.Clone(req.Context())
	counted.Body = &rawdataProgressBody{ReadCloser: req.Body, ctx: req.Context(), part: part}
	return t.base.RoundTrip(counted)
}

type rawdataProgressBody struct {
	io.ReadCloser
	ctx  context.Context
	part rawdataS3Part
	sent int64
}

func (b *rawdataProgressBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.sent += int64(n)
		// Chunked signing adds framing bytes; progress never exceeds the part.
		rawdata.ReportUploadProgress(b.ctx, b.part.index, min(b.sent, b.part.length))
	}
	return n, err
}

func (s *rawdataS3Store) Upload(ctx context.Context, filename, filePath, checksum string) error {
	key, ok := s.objectKey(filename)
	if !ok {
		return rawdata.ErrUploadRejected
	}
	file, err := os.Open(filePath)
	if err != nil {
		return errors.New("spool_file_unavailable")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return errors.New("spool_file_unavailable")
	}
	contentType := "application/json"
	switch path.Ext(filename) {
	case ".zip":
		contentType = "application/zip"
	case ".jsonl":
		contentType = "application/x-ndjson"
	}
	bucket := aws.String(s.bucket)
	metadata := map[string]string{"sha256": checksum}
	if info.Size() >= rawdataS3MultipartThreshold {
		err = s.uploadMultipart(ctx, file, filePath, info.Size(), checksum, bucket, aws.String(key), aws.String(contentType), metadata)
	} else {
		_, err = s.client.PutObject(withRawdataS3Part(ctx, 0, info.Size()), &s3.PutObjectInput{
			Bucket: bucket, Key: aws.String(key), Body: file, ContentLength: aws.Int64(info.Size()),
			ContentType: aws.String(contentType), Metadata: metadata,
		})
		if err == nil {
			rawdata.ReportUploadProgress(ctx, 0, info.Size())
		}
	}
	if err != nil {
		reason := rawdataS3Failure(err)
		slog.Warn("rawdata.s3_request_failed", "reason", reason)
		if rawdataS3UploadRejected(err) {
			return rawdata.ErrUploadRejected
		}
		return rawdata.NewUploadFailureError(reason, err)
	}
	return nil
}

// rawdataMultipartCheckpoint 记录大文件分片上传的持久化断点信息，确保遇瞬时失败、限流或重启后可接着已传分片继续上传。
type rawdataMultipartCheckpoint struct {
	Endpoint string         `json:"endpoint"`
	Bucket   string         `json:"bucket"`
	Key      string         `json:"key"`
	Checksum string         `json:"checksum"`
	Size     int64          `json:"size"`
	PartSize int64          `json:"part_size"`
	UploadID string         `json:"upload_id"`
	Parts    map[int]string `json:"parts,omitempty"`
}

func (s *rawdataS3Store) effectivePartSize(size int64) int64 {
	base := int64(rawdataS3PartSize)
	if s.partSize > 0 {
		base = s.partSize
	}
	return max(base, (size-1)/rawdataS3MaxParts+1)
}

func (s *rawdataS3Store) effectiveConcurrency() int {
	if s.concurrency > 0 {
		return s.concurrency
	}
	return rawdataS3PartConcurrency
}

func (s *rawdataS3Store) matchesCheckpoint(cp *rawdataMultipartCheckpoint, key, checksum string, size int64) bool {
	if cp == nil || cp.UploadID == "" || cp.PartSize < rawdataS3MinPartSize {
		return false
	}
	if cp.Endpoint != s.endpoint || cp.Bucket != s.bucket || cp.Key != key || cp.Checksum != checksum || cp.Size != size {
		return false
	}
	return (size-1)/cp.PartSize+1 <= rawdataS3MaxParts
}

func loadMultipartCheckpoint(checkpointPath string) (*rawdataMultipartCheckpoint, error) {
	data, err := os.ReadFile(checkpointPath)
	if err != nil {
		return nil, err
	}
	var cp rawdataMultipartCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return nil, err
	}
	if cp.Parts == nil {
		cp.Parts = make(map[int]string)
	}
	return &cp, nil
}

func saveMultipartCheckpoint(checkpointPath string, cp *rawdataMultipartCheckpoint) error {
	payload, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	dir := filepath.Dir(checkpointPath)
	tmp, err := os.CreateTemp(dir, ".s3upload-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, checkpointPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (s *rawdataS3Store) listUploadedParts(ctx context.Context, bucket, key *string, uploadID string, totalSize, partSize int64) (map[int]string, error) {
	partCount := int((totalSize-1)/partSize + 1)
	uploaded := make(map[int]string)
	var marker *string
	for {
		out, err := s.client.ListParts(ctx, &s3.ListPartsInput{
			Bucket:           bucket,
			Key:              key,
			UploadId:         aws.String(uploadID),
			PartNumberMarker: marker,
		})
		if err != nil {
			return nil, err
		}
		for _, part := range out.Parts {
			num := int(aws.ToInt32(part.PartNumber))
			if num < 1 || num > partCount {
				continue
			}
			expectedLen := min(partSize, totalSize-int64(num-1)*partSize)
			etag := strings.TrimSpace(aws.ToString(part.ETag))
			if etag != "" && aws.ToInt64(part.Size) == expectedLen {
				uploaded[num] = etag
			}
		}
		if !aws.ToBool(out.IsTruncated) {
			break
		}
		next := aws.ToString(out.NextPartNumberMarker)
		if next == "" || next == aws.ToString(marker) {
			break
		}
		marker = aws.String(next)
	}
	return uploaded, nil
}

func (s *rawdataS3Store) uploadMultipart(ctx context.Context, file *os.File, filePath string, size int64, checksum string, bucket, key, contentType *string, metadata map[string]string) error {
	checkpointPath := filePath + rawdataS3CheckpointSuffix
	var cp *rawdataMultipartCheckpoint

	// 优先恢复同目标、同校验和的未完成分片断点；只有确认远端任务失效或目标变更时才重建。
	if loaded, err := loadMultipartCheckpoint(checkpointPath); err == nil {
		if s.matchesCheckpoint(loaded, aws.ToString(key), checksum, size) {
			remoteParts, listErr := s.listUploadedParts(ctx, bucket, key, loaded.UploadID, size, loaded.PartSize)
			switch {
			case listErr == nil:
				loaded.Parts = remoteParts
				cp = loaded
				if saveErr := saveMultipartCheckpoint(checkpointPath, cp); saveErr != nil {
					slog.Warn("rawdata.s3_checkpoint_save_failed", "error", saveErr)
				}
			case rawdataS3IsNoSuchUpload(listErr):
				_ = os.Remove(checkpointPath)
			case rawdataS3IsListUnsupported(listErr):
				// 仅授权写权限而无 ListParts 权限的桶，退回依据本地持久化的已传分片表继续续传。
				cp = loaded
			default:
				// 遭遇 503/超时等瞬时故障时保留本地断点，避免销毁已有分片进度。
				return fmt.Errorf("list uploaded parts: %w", listErr)
			}
		} else {
			_ = os.Remove(checkpointPath)
		}
	}

	if cp == nil {
		partSize := s.effectivePartSize(size)
		start, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
			Bucket: bucket, Key: key, ContentType: contentType, Metadata: metadata,
		})
		if err != nil {
			return fmt.Errorf("create multipart upload: %w", err)
		}
		uploadID := aws.ToString(start.UploadId)
		if uploadID == "" {
			return errors.New("s3 multipart response missing upload id")
		}
		cp = &rawdataMultipartCheckpoint{
			Endpoint: s.endpoint,
			Bucket:   s.bucket,
			Key:      aws.ToString(key),
			Checksum: checksum,
			Size:     size,
			PartSize: partSize,
			UploadID: uploadID,
			Parts:    make(map[int]string),
		}
		if saveErr := saveMultipartCheckpoint(checkpointPath, cp); saveErr != nil {
			slog.Warn("rawdata.s3_checkpoint_save_failed", "error", saveErr)
		}
	}

	partSize := cp.PartSize
	partCount := int((size-1)/partSize + 1)
	parts := make([]types.CompletedPart, partCount)
	var cpMu sync.Mutex

	// 对断点中确认已上传成功的分片，直接填入 CompletedPart 并上报续传进度基线，跳过重复传输。
	for index := range parts {
		partNum := index + 1
		if etag := cp.Parts[partNum]; etag != "" {
			offset := int64(index) * partSize
			length := min(partSize, size-offset)
			parts[index] = types.CompletedPart{PartNumber: aws.Int32(int32(partNum)), ETag: aws.String(etag)}
			rawdata.ReportUploadResumed(ctx, index, length)
		}
	}

	abortAndReset := func() {
		abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, _ = s.client.AbortMultipartUpload(abortCtx, &s3.AbortMultipartUploadInput{
			Bucket: bucket, Key: key, UploadId: aws.String(cp.UploadID),
		})
		_ = os.Remove(checkpointPath)
	}

	uploadIDPtr := aws.String(cp.UploadID)
	group, partCtx := errgroup.WithContext(ctx)
	group.SetLimit(s.effectiveConcurrency())
	for index := range parts {
		if parts[index].ETag != nil {
			continue
		}
		if partCtx.Err() != nil {
			break
		}
		group.Go(func() error {
			if err := partCtx.Err(); err != nil {
				return err
			}
			offset := int64(index) * partSize
			length := min(partSize, size-offset)
			partNumber := aws.Int32(int32(index + 1))
			out, err := s.client.UploadPart(withRawdataS3Part(partCtx, index, length), &s3.UploadPartInput{
				Bucket: bucket, Key: key, UploadId: uploadIDPtr, PartNumber: partNumber,
				Body: io.NewSectionReader(file, offset, length), ContentLength: aws.Int64(length),
			})
			if err != nil {
				return fmt.Errorf("upload part %d: %w", index+1, err)
			}
			etag := aws.ToString(out.ETag)
			if etag == "" {
				return fmt.Errorf("upload part %d: missing etag", index+1)
			}
			parts[index] = types.CompletedPart{PartNumber: partNumber, ETag: out.ETag}
			rawdata.ReportUploadProgress(ctx, index, length)

			cpMu.Lock()
			cp.Parts[index+1] = etag
			snapshotParts := maps.Clone(cp.Parts)
			cpSnapshot := *cp
			cpSnapshot.Parts = snapshotParts
			saveErr := saveMultipartCheckpoint(checkpointPath, &cpSnapshot)
			cpMu.Unlock()
			if saveErr != nil {
				slog.Warn("rawdata.s3_checkpoint_save_failed", "error", saveErr)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		if rawdataS3IsNoSuchUpload(err) {
			_ = os.Remove(checkpointPath)
		} else if rawdataS3ShouldAbortMultipart(err) {
			abortAndReset()
		}
		return err
	}
	if err := ctx.Err(); err != nil {
		// 暂停、发版重启或总超时取消时不调用 Abort，保留断点等待下次继续上传。
		return err
	}
	_, err := s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: key, UploadId: uploadIDPtr,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	})
	if err != nil {
		if rawdataS3IsNoSuchUpload(err) {
			_ = os.Remove(checkpointPath)
		} else if rawdataS3ShouldAbortMultipart(err) {
			abortAndReset()
		}
		return fmt.Errorf("complete multipart upload: %w", err)
	}
	_ = os.Remove(checkpointPath)
	return nil
}

func rawdataS3IsNoSuchUpload(err error) bool {
	var apiError smithy.APIError
	if errors.As(err, &apiError) && apiError.ErrorCode() == "NoSuchUpload" {
		return true
	}
	var responseError *smithyhttp.ResponseError
	return errors.As(err, &responseError) && responseError.HTTPStatusCode() == http.StatusNotFound
}

func rawdataS3IsListUnsupported(err error) bool {
	var responseError *smithyhttp.ResponseError
	if !errors.As(err, &responseError) {
		return false
	}
	switch responseError.HTTPStatusCode() {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	default:
		return false
	}
}

// rawdataS3ShouldAbortMultipart 判断错误是否属于不可恢复/拒绝类分片错误；503、限流、网络抖动与取消均保留断点等待续传。
func rawdataS3ShouldAbortMultipart(err error) bool {
	if rawdataS3UploadRejected(err) {
		return true
	}
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "InvalidPart", "InvalidPartOrder", "EntityTooSmall", "EntityTooLarge":
			return true
		}
	}
	return false
}

func rawdataS3Failure(err error) string {
	var responseError *smithyhttp.ResponseError
	if errors.As(err, &responseError) {
		return fmt.Sprintf("s3_upload_http_%d", responseError.HTTPStatusCode())
	}
	if errors.Is(err, context.Canceled) {
		return "s3_upload_cancelled"
	}
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkError) && networkError.Timeout() {
		return "s3_upload_timeout"
	}
	return "s3_upload_failed"
}

func rawdataS3UploadRejected(err error) bool {
	var responseError *smithyhttp.ResponseError
	if !errors.As(err, &responseError) {
		return false
	}
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "RequestTimeout", "RequestTimeoutException", "OperationAborted", "SlowDown",
			"Throttling", "ThrottlingException", "TooManyRequestsException":
			return false
		}
	}
	switch responseError.HTTPStatusCode() {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return true
	default:
		return false
	}
}

func (s *rawdataS3Store) Test(ctx context.Context) (service.RawdataS3Capabilities, error) {
	bucket := aws.String(s.bucket)
	key := aws.String(path.Join(s.prefix, ".probe", uuid.NewString()+".json"))
	payload := []byte(`{"probe":"sub2api-rawdata"}`)
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: bucket, Key: key, Body: bytes.NewReader(payload),
		ContentLength: aws.Int64(int64(len(payload))), ContentType: aws.String("application/json"),
	})
	if err != nil {
		return service.RawdataS3Capabilities{}, err
	}
	// 只写凭据允许无删除/列举权限，探测结果仅用于前端决定是否置灰删除和展示远端列表
	caps := service.RawdataS3Capabilities{CanWrite: true}
	deleteCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	_, delErr := s.client.DeleteObject(deleteCtx, &s3.DeleteObjectInput{Bucket: bucket, Key: key})
	cancel()
	caps.CanDelete = delErr == nil || rawdataS3IsNotFound(delErr)

	listCtx, listCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	caps.CanList, caps.Checked = s.probeList(listCtx)
	listCancel()
	return caps, nil
}

// ProbeCapabilities 在不向存储桶写入任何对象的前提下探测当前凭据的列举与删除权限。
func (s *rawdataS3Store) ProbeCapabilities(ctx context.Context) service.RawdataS3Capabilities {
	var caps service.RawdataS3Capabilities
	caps.CanList, caps.Checked = s.probeList(ctx)
	if !caps.Checked || ctx.Err() != nil {
		return caps
	}

	// 对不存在的探测键发起幂等 DeleteObject：有删权限返回 204/404，无删权限返回 403 AccessDenied
	probeKey := path.Join(s.prefix, ".probe", "permission-check")
	_, delErr := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(probeKey),
	})
	caps.CanDelete = delErr == nil || rawdataS3IsNotFound(delErr)
	return caps
}

// A timeout, cancellation or authentication failure says nothing about the
// ListBucket policy. Only a completed listing or an explicit denial is conclusive.
func (s *rawdataS3Store) probeList(ctx context.Context) (allowed, checked bool) {
	input := &s3.ListObjectsV2Input{
		Bucket:  aws.String(s.bucket),
		MaxKeys: aws.Int32(1),
	}
	if p := s.listPrefix(); p != "" {
		input.Prefix = aws.String(p)
	}
	_, err := s.client.ListObjectsV2(ctx, input)
	if ctx.Err() != nil {
		return false, false
	}
	return err == nil, err == nil || rawdataS3ListDenied(err)
}

func (s *rawdataS3Store) listPrefix() string {
	trimmed := strings.Trim(strings.TrimSpace(s.prefix), "/")
	if trimmed == "" {
		return ""
	}
	return trimmed + "/"
}

func (s *rawdataS3Store) DownloadURL(ctx context.Context, filename string) (string, error) {
	key, ok := s.objectKey(filename)
	if !ok {
		return "", service.ErrRawdataS3ObjectNotFound
	}
	bucket := aws.String(s.bucket)
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: bucket, Key: aws.String(key)})
	if rawdataS3IsForbidden(err) {
		return "", service.ErrRawdataS3Forbidden
	}
	if rawdataS3IsNotFound(err) {
		return "", service.ErrRawdataS3ObjectNotFound
	}
	if err != nil {
		return "", err
	}
	attachment := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(filename)})
	signed, err := s3.NewPresignClient(s.client).PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: bucket, Key: aws.String(key),
		ResponseContentDisposition: aws.String(attachment),
		ResponseCacheControl:       aws.String("private, no-store"),
	}, s3.WithPresignExpires(5*time.Minute))
	if err != nil {
		return "", err
	}
	return signed.URL, nil
}

// List 返回当前前缀下最近修改的原始数据文件（含旧批次和按日期与模型归档的 JSONL），最新在前。
// under 是相对前缀的键前缀（日期或日期/模型目录），keep 按相对键筛选；truncated 表示匹配数超过 limit。
func (s *rawdataS3Store) List(ctx context.Context, under string, limit int, keep func(string) bool) ([]service.RawdataS3Object, bool, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	prefix := s.listPrefix()
	objects := make([]service.RawdataS3Object, 0, limit)
	truncated := false
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket), Prefix: aws.String(prefix + under), MaxKeys: aws.Int32(1000),
	}, func(options *s3.ListObjectsV2PaginatorOptions) { options.StopOnDuplicateToken = true })
	for pages.HasMorePages() {
		out, err := pages.NextPage(ctx)
		if err != nil {
			if rawdataS3ListDenied(err) {
				return nil, false, service.ErrRawdataS3Forbidden
			}
			return nil, false, err
		}
		for _, item := range out.Contents {
			key := aws.ToString(item.Key)
			rel, matches := strings.CutPrefix(key, prefix)
			if !matches || len(key) > rawdataS3MaxKeyBytes || !validRawdataS3Filename(rel) || keep != nil && !keep(rel) {
				continue
			}
			var modified time.Time
			if item.LastModified != nil {
				modified = item.LastModified.UTC()
			}
			day, model := rawdata.ParseObjectKey(rel)
			objects = append(objects, service.RawdataS3Object{
				Key:          key,
				Filename:     rel,
				Date:         day,
				Model:        model,
				Bytes:        aws.ToInt64(item.Size),
				LastModified: modified,
			})
		}
		// S3 lists by key. Keep the newest objects across every page with
		// bounded memory, including when date folders sort oldest first.
		slices.SortFunc(objects, func(a, b service.RawdataS3Object) int {
			if latest := b.LastModified.Compare(a.LastModified); latest != 0 {
				return latest
			}
			return strings.Compare(a.Key, b.Key)
		})
		if len(objects) > limit {
			truncated = true
			objects = objects[:limit]
		}
	}
	return objects, truncated, nil
}

// Delete 删除当前前缀下的指定原始数据文件，参数为前缀相对路径。
func (s *rawdataS3Store) Delete(ctx context.Context, filename string) error {
	key, ok := s.objectKey(filename)
	if !ok {
		return errors.New("invalid rawdata s3 filename")
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err == nil || rawdataS3IsNotFound(err) {
		return nil
	}
	if rawdataS3IsForbidden(err) {
		return service.ErrRawdataS3Forbidden
	}
	return err
}

func (s *rawdataS3Store) objectKey(filename string) (string, bool) {
	key := s.listPrefix() + filename
	return key, len(key) <= rawdataS3MaxKeyBytes && validRawdataS3Filename(filename)
}

func validRawdataS3Filename(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	if strings.Contains(name, "\\") {
		return false
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	date, remainder, nested := strings.Cut(name, "/")
	if !nested {
		return strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".zip")
	}
	model, filename, ok := strings.Cut(remainder, "/")
	if !ok || len(date) != len(time.DateOnly) || !strings.HasSuffix(filename, ".jsonl") {
		return false
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return false
	}
	return validRawdataS3Segment(model) && validRawdataS3Segment(strings.TrimSuffix(filename, ".jsonl"))
}

func validRawdataS3Segment(segment string) bool {
	if segment == "" || segment == "." || segment == ".." {
		return false
	}
	for _, ch := range segment {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') &&
			(ch < '0' || ch > '9') && !strings.ContainsRune("._-~", ch) {
			return false
		}
	}
	return true
}

// An S3-compatible endpoint may return a plain 403. If the service provides
// an error code, distinguish policy denials from expired or invalid credentials.
func rawdataS3ListDenied(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "AccessDenied", "Forbidden", "AllAccessDisabled":
			return true
		case "", "UnknownError":
		default:
			return false
		}
	}
	var responseError *smithyhttp.ResponseError
	return errors.As(err, &responseError) && responseError.HTTPStatusCode() == http.StatusForbidden
}

func rawdataS3IsForbidden(err error) bool {
	if err == nil {
		return false
	}
	var responseError *smithyhttp.ResponseError
	if errors.As(err, &responseError) {
		if responseError.HTTPStatusCode() == http.StatusForbidden || responseError.HTTPStatusCode() == http.StatusUnauthorized {
			return true
		}
	}
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "AccessDenied", "UnauthorizedAccess", "SignatureDoesNotMatch", "InvalidAccessKeyId":
			return true
		}
	}
	return false
}

func rawdataS3IsNotFound(err error) bool {
	if err == nil {
		return false
	}
	var responseError *smithyhttp.ResponseError
	if errors.As(err, &responseError) && responseError.HTTPStatusCode() == http.StatusNotFound {
		return true
	}
	var apiError smithy.APIError
	if errors.As(err, &apiError) && apiError.ErrorCode() == "NoSuchKey" {
		return true
	}
	return false
}

func rawdataS3Dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	privateAllowed := service.RawdataS3PrivateHostAllowed(host)
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	result := errors.New("s3 endpoint resolved to a disallowed address")
	for _, candidate := range ips {
		ip, ok := netip.AddrFromSlice(candidate.IP)
		if !ok || !rawdataS3AddressAllowed(ip.Unmap(), privateAllowed) {
			continue
		}
		var conn net.Conn
		conn, result = dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if result == nil {
			return conn, nil
		}
	}
	return nil, result
}

var rawdataCGNAT = netip.MustParsePrefix("100.64.0.0/10")

func rawdataS3AddressAllowed(ip netip.Addr, privateAllowed bool) bool {
	if !ip.IsGlobalUnicast() || rawdataCGNAT.Contains(ip) {
		return false
	}
	return privateAllowed || !ip.IsPrivate()
}
