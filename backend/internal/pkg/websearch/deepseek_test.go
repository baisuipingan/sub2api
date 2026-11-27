package websearch

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type deepSeekTestTransport func(*http.Request) (*http.Response, error)

func (f deepSeekTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDeepSeekSearchUsesStandaloneEndpointAndRejectsRedirects(t *testing.T) {
	requests := 0
	transport := deepSeekTestTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		require.Equal(t, deepSeekSearchEndpoint, req.URL.String())
		require.Equal(t, "Bearer test-key", req.Header.Get("Authorization"))
		var input deepSeekSearchRequest
		require.NoError(t, json.NewDecoder(req.Body).Decode(&input))
		require.Equal(t, "search phrase", input.Query)
		require.Equal(t, 3, input.Count)
		if requests == 1 {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{"results":[{"url":"https://example.org","title":"Example","summary":"summary"}]}`))}, nil
		}
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://other.example.org"}}, Body: http.NoBody}, nil
	})
	provider := NewDeepSeekProvider("test-key", &http.Client{Transport: transport})
	input := SearchRequest{Query: "search phrase", MaxResults: 3}
	result, err := provider.Search(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, []SearchResult{{URL: "https://example.org", Title: "Example", Snippet: "summary"}}, result.Results)
	_, err = provider.Search(t.Context(), input)
	require.Error(t, err)
	require.Equal(t, 2, requests)
}
