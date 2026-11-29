package service

import (
	"encoding/json"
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
