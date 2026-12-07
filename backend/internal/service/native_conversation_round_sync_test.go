package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeConversationRoundSyncReplayValidation(t *testing.T) {
	plain := json.RawMessage(`"Question"`)
	call := json.RawMessage(`[{"type":"toolCall","id":"call_1","name":"search","arguments":"{\"z\":1,\"a\":2}"}]`)
	result := json.RawMessage(`[{"type":"text","text":"Result"}]`)
	answer := json.RawMessage(`[{"type":"thinking","thinking":"","thinkingSignature":"{\"type\":\"reasoning\",\"id\":\"rs_1\",\"summary\":[],\"encrypted_content\":\"encrypted\"}"},{"type":"text","text":"Answer"}]`)
	replay := NativeConversationReplay{Version: 1, Context: NativeConversationReplayContext{Version: 1}}
	replay.Messages = []NativeConversationReplayMessage{
		{Role: "user", Timestamp: 1, Content: plain},
		{Role: "assistant", Timestamp: 2, Content: call, API: "openai-responses", Provider: "openai", Model: "GPT", StopReason: "toolUse"},
		{Role: "toolResult", Timestamp: 3, Content: result, ToolCallID: "call_1", ToolName: "search", IsError: new(bool)},
		{Role: "assistant", Timestamp: 4, Content: answer, API: "openai-responses", Provider: "openai", Model: "GPT", StopReason: "stop"},
	}
	require.True(t, validNativeReplay(replay))
	replay.Messages[2].ToolName = "other"
	require.False(t, validNativeReplay(replay))
	replay.Messages[2].ToolName = "search"
	replay.Messages[3].Content = json.RawMessage(`[{"type":"thinking","thinking":"private reasoning","thinkingSignature":"{\"type\":\"reasoning\",\"id\":\"rs_1\",\"summary\":[]}" }]`)
	require.False(t, validNativeReplay(replay))
	replay.Messages[3].Content = json.RawMessage(`[{"type":"thinking","thinking":"","thinkingSignature":"{\"type\":\"reasoning\",\"id\":\"rs_1\",\"summary\":[],\"content\":[\"leaked\"]}" }]`)
	require.False(t, validNativeReplay(replay))
	replay.Messages[3].Content = answer
	replay.Messages[0].Content = json.RawMessage(`[{"type":"image","data":"base64-data"}]`)
	require.False(t, validNativeReplay(replay))
	replay.Messages = nil
	require.True(t, validNativeReplay(replay))
	replay.Projected = true
	replay.Context.PrunedBeforeTurnID = uuid.NewString()
	raw, err := json.Marshal(replay)
	require.NoError(t, err)
	var projected NativeConversationReplay
	require.True(t, decodeReplayField(raw, &projected))
	require.True(t, projected.Projected)
	require.Equal(t, replay.Context.PrunedBeforeTurnID, projected.Context.PrunedBeforeTurnID)
	require.True(t, validNativeReplay(projected))
	projected.Context.PrunedBeforeTurnID = "invalid-turn-id"
	require.False(t, validNativeReplay(projected))
}

func TestNativeConversationRoundSyncManifestValidation(t *testing.T) {
	id := uuid.NewString()
	turn := NativeConversationTurn{ID: id, Status: "completed", Messages: []NativeConversationMessage{
		{ID: id + ":user", TurnID: id, Role: "user", Text: "hello", CreatedAt: time.Now()},
	}, Files: []NativeConversationFile{{
		VersionID: uuid.NewString(), Name: "Document.txt", State: "pending", Bytes: 1,
		MIME: "text/plain", Source: "generated", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}}}
	require.True(t, validNativeTurn(turn))
	turn.Files[0].CloudVersionID = uuid.NewString()
	require.False(t, validNativeTurn(turn))
	turn.Files[0].State = "synced"
	require.False(t, validNativeTurn(turn))
	turn.Files[0].ResourceID = uuid.NewString()
	require.True(t, validNativeTurn(turn))
	turn.Messages[0].TurnID = uuid.NewString()
	require.False(t, validNativeTurn(turn))
}

