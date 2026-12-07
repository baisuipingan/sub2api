package rawdata

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestCapturePreservesCompleteBodiesWithoutGatewayHeaderLeak(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)

	// 验证网关不存储 HTTP 认证头（API Key 不落盘），但对正文中的代码/凭据样例/图片 Base64 全部完整保留
	reqBody := `{"model":"gpt-6-astra","input":"task-management-service sk-proj-1234567890abcdef data:image/png;base64,AAAA","tools":[{"parameters":{"properties":{"password":{"type":"string"},"api_key":{"type":"string"}}}}]}`
	respBody := `{"id":"resp_1","output":[{"text":"ok with Bearer example_token_123456"}]}`

	ctx := manager.Begin(context.Background(), 12, 9, "", "gpt-6-astra", "sk-gateway-live-secret-do-not-store")
	req, err := NewModelRequest(ctx, http.MethodPost, "https://models.example/v1/responses", []byte(reqBody), "openai", "")
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer upstream-secret-token-xyz")
	req.Header.Set("X-API-Key", "upstream-api-key-999")
	attempt := StartHTTP(req, "upstream_http_entity")
	if attempt == nil {
		t.Fatal("capture attempt was not admitted")
	}
	attempt.RequestEnd()
	attempt.Response([]byte(respBody))
	attempt.End(http.StatusOK, "eof")
	Finish(ctx)

	waitUntil(t, func() bool { return manager.Stats().Saved == 1 && len(manager.Batches()) == 1 })
	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	buf := make([]byte, 8192)
	n, _ := file.Read(buf)
	saved := string(buf[:n])

	if strings.Contains(saved, "upstream-secret-token-xyz") || strings.Contains(saved, "upstream-api-key-999") || strings.Contains(saved, "sk-gateway-live-secret-do-not-store") {
		t.Fatalf("HTTP header API key leaked into saved rawdata: %s", saved)
	}
	if !strings.Contains(saved, "task-management-service") || !strings.Contains(saved, "data:image/png;base64,AAAA") {
		t.Fatalf("request body was not preserved intact: %s", saved)
	}
}

func TestProxyCredentialsParsesPassword(t *testing.T) {
	proxySecrets := ProxyCredentials("http://proxy-user:opaque%2Bpassword@proxy.example")
	if len(proxySecrets) != 2 || proxySecrets[0] != "opaque+password" {
		t.Fatal("proxy credentials were not decoded")
	}
}
