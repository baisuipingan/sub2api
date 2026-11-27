package service

import (
	"context"
	"net/http"
	"testing"
	"time"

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

type haHaSearchTestEncryptor struct{}

func (haHaSearchTestEncryptor) Encrypt(string) (string, error) { return "ciphertext", nil }
func (haHaSearchTestEncryptor) Decrypt(string) (string, error) {
	return haHaSearchSecretPrefix("brave") + "test-provider-key", nil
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
				{URL: "javascript:alert(1)"}, {URL: "https://user@example.com"}, {URL: "https://example.com", Title: "Example"},
			}}, nil
		})
	}
	price := .03
	input := HaHaSearchInput{UserID: 1, APIKeyID: 2, OperationID: uuid.NewString(), Query: " query ", Provider: "brave", ExpectedPriceUSD: &price}
	op, err := svc.Search(ctx, input)
	require.NoError(t, err)
	require.Equal(t, HaHaSearchSucceeded, op.Status)
	require.Equal(t, []websearch.SearchResult{{URL: "https://example.com", Title: "Example"}}, op.Results)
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
