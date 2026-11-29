package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type haHaSearchTestSettings struct {
	SettingRepository
	value string
}

func (s *haHaSearchTestSettings) GetValue(context.Context, string) (string, error) {
	if s.value == "" {
		return "", ErrSettingNotFound
	}
	return s.value, nil
}

func (s *haHaSearchTestSettings) Set(_ context.Context, _ string, value string) error {
	s.value = value
	return nil
}

type haHaSearchTestEncryptor struct {
	provider string
	err      error
}

func (haHaSearchTestEncryptor) Encrypt(string) (string, error) { return "ciphertext", nil }
func (e haHaSearchTestEncryptor) Decrypt(string) (string, error) {
	provider := e.provider
	if provider == "" {
		provider = "brave"
	}
	return haHaSearchSecretPrefix(provider) + "test-provider-key", e.err
}

type haHaSearchTestRepository struct {
	HaHaSearchRepository
	op *HaHaSearchOperation
}

func (r *haHaSearchTestRepository) Get(context.Context, int64, string) (*HaHaSearchOperation, error) {
	if r.op == nil {
		return nil, ErrHaHaSearchNotFound
	}
	return r.op, nil
}

func (r *haHaSearchTestRepository) PurgeOperation(_ context.Context, userID int64, operationID string) error {
	if r.op == nil || r.op.UserID != userID || r.op.OperationID != operationID {
		return ErrHaHaSearchNotFound
	}
	r.op.Query = ""
	r.op.Results = nil
	r.op.PayloadPurged = true
	return nil
}

func (r *haHaSearchTestRepository) Reserve(_ context.Context, in HaHaSearchInput, price float64, _ time.Time) (*HaHaSearchOperation, bool, error) {
	r.op = &HaHaSearchOperation{UserID: in.UserID, APIKeyID: in.APIKeyID, OperationID: in.OperationID, Query: in.Query,
		Limit: in.Limit, Provider: in.Provider, PriceUSD: price, Status: HaHaSearchRunning}
	return r.op, true, nil
}

func (r *haHaSearchTestRepository) Finish(ctx context.Context, _ int64, _ string, results []websearch.SearchResult, failure string) (*HaHaSearchOperation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.op.Results, r.op.ErrorCode, r.op.Status = results, failure, HaHaSearchSucceeded
	if failure != "" {
		r.op.Status = HaHaSearchFailed
	}
	return r.op, nil
}

type haHaSearchTestProvider func(context.Context, websearch.SearchRequest) (*websearch.SearchResponse, error)

func (f haHaSearchTestProvider) Search(ctx context.Context, req websearch.SearchRequest) (*websearch.SearchResponse, error) {
	return f(ctx, req)
}

func (haHaSearchTestProvider) Name() string { return "brave" }

type haHaSearchTestKeys struct {
	APIKeyRepository
	key *APIKey
}

func (r haHaSearchTestKeys) GetByID(context.Context, int64) (*APIKey, error) {
	return r.key, nil
}

func TestHaHaSearchAuditsAllCallersBeforeReservation(t *testing.T) {
	repo := &haHaSearchTestRepository{}
	keys := &APIKeyService{apiKeyRepo: haHaSearchTestKeys{key: &APIKey{ID: 2, UserID: 1}}}
	svc := NewHaHaSearchService(repo, &haHaSearchTestSettings{}, haHaSearchTestEncryptor{}, nil, keys)
	_, err := svc.UpdateConfig(t.Context(), HaHaSearchConfigUpdate{Enabled: true, Provider: "brave", PriceUSD: .03, APIKey: "secret"})
	require.NoError(t, err)
	svc.provider = func(_, _ string, _ *http.Client) websearch.Provider {
		return haHaSearchTestProvider(func(context.Context, websearch.SearchRequest) (*websearch.SearchResponse, error) {
			t.Fatal("blocked search reached the provider")
			return nil, nil
		})
	}
	blocked := infraerrors.Forbidden("prompt_guard_blocked", "Search blocked by prompt audit")
	checks := 0
	svc.BindQueryAudit(func(_ context.Context, key *APIKey, query string) error {
		checks++
		require.EqualValues(t, 2, key.ID)
		require.Equal(t, "query", query)
		return blocked
	})
	input := HaHaSearchInput{UserID: 1, APIKeyID: 2, OperationID: uuid.NewString(), Query: " query "}
	_, err = svc.Search(t.Context(), input)
	require.ErrorIs(t, err, blocked)
	groupID := int64(7)
	keys.apiKeyRepo = haHaSearchTestKeys{key: &APIKey{ID: 2, UserID: 1, Purpose: APIKeyPurposeWorkbench, GroupID: &groupID}}
	input.WorkbenchGroupID = groupID
	_, err = svc.Search(t.Context(), input)
	require.ErrorIs(t, err, blocked)
	input.WorkbenchRunID, input.WorkbenchOperationID = uuid.NewString(), "search-1"
	input.OperationID = workbenchSearchOperationID(input.WorkbenchRunID, input.WorkbenchOperationID)
	_, err = svc.Search(t.Context(), input)
	require.ErrorIs(t, err, blocked)
	receipt, err := officeNetworkReceipt("web_search", nil, err, nil)
	require.NoError(t, err)
	require.Equal(t, "prompt_guard_blocked", receipt.ErrorCode)
	require.Equal(t, "Search blocked by prompt audit", receipt.ErrorMessage)
	projection := BuildWorkbenchToolProjection(OfficeOperation{
		Kind: OfficeOperationTool, State: OfficeOperationCompleted,
		Input: []byte(`{"tool":"web_search","query":"query"}`), Result: &receipt,
	})
	require.Equal(t, "Search blocked by prompt audit", projection.Detail.ErrorMessage)
	require.Equal(t, 3, checks)
	require.Nil(t, repo.op)
}

