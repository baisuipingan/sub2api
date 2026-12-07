package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"golang.org/x/net/html"
)

const (
	NativeWebReadMaxURLBytes  = 4096
	NativeWebReadMaxTextSize  = 32 << 10
	NativeWebReadMaxPerMinute = 30
	officeWebReadMaxTextSize  = 64 << 10
	nativeWebReadMaxTextRunes = 8_000
	nativeWebReadMaxActive    = 12
	nativeWebReadTimeout      = 25 * time.Second
)

var (
	ErrNativeWebReadInvalid   = infraerrors.BadRequest("WEB_READ_INVALID", "The page URL or operation ID is invalid")
	ErrNativeWebReadKey       = infraerrors.Forbidden("WEB_READ_KEY_UNAVAILABLE", "An active API key owned by your account is required")
	ErrNativeWebReadNotFound  = infraerrors.NotFound("WEB_READ_NOT_FOUND", "Page read operation not found")
	ErrNativeWebReadConflict  = infraerrors.Conflict("WEB_READ_OPERATION_CONFLICT", "This operation ID is bound to another URL")
	ErrNativeWebReadCapacity  = infraerrors.TooManyRequests("WEB_READ_CAPACITY", "Page reading is busy. Retry using the same operation ID")
	ErrNativeWebReadRateLimit = infraerrors.TooManyRequests("WEB_READ_RATE_LIMITED", "This API key has reached the page reading limit")
	ErrNativeWebReadDisabled  = infraerrors.NotFound("WEB_READ_UNAVAILABLE", "Page reading is unavailable")
)

type NativeWebReadStatus string

const (
	NativeWebReadRunning   NativeWebReadStatus = "running"
	NativeWebReadSucceeded NativeWebReadStatus = "succeeded"
	NativeWebReadFailed    NativeWebReadStatus = "failed"
	NativeWebReadUnknown   NativeWebReadStatus = "unknown"
)

type NativeWebReadReceipt struct {
	OperationID string              `json:"operation_id"`
	Status      NativeWebReadStatus `json:"status"`
	URL         string              `json:"url,omitempty"`
	Text        string              `json:"text,omitempty"`
	ErrorCode   string              `json:"error_code,omitempty"`
	APIKeyID    int64               `json:"-"`
	Digest      []byte              `json:"-"`
}

type NativeWebReadRepository interface {
	Get(context.Context, int64, int64, string) (NativeWebReadReceipt, error)
	Purge(context.Context, int64, int64, string) error
	PurgeForUser(context.Context, int64, string) error
	Admit(ctx context.Context, userID, keyID, workbenchGroupID int64, operationID string, digest []byte) (NativeWebReadReceipt, bool, error)
	Finish(context.Context, int64, int64, string, []byte, NativeWebReadReceipt) (NativeWebReadReceipt, error)
	Cleanup(context.Context) (int64, error)
}

type NativeWebReadSettings interface {
	GetWorkbenchConfig(context.Context) (*WorkbenchConfig, error)
}

type NativeWebReadService struct {
	repo     NativeWebReadRepository
	settings NativeWebReadSettings
	readPage func(context.Context, string) (workbenchWebPage, error)
	ctx      context.Context
	cancel   context.CancelFunc
	slots    chan struct{}
	mu       sync.Mutex
	stopping bool
	wg       sync.WaitGroup
	cleanup  sync.WaitGroup
}

func ProvideNativeWebReadService(repo NativeWebReadRepository, settings NativeWebReadSettings) *NativeWebReadService {
	ctx, cancel := context.WithCancel(context.Background())
	service := &NativeWebReadService{repo: repo, settings: settings, readPage: readPublicWebPage,
		ctx: ctx, cancel: cancel, slots: make(chan struct{}, nativeWebReadMaxActive)}
	service.cleanup.Go(service.cleanupExpired)
	return service
}

