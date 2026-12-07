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
		DialContext:           rawdataS3Dial,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       45 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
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
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(path.Join(s.prefix, filename)),
		Body: file, ContentLength: aws.Int64(info.Size()), ContentType: aws.String("application/json"),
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

func (s *rawdataS3Store) Test(ctx context.Context) error {
	bucket := aws.String(s.bucket)
	key := aws.String(path.Join(s.prefix, ".probe", uuid.NewString()+".json"))
	payload := []byte(`{"probe":"sub2api-rawdata"}`)
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: bucket, Key: key, Body: bytes.NewReader(payload),
		ContentLength: aws.Int64(int64(len(payload))), ContentType: aws.String("application/json"),
	})
	if err != nil {
		return err
	}
	// A writer-only credential need not be able to delete objects. Bucket
	// lifecycle rules can remove probe objects under this reserved prefix.
	deleteCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, _ = s.client.DeleteObject(deleteCtx, &s3.DeleteObjectInput{Bucket: bucket, Key: key})
	return nil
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
