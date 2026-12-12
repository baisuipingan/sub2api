//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWSPassthroughUsageMeta_InitFromFirstFrame_MappedModelCandidate(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"sol","reasoning":{"effort":"max"}}`)

	meta := newOpenAIWSPassthroughUsageMeta("sol", body)
	meta.initFromFirstFrame(body, "gpt-5.6-sol")

	got := meta.reasoningEffort.Load()
	require.NotNil(t, got, "reasoning effort should be set")
	require.Equal(t, "max", *got, "mapped model gpt-5.6-sol should preserve max")
}

func TestWSPassthroughUsageMeta_InitFromFirstFrame_LegacyMax(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"gpt-5.4","reasoning":{"effort":"max"}}`)

	meta := newOpenAIWSPassthroughUsageMeta("gpt-5.4", body)
	meta.initFromFirstFrame(body, "gpt-5.4")
	_, err := meta.applyReasoningEffort(body, "gpt-5.4", nil)
	require.NoError(t, err)

	got := meta.reasoningEffort.Load()
	require.NotNil(t, got)
	require.Equal(t, "xhigh", *got)
	requested := meta.requestedReasoningEffort.Load()
	require.NotNil(t, requested)
	require.Equal(t, "max", *requested, "usage should keep the pre-mapping requested effort")

	meta.updateFromResponseCreate(body, "future-model", "gpt-5.4")
	require.Equal(t, "max", *meta.reasoningEffort.Load())
}

func TestWSPassthroughUsageMeta_UpdateFromResponseCreate_MappedModelCandidate(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"sol","reasoning":{"effort":"max"}}`)

	meta := newOpenAIWSPassthroughUsageMeta("sol", body)
	meta.updateFromResponseCreate(body, "gpt-5.6-sol", "sol")

	got := meta.reasoningEffort.Load()
	require.NotNil(t, got)
	require.Equal(t, "max", *got, "mapped model should preserve max on multi-turn update")
}

func TestWSPassthroughUnspecifiedEffortFollowsSession(t *testing.T) {
	meta := newOpenAIWSPassthroughUsageMeta("client-model", nil)
	hooks := &OpenAIWSIngressHooks{ReasoningEffortMappings: []ReasoningEffortMapping{{From: ReasoningEffortUnspecified, To: "high", Model: "client-model"}}}
	omitted := []byte(`{"type":"response.create","input":[]}`)
	check := func(payload []byte, requested, forwarded string) {
		t.Helper()
		model := meta.requestModelForFrame(payload)
		next, err := meta.applyReasoningEffort(payload, model, hooks)
		require.NoError(t, err)
		require.Equal(t, requested, optionalStringValue(meta.requestedReasoningEffort.Load()))
		require.Equal(t, forwarded, gjson.GetBytes(next, "reasoning.effort").String())
	}
	check(omitted, ReasoningEffortUnspecified, "high")
	for _, frame := range []string{`{"type":"response.cancel"}`, `{"type":"session.update","session":{"model":"client-model"}}`} {
		payload := []byte(frame)
		next, _, err := applyOpenAIWSReasoningEffortPolicy(payload, hooks, "client-model")
		require.NoError(t, err)
		require.Equal(t, payload, next)
	}
	meta.updateSession([]byte(`{"type":"session.update","session":{"reasoning":{"effort":"none"}}}`))
	check(omitted, "", "")
	meta.updateSession([]byte(`{"type":"session.update","session":{"instructions":"new"}}`))
	check(omitted, "", "")
	check([]byte(`{"type":"response.create","reasoning":{"effort":"low"}}`), "low", "low")
	meta.updateSession([]byte(`{"type":"session.update","session":{"reasoning":{"effort":null}}}`))
	check(omitted, ReasoningEffortUnspecified, "high")
	meta.updateSession([]byte(`{"type":"session.update","session":{"model":"other-model"}}`))
	check(omitted, "", "")
	check([]byte(`{"type":"response.create","model":"client-model","input":[{"type":"configuration_update","reasoning":{"effort":"none"}}]}`), "none", "")
}

func TestWSPassthroughFollowupMapsLegacyProAfterNormalization(t *testing.T) {
	upstream := newStagedPassthroughConn()
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	account := passthroughLifecycleAccount()
	account.Type = AccountTypeOAuth
	account.Credentials = map[string]any{"access_token": "test-access"}
	account.Extra = map[string]any{"openai_oauth_responses_websockets_v2_mode": OpenAIWSIngressModePassthrough}
	hooks := &OpenAIWSIngressHooks{ReasoningEffortMappings: []ReasoningEffortMapping{
		{From: ReasoningEffortUnspecified, To: "high"}, {From: "max", To: "low"},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	server, _ := startPassthroughLifecycleServerWithHooks(t, ctx, newPassthroughLifecycleService(cfg, upstream), account,
		func(*gin.Context) *OpenAIWSIngressHooks { return hooks })
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1"}`)
	defer func() { _ = client.CloseNow() }()
	assertNextEffort := func(want string) {
		t.Helper()
		select {
		case payload := <-upstream.writes:
			require.Equal(t, want, gjson.GetBytes(payload, "reasoning.effort").String())
		case <-ctx.Done():
			t.Fatal("timed out waiting for forwarded response.create")
		}
	}
	assertNextEffort("high")
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_first","model":"gpt-5.1"}}`)
	_, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
	require.NoError(t, err)
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","previous_response_id":"resp_first","reasoning":{"mode":"pro"}}`)))
	assertNextEffort("low")
}