// Submit admits one free page fetch and returns a durable receipt. Page reads
// are idempotent for the URL, user, key and operation UUID for 24 hours.
func (s *NativeWebReadService) Submit(ctx context.Context, userID, keyID, workbenchGroupID int64, purpose, operationID, rawURL string) (NativeWebReadReceipt, error) {
	if s.ctx.Err() != nil {
		return NativeWebReadReceipt{}, ErrNativeWebReadCapacity
	}
	if !validNativeWebReadKey(userID, keyID, workbenchGroupID, purpose) {
		return NativeWebReadReceipt{}, ErrNativeWebReadKey
	}
	if len(rawURL) > NativeWebReadMaxURLBytes || officeReadURL(rawURL) != nil {
		return NativeWebReadReceipt{}, ErrNativeWebReadInvalid
	}
	parsedID, err := parseNativeWebReadOperationID(operationID)
	if err != nil {
		return NativeWebReadReceipt{}, err
	}
	digest := sha256.Sum256([]byte(rawURL))
	prior, err := s.repo.Get(ctx, userID, keyID, parsedID)
	if err == nil {
		return nativeWebReadPrior(prior, keyID, digest[:])
	}
	if !errors.Is(err, ErrNativeWebReadNotFound) {
		return NativeWebReadReceipt{}, err
	}
	if s.settings == nil {
		return NativeWebReadReceipt{}, ErrNativeWebReadDisabled
	}
	settings, err := s.settings.GetWorkbenchConfig(ctx)
	if err != nil {
		return NativeWebReadReceipt{}, err
	}
	if settings == nil || !settings.ChatEnabled || !settings.BrowserNativeEnabled || !settings.SearchEnabled {
		return NativeWebReadReceipt{}, ErrNativeWebReadDisabled
	}
	if workbenchGroupID > 0 && settings.AgentGroupID != workbenchGroupID {
		return NativeWebReadReceipt{}, ErrOfficeRouteChanged
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return NativeWebReadReceipt{}, ErrNativeWebReadCapacity
	}
	prior, created, err := s.repo.Admit(ctx, userID, keyID, workbenchGroupID, parsedID, digest[:])
	if err != nil || !created {
		<-s.slots
		if err == nil {
			return nativeWebReadPrior(prior, keyID, digest[:])
		}
		return NativeWebReadReceipt{}, err
	}
	s.mu.Lock()
	if s.stopping || s.ctx.Err() != nil {
		s.mu.Unlock()
		<-s.slots
		stopped := NativeWebReadReceipt{OperationID: parsedID, Status: NativeWebReadFailed, ErrorCode: "WEB_READ_INTERRUPTED"}
		store, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.repo.Finish(store, userID, keyID, parsedID, digest[:], stopped)
	}
	s.wg.Go(func() {
		defer func() { <-s.slots }()
		s.run(userID, keyID, parsedID, rawURL, digest[:])
	})
	s.mu.Unlock()
	return prior, nil
}

func nativeWebReadPrior(prior NativeWebReadReceipt, keyID int64, digest []byte) (NativeWebReadReceipt, error) {
	if prior.APIKeyID != keyID || !equalNativeWebReadDigest(prior.Digest, digest) {
		return NativeWebReadReceipt{}, ErrNativeWebReadConflict
	}
	return prior, nil
}

func parseNativeWebReadOperationID(raw string) (string, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil || id.Version() != 4 || id.String() != raw {
		return "", ErrNativeWebReadInvalid
	}
	return id.String(), nil
}

func equalNativeWebReadDigest(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	return bytes.Equal(a, b)
}

func validNativeWebReadKey(userID, keyID, workbenchGroupID int64, purpose string) bool {
	return userID > 0 && keyID > 0 && workbenchGroupID >= 0 &&
		(workbenchGroupID > 0) == (purpose == APIKeyPurposeWorkbench)
}

func (s *NativeWebReadService) Get(ctx context.Context, userID, keyID, workbenchGroupID int64, purpose, operationID string) (NativeWebReadReceipt, error) {
	if !validNativeWebReadKey(userID, keyID, workbenchGroupID, purpose) {
		return NativeWebReadReceipt{}, ErrNativeWebReadKey
	}
	parsedID, err := parseNativeWebReadOperationID(operationID)
	if err != nil {
		return NativeWebReadReceipt{}, err
	}
	return s.repo.Get(ctx, userID, keyID, parsedID)
}

func (s *NativeWebReadService) Purge(ctx context.Context, userID, keyID int64, purpose, operationID string) error {
	if userID <= 0 || keyID <= 0 || purpose == APIKeyPurposeWorkbench {
		return ErrNativeWebReadKey
	}
	parsedID, err := parseNativeWebReadOperationID(operationID)
	if err != nil {
		return err
	}
	return s.repo.Purge(ctx, userID, keyID, parsedID)
}

func (s *NativeWebReadService) PurgeForUser(ctx context.Context, userID int64, operationID string) error {
	if userID <= 0 {
		return ErrNativeWebReadKey
	}
	parsedID, err := parseNativeWebReadOperationID(operationID)
	if err != nil {
		return err
	}
	return s.repo.PurgeForUser(ctx, userID, parsedID)
}

