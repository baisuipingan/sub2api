package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type workbenchGPTLoopTestRepo struct {
	*workbenchRetryTestRepo
	replay         replayTestRepository
	finishedStatus string
	finishedCode   string
}

func (r *workbenchGPTLoopTestRepo) BrowserReplayState(ctx context.Context, run OfficeRun) (OfficeReplayState, error) {
	return r.replay.BrowserReplayState(ctx, run)
}

func (r *workbenchGPTLoopTestRepo) PinBrowserReplay(ctx context.Context, lease OfficeRunLease, checkpoint *OfficeReplayCheckpoint, nativeFrom int64) error {
	return r.replay.PinBrowserReplay(ctx, lease, checkpoint, nativeFrom)
}

func (r *workbenchGPTLoopTestRepo) BrowserContextArtifacts(context.Context, OfficeRun, []string) (map[string][]OfficeResource, error) {
	return nil, nil
}

func (r *workbenchGPTLoopTestRepo) GetOperation(ctx context.Context, user int64, run, id string) (*OfficeOperation, error) {
	return (&workbenchToolTestRepo{r.officeBridgeTestRepo}).GetOperation(ctx, user, run, id)
}

func (r *workbenchGPTLoopTestRepo) FinishRun(ctx context.Context, lease OfficeRunLease, status string, content json.RawMessage, code, message string) (*OfficeRun, error) {
	r.finishedStatus, r.finishedCode = status, code
	return r.officeBridgeTestRepo.FinishRun(ctx, lease, status, content, code, message)
}

func gptWorkbenchLoopFixture(router http.Handler) (*OfficeAgentService, *workbenchGPTLoopTestRepo, workbenchBrowserParameters) {
	svc, base := officeBridgeFixture(router)
	svc.settings = &SettingService{settingRepo: &workbenchSettingsStub{values: map[string]string{
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"browser_native_enabled":true,"agent_group_id":1}`,
	}}}
	params := workbenchBrowserParameters{HistoryVersion: workbenchReplayHistoryVersion, AgentLoopVersion: workbenchGPTLoopVersion,
		Protocol: workbenchProtocolResponses, ProfileModel: "gpt-6.2-sol"}
	base.lease.Run.BrowserDriven = true
	base.lease.Run.Parameters = workbenchNativeJSON(params)
	base.lease.Run.Limits.MaxOutputTokens = 0
	turn := OfficeReplayTurn{
		Sequence: 1,
		RunID:    base.lease.Run.ID,
		User:     OfficeMessage{Role: "user", Content: json.RawMessage(`{"text":"Check this"}`)},
	}
	repo := &workbenchGPTLoopTestRepo{
		workbenchRetryTestRepo: &workbenchRetryTestRepo{workbenchNativeBridgeRepo: &workbenchNativeBridgeRepo{officeBridgeTestRepo: base}},
		replay:                 replayTestRepository{state: OfficeReplayState{Turns: []OfficeReplayTurn{turn}}},
	}
	svc.repo = repo
	return svc, repo, params
}

func TestWorkbenchGPTLoopContinuesFromDurableToolResult(t *testing.T) {
	for _, test := range []struct {
		name       string
		disconnect bool
	}{{name: "attached"}, {name: "disconnect and resume", disconnect: true}} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			browser, disconnect := context.WithCancel(ctx)
			defer disconnect()
			var bodies [][]byte
			svc, repo, _ := gptWorkbenchLoopFixture(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				bodies = append(bodies, body)
				w.Header().Set("Content-Type", "text/event-stream")
				if len(bodies) == 1 {
					if test.disconnect {
						disconnect()
					}
					_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","status":"completed","call_id":"call_read","name":"web_read","arguments":"{}"}]}}`+"\n\n")
					return
				}
				_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","phase":"commentary","content":[{"type":"output_text","text":"I checked the result."}]},{"type":"message","phase":"final_answer","content":[{"type":"output_text","text":"The page was unavailable."}]}]}}`+"\n\n")
			}))
			require.NoError(t, svc.executeBrowserStep(ctx, browser, repo, repo.lease))
			if test.disconnect {
				require.Len(t, bodies, 1)
				require.Len(t, repo.ops, 1, "only the admitted model call runs after the browser disconnects")
				require.NoError(t, svc.executeBrowserStep(ctx, ctx, repo, repo.lease))
			}
			require.Len(t, bodies, 2)
			require.Len(t, repo.ops, 3)
			require.Equal(t, "WEB_READ_UNAVAILABLE", repo.ops["browser:tool:0:0"].Result.ErrorCode)
			require.Equal(t, gjson.GetBytes(bodies[0], "input.0").Raw, gjson.GetBytes(bodies[1], "input.0").Raw)
			require.Equal(t, "function_call_output", gjson.GetBytes(bodies[1], "input.3.type").String())
			require.Equal(t, "call_read", gjson.GetBytes(bodies[1], "input.3.call_id").String())
			require.Contains(t, gjson.GetBytes(bodies[1], "input.3.output").String(), "WEB_READ_UNAVAILABLE")
			require.Equal(t, OfficeRunCompleted, repo.finishedStatus)
			require.Equal(t, "The page was unavailable.", gjson.GetBytes(repo.finishedContent, "text").String())
		})
	}
}

