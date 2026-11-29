package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type fakeNativeWebReadRepository struct {
	mu       sync.Mutex
	rows     map[string]NativeWebReadReceipt
	active   bool
	finishes int
}

func newFakeNativeWebReadRepository() *fakeNativeWebReadRepository {
	return &fakeNativeWebReadRepository{rows: make(map[string]NativeWebReadReceipt), active: true}
}

type fakeNativeWebReadSettings struct {
	config *WorkbenchConfig
	err    error
}

func nativeWebReadTestService(t *testing.T, repo NativeWebReadRepository, settings NativeWebReadSettings) *NativeWebReadService {
	t.Helper()
	reads := ProvideNativeWebReadService(repo, settings)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, reads.Stop(ctx))
	})
	return reads
}

func (settings fakeNativeWebReadSettings) GetWorkbenchConfig(context.Context) (*WorkbenchConfig, error) {
	return settings.config, settings.err
}

func nativeWebReadTestKey(userID, keyID int64, operationID string) string {
	return fmt.Sprintf("%d:%d:%s", userID, keyID, operationID)
}

func (r *fakeNativeWebReadRepository) Get(_ context.Context, userID, keyID int64, operationID string) (NativeWebReadReceipt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	receipt, ok := r.rows[nativeWebReadTestKey(userID, keyID, operationID)]
	if !ok {
		return NativeWebReadReceipt{}, ErrNativeWebReadNotFound
	}
	return receipt, nil
}

func (r *fakeNativeWebReadRepository) Purge(_ context.Context, userID, keyID int64, operationID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := nativeWebReadTestKey(userID, keyID, operationID)
	receipt, ok := r.rows[key]
	if !ok {
		return nil
	}
	receipt.URL, receipt.Text = "", ""
	r.rows[key] = receipt
	return nil
}

func (r *fakeNativeWebReadRepository) PurgeForUser(_ context.Context, userID int64, operationID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, receipt := range r.rows {
		if receipt.OperationID != operationID || !strings.HasPrefix(key, fmt.Sprintf("%d:", userID)) {
			continue
		}
		receipt.URL, receipt.Text = "", ""
		r.rows[key] = receipt
	}
	return nil
}

func (r *fakeNativeWebReadRepository) Admit(_ context.Context, userID, keyID, _ int64, operationID string, digest []byte) (NativeWebReadReceipt, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.active {
		return NativeWebReadReceipt{}, false, ErrNativeWebReadKey
	}
	key := nativeWebReadTestKey(userID, keyID, operationID)
	if receipt, ok := r.rows[key]; ok {
		return receipt, false, nil
	}
	receipt := NativeWebReadReceipt{OperationID: operationID, APIKeyID: keyID, Digest: append([]byte(nil), digest...), Status: NativeWebReadRunning}
	r.rows[key] = receipt
	return receipt, true, nil
}

func (r *fakeNativeWebReadRepository) Finish(_ context.Context, userID, keyID int64, operationID string, digest []byte, result NativeWebReadReceipt) (NativeWebReadReceipt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := nativeWebReadTestKey(userID, keyID, operationID)
	receipt, ok := r.rows[key]
	if !ok || !equalNativeWebReadDigest(receipt.Digest, digest) {
		return NativeWebReadReceipt{}, ErrNativeWebReadNotFound
	}
	result.APIKeyID, result.Digest = keyID, receipt.Digest
	r.rows[key] = result
	r.finishes++
	return result, nil
}

func (r *fakeNativeWebReadRepository) Cleanup(context.Context) (int64, error) { return 0, nil }