func TestHaHaSearchPurgeRemovesQueryAndResultsButKeepsSettlement(t *testing.T) {
	operationID := uuid.NewString()
	repository := &haHaSearchTestRepository{op: &HaHaSearchOperation{
		UserID: 1, APIKeyID: 2, OperationID: operationID, Status: HaHaSearchSucceeded,
		Query: "private query", Results: []websearch.SearchResult{{URL: "https://example.com", Title: "private result"}}, PriceUSD: .03,
	}}
	service := NewHaHaSearchService(repository, &haHaSearchTestSettings{}, haHaSearchTestEncryptor{}, nil, nil)
	require.NoError(t, service.PurgeOperation(context.Background(), 1, 2, operationID))
	receipt, err := service.Get(context.Background(), 1, operationID)
	require.NoError(t, err)
	require.Empty(t, receipt.Query)
	require.Empty(t, receipt.Results)
	require.True(t, receipt.PayloadPurged)
	require.Equal(t, .03, receipt.PriceUSD)
	require.Equal(t, HaHaSearchSucceeded, receipt.Status)
	require.ErrorIs(t, service.PurgeOperation(context.Background(), 1, 3, operationID), ErrHaHaSearchNotFound)
}

func TestHaHaSearchReplayPreservesQuoteAndFiltersLinks(t *testing.T) {
	settings := &haHaSearchTestSettings{}
	repo := &haHaSearchTestRepository{}
	svc := NewHaHaSearchService(repo, settings, haHaSearchTestEncryptor{}, nil, nil)
	_, err := svc.UpdateConfig(t.Context(), HaHaSearchConfigUpdate{Enabled: true, Provider: "brave", PriceUSD: .03, APIKey: "secret"})
	require.NoError(t, err)
	require.NotContains(t, settings.value, "secret")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	searches := 0
	svc.provider = func(_, _ string, _ *http.Client) websearch.Provider {
		return haHaSearchTestProvider(func(ctx context.Context, req websearch.SearchRequest) (*websearch.SearchResponse, error) {
			searches++
			cancel()
			require.NoError(t, ctx.Err())
			require.Equal(t, "query", req.Query)
			return &websearch.SearchResponse{Results: []websearch.SearchResult{
				{URL: "javascript:alert(1)"}, {URL: "https://user@example.com"},
				{URL: " https://example.com ", Title: "Example"}, {URL: "https://EXAMPLE.com/#section", Title: "Duplicate"},
				{URL: "https://docs.example.com/api", Title: "API"},
			}}, nil
		})
	}
	price := .03
	input := HaHaSearchInput{UserID: 1, APIKeyID: 2, OperationID: uuid.NewString(), Query: " query ", Limit: 2, Provider: "brave", ExpectedPriceUSD: &price}
	op, err := svc.Search(ctx, input)
	require.NoError(t, err)
	require.Equal(t, HaHaSearchSucceeded, op.Status)
	require.Equal(t, []websearch.SearchResult{
		{URL: "https://example.com", Title: "Example"}, {URL: "https://docs.example.com/api", Title: "API"},
	}, op.Results)
	require.Equal(t, price, op.PriceUSD)
	_, err = svc.UpdateConfig(t.Context(), HaHaSearchConfigUpdate{Enabled: false, Provider: "brave", PriceUSD: .1})
	require.NoError(t, err)
	replay, err := svc.Search(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, op, replay)
	require.Equal(t, 1, searches)
	input.Query = "different"
	_, err = svc.Search(t.Context(), input)
	require.ErrorIs(t, err, ErrHaHaSearchConflict)
}

