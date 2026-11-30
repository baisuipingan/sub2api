package repository

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const privateStorageTargetLock int64 = 7_505_001_000_000_000

func NewPrivateStorageTargetLocker(db *sql.DB) service.PrivateStorageTargetLocker {
	return func(ctx context.Context) (func(), error) {
		if db.Stats().MaxOpenConnections == 1 {
			return nil, errors.New("private storage locking requires at least two PostgreSQL connections")
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return nil, err
			}
			var locked bool
			err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock($1)", privateStorageTargetLock).Scan(&locked)
			if err == nil && locked {
				return func() { _ = tx.Rollback() }, nil
			}
			_ = tx.Rollback()
			if err != nil {
				return nil, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-ticker.C:
			}
		}
	}
}

func lockPrivateObjectCleanup(ctx context.Context, db *sql.DB, key int64) (func(), error) {
	if db.Stats().MaxOpenConnections == 1 {
		return nil, errors.New("private object cleanup locking requires at least two PostgreSQL connections")
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		conn, err := db.Conn(ctx)
		if err != nil {
			return nil, err
		}
		var acquired bool
		err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&acquired)
		if err == nil && acquired {
			var once sync.Once
			return func() {
				once.Do(func() {
					unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					if _, unlockErr := conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", key); unlockErr != nil {
						_ = conn.Raw(func(any) error { return driver.ErrBadConn })
					}
					_ = conn.Close()
				})
			}, nil
		}
		_ = conn.Close()
		if err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

type privateS3Store struct {
	client *s3.Client
	bucket string
}

func NewPrivateObjectStoreFactory() service.PrivateObjectStoreFactory {
	return func(ctx context.Context, cfg *config.ImageStorageConfig) (service.PrivateObjectStore, error) {
		client, err := newS3Client(ctx, s3ClientParams{
			Endpoint: cfg.Endpoint, Region: cfg.Region, AccessKeyID: cfg.AccessKeyID,
			SecretAccessKey: cfg.SecretAccessKey, ForcePathStyle: cfg.ForcePathStyle,
		})
		if err != nil {
			return nil, err
		}
		return &privateS3Store{client: client, bucket: cfg.Bucket}, nil
	}
}

func (s *privateS3Store) Put(ctx context.Context, key, contentType string, data []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: bytes.NewReader(data), ContentType: &contentType,
	})
	return err
}

func (s *privateS3Store) PutAttachment(ctx context.Context, key, name string, data []byte) error {
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: bytes.NewReader(data),
		ContentType: aws.String("application/octet-stream"), ContentDisposition: &disposition,
	})
	return err
}

func (s *privateS3Store) Get(ctx context.Context, key string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 || maxBytes == math.MaxInt64 {
		return nil, service.ErrPrivateObjectInvalid
	}
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		var api smithy.APIError
		if errors.As(err, &api) && (api.ErrorCode() == "NoSuchKey" || api.ErrorCode() == "NotFound") {
			return nil, service.ErrPrivateObjectNotFound
		}
		return nil, err
	}
	defer func() { _ = result.Body.Close() }()
	if result.ContentLength != nil && *result.ContentLength > maxBytes {
		return nil, service.ErrPrivateObjectInvalid
	}
	data, err := io.ReadAll(io.LimitReader(result.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, service.ErrPrivateObjectInvalid
	}
	return data, nil
}

func (s *privateS3Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key})
	return err
}

func (s *privateS3Store) PresignGet(ctx context.Context, key string, expiry time.Duration) (string, error) {
	result, err := s3.NewPresignClient(s.client).PresignGetObject(ctx,
		&s3.GetObjectInput{Bucket: &s.bucket, Key: &key}, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", err
	}
	return result.URL, nil
}

func (s *privateS3Store) VerifyPrivateRead(ctx context.Context, key, signedURL string, expected []byte) error {
	anonymous := s3.New(s.client.Options(), func(options *s3.Options) {
		options.Credentials = aws.AnonymousCredentials{}
	})
	plain, err := anonymous.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err == nil {
		_ = plain.Body.Close()
		return errors.New("storage object is readable without authorization")
	}
	var status *smithyhttp.ResponseError
	if !errors.As(err, &status) || !privateReadDenied(status.HTTPStatusCode(), s.client.Options().BaseEndpoint, err) {
		return fmt.Errorf("anonymous storage read could not be verified: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
	if err != nil {
		return errors.New("storage signed read URL is invalid")
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("storage endpoint could not be reached by signed URL")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("storage signed URL returned HTTP %d", response.StatusCode)
	}
	actual, err := io.ReadAll(io.LimitReader(response.Body, int64(len(expected)+1)))
	if err != nil || !bytes.Equal(actual, expected) {
		return errors.New("storage signed URL returned unexpected content")
	}
	return nil
}

func privateReadDenied(status int, endpoint *string, err error) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return true
	case http.StatusBadRequest:
		// R2 rejects requests without an Authorization header with this S3 error.
		var api smithy.APIError
		return endpoint != nil && isR2S3Endpoint(*endpoint) && errors.As(err, &api) &&
			api.ErrorCode() == "InvalidArgument" && api.ErrorMessage() == "Authorization"
	default:
		return false
	}
}

func isR2S3Endpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	account, ok := strings.CutSuffix(strings.ToLower(u.Hostname()), ".r2.cloudflarestorage.com")
	if !ok {
		return false
	}
	if id, jurisdiction, hasJurisdiction := strings.Cut(account, "."); hasJurisdiction {
		switch jurisdiction {
		case "eu", "us", "fedramp":
			account = id
		default:
			return false
		}
	}
	return len(account) == 32 && strings.Trim(account, "0123456789abcdef") == ""
}

func (s *privateS3Store) PresignOfficePut(ctx context.Context, key, mime string, size int64, checksum string, createOnly bool, expiry time.Duration) (string, http.Header, error) {
	input := &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, ContentType: &mime, ContentLength: &size, ContentMD5: &checksum,
	}
	if createOnly {
		input.IfNoneMatch = aws.String("*")
	}
	result, err := s3.NewPresignClient(s.client).PresignPutObject(ctx, input, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", nil, err
	}
	headers := result.SignedHeader.Clone()
	headers.Del("Host")
	if headers.Get("Content-MD5") != checksum {
		return "", nil, fmt.Errorf("office upload checksum missing from signed headers")
	}
	headers.Set("Content-Type", mime)
	return result.URL, headers, nil
}