func TestNativeWebReadValidatesURLKeyAndOperationID(t *testing.T) {
	t.Parallel()
	service := nativeWebReadTestService(t, newFakeNativeWebReadRepository(), fakeNativeWebReadSettings{config: enabledNativeWebReadConfig()})
	valid := uuid.NewString()
	for _, test := range []struct {
		name, purpose, id, url string
		want                   error
	}{
		{name: "workbench key", purpose: APIKeyPurposeWorkbench, id: valid, url: "https://example.com", want: ErrNativeWebReadKey},
		{name: "invalid scheme", id: valid, url: "file:///etc/passwd", want: ErrNativeWebReadInvalid},
		{name: "credentials", id: valid, url: "https://user@example.com", want: ErrNativeWebReadInvalid},
		{name: "fragment", id: valid, url: "https://example.com/#secret", want: ErrNativeWebReadInvalid},
		{name: "unsupported port", id: valid, url: "https://example.com:8443", want: ErrNativeWebReadInvalid},
		{name: "invalid id", id: "not-an-id", url: "https://example.com", want: ErrNativeWebReadInvalid},
		{name: "non-v4 id", id: uuid.MustParse("00000000-0000-0000-0000-000000000001").String(), url: "https://example.com", want: ErrNativeWebReadInvalid},
		{name: "oversized URL", id: valid, url: "https://example.com/" + strings.Repeat("a", NativeWebReadMaxURLBytes), want: ErrNativeWebReadInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := service.Submit(context.Background(), 10, 20, 0, test.purpose, test.id, test.url)
			require.ErrorIs(t, err, test.want)
		})
	}
}

func TestNativeWebReadPurgePreservesReceiptButRemovesPageContent(t *testing.T) {
	t.Parallel()
	repo := newFakeNativeWebReadRepository()
	svc := nativeWebReadTestService(t, repo, fakeNativeWebReadSettings{config: enabledNativeWebReadConfig()})
	id := uuid.NewString()
	digest := sha256.Sum256([]byte("https://example.com"))
	_, _, err := repo.Admit(context.Background(), 4, 9, 0, id, digest[:])
	require.NoError(t, err)
	_, err = repo.Finish(context.Background(), 4, 9, id, digest[:],
		NativeWebReadReceipt{Status: NativeWebReadSucceeded, URL: "https://example.com", Text: "private page"})
	require.NoError(t, err)
	require.NoError(t, svc.Purge(context.Background(), 4, 9, "", id))
	result, err := svc.Get(context.Background(), 4, 9, 0, "", id)
	require.NoError(t, err)
	require.Equal(t, NativeWebReadSucceeded, result.Status)
	require.Empty(t, result.URL)
	require.Empty(t, result.Text)
}

func TestNativeWebReadReceiptBindsUserKeyAndURL(t *testing.T) {
	t.Parallel()
	repository := newFakeNativeWebReadRepository()
	service := nativeWebReadTestService(t, repository, fakeNativeWebReadSettings{config: enabledNativeWebReadConfig()})
	var calls atomic.Int64
	service.readPage = func(_ context.Context, raw string) (workbenchWebPage, error) {
		calls.Add(1)
		return workbenchWebPage{URL: raw, Text: "article"}, nil
	}
	id := uuid.NewString()
	initial, err := service.Submit(context.Background(), 7, 9, 0, "", id, "https://example.com/article")
	require.NoError(t, err)
	require.Equal(t, NativeWebReadRunning, initial.Status)

	wait, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, service.Wait(wait))
	finished, err := service.Get(context.Background(), 7, 9, 0, "", id)
	require.NoError(t, err)
	require.Equal(t, NativeWebReadSucceeded, finished.Status)
	require.Equal(t, "article", finished.Text)

	replayed, err := service.Submit(context.Background(), 7, 9, 0, "", id, "https://example.com/article")
	require.NoError(t, err)
	require.Equal(t, NativeWebReadSucceeded, replayed.Status)
	require.EqualValues(t, 1, calls.Load())
	_, err = service.Submit(context.Background(), 7, 9, 0, "", id, "https://example.com/other")
	require.ErrorIs(t, err, ErrNativeWebReadConflict)
	_, err = service.Get(context.Background(), 8, 9, 0, "", id)
	require.ErrorIs(t, err, ErrNativeWebReadNotFound)
	_, err = service.Get(context.Background(), 7, 10, 0, "", id)
	require.ErrorIs(t, err, ErrNativeWebReadNotFound)
	require.Equal(t, 1, repository.finishes)
}

