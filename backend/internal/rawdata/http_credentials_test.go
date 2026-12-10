package rawdata

import (
	"context"
	"encoding/json"
	"io"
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

	ctx := manager.Begin(context.Background(), 12, 9, "test-request")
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

	waitUntil(t, func() bool { return manager.Stats().Saved == 1 && len(manager.Batches()) == 1 })
	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var batch []struct {
		Attempts []struct {
			Request, Response string
		}
	}
	if err := json.NewDecoder(file).Decode(&batch); err != nil {
		t.Fatal(err)
	}
	if len(batch) != 1 || len(batch[0].Attempts) != 1 {
		t.Fatal("expected one archived attempt")
	}
	attemptData := batch[0].Attempts[0]
	if attemptData.Request != reqBody || attemptData.Response != respBody {
		t.Fatal("archive did not preserve the complete bodies")
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	saved, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "upstream-secret-token-xyz") || strings.Contains(string(saved), "upstream-api-key-999") {
		t.Fatal("archive included HTTP authentication headers")
	}
}
