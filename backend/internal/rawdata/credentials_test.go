package rawdata

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKnownCredentialsPreventArchive(t *testing.T) {
	const gatewayKey = "fixture-gateway-credential-secret"
	const upstreamKey = "fixture-upstream-credential-secret"
	for _, test := range []struct {
		name       string
		protocol   string
		request    []string
		response   []string
		completion string
		dropped    bool
	}{
		{"gateway key echoed", "http", []string{"{\"text\":\"" + gatewayKey + "\"}"}, []string{"{}"}, "eof", true},
		{"upstream key echoed", "http", []string{"{}"}, []string{"{\"text\":\"" + upstreamKey + "\"}"}, "eof", true},
		{"explicit key", "http", []string{"{\"api_key\":\"any-opaque-value\"}"}, []string{"{}"}, "eof", true},
		{"escaped key", "http", []string{"{\"api\\u005fkey\":\"opaque-value\"}"}, []string{"{}"}, "eof", true},
		{"escaped credential", "http", []string{"{\"text\":\"fixture-gateway-credential-\\u0073ecret\"}"}, []string{"{}"}, "eof", true},
		{"stream deltas", "sse", []string{"{}"}, []string{
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"fixture-upstream-\"}\n\n",
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"credential-secret\"}\n\n",
			"data: {\"type\":\"response.completed\"}\n\n",
		}, "closed", true},
		{"ws deltas", "websocket", []string{"{}"}, []string{
			"{\"type\":\"response.output_text.delta\",\"delta\":\"fixture-upstream-\"}",
			"{\"type\":\"response.output_text.delta\",\"delta\":\"credential-secret\"}",
			"{\"type\":\"response.completed\"}",
		}, "websocket_terminal", true},
		{"clean schema", "http", []string{"{\"tools\":[{\"parameters\":{\"properties\":{\"api_key\":{\"type\":\"string\"}}}}],\"input\":\"data:image/png;base64,AAAA\"}"},
			[]string{"{\"text\":\"raw body unchanged\",\"api_key\":\"\"}"}, "eof", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := testManager(t, t.TempDir(), nil)
			cfg := testConfig()
			cfg.RecordsPerFile = 1
			manager.Configure(cfg)
			ctx := manager.Begin(t.Context(), 12, 9, "", "gpt-6-astra", gatewayKey)
			attempt := Start(ctx, "openai", "gpt-6-astra", test.protocol, "upstream", upstreamKey)
			if attempt == nil {
				t.Fatal("capture not admitted")
			}
			for _, part := range test.request {
				attempt.Request([]byte(part))
			}
			attempt.RequestEnd()
			for _, part := range test.response {
				attempt.Response([]byte(part))
			}
			attempt.End(200, test.completion)
			Finish(ctx)
			waitUntil(t, func() bool {
				stats := manager.Stats()
				return stats.Saved+stats.Dropped["credential_detected"] > 0
			})
			stats := manager.Stats()
			if test.dropped {
				if stats.Dropped["credential_detected"] != 1 || stats.Saved != 0 || len(manager.Batches()) != 0 {
					t.Fatal("sensitive sample was not excluded")
				}
				return
			}
			if stats.Saved != 1 || len(manager.Batches()) != 1 {
				t.Fatal("clean sample was excluded")
			}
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
			if len(batch) != 1 || len(batch[0].Attempts) != 1 ||
				batch[0].Attempts[0].Request != strings.Join(test.request, "") ||
				batch[0].Attempts[0].Response != strings.Join(test.response, "") {
				t.Fatal("clean raw text changed")
			}
		})
	}
}

func TestCredentialsAreBoundedAndDeduplicated(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)
	ctx := manager.Begin(t.Context(), 12, 9, "", "gpt-6-astra", "fixture-secret")
	attempt := Start(ctx, "openai", "gpt-6-astra", "http", "upstream")
	for range maxCredentials * 2 {
		attempt.AddCredentials("fixture-secret")
	}
	if got := len(session(ctx).record.secrets); got != 1 {
		t.Fatalf("repeated known credential took %d slots", got)
	}
	attempt.AddCredentials(strings.Repeat("x", maxCredentialBytes+1))
	Finish(ctx)
	if manager.Stats().Dropped["credential_limit"] != 1 || len(manager.Batches()) != 0 {
		t.Fatal("an unbounded observed credential was accepted")
	}
}
