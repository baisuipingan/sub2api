package repository

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/google/uuid"
)

type rawdataS3Store struct {
	client    *s3.Client
	transport *http.Transport
	bucket    string
	prefix    string
}

func NewRawdataS3Store(ctx context.Context, cfg service.RawdataS3Config) (service.RawdataObjectStore, error) {
	transport := &http.Transport{
		DialContext:         rawdataS3Dial,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     45 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
		// 适配 256 MiB 大文件单次上传后对象存储落盘校验的响应头等待时长
		ResponseHeaderTimeout: 120 * time.Second,
	}
	httpClient := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	client, err := newS3Client(ctx, s3ClientParams{
		Endpoint: cfg.Endpoint, Region: cfg.Region, AccessKeyID: cfg.AccessKeyID,
		SecretAccessKey: cfg.SecretAccessKey, ForcePathStyle: cfg.ForcePathStyle,
		HTTPClient: httpClient, IgnoreConfiguredEndpoint: true,
	})
	if err != nil {
		return nil, err
	}
	return &rawdataS3Store{client: client, transport: transport, bucket: cfg.Bucket, prefix: cfg.Prefix}, nil
}

func (s *rawdataS3Store) Close() {
	s.transport.CloseIdleConnections()
}

func (s *rawdataS3Store) Upload(ctx context.Context, filename, filePath, checksum string) error {
	file, err := os.Open(filePath)
	if err != nil {
		return errors.New("spool_file_unavailable")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return errors.New("spool_file_unavailable")
	}
	contentType := "application/json"
	if strings.HasSuffix(filename, ".zip") {
		contentType = "application/zip"
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(path.Join(s.prefix, filename)),
		Body: file, ContentLength: aws.Int64(info.Size()), ContentType: aws.String(contentType),
		Metadata: map[string]string{"sha256": checksum},
	})
	if err != nil {
		if rawdataS3UploadRejected(err) {
			return rawdata.ErrUploadRejected
		}
		return errors.New("s3_put_object_failed")
	}
	return nil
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
	caps := service.RawdataS3Capabilities{Checked: true}
	deleteCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	_, delErr := s.client.DeleteObject(deleteCtx, &s3.DeleteObjectInput{Bucket: bucket, Key: key})
	cancel()
	caps.CanDelete = delErr == nil || rawdataS3IsNotFound(delErr)

	listCtx, listCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	caps.CanList = s.probeList(listCtx)
	listCancel()
	return caps, nil
}

// ProbeCapabilities 在不向存储桶写入任何对象的前提下探测当前凭据的列举与删除权限。
func (s *rawdataS3Store) ProbeCapabilities(ctx context.Context) service.RawdataS3Capabilities {
	caps := service.RawdataS3Capabilities{Checked: true}
	caps.CanList = s.probeList(ctx)

	// 对不存在的探测键发起幂等 DeleteObject：有删权限返回 204/404，无删权限返回 403 AccessDenied
	probeKey := path.Join(s.prefix, ".probe", "permission-check")
	_, delErr := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(probeKey),
	})
	caps.CanDelete = delErr == nil || rawdataS3IsNotFound(delErr)
	return caps
}

func (s *rawdataS3Store) probeList(ctx context.Context) bool {
	input := &s3.ListObjectsV2Input{
		Bucket:  aws.String(s.bucket),
		MaxKeys: aws.Int32(1),
	}
	if p := s.listPrefix(); p != "" {
		input.Prefix = aws.String(p)
	}
	_, err := s.client.ListObjectsV2(ctx, input)
	return err == nil
}

func (s *rawdataS3Store) listPrefix() string {
	trimmed := strings.Trim(strings.TrimSpace(s.prefix), "/")
	if trimmed == "" {
		return ""
	}
	return trimmed + "/"
}

// List 列举当前前缀下所有 .json / .zip 批次对象（自动跳过 .probe/ 与子目录），按修改时间倒序返回。
func (s *rawdataS3Store) List(ctx context.Context, limit int) ([]service.RawdataS3Object, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	prefix := s.listPrefix()
	objects := make([]service.RawdataS3Object, 0)
	var token *string
	for len(objects) < limit {
		input := &s3.ListObjectsV2Input{
			Bucket:            aws.String(s.bucket),
			MaxKeys:           aws.Int32(int32(min(1000, max(100, limit)))),
			ContinuationToken: token,
		}
		if prefix != "" {
			input.Prefix = aws.String(prefix)
		}
		out, err := s.client.ListObjectsV2(ctx, input)
		if err != nil {
			if rawdataS3IsForbidden(err) {
				return nil, service.ErrRawdataS3Forbidden
			}
			return nil, err
		}
		for _, item := range out.Contents {
			key := aws.ToString(item.Key)
			rel := strings.TrimPrefix(key, prefix)
			if !validRawdataS3Filename(rel) {
				continue
			}
			var modified time.Time
			if item.LastModified != nil {
				modified = item.LastModified.UTC()
			}
			objects = append(objects, service.RawdataS3Object{
				Key:          key,
				Filename:     rel,
				Bytes:        aws.ToInt64(item.Size),
				LastModified: modified,
			})
			if len(objects) >= limit {
				break
			}
		}
		if !aws.ToBool(out.IsTruncated) || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}
	slices.SortFunc(objects, func(a, b service.RawdataS3Object) int {
		return b.LastModified.Compare(a.LastModified)
	})
	return objects, nil
}

// Delete 删除当前前缀下指定的 .json / .zip 批次对象。
func (s *rawdataS3Store) Delete(ctx context.Context, filename string) error {
	if !validRawdataS3Filename(filename) {
		return errors.New("invalid rawdata s3 filename")
	}
	key := path.Join(s.prefix, filename)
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

func validRawdataS3Filename(name string) bool {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || name == "." || name == ".." {
		return false
	}
	return strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".zip")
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
