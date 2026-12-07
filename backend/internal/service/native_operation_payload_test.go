package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeOperationPayloadPurgeKeepsBillingStatusAndClearsBothPayloads(t *testing.T) {
	id := uuid.NewString()
	searchRepo := &haHaSearchTestRepository{op: &HaHaSearchOperation{
		UserID: 1, APIKeyID: 2, OperationID: id, Query: "private query",
		Results:  []websearch.SearchResult{{URL: "https://example.com", Title: "private result"}},
		PriceUSD: .03, Status: HaHaSearchSucceeded,
	}}
	search := NewHaHaSearchService(searchRepo, &haHaSearchTestSettings{}, haHaSearchTestEncryptor{}, nil, nil)
	readRepo := newFakeNativeWebReadRepository()
	readRepo.rows[nativeWebReadTestKey(1, 2, id)] = NativeWebReadReceipt{
		OperationID: id, APIKeyID: 2, Status: NativeWebReadSucceeded,
		URL: "https://example.com", Text: "private page",
	}
	reads := ProvideNativeWebReadService(readRepo, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, reads.Stop(ctx))
	})
	service := NewNativeOperationPayloadService(search, reads)

	require.NoError(t, service.Purge(context.Background(), 1, id))
	require.Empty(t, searchRepo.op.Query)
	require.Empty(t, searchRepo.op.Results)
	require.True(t, searchRepo.op.PayloadPurged)
	require.Equal(t, HaHaSearchSucceeded, searchRepo.op.Status)
	require.Equal(t, .03, searchRepo.op.PriceUSD)
	page, err := readRepo.Get(context.Background(), 1, 2, id)
	require.NoError(t, err)
	require.Equal(t, NativeWebReadSucceeded, page.Status)
	require.Empty(t, page.URL)
	require.Empty(t, page.Text)
}