func TestWorkbenchGPTLoopSavesOutputLimitWithoutDispatchOrRetry(t *testing.T) {
	calls := 0
	svc, repo, _ := gptWorkbenchLoopFixture(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"output_tokens":10},"output":[{"type":"message","phase":"final_answer","content":[{"type":"output_text","text":"The first section"}]},{"type":"function_call","status":"incomplete","call_id":"call_pending","name":"web_read","arguments":"{"}]}}`+"\n\n")
	}))
	ctx := context.Background()
	require.NoError(t, svc.executeBrowserStep(ctx, ctx, repo, repo.lease))
	require.Equal(t, 1, calls)
	require.Len(t, repo.ops, 1)
	var reply OfficeGatewayReply
	require.NoError(t, json.Unmarshal(repo.ops["browser:model:0"].Result.Output, &reply))
	require.False(t, reply.Retryable)
	require.NotNil(t, reply.Native)
	require.JSONEq(t, `null`, string(reply.Native.Native))
	require.Empty(t, reply.Native.Calls)
	require.Equal(t, OfficeRunPartiallyCompleted, repo.finishedStatus)
	require.Equal(t, "MODEL_OUTPUT_LIMIT", repo.finishedCode)
	require.Equal(t, "The first section", gjson.GetBytes(repo.finishedContent, "text").String())
}

func TestWorkbenchGPTLoopVersionPinsResponsesShape(t *testing.T) {
	svc, repo, params := gptWorkbenchLoopFixture(nil)
	run := repo.lease.Run
	run.SearchEnabled = true
	legacy := params
	legacy.AgentLoopVersion = 0
	input, err := svc.replayTestInput(t, repo, run, legacy, nil)
	require.NoError(t, err)
	_, oldBody, err := buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.Equal(t, browserInstructions(workbenchProtocolResponses, true, false), gjson.GetBytes(oldBody, "input.0.content.0.text").String())
	require.False(t, gjson.GetBytes(oldBody, "tool_choice").Exists())
	input, err = svc.replayTestInput(t, repo, run, params, nil)
	require.NoError(t, err)
	_, body, err := buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.Equal(t, "developer", gjson.GetBytes(body, "input.0.role").String())
	require.Contains(t, gjson.GetBytes(body, "input.0.content.0.text").String(), "# Context and authority")
	require.Contains(t, gjson.GetBytes(body, "input.0.content.0.text").String(), "# Web research")
	require.Equal(t, "Check this", gjson.GetBytes(body, "input.1.content").String())
	require.Equal(t, "auto", gjson.GetBytes(body, "tool_choice").String())
	require.True(t, gjson.GetBytes(body, "parallel_tool_calls").Bool())
	require.False(t, gjson.GetBytes(body, "max_output_tokens").Exists())
	require.False(t, gjson.GetBytes(body, "instructions").Exists())
	require.True(t, isWorkbenchGPTResponses(workbenchProtocolResponses, "gpt-6.2-sol", "public-alias"))
	require.False(t, isWorkbenchGPTResponses(workbenchProtocolResponses, "claude-sonnet", "gpt-public"))
	require.False(t, isWorkbenchGPTResponses(workbenchProtocolChatCompletions, "gpt-6.2-sol", "public-alias"))
}
