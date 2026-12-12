package rawdata

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCapturePreservesCompleteBodiesWithoutGatewayHeaderLeak(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	manager.Configure(testConfig())

	// 验证网关不存储 HTTP 认证头（API Key 不落盘），但对正文中的代码/凭据样例/图片 Base64 全部完整保留
	reqBody := `{"model":"gpt-6-astra","input":"task-management-service sk-proj-1234567890abcdef data:image/png;base64,AAAA","tools":[{"parameters":{"properties":{"password":{"type":"string"},"api_key":{"type":"string"}}}}]}`
	respBody := `{"id":"resp_1","output":[{"text":"ok with [REDACTED_TOKEN]"}]}`

	ctx := manager.Begin(context.Background(), 12, 9)
	req, err := NewModelRequest(ctx, http.MethodPost, "https://models.example/v1/responses", []byte(reqBody), "openai", "")
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer upstream-secret-token-xyz")
	req.Header.Set("X-API-Key", strings.Repeat("upstream-api-key-999", 600))
	attempt := StartHTTP(req, "upstream_http_entity")
	if attempt == nil {
		t.Fatal("capture attempt was not admitted")
	}
	attempt.RequestEnd()
	attempt.Response([]byte(respBody))
	attempt.End(http.StatusOK, "eof")
	Finish(ctx)

	waitWritten(t, manager, 1)
	line := onlyLine(t, manager)
	var row deliveryRecord
	if err := json.Unmarshal(line, &row); err != nil {
		t.Fatal(err)
	}
	if string(row.Request) != reqBody || string(row.Response.Data) != respBody {
		t.Fatal("archive did not preserve the complete bodies")
	}
	if strings.Contains(string(line), "upstream-secret-token-xyz") || strings.Contains(string(line), "upstream-api-key-999") {
		t.Fatal("archive included HTTP authentication headers")
	}
}
