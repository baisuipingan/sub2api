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

func TestCredentialScannerAvoidsCodingPromptFalsePositives(t *testing.T) {
	scanner := credentialScanner{known: []string{"sk-real-gateway-secret-999999"}}
	// 正常代码/提示词（含 task-xxx、risk-xxx、工具 JSON Schema、文档 URL ?key=、示例代码 Bearer 占位符）不应被误杀
	safeSamples := []string{
		`{"input":"check task-management-service and disk-usage-report and risk-control-panel"}`,
		`{"tools":[{"type":"function","name":"login","parameters":{"type":"object","properties":{"password":{"type":"string"},"authorization":{"type":"string"},"api_key":{"type":"string"}}}}]}`,
		`{"input":"fetch https://example.com/docs?key=demo&sig=preview with Authorization: Bearer your_token_placeholder"}`,
		`{"input":"ASK-12345678901234567890 is an uppercase issue code"}`,
	}
	for _, sample := range safeSamples {
		if reason := scanner.json([]byte(sample)); reason != "" {
			t.Fatalf("expected safe coding prompt to pass, got %q for %s", reason, sample)
		}
	}

	// 真实密钥仍必须严格拦截
	unsafeSamples := []string{
		`{"input":"leak sk-real-gateway-secret-999999"}`,
		`{"input":"key=sk-proj-1234567890abcdefghij"}`,
		`{"api_key":"real-secret-value"}`,
		`{"input":"-----BEGIN PRIVATE KEY-----\nMIIE...\n-----END PRIVATE KEY-----"}`,
	}
	for _, sample := range unsafeSamples {
		if reason := scanner.json([]byte(sample)); reason != "credential_detected" {
			t.Fatalf("expected secret sample to be rejected, got %q for %s", reason, sample)
		}
	}
}
