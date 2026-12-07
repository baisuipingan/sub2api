package rawdata

import (
	"context"
	"encoding/base64"
	"net/http"
	"testing"
)

func TestCaptureRejectsEchoedNoncanonicalCredentials(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())

	tests := []struct {
		name   string
		header http.Header
		echo   string
	}{
		{
			name:   "Anthropic and Vertex lower-case authorization",
			header: http.Header{"authorization": {"Bearer jungle-otter-12"}},
			echo:   "jungle-otter-12",
		},
		{
			name:   "raw lowercase api key",
			header: http.Header{"x-api-key": {"quiet-mango-87"}},
			echo:   "quiet-mango-87",
		},
		{
			name:   "noncanonical cookie with malformed sibling",
			header: http.Header{"cOoKie": {"bad-pair; session=\"velvet-puffin-46\"; pref=large"}},
			echo:   "velvet-puffin-46",
		},
		{
			name:   "upstream relay override",
			header: http.Header{"x-auth-token": {"amber-zebra-25"}},
			echo:   "amber-zebra-25",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := manager.Stats().Dropped["credential_detected"]
			ctx := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "")
			req, err := NewModelRequest(ctx, http.MethodPost, "https://models.example", []byte(`{"model":"gpt-6-astra"}`), "openai", "")
			if err != nil {
				t.Fatal(err)
			}
			req.Header = tc.header
			attempt := StartHTTP(req, "upstream_http_entity")
			if attempt == nil {
				t.Fatal("capture attempt was not admitted")
			}
			attempt.RequestEnd()
			attempt.Response([]byte(`{"error":{"message":"upstream rejected ` + tc.echo + `"}}`))
			attempt.End(http.StatusUnauthorized, "eof")
			Finish(ctx)
			waitUntil(t, func() bool { return manager.Stats().Dropped["credential_detected"] == before+1 })
		})
	}
	if saved := manager.Stats().Saved; saved != 0 {
		t.Fatalf("saved %d credential-bearing samples", saved)
	}
}

func TestCaptureRejectsRotatedAgentAssertionAndProxyCredentials(t *testing.T) {
	proxySecrets := ProxyCredentials("http://proxy-user:opaque%2Bpassword@proxy.example")
	if len(proxySecrets) != 2 || proxySecrets[0] != "opaque+password" {
		t.Fatal("proxy credentials were not decoded")
	}
	assertion := base64.RawURLEncoding.EncodeToString([]byte(
		`{"agent_runtime_id":"test-runtime","signature":"signed-value","task_id":"test-task","timestamp":"2026-12-07T00:00:00Z"}`))
	scanner := credentialScanner{known: proxySecrets}
	for _, value := range append(proxySecrets, assertion) {
		if reason := scanner.json([]byte(`{"error":"invalid credentials ` + value + `"}`)); reason != "credential_detected" {
			t.Fatal("echoed credential was accepted")
		}
	}
}