func TestNativeConversationRoundSyncToolPlacement(t *testing.T) {
	id := uuid.NewString()
	now := time.Now()
	outputs := make([]string, 17)
	for i := range outputs {
		outputs[i] = uuid.NewString()
	}
	turn := NativeConversationTurn{
		ID: id, Status: "completed",
		Messages: []NativeConversationMessage{
			{ID: "request", TurnID: id, Role: "user", Text: "Create the report", CreatedAt: now},
			{ID: "answer", TurnID: id, Role: "assistant", Text: "The report is ready", CreatedAt: now},
			{ID: "steering", TurnID: id, Role: "user", Text: "Add the chart", CreatedAt: now},
		},
		OutputVersionIDs: outputs,
	}
	for _, test := range []struct {
		name      string
		after     string
		delivered []string
		valid     bool
	}{
		{name: "legacy tool", valid: true},
		{name: "after steering", after: "steering", delivered: outputs[:16], valid: true},
		{name: "unknown anchor", after: "unrelated-request"},
		{name: "assistant anchor", after: "answer"},
		{name: "too many versions", after: "request", delivered: outputs},
		{name: "duplicate version", after: "request", delivered: []string{outputs[0], outputs[0]}},
		{name: "invalid version", after: "request", delivered: []string{"invalid"}},
		{name: "not a declared output", after: "request", delivered: []string{uuid.NewString()}},
	} {
		t.Run(test.name, func(t *testing.T) {
			turn.Tools = []NativeConversationTool{{
				Name: "交付最终文件", State: "done", AfterMessageID: test.after, DeliveredVersionIDs: test.delivered,
			}}
			require.Equal(t, test.valid, validNativeTurn(turn))
			if !test.valid {
				return
			}
			encoded, err := json.Marshal(turn)
			require.NoError(t, err)
			if test.after == "" {
				require.NotContains(t, string(encoded), "after_message_id")
				require.NotContains(t, string(encoded), "delivered_version_ids")
				require.NotContains(t, string(encoded), "tool_name")
				require.NotContains(t, string(encoded), "parameters_summary")
			}
			var decoded NativeConversationTurn
			decoder := json.NewDecoder(strings.NewReader(string(encoded)))
			decoder.DisallowUnknownFields()
			require.NoError(t, decoder.Decode(&decoded))
			require.Equal(t, turn.Tools, decoded.Tools)
			require.True(t, validNativeTurn(decoded))
		})
	}
}

func TestNativeConversationRoundSyncToolSummaries(t *testing.T) {
	id := uuid.NewString()
	file := uuid.NewString()
	turn := NativeConversationTurn{
		ID: id, Status: "completed",
		Messages: []NativeConversationMessage{{ID: "request", TurnID: id, Role: "user", Text: "Create the report", CreatedAt: time.Now()}},
		Files: []NativeConversationFile{{VersionID: file, Name: "report.txt", State: "pending", Bytes: 1,
			MIME: "text/plain", Source: "generated", SHA256: strings.Repeat("a", 64)}},
		OutputVersionIDs: []string{file},
		Tools: []NativeConversationTool{{
			ID: "tool-1-0", BatchID: "tool-batch-1:1", Name: "读取网页", State: "done",
			ToolName: "web_read", InputSummary: "图表设计", ParametersSummary: `{"url":"https://example.com"}`, ResultSummary: "图表设计说明",
			Sources: []NativeConversationCitation{{Title: "图表设计", URL: "https://example.com", Snippet: "图表设计说明"}},
		}, {
			ID: "tool-3-0", BatchID: "tool-batch-3", Name: "生成文件", State: "done", GeneratedVersionID: file,
		}},
	}
	require.True(t, validNativeTurn(turn))
	wire, err := json.Marshal(turn)
	require.NoError(t, err)
	var decoded NativeConversationTurn
	decoder := json.NewDecoder(strings.NewReader(string(wire)))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&decoded))
	require.Equal(t, turn.Tools, decoded.Tools)
	require.True(t, validNativeTurn(decoded))

	for _, test := range []struct {
		name   string
		mutate func(*NativeConversationTurn)
	}{
		{"invalid batch id", func(turn *NativeConversationTurn) { turn.Tools[0].BatchID = "tool batch" }},
		{"invalid tool name", func(turn *NativeConversationTurn) { turn.Tools[0].ToolName = "web.read" }},
		{"oversize tool name", func(turn *NativeConversationTurn) { turn.Tools[0].ToolName = strings.Repeat("a", 65) }},
		{"oversize summary", func(turn *NativeConversationTurn) { turn.Tools[0].InputSummary = strings.Repeat("x", 1537) }},
		{"oversize parameter summary", func(turn *NativeConversationTurn) { turn.Tools[0].ParametersSummary = strings.Repeat("长", 513) }},
		{"invalid parameter summary", func(turn *NativeConversationTurn) { turn.Tools[0].ParametersSummary = "x\x00y" }},
		{"invalid result", func(turn *NativeConversationTurn) { turn.Tools[0].ResultSummary = "x\x00y" }},
		{"oversize snippet", func(turn *NativeConversationTurn) { turn.Tools[0].Sources[0].Snippet = strings.Repeat("x", 1441) }},
		{"unpublished generated file", func(turn *NativeConversationTurn) { turn.OutputVersionIDs = nil }},
		{"generated file missing from turn", func(turn *NativeConversationTurn) { turn.Files = nil }},
		{"unfinished generated file", func(turn *NativeConversationTurn) { turn.Tools[1].State = "running" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var candidate NativeConversationTurn
			require.NoError(t, json.Unmarshal(wire, &candidate))
			test.mutate(&candidate)
			require.False(t, validNativeTurn(candidate))
		})
	}
}