func TestHaHaSearchReadinessRequiresUsableStoredCredentials(t *testing.T) {
	repo := &haHaSearchTestRepository{}
	svc := NewHaHaSearchService(repo, &haHaSearchTestSettings{}, haHaSearchTestEncryptor{}, nil, nil)
	cfg, err := svc.UpdateConfig(t.Context(), HaHaSearchConfigUpdate{Enabled: true, Provider: "brave", APIKey: "search-key"})
	require.NoError(t, err)
	require.True(t, cfg.Ready)
	svc.encryptor = haHaSearchTestEncryptor{err: errors.New("decryption failed")}
	cfg, err = svc.Status(t.Context())
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.True(t, cfg.APIKeyConfigured)
	require.False(t, cfg.Ready)
	_, err = svc.UpdateConfig(t.Context(), HaHaSearchConfigUpdate{Enabled: true, Provider: "brave"})
	require.ErrorIs(t, err, errHaHaSearchKeyUnusable)
	_, err = svc.Test(t.Context(), "query", 1)
	require.ErrorIs(t, err, errHaHaSearchKeyUnusable)
	_, err = svc.Search(t.Context(), HaHaSearchInput{UserID: 1, APIKeyID: 2, OperationID: uuid.NewString(), Query: "query"})
	require.ErrorIs(t, err, ErrHaHaSearchUnavailable)
	require.Nil(t, repo.op)
}

type haHaSearchTestTransport func(*http.Request) (*http.Response, error)

func (f haHaSearchTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestHaHaSearchProviderFailuresAreSafeAndReplayable(t *testing.T) {
	const sensitive = "private-provider-error"
	for _, tt := range []struct {
		name     string
		provider string
		status   int
		err      error
		code     string
	}{
		{name: "auth", provider: "brave", status: http.StatusUnauthorized, code: "SEARCH_PROVIDER_AUTH_FAILED"},
		{name: "quota", provider: "exa", status: http.StatusPaymentRequired, code: "SEARCH_PROVIDER_QUOTA_EXCEEDED"},
		{name: "tavily plan limit", provider: "tavily", status: 432, code: "SEARCH_PROVIDER_QUOTA_EXCEEDED"},
		{name: "tavily paygo limit", provider: "tavily", status: 433, code: "SEARCH_PROVIDER_QUOTA_EXCEEDED"},
		{name: "tavily capacity", provider: "tavily", status: 434, code: "SEARCH_PROVIDER_UNAVAILABLE"},
		{name: "rate limit", provider: "tavily", status: http.StatusTooManyRequests, code: "SEARCH_PROVIDER_RATE_LIMITED"},
		{name: "outage", provider: "deepseek", status: http.StatusServiceUnavailable, code: "SEARCH_PROVIDER_UNAVAILABLE"},
		{name: "unreachable", provider: "brave", err: errors.New(sensitive), code: "SEARCH_PROVIDER_UNAVAILABLE"},
		{name: "timeout", provider: "brave", err: context.DeadlineExceeded, code: "SEARCH_TIMEOUT"},
		{name: "malformed response", provider: "tavily", status: http.StatusOK, code: "SEARCH_UPSTREAM_ERROR"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &haHaSearchTestRepository{}
			svc := NewHaHaSearchService(repo, &haHaSearchTestSettings{}, haHaSearchTestEncryptor{provider: tt.provider}, nil, nil)
			_, err := svc.UpdateConfig(t.Context(), HaHaSearchConfigUpdate{Enabled: true, Provider: tt.provider, APIKey: "test-provider-key", PriceUSD: .005})
			require.NoError(t, err)
			requests := 0
			svc.client.Transport = haHaSearchTestTransport(func(*http.Request) (*http.Response, error) {
				requests++
				if tt.err != nil {
					return nil, tt.err
				}
				return &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(sensitive))}, nil
			})
			_, err = svc.Test(t.Context(), "query", 1)
			require.Error(t, err)
			require.Equal(t, tt.code, infraerrors.Reason(err))
			require.NotContains(t, err.Error(), sensitive)
			require.Nil(t, repo.op)

			input := HaHaSearchInput{UserID: 1, APIKeyID: 2, OperationID: uuid.NewString(), Query: "query"}
			op, err := svc.Search(t.Context(), input)
			require.NoError(t, err)
			require.Equal(t, HaHaSearchFailed, op.Status)
			require.Equal(t, tt.code, op.ErrorCode)
			require.Empty(t, op.Results)
			replay, err := svc.Search(t.Context(), input)
			require.NoError(t, err)
			require.Equal(t, op, replay)
			require.Equal(t, 2, requests)

			receipt, err := officeNetworkReceipt("web_search", op, &workbenchSearchFailure{code: op.ErrorCode}, nil)
			require.NoError(t, err)
			require.Equal(t, tt.code, receipt.ErrorCode)
			require.Equal(t, "failed", receipt.ToolStatus)
			require.NotContains(t, string(receipt.Output), sensitive)
		})
	}
}