func TestNativeWebReadRequiresCurrentFeatureGateButCanReplayExistingOperation(t *testing.T) {
	t.Parallel()
	repository := newFakeNativeWebReadRepository()
	pageURL := "https://example.com/article"
	id := uuid.NewString()
	digest := sha256.Sum256([]byte(pageURL))
	prior, created, err := repository.Admit(context.Background(), 7, 9, 0, id, digest[:])
	require.NoError(t, err)
	require.True(t, created)
	_, err = repository.Finish(context.Background(), 7, 9, id, digest[:], NativeWebReadReceipt{
		Status: NativeWebReadSucceeded, URL: pageURL, Text: "article",
	})
	require.NoError(t, err)
	service := nativeWebReadTestService(t, repository, fakeNativeWebReadSettings{config: &WorkbenchConfig{ChatEnabled: true}})
	service.readPage = func(context.Context, string) (workbenchWebPage, error) {
		t.Fatal("a replay must not fetch the page again")
		return workbenchWebPage{}, nil
	}
	replayed, err := service.Submit(context.Background(), 7, 9, 0, "", id, pageURL)
	require.NoError(t, err)
	require.Equal(t, NativeWebReadSucceeded, replayed.Status)
	_, err = service.Submit(context.Background(), 7, 9, 0, "", uuid.NewString(), pageURL)
	require.ErrorIs(t, err, ErrNativeWebReadDisabled)
	require.Equal(t, NativeWebReadRunning, prior.Status)
}

func enabledNativeWebReadConfig() *WorkbenchConfig {
	return &WorkbenchConfig{ChatEnabled: true, BrowserNativeEnabled: true, SearchEnabled: true}
}

func TestReadPublicWebPageBoundsAndExtractsContent(t *testing.T) {
	t.Parallel()
	raw := "https://example.com/article"
	response := func(contentType, body string, status int) *http.Response {
		request, _ := http.NewRequest(http.MethodGet, raw, nil)
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body)), Request: request}
	}
	client := func(contentType, body string, status int) *http.Client {
		return &http.Client{Transport: nativeWebReadTransport(func(*http.Request) (*http.Response, error) {
			return response(contentType, body, status), nil
		})}
	}

	page, err := readPublicWebPageWithClient(context.Background(), raw, client("text/html; charset=utf-8", `<html><body><p>正文</p><script>secret()</script><style>display:none</style><noscript>ignored</noscript><p>尾部</p></body></html>`, http.StatusOK))
	require.NoError(t, err)
	require.Equal(t, raw, page.URL)
	require.Contains(t, page.Text, "正文")
	require.Contains(t, page.Text, "尾部")
	require.NotContains(t, page.Text, "secret")
	require.NotContains(t, page.Text, "display")
	require.NotContains(t, page.Text, "ignored")

	page, err = readPublicWebPageWithClient(context.Background(), raw, client("text/plain", strings.Repeat("x", NativeWebReadMaxTextSize+512), http.StatusOK))
	require.NoError(t, err)
	require.LessOrEqual(t, len(page.Text), officeWebReadMaxTextSize)
	require.LessOrEqual(t, len(truncateNativeWebReadText(strings.Repeat("😀", 16000))), NativeWebReadMaxTextSize)
	require.LessOrEqual(t, len([]rune(truncateNativeWebReadText(strings.Repeat("😀", 16000)))), nativeWebReadMaxTextRunes)

	_, err = readPublicWebPageWithClient(context.Background(), raw, client("application/pdf", "%PDF-1.7", http.StatusOK))
	require.ErrorIs(t, err, errWorkbenchWebReadContentType)
	_, err = readPublicWebPageWithClient(context.Background(), raw, client("text/html", "private", http.StatusForbidden))
	require.ErrorAs(t, err, new(workbenchWebPageStatus))
	_, err = readPublicWebPageWithClient(context.Background(), raw, client("text/plain", strings.Repeat("x", (2<<20)+1), http.StatusOK))
	require.ErrorIs(t, err, errWorkbenchWebReadTooLarge)
}

type nativeWebReadTransport func(*http.Request) (*http.Response, error)

func (transport nativeWebReadTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}
