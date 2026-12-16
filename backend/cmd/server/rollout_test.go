package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRolloutTrafficTrackingPreservesResponseWriter(t *testing.T) {
	s := &rolloutStatus{}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	req.Header.Set("Upgrade", "websocket")
	s.track(http.HandlerFunc(func(actual http.ResponseWriter, _ *http.Request) {
		require.Same(t, w, actual)
		require.Equal(t, int64(1), s.active.Load())
		require.Equal(t, int64(1), s.upgrades.Load())
	})).ServeHTTP(w, req)
	require.Zero(t, s.active.Load())
	require.Zero(t, s.upgrades.Load())
	s.track(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	require.Equal(t, uint64(1), s.seen.Load())
}

func TestRolloutStatusNeverAcceptsCommands(t *testing.T) {
	s := &rolloutStatus{}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
	require.Equal(t, http.StatusNotFound, w.Code)
}
