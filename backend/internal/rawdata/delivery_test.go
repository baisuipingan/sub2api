package rawdata

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestJSONLCaptureWritesDeliveryObjects(t *testing.T) {
	const gpt = "gpt-6-astra"
	const claude = "claude-opus-5-5"
	const gemini = "gemini-4-carbon"
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat = "jsonl"
	cfg.ModelAllowlist = []string{gpt, claude, gemini}
	manager.Configure(cfg)

	for _, tc := range []struct {
		provider string
		model    string
		request  string
		events   []string
		want     string
		session  string
		effort   string
	}{
		{
			provider: "openai", model: gpt,
			request: `{"model":"gpt-6-astra","client_metadata":{"session_id":"forwarded"},"reasoning":{"effort":"xhigh"},"prompt_cache_key":"request-cache","input":[{"encrypted_content":"sealed","image_url":"data:image/png;base64,AAAA"}]}`,
			events: []string{
				`{"type":"response.output_text.delta","delta":"ok"}`,
				`{"type":"response.completed","response":{"model":"gpt-6-astra","status":"completed","prompt_cache_key":"response-cache","output":[{"encrypted_content":"sealed-response","type":"reasoning"}],"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4,"unrecognized":{"amount":9007199254740993}}}}`,
				`[DONE]`,
			},
			want:   `{"model":"gpt-6-astra","status":"completed","prompt_cache_key":"response-cache","output":[{"encrypted_content":"sealed-response","type":"reasoning"}],"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4,"unrecognized":{"amount":9007199254740993}}}`,
			effort: "xhigh",
		},
		{
			provider: "anthropic", model: claude,
			request: `{"model":"claude-opus-5-5","system":"keep this"}`,
			events: []string{
				`{"type":"message_start","message":{"id":"msg_1","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":4,"cache_read_input_tokens":8,"output_tokens":0}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"plan"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"original"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call_1","name":"example","input":{}}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"token\":"}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"sample\"}"}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":5}}`,
				`{"type":"message_stop"}`,
			},
			want:    `{"id":"msg_1","model":"claude-opus-5-5","content":[{"type":"thinking","thinking":"plan","signature":"sig-original"},{"type":"tool_use","id":"call_1","name":"example","input":{"token":"sample"}}],"usage":{"input_tokens":4,"cache_read_input_tokens":8,"output_tokens":5},"stop_reason":"tool_use","stop_sequence":null}`,
			session: "client-claude",
		},
		{
			provider: "gemini", model: gemini,
			request: `{"contents":[{"role":"user","parts":[{"text":"example"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH"}}}`,
			events: []string{
				`{"modelVersion":"gemini-4-carbon","candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"first"}]}}],"usageMetadata":{"promptTokenCount":4}}`,
				`{"candidates":[{"index":0,"content":{"parts":[{"thoughtSignature":"original","functionCall":{"name":"example","args":{"x":1}}},{"inlineData":{"data":"AAAA","mimeType":"image/png"}}]},"finishReason":"MAX_TOKENS"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2,"totalTokenCount":6}}`,
			},
			want:   `{"modelVersion":"gemini-4-carbon","candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"first"},{"thoughtSignature":"original","functionCall":{"name":"example","args":{"x":1}}},{"inlineData":{"data":"AAAA","mimeType":"image/png"}}]},"finishReason":"MAX_TOKENS"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2,"totalTokenCount":6}}`,
			effort: "HIGH",
		},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			ctx := manager.Begin(t.Context(), 12, 9, tc.provider+"-request")
			ObserveClientSession(ctx, nil, tc.session)
			failed := Start(ctx, tc.provider, tc.model, "http", "upstream_http_entity")
			failed.Request([]byte(`{}`))
			failed.RequestEnd()
			failed.Response([]byte(`{"error":"rate limited"}`))
			failed.End(429, "eof")

			success := Start(ctx, tc.provider, tc.model, "sse", "upstream_http_entity")
			success.Request([]byte(tc.request))
			success.RequestEnd()
			success.Response([]byte("data: " + strings.Join(tc.events, "\r\n\r\ndata: ") + "\r\n\r\n"))
			success.End(200, "closed")
			Finish(ctx)
			waitUntil(t, func() bool { return manager.Stats().OpenRecords == 1 })
			require.True(t, manager.Flush(t.Context()))
			batches := manager.Batches()
			for _, batch := range batches {
				if batch.Models[tc.model]+batch.Models[tc.provider+":"+tc.model] != 1 {
					continue
				}
				file, err := manager.OpenBatch(batch.ID)
				require.NoError(t, err)
				defer func() { _ = file.Close() }()
				var row map[string]json.RawMessage
				require.NoError(t, json.NewDecoder(file).Decode(&row))
				require.Len(t, row, 6+boolInt(tc.session != ""))
				require.JSONEq(t, tc.request, string(row["request"]))
				require.JSONEq(t, `200`, string(row["status_code"]))
				var response map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(row["response"], &response))
				require.Len(t, response, 2)
				require.JSONEq(t, tc.want, string(response["response_data"]))
				if tc.provider == "openai" {
					require.Equal(t, tc.want, string(response["response_data"]))
				}
				var streamEvents []json.RawMessage
				require.NoError(t, json.Unmarshal(response["stream_events"], &streamEvents))
				require.Len(t, streamEvents, len(tc.events))
				for i, event := range tc.events {
					if event == "[DONE]" {
						require.Equal(t, `"[DONE]"`, string(streamEvents[i]))
						continue
					}
					require.JSONEq(t, event, string(streamEvents[i]))
				}
				if tc.session == "" {
					require.NotContains(t, row, "session_id")
				} else {
					require.JSONEq(t, `"`+tc.session+`"`, string(row["session_id"]))
				}
				if tc.effort == "" {
					require.Equal(t, "null", string(row["reasoning_effort"]))
				} else {
					require.JSONEq(t, `"`+tc.effort+`"`, string(row["reasoning_effort"]))
				}
				return
			}
			t.Fatal("no batch for the selected upstream model")
		})
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