func (s *NativeWebReadService) run(userID, keyID int64, operationID, rawURL string, digest []byte) {
	ctx, cancel := context.WithTimeout(s.ctx, nativeWebReadTimeout)
	defer cancel()
	page, err := s.readPage(ctx, rawURL)
	receipt := NativeWebReadReceipt{OperationID: operationID}
	if err != nil {
		receipt.Status, receipt.ErrorCode = NativeWebReadFailed, nativeWebReadErrorCode(err, ctx.Err())
	} else {
		page.Text = truncateNativeWebReadText(page.Text)
		receipt.Status, receipt.URL, receipt.Text = NativeWebReadSucceeded, page.URL, page.Text
	}
	store, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if _, err := s.repo.Finish(store, userID, keyID, operationID, digest, receipt); err != nil {
		// A result can be recovered through the same operation ID until its
		// running lease expires. Do not make another fetch in this goroutine.
		return
	}
}

func nativeWebReadErrorCode(err, contextErr error) string {
	code, _ := workbenchNetworkOutcome("web_read", err, contextErr)
	if code == "" {
		return "WEB_READ_FAILED"
	}
	return code
}

func readPublicWebPage(ctx context.Context, raw string) (workbenchWebPage, error) {
	return readPublicWebPageWithClient(ctx, raw, officeWebClient)
}

func readPublicWebPageWithClient(ctx context.Context, raw string, client *http.Client) (workbenchWebPage, error) {
	if officeReadURL(raw) != nil {
		return workbenchWebPage{}, errWorkbenchWebReadURLInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return workbenchWebPage{}, errWorkbenchWebReadURLInvalid
	}
	req.Header.Set("User-Agent", "HaHaCode-Workbench/1.0")
	req.Header.Set("Accept", "text/html,text/plain")
	resp, err := client.Do(req)
	if err != nil {
		return workbenchWebPage{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return workbenchWebPage{}, workbenchWebPageStatus(resp.StatusCode)
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(contentType, "text/html") && !strings.HasPrefix(contentType, "text/plain") {
		return workbenchWebPage{}, errWorkbenchWebReadContentType
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil {
		return workbenchWebPage{}, fmt.Errorf("%w: %v", errWorkbenchWebReadBody, err)
	}
	if len(body) > 2<<20 {
		return workbenchWebPage{}, errWorkbenchWebReadTooLarge
	}
	text := strings.ToValidUTF8(string(body), "�")
	if strings.HasPrefix(contentType, "text/html") {
		text, err = extractOfficeWebText(text)
		if err != nil {
			return workbenchWebPage{}, err
		}
	}
	runes := []rune(text)
	if len(runes) > 16000 {
		text = string(runes[:16000])
	}
	if len(text) > officeWebReadMaxTextSize {
		text = truncateOfficeWebText(text, officeWebReadMaxTextSize)
	}
	return workbenchWebPage{URL: resp.Request.URL.String(), Text: strings.ToValidUTF8(text, "�")}, nil
}

func extractOfficeWebText(source string) (string, error) {
	var out strings.Builder
	tokenizer := html.NewTokenizer(strings.NewReader(source))
	skip := 0
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		token := tokenizer.Token()
		if kind == html.StartTagToken && (token.Data == "script" || token.Data == "style" || token.Data == "noscript") {
			skip++
		}
		if kind == html.EndTagToken && (token.Data == "script" || token.Data == "style" || token.Data == "noscript") {
			skip = max(0, skip-1)
		}
		if kind == html.TextToken && skip == 0 {
			text := strings.TrimSpace(token.Data)
			if text != "" {
				_, _ = out.WriteString(text)
				_ = out.WriteByte('\n')
			}
			if out.Len() >= officeWebReadMaxTextSize {
				break
			}
		}
	}
	return truncateOfficeWebText(out.String(), officeWebReadMaxTextSize), nil
}

func truncateNativeWebReadText(text string) string {
	runes := []rune(text)
	if len(runes) > nativeWebReadMaxTextRunes {
		text = string(runes[:nativeWebReadMaxTextRunes])
	}
	return truncateOfficeWebText(text, NativeWebReadMaxTextSize)
}

func truncateOfficeWebText(text string, maximum int) string {
	if len(text) <= maximum {
		return text
	}
	text = text[:maximum]
	for !utf8.ValidString(text) && len(text) > 0 {
		text = text[:len(text)-1]
	}
	return text
}

func (s *NativeWebReadService) Wait(ctx context.Context) error {
	return s.wait(ctx)
}

func (s *NativeWebReadService) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stopping = true
	s.cancel()
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		s.cleanup.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *NativeWebReadService) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *NativeWebReadService) cleanupExpired() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
		for ctx.Err() == nil {
			count, err := s.repo.Cleanup(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.Error("native web read cleanup failed", "error", err)
				}
				break
			}
			if count < 100 {
				break
			}
		}
		cancel()
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type workbenchWebPage struct {
	URL  string `json:"url"`
	Text string `json:"text"`
}
