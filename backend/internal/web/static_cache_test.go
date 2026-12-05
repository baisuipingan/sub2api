//go:build unit

package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsFingerprintedEmbeddedAssetPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		path string
		want bool
	}{
		{name: "fingerprinted_js", path: "assets/index-AbCd1234.js", want: true},
		{name: "fingerprinted_css", path: "assets/app-a1B2c3D4.css", want: true},
		{name: "fingerprinted_url_safe_hash", path: "assets/app-aB1-2_Cd.css", want: true},
		{name: "nested_fingerprinted_asset", path: "assets/vendor/chunk-AbCd1234.js", want: true},
		{name: "versioned_office_wasm", path: "assets/native-office-0123456789abcdef/pyodide.asm.wasm", want: true},
		{name: "unversioned_office_wasm", path: "assets/native-office/pyodide.asm.wasm", want: false},
		{name: "leading_slash_fingerprinted_asset", path: "/assets/index-AbCd1234.js", want: true},
		{name: "unhashed_asset", path: "assets/index.js", want: false},
		{name: "short_suffix", path: "assets/index-abc123.js", want: false},
		{name: "logo", path: "logo.png", want: false},
		{name: "favicon", path: "favicon.ico", want: false},
		{name: "fingerprint_outside_assets", path: "downloads/index-AbCd1234.js", want: false},
		{name: "index_html", path: "index.html", want: false},
		{name: "spa_route", path: "dashboard", want: false},
		{name: "assets_prefix_only", path: "assets", want: false},
		{name: "similar_name", path: "assets-backup/x.js", want: false},
		{name: "empty", path: "", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, isFingerprintedEmbeddedAssetPath(tc.path))
		})
	}
}

func TestApplyRuntimeWorkerHeaders(t *testing.T) {
	t.Parallel()
	header := make(http.Header)
	header.Set("Content-Security-Policy", "script-src 'self'")
	applyRuntimeWorkerHeaders(header, "assets/agent.worker-AbCd1234.js")
	assert.Equal(t, "script-src 'self'", header.Get("Content-Security-Policy"))
	applyRuntimeWorkerHeaders(header, "assets/native-office.worker-AbCd1234.js")
	assert.Equal(t, officeWorkerCSP, header.Get("Content-Security-Policy"))
	assert.NotContains(t, officeWorkerCSP, "'unsafe-eval'")
	applyRuntimeWorkerHeaders(header, "assets/native-code.worker-AbCd1234.js")
	assert.Equal(t, isolatedWorkerCSP, header.Get("Content-Security-Policy"))
	assert.NotContains(t, isolatedWorkerCSP, "'unsafe-eval'")
	assert.True(t, isBundledRuntimeAsset("assets/native-code.worker-AbCd1234.js"))
	applyRuntimeWorkerHeaders(header, "assets/html-preview.worker-AbCd1234.js")
	assert.Equal(t, isolatedWorkerCSP, header.Get("Content-Security-Policy"))
	assert.True(t, isBundledRuntimeAsset("assets/html-preview.worker-AbCd1234.js"))
	applyRuntimeWorkerHeaders(header, "assets/web-project-validation.worker-AbCd1234.js")
	assert.Equal(t, isolatedWorkerCSP, header.Get("Content-Security-Policy"))
	assert.True(t, isBundledRuntimeAsset("assets/esbuild-AbCd1234.wasm"))

	sandboxHeader := make(http.Header)
	sandboxHeader.Set("X-Frame-Options", "DENY")
	applyRuntimeWorkerHeaders(sandboxHeader, workbenchSandboxPath)
	assert.Equal(t, workbenchSandboxCSP, sandboxHeader.Get("Content-Security-Policy"))
	assert.Equal(t, "SAMEORIGIN", sandboxHeader.Get("X-Frame-Options"))
	assert.Contains(t, workbenchSandboxCSP, "sandbox allow-scripts allow-forms;")
	assert.NotContains(t, workbenchSandboxCSP, "allow-same-origin")
	assert.Contains(t, workbenchSandboxCSP, "connect-src 'none'")
	assert.Contains(t, workbenchSandboxCSP, "form-action 'none'")
	assert.True(t, isBundledRuntimeAsset(workbenchSandboxPath))
}

func TestServeCompressedOfficeAsset(t *testing.T) {
	t.Parallel()
	const asset = "assets/native-office-0123456789abcdef/pyodide.asm.wasm"
	var encoded bytes.Buffer
	compressor := gzip.NewWriter(&encoded)
	_, err := compressor.Write([]byte("verified browser runtime"))
	require.NoError(t, err)
	require.NoError(t, compressor.Close())
	dist := fstest.MapFS{asset + ".gz": &fstest.MapFile{Data: encoded.Bytes()}}
	for _, test := range []struct {
		encoding string
		serve    bool
	}{
		{encoding: "br, gzip, deflate", serve: true},
		{encoding: "gzip;q=0.4", serve: true},
		{encoding: "br, gzip;q=0"},
		{encoding: "br"},
	} {
		request := httptest.NewRequest(http.MethodGet, "/"+asset, nil)
		request.Header.Set("Accept-Encoding", test.encoding)
		response := httptest.NewRecorder()
		require.Equal(t, test.serve, serveCompressedOfficeAsset(response, request, dist, asset))
		assert.Contains(t, response.Header().Values("Vary"), "Accept-Encoding")
		if !test.serve {
			assert.Empty(t, response.Header().Get("Content-Encoding"))
			continue
		}
		assert.Equal(t, "gzip", response.Header().Get("Content-Encoding"))
		assert.Equal(t, "application/wasm", response.Header().Get("Content-Type"))
		decoder, err := gzip.NewReader(response.Body)
		require.NoError(t, err)
		decoded, err := io.ReadAll(decoder)
		require.NoError(t, err)
		require.NoError(t, decoder.Close())
		assert.Equal(t, "verified browser runtime", string(decoded))
	}
}

func TestApplyStaticAssetCacheHeaders(t *testing.T) {
	t.Parallel()

	t.Run("sets_immutable_cache_for_fingerprinted_asset", func(t *testing.T) {
		t.Parallel()
		header := make(http.Header)
		applyStaticAssetCacheHeaders(header, "assets/index-AbCd1234.js")
		assert.Equal(t, staticAssetsCacheControl, header.Get("Cache-Control"))
	})

	for _, path := range []string{"assets/index.js", "logo.png", "favicon.ico", "index.html"} {
		path := path
		t.Run("skips_"+path, func(t *testing.T) {
			t.Parallel()
			header := make(http.Header)
			applyStaticAssetCacheHeaders(header, path)
			assert.Empty(t, header.Get("Cache-Control"))
		})
	}

	t.Run("nil_header_is_noop", func(t *testing.T) {
		t.Parallel()
		assert.NotPanics(t, func() {
			applyStaticAssetCacheHeaders(nil, "assets/index-AbCd1234.js")
		})
	})
}
