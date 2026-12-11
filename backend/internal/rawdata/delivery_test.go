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
			ctx := manager.Begin(t.Context(), 12, 9)
			wantRequestID := session(ctx).record.RequestID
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
				require.JSONEq(t, `"`+wantRequestID+`"`, string(row["request_id"]))
				require.JSONEq(t, tc.request, string(row["request"]))
				require.JSONEq(t, `200`, string(row["status_code"]))
				var response map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(row["response"], &response))
				require.Len(t, response, 2)
				require.JSONEq(t, tc.want, string(response["response_data"]))
				if tc.provider == "openai" {
					require.Equal(t, tc.want, string(response["response_data"]))
				}
				var streamEvents []deliveryStreamEvent
				require.NoError(t, json.Unmarshal(response["stream_events"], &streamEvents))
				require.Len(t, streamEvents, len(tc.events))
				for i, event := range tc.events {
					require.Empty(t, streamEvents[i].Event)
					if event == "[DONE]" {
						require.Equal(t, `"[DONE]"`, string(streamEvents[i].Data))
						continue
					}
					require.JSONEq(t, event, string(streamEvents[i].Data))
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

func TestDeliveryKeepsSSEEventNames(t *testing.T) {
	// Types live only on event: lines; JSON bodies omit "type" so a lost name
	// would make assembly and stream_events both fail to identify the event.
	body := strings.Join([]string{
		"event: message_start",
		`data: {"message":{"id":"msg_1","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
		"",
		"event: content_block_start",
		`data: {"index":0,"content_block":{"type":"text","text":""}}`,
		"",
		"event: content_block_delta",
		`data: {"index":0,"delta":{"text":"hi"}}`,
		"",
		"event: content_block_stop",
		`data: {"index":0}`,
		"",
		"event: message_delta",
		`data: {"delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":1}}`,
		"",
		"event: message_stop",
		"data: {}",
		"",
		"",
	}, "\r\n")
	line, err := encodeDelivery(&record{}, &Attempt{
		Protocol: "sse",
		Status:   200,
		request:  payload{bytes: []byte(`{"model":"claude-opus-5-5","system":"keep"}`)},
		response: payload{bytes: []byte(body)},
	})
	require.NoError(t, err)

	var row deliveryRecord
	require.NoError(t, json.Unmarshal(line, &row))
	require.Equal(t, 200, row.StatusCode)
	require.Len(t, row.Response.StreamEvents, 6)
	names := make([]string, len(row.Response.StreamEvents))
	for i, event := range row.Response.StreamEvents {
		names[i] = event.Event
		require.NotContains(t, string(event.Data), `"type":"message_`)
	}
	require.Equal(t, []string{
		"message_start", "content_block_start", "content_block_delta",
		"content_block_stop", "message_delta", "message_stop",
	}, names)
	require.JSONEq(t, `{"id":"msg_1","model":"claude-opus-5-5","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":1,"output_tokens":1},"stop_reason":"end_turn","stop_sequence":null}`, string(row.Response.Data))
}
