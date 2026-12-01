package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
)

const officeMaxModelResponse = 1 << 20

// OfficeGatewayReply is an internal, bounded response inbox. It is never a
// public conversation message and never includes an Authorization header.
type OfficeGatewayReply struct {
	Status           int                   `json:"status"`
	ContentType      string                `json:"content_type,omitempty"`
	Body             []byte                `json:"body,omitempty"`
	RequestID        string                `json:"request_id"`
	Native           *workbenchNativeReply `json:"native_reply,omitempty"`
	IncompleteReason string                `json:"incomplete_reason,omitempty"`
	ErrorCode        string                `json:"error_code,omitempty"`
	Retryable        bool                  `json:"retryable,omitempty"`
	RetryAfterMillis int64                 `json:"retry_after_ms,omitempty"`
}

type workbenchGatewayOutcome struct {
	status                int
	code                  string
	hasUsage              bool
	cacheReadTokens       int
	browserModel          bool
	privateModelReasoning bool
	upstreamAttempted     bool
	upstreamStarted       time.Time
	upstreamUncertain     bool
	settlementFailed      bool
}

func IsBrowserModelGatewayRequest(ctx context.Context) bool {
	outcome, _ := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome)
	return outcome != nil && outcome.browserModel
}

// MarkBrowserModelPrivateReasoning applies the replay privacy of the trusted
// upstream route to its browser operation. Live event delivery is unaffected.
func MarkBrowserModelPrivateReasoning(ctx context.Context) {
	if outcome, _ := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome); outcome != nil && outcome.browserModel {
		outcome.privateModelReasoning = true
	}
}

func MarkBrowserModelUpstreamAttempt(ctx context.Context) {
	if outcome, _ := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome); outcome != nil && outcome.browserModel {
		if !outcome.upstreamAttempted {
			outcome.upstreamStarted = time.Now()
		}
		outcome.upstreamAttempted = true
	}
}

// BrowserModelMayFailover preserves normal rejection-based account routing.
// Transport and inference failures may have reached the upstream model, so
// neither the gateway nor its browser caller should repeat them automatically.
func BrowserModelMayFailover(ctx context.Context, failure *UpstreamFailoverError) bool {
	outcome, _ := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome)
	if outcome == nil || !outcome.browserModel || failure.IsCredentialFailure() ||
		(failure.StatusCode == http.StatusTooManyRequests && failure.StreamFailedFrame == nil) {
		return true
	}
	outcome.upstreamUncertain = failure.StatusCode < 400 || failure.StatusCode >= 500 ||
		failure.StatusCode == http.StatusRequestTimeout || failure.StreamFailedFrame != nil
	return false
}

func MarkBrowserModelSettlementFailed(ctx context.Context) {
	if outcome, _ := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome); outcome != nil && outcome.browserModel {
		outcome.settlementFailed = true
	}
}

// IsWorkbenchGatewayRequest recognizes requests created by the internal bridge.
func IsWorkbenchGatewayRequest(ctx context.Context) bool {
	groupID, _ := ctx.Value(ctxkey.WorkbenchGroupID).(int64)
	return groupID > 0
}

// MarkWorkbenchGatewayFailure records a local gateway decision for the browser
// workbench without changing the public response format for any protocol.
func MarkWorkbenchGatewayFailure(ctx context.Context, status int, code string) {
	if outcome, ok := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome); ok && outcome.code == "" && status >= 400 && code != "" {
		outcome.status, outcome.code = status, strings.ToUpper(code)
	}
}

// MarkWorkbenchGatewayUpstreamFailure classifies terminal upstream errors using
// only trusted status and credential metadata.
func MarkWorkbenchGatewayUpstreamFailure(ctx context.Context, status int, credentialError bool) {
	switch {
	case credentialError || status == http.StatusUnauthorized || status == http.StatusForbidden:
		MarkWorkbenchGatewayFailure(ctx, http.StatusBadGateway, "MODEL_UPSTREAM_ACCESS_DENIED")
	case status == http.StatusTooManyRequests:
		MarkWorkbenchGatewayFailure(ctx, status, "MODEL_UPSTREAM_RATE_LIMITED")
	case status >= http.StatusInternalServerError && status <= 599:
		MarkWorkbenchGatewayFailure(ctx, http.StatusServiceUnavailable, "MODEL_UPSTREAM_UNAVAILABLE")
	}
}

// MarkWorkbenchGatewayUsage makes upstream usage available to the retry
// policy even when a protocol adapter did not send a usage frame.
func MarkWorkbenchGatewayUsage(ctx context.Context, result *OpenAIForwardResult) {
	outcome, ok := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome)
	if !ok || result == nil {
		return
	}
	tokens := result.Usage.billingUsageTokens()
	outcome.cacheReadTokens = max(outcome.cacheReadTokens, tokens.CacheReadTokens)
	outcome.hasUsage = outcome.hasUsage || tokens != (UsageTokens{}) ||
		result.ImageCount > 0 || result.VideoCount > 0 || result.SearchCount > 0 || result.WebSearchCalls > 0 || result.AudioUsage != nil
}

// MarkWorkbenchGatewayNativeUsage applies the same retry guard to native
// Claude/Gemini responses and protocol adapters using ForwardResult.
func MarkWorkbenchGatewayNativeUsage(ctx context.Context, result *ForwardResult) {
	outcome, ok := ctx.Value(ctxkey.WorkbenchGatewayOutcome).(*workbenchGatewayOutcome)
	if !ok || result == nil {
		return
	}
	tokens := result.Usage.billingUsageTokens()
	outcome.cacheReadTokens = max(outcome.cacheReadTokens, tokens.CacheReadTokens)
	outcome.hasUsage = outcome.hasUsage || tokens != (UsageTokens{}) ||
		result.ImageCount > 0 || result.SearchCount > 0 || result.AudioUsage != nil || result.CacheStorageTokenHours > 0
}

// InvokeModel uses the ordinary gateway router and persists bounded results
// before returning them to the worker. Assistant SSE text is exposed separately
// as Go-owned conversation events; completed inbox replay never calls upstream.
func (s *OfficeAgentService) InvokeModel(ctx context.Context, lease OfficeRunLease, operationID string, body []byte) (*OfficeGatewayReply, error) {
	return s.InvokeModelPurpose(ctx, lease, operationID, body, "")
}
func (s *OfficeAgentService) InvokeModelPurpose(ctx context.Context, lease OfficeRunLease, operationID string, body []byte, purpose string) (*OfficeGatewayReply, error) {
	if purpose != "" && purpose != "context_compaction" {
		return nil, ErrOfficeInvalid
	}
	if !s.Enabled() {
		return nil, ErrOfficeDisabled
	}
	if !officeIdentifier(operationID, 128) || len(body) == 0 {
		return nil, ErrOfficeInvalid
	}
	if s.modelRequestBodyLimit > 0 && int64(len(body)) > s.modelRequestBodyLimit {
		return nil, ErrOfficeModelInputTooLarge
	}
	normalized, err := normalizeOfficeModelRequest(body, lease.Run)
	if err != nil {
		return nil, err
	}
	if s.modelRequestBodyLimit > 0 && int64(len(normalized)) > s.modelRequestBodyLimit {
		return nil, ErrOfficeModelInputTooLarge
	}
	return s.invokeOfficeGateway(ctx, lease, operationID, "/v1/chat/completions", normalized, purpose, "")
}

func (s *OfficeAgentService) invokeOfficeGateway(ctx context.Context, lease OfficeRunLease, operationID, endpoint string, normalized []byte, purpose string, protocol workbenchProtocol) (*OfficeGatewayReply, error) {
	if s.modelRequestBodyLimit > 0 && int64(len(normalized)) > s.modelRequestBodyLimit {
		return nil, ErrOfficeModelInputTooLarge
	}
	if err := s.repo.CheckLease(ctx, lease); err != nil {
		return nil, err
	}
	key, err := s.authorize(ctx, lease.Run)
	if err != nil {
		return nil, err
	}
	requestID := "office-" + officeDigest([]byte(lease.Run.ID + ":" + operationID))[:40]
	digest := sha256.New()
	_, _ = io.WriteString(digest, purpose+":")
	if protocol != "" {
		_, _ = io.WriteString(digest, endpoint+":")
	}
	_, _ = digest.Write(normalized)
	// Replay fences on the exact request digest. The next step reconstructs
	// the request from the conversation and recorded tool exchanges.
	op, _, err := s.repo.PrepareOperation(ctx, lease, OfficeOperationPrepare{ID: operationID, Kind: OfficeOperationModel,
		InputHash: hex.EncodeToString(digest.Sum(nil)), RequestID: requestID})
	if err != nil {
		return nil, err
	}
	if op.State == OfficeOperationCompleted && op.Result != nil {
		var reply OfficeGatewayReply
		if json.Unmarshal(op.Result.Output, &reply) != nil {
			return nil, ErrOfficeResultUnknown
		}
		return &reply, nil
	}
	if op.State != OfficeOperationPrepared {
		return nil, ErrOfficeResultUnknown
	}
	captureResponses := lease.Run.BrowserDriven && protocol == workbenchProtocolResponses
	if captureResponses {
		select {
		case officeResponsesCaptureSlots <- struct{}{}:
			defer func() { <-officeResponsesCaptureSlots }()
		default:
			return nil, ErrOfficeStepBusy
		}
	}
	if !lease.Run.BrowserDriven {
		select {
		case s.modelSlots <- struct{}{}:
			defer func() { <-s.modelSlots }()
		default:
			return nil, ErrOfficeCapacity // Still prepared; no supplier call was sent.
		}
	}
	if _, err := s.repo.DispatchOperation(ctx, lease, operationID); err != nil {
		return nil, err
	}
	// No request-derived Gin context or response writer is retained. The bounded
	// call may finish its usage/result after the worker connection disconnects.
	deadline := time.Now().Add(time.Duration(min(lease.Run.Limits.MaxRunSeconds, 300)) * time.Second)
	if !lease.Run.BrowserDriven && lease.Run.StartedAt != nil {
		deadline = minOfficeTime(deadline, lease.Run.StartedAt.Add(time.Duration(int64(lease.Run.Limits.MaxRunSeconds)+lease.Run.PausedSeconds)*time.Second))
	}
	baseCtx := ctx
	if !lease.Run.BrowserDriven {
		baseCtx = context.WithoutCancel(ctx)
	}
	callCtx, cancel := context.WithDeadline(baseCtx, deadline)
	defer cancel()
	callCtx = context.WithValue(callCtx, ctxkey.ClientRequestID, requestID)
	var outcome workbenchGatewayOutcome
	if lease.Run.BrowserDriven {
		callCtx = context.WithValue(callCtx, ctxkey.WorkbenchGatewayOutcome, &outcome)
	}
	if lease.Run.GroupID > 0 {
		callCtx = context.WithValue(callCtx, ctxkey.WorkbenchGroupID, lease.Run.GroupID)
	}
	if lease.Run.BrowserDriven && protocol == workbenchProtocolAnthropic {
		callCtx = context.WithValue(callCtx, ctxkey.WorkbenchAnthropicMessages, true)
	}
	request, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, s.unknownOfficeOperation(lease, operationID)
	}
	requestmodel.ResetRequestBody(request, normalized)
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "sub2api-office-agent-pilot")
	if lease.Run.BrowserDriven {
		request.Header.Set("User-Agent", "HaHaCode-Workbench/1.0")
		request.Header.Set("session_id", lease.Run.ConversationID)
	}
	if protocol == workbenchProtocolAnthropic {
		request.Header.Set("anthropic-version", "2023-06-01")
	}
	request.RemoteAddr = "127.0.0.1:0"
	s.mu.RLock()
	router := s.router
	s.mu.RUnlock()
	writer := &officeBoundedWriter{header: make(http.Header), limit: officeMaxModelResponse, cancel: cancel}
	var requested struct {
		Stream bool `json:"stream"`
	}
	_ = json.Unmarshal(normalized, &requested)
	var live *officeLiveStream
	if (requested.Stream || protocol != "") && purpose != "context_compaction" {
		live = &officeLiveStream{ctx: callCtx, service: s, lease: lease, operation: operationID}
	}
	preserveResponsesPartial := captureResponses && workbenchRunUsesGPTLoop(lease.Run)
	if captureResponses {
		writer.responses = &officeResponsesCapture{
			stream: workbenchNativeStream{protocol: protocol, preserveResponsesPartial: preserveResponsesPartial},
			live:   live,
		}
	} else if live != nil {
		if protocol != "" {
			live.native = &workbenchNativeStream{protocol: protocol}
		}
		writer.onWrite = live.write
	}
	// Cancellation/lease loss stops new work; bounded monitoring also terminates
	// this in-flight request. Any late usage remains the original gateway's job.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-callCtx.Done():
				return
			case <-ticker.C:
				check, checkCancel := context.WithTimeout(callCtx, time.Second)
				err := s.repo.CheckLease(check, lease)
				checkCancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	func() {
		defer close(stop)
		defer func() {
			if recover() != nil {
				writer.err = errOfficeGatewayPanic
			}
		}()
		router.ServeHTTP(writer, request)
	}()
	<-done
	if writer.err == nil {
		switch {
		case writer.responses != nil && writer.responses.used:
			writer.err = writer.responses.flushProgress()
		case live != nil:
			writer.err = live.flush()
		}
	}
	complete := officeResponseComplete(writer)
	reply := &OfficeGatewayReply{Status: writer.status, ContentType: writer.header.Get("Content-Type"),
		Body: writer.body.Bytes(), RequestID: requestID}
	var parseErr error
	var stream *workbenchNativeStream
	if live != nil {
		stream = live.native
	}
	if protocol != "" && writer.status >= 200 && writer.status < 300 {
		var parsed workbenchNativeReply
		if writer.responses != nil && writer.responses.used {
			stream = &writer.responses.stream
			parsed, parseErr = writer.responses.result()
			if writer.err == nil && errors.Is(parseErr, io.ErrShortBuffer) {
				writer.err = parseErr
			}
		} else {
			stream = &workbenchNativeStream{protocol: protocol, preserveResponsesPartial: preserveResponsesPartial}
			parsed, parseErr = stream.readResponse(writer.body.Bytes())
		}
		var upstream *workbenchNativeUpstreamError
		switch {
		case parseErr == nil:
			reply.Native = &parsed
			complete = true
		case errors.As(parseErr, &upstream):
			reply.IncompleteReason = upstream.Reason
			if upstream.Code != "" {
				reply.Status, reply.ErrorCode = http.StatusBadGateway, upstream.Code
			}
			complete = true
		default:
			complete = false
		}
	} else if protocol != "" && writer.status >= 400 && writer.status <= 599 {
		// An HTTP rejection is still known when its error body is empty or not JSON.
		complete = true
	}
	if protocol != "" && outcome.code != "" {
		// A keepalive may have committed HTTP 200 before a gateway failure.
		// Keep the parsed stream for the output and usage retry guards.
		reply.Status = outcome.status
		reply.ErrorCode = outcome.code
		reply.Native, reply.IncompleteReason = nil, ""
		complete = true
	}
	settlementStatus := reply.Status
	if stream != nil && reply.ErrorCode != "" && writer.status == http.StatusOK {
		// Preserve the gateway status for SSE failures, which may have usage.
		settlementStatus = writer.status
	}
	if writer.err != nil || !complete {
		var code, reason string
		if lease.Run.BrowserDriven && protocol != "" && ctx.Err() == nil {
			code, reason = workbenchModelResponseFailure(writer.err, parseErr, callCtx.Err())
		}
		if code == "" {
			if repo, ok := s.repo.(workbenchBrowserRepository); lease.Run.BrowserDriven && ok {
				fence, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				return nil, repo.ResolveBrowserDispatch(fence, lease, operationID)
			}
			return nil, s.unknownOfficeOperation(lease, operationID)
		}
		slog.Warn("workbench model response rejected", "request_id", requestID, "run_id", lease.Run.ID,
			"operation_id", operationID, "protocol", protocol, "code", code, "reason", reason)
		reply.Status, reply.ErrorCode = http.StatusBadGateway, code
		reply.Native, reply.IncompleteReason = nil, ""
		settlementStatus = writer.status
	}
	if protocol != "" {
		if reply.ErrorCode == "" {
			reply.ErrorCode = officeGatewayErrorCode(reply.Body)
		}
		reply.Body = nil
		if lease.Run.BrowserDriven && ctx.Err() == nil && (callCtx.Err() == nil || reply.ErrorCode == "MODEL_STREAM_TIMEOUT") {
			reply.RetryAfterMillis = workbenchModelRetryAfter(writer.header.Get("Retry-After"), time.Now())
			reply.Retryable = !outcome.hasUsage && isWorkbenchRetryableModelFailure(reply) &&
				(stream == nil || (!stream.done && !stream.completed && !stream.hasUsage && !stream.hasResponseOutput()))
		}
	}
	encoded, err := json.Marshal(reply)
	if err == nil && captureResponses {
		// The repository also bounds the outer result envelope.
		envelope, _ := json.Marshal(OfficeOperationResult{HTTPStatus: settlementStatus})
		if len(encoded)+len(envelope)-len("null") > OfficeMaxOperationResultBytes {
			slog.Warn("workbench model response rejected", "request_id", requestID, "run_id", lease.Run.ID,
				"operation_id", operationID, "protocol", protocol, "code", "MODEL_RESPONSE_TOO_LARGE", "reason", "stored response size limit")
			reply = &OfficeGatewayReply{Status: http.StatusBadGateway, ContentType: reply.ContentType,
				RequestID: reply.RequestID, ErrorCode: "MODEL_RESPONSE_TOO_LARGE"}
			encoded, err = json.Marshal(reply)
		}
	}
	if err != nil || len(encoded) > OfficeMaxOperationResultBytes {
		return nil, s.unknownOfficeOperation(lease, operationID)
	}
	// A lost downstream acknowledgement can re-read this inbox; no new model
	// invocation is made. A cancelled run may accept only this original result.
	storeCtx, storeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer storeCancel()
	_, err = s.repo.RecordOperationResult(storeCtx, lease, operationID, OfficeOperationResult{Output: encoded, HTTPStatus: settlementStatus})
	if err != nil {
		return nil, ErrOfficeResultUnknown
	}
	return reply, nil
}

func officeGatewayErrorCode(body []byte) string {
	var decoded struct {
		Code  json.RawMessage `json:"code"`
		Error struct {
			Code json.RawMessage `json:"code"`
			Type string          `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &decoded) != nil {
		return ""
	}
	for _, field := range []json.RawMessage{decoded.Error.Code, decoded.Code} {
		var code string
		if json.Unmarshal(field, &code) == nil && officeIdentifier(code, 64) {
			return strings.ToUpper(code)
		}
	}
	switch decoded.Error.Type {
	case "model_not_found", "billing_service_error", "rate_limit_exceeded":
		return strings.ToUpper(decoded.Error.Type)
	}
	return ""
}

func (reply OfficeGatewayReply) workbenchResult(protocol workbenchProtocol) (workbenchNativeReply, error) {
	if reply.Native != nil {
		return *reply.Native, nil
	}
	if reply.IncompleteReason != "" {
		return workbenchNativeReply{}, &workbenchNativeUpstreamError{Reason: reply.IncompleteReason}
	}
	return parseWorkbenchNativeResponse(protocol, reply.Body)
}

func (s *OfficeAgentService) unknownOfficeOperation(lease OfficeRunLease, operationID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.repo.MarkOperationUnknown(ctx, lease, operationID, "model result could not be confirmed; automatic replay is disabled")
	return ErrOfficeResultUnknown
}

func normalizeOfficeModelRequest(body []byte, run OfficeRun) ([]byte, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		return nil, ErrOfficeInvalid
	}
	allowed := map[string]bool{"model": true, "messages": true, "tools": true, "tool_choice": true,
		"parallel_tool_calls": true, "max_tokens": true, "max_completion_tokens": true, "stream": true,
		"stream_options": true, "temperature": true, "top_p": true, "reasoning_effort": true, "response_format": true}
	for name := range fields {
		if !allowed[name] {
			return nil, ErrOfficeInvalid
		}
	}
	var model string
	if json.Unmarshal(fields["model"], &model) != nil || model != run.Model {
		return nil, ErrOfficeRouteChanged
	}
	var messages []struct {
		Role             string          `json:"role"`
		Content          json.RawMessage `json:"content"`
		ToolCalls        json.RawMessage `json:"tool_calls"`
		ToolID           string          `json:"tool_call_id"`
		ReasoningContent json.RawMessage `json:"reasoning_content"`
	}
	if json.Unmarshal(fields["messages"], &messages) != nil || len(messages) == 0 || len(messages) > 2000 {
		return nil, ErrOfficeInvalid
	}
	var capabilities struct {
		SupportsVision      bool `json:"supports_vision"`
		ReplayToolReasoning bool `json:"replay_tool_reasoning"`
	}
	_ = json.Unmarshal(run.Parameters, &capabilities)
	images := 0
	for _, message := range messages {
		if message.Role != "system" && message.Role != "user" && message.Role != "assistant" && message.Role != "tool" {
			return nil, ErrOfficeInvalid
		}
		if len(message.ReasoningContent) != 0 {
			var reasoning string
			var toolCalls []json.RawMessage
			if !capabilities.ReplayToolReasoning || message.Role != "assistant" || len(fields["tools"]) == 0 ||
				json.Unmarshal(message.ReasoningContent, &reasoning) != nil || reasoning == "" ||
				json.Unmarshal(message.ToolCalls, &toolCalls) != nil || len(toolCalls) == 0 {
				return nil, ErrOfficeInvalid
			}
		}
		if len(message.Content) == 0 || string(message.Content) == "null" {
			continue
		}
		var text string
		if json.Unmarshal(message.Content, &text) == nil {
			continue
		}
		if !capabilities.SupportsVision || run.Mode != "office" || message.Role != "user" {
			return nil, ErrOfficeInvalid
		}
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL *struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if json.Unmarshal(message.Content, &parts) != nil || len(parts) == 0 || len(parts) > 4 {
			return nil, ErrOfficeInvalid
		}
		for _, part := range parts {
			switch part.Type {
			case "text":
				if part.ImageURL != nil {
					return nil, ErrOfficeInvalid
				}
			case "image_url":
				images++
				if images > 1 || part.ImageURL == nil {
					return nil, ErrOfficeInvalid
				}
				u := part.ImageURL.URL
				var encoded, mime string
				if strings.HasPrefix(u, "data:image/png;base64,") {
					mime = "png"
					encoded = strings.TrimPrefix(u, "data:image/png;base64,")
				} else if strings.HasPrefix(u, "data:image/jpeg;base64,") {
					mime = "jpeg"
					encoded = strings.TrimPrefix(u, "data:image/jpeg;base64,")
				} else {
					return nil, ErrOfficeInvalid
				}
				if len(encoded) > 128<<10 {
					return nil, ErrOfficeInvalid
				}
				data, e := base64.StdEncoding.Strict().DecodeString(encoded)
				if e != nil || len(data) > 96<<10 {
					return nil, ErrOfficeInvalid
				}
				cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
				if e != nil || format != mime || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 4<<20 {
					return nil, ErrOfficeInvalid
				}
			default:
				return nil, ErrOfficeInvalid
			}
		}
	}
	var maxTokens, maxCompletion int
	for name, ptr := range map[string]*int{"max_tokens": &maxTokens, "max_completion_tokens": &maxCompletion} {
		if raw, ok := fields[name]; ok {
			if json.Unmarshal(raw, ptr) != nil || *ptr < 1 || *ptr > run.Limits.MaxOutputTokens {
				return nil, ErrOfficeBudgetExceeded
			}
		}
	}
	if maxTokens != 0 && maxCompletion != 0 {
		return nil, ErrOfficeInvalid
	}
	if maxTokens == 0 && maxCompletion == 0 {
		return nil, ErrOfficeBudgetExceeded // Never silently permit unbounded output.
	}
	if raw, ok := fields["tools"]; ok {
		var tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if json.Unmarshal(raw, &tools) != nil || len(tools) > 12 {
			return nil, ErrOfficeInvalid
		}
		for _, tool := range tools {
			if tool.Function.Name == "inspect_rendered_image" && !capabilities.SupportsVision {
				return nil, ErrOfficeInvalid
			}
			if tool.Type != "function" || !officeApprovedTool(tool.Function.Name) || ((tool.Function.Name == "web_search" || tool.Function.Name == "web_read") && !run.SearchEnabled) || (run.Mode == "chat" && tool.Function.Name != "web_search" && tool.Function.Name != "web_read") {
				return nil, ErrOfficeInvalid
			}
		}
	}
	// The runtime may request several tool calls; it must execute them serially.
	if len(fields["tools"]) > 0 {
		fields["parallel_tool_calls"] = json.RawMessage("false")
	} else {
		delete(fields, "parallel_tool_calls")
	}
	normalized, err := json.Marshal(fields)
	if err != nil {
		return nil, ErrOfficeInvalid
	}
	return normalized, nil
}

func officeApprovedTool(name string) bool {
	switch name {
	case "execute_office_python", "read_file", "write_file", "edit_file", "ls", "glob", "grep", "write_todos", "ask_user", "web_search", "web_read", "inspect_rendered_image":
		return true
	default:
		return false
	}
}

var errOfficeGatewayPanic = errors.New("model gateway handler panicked")

type officeBoundedWriter struct {
	header    http.Header
	body      bytes.Buffer
	status    int
	limit     int
	err       error
	cancel    context.CancelFunc
	onWrite   func([]byte) error
	responses *officeResponsesCapture
}

func (w *officeBoundedWriter) Header() http.Header { return w.header }
func (w *officeBoundedWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}
func (w *officeBoundedWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.err != nil {
		return 0, w.err
	}
	streaming := w.status >= 200 && w.status < 300 && strings.HasPrefix(w.header.Get("Content-Type"), "text/event-stream")
	if w.responses != nil && streaming {
		if err := w.responses.write(data); err != nil {
			w.err = err
			w.cancel()
			return 0, err
		}
		return len(data), nil
	}
	if len(data) > w.limit-w.body.Len() {
		w.err = io.ErrShortBuffer
		w.cancel()
		return 0, w.err
	}
	if w.onWrite != nil && streaming {
		if err := w.onWrite(data); err != nil {
			var parseFailure workbenchNativeParseFailure
			if !errors.As(err, &parseFailure) {
				w.err = err
				w.cancel()
				return 0, err
			}
			// Stop publishing the draft. Keep receiving the bounded response so the
			// gateway can collect usage and final validation sees the full stream.
			w.onWrite = nil
		}
	}
	return w.body.Write(data)
}
func (w *officeBoundedWriter) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
}

func officeResponseComplete(w *officeBoundedWriter) bool {
	if w.status < 200 || w.status > 599 || w.body.Len() == 0 {
		return false
	}
	if strings.HasPrefix(w.header.Get("Content-Type"), "text/event-stream") {
		// A model can mention the literal text in a JSON delta. Only an actual
		// complete SSE data frame terminates a stream.
		var dataLines []string
		for _, line := range strings.Split(strings.ReplaceAll(w.body.String(), "\r\n", "\n"), "\n") {
			if line == "" {
				if strings.Join(dataLines, "\n") == "[DONE]" {
					return true
				}
				dataLines = dataLines[:0]
				continue
			}
			if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
		}
		return false
	}
	return json.Valid(w.body.Bytes())
}

func (s *OfficeAgentService) PrepareTool(ctx context.Context, lease OfficeRunLease, operationID string, input json.RawMessage) (*OfficeOperation, bool, error) {
	op, err := s.prepareToolOperation(ctx, lease, operationID, input)
	if err != nil || op.State == OfficeOperationCompleted {
		return op, false, err
	}
	op, err = s.repo.DispatchOperation(ctx, lease, operationID)
	return op, err == nil, err
}

func (s *OfficeAgentService) prepareToolOperation(ctx context.Context, lease OfficeRunLease, operationID string, input json.RawMessage) (*OfficeOperation, error) {
	if !officeIdentifier(operationID, 128) || len(input) == 0 || len(input) > OfficeMaxOperationInputBytes || !json.Valid(input) {
		return nil, ErrOfficeInvalid
	}
	if _, err := s.authorize(ctx, lease.Run); err != nil {
		return nil, err
	}
	var canonical any
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	if decoder.Decode(&canonical) != nil {
		return nil, ErrOfficeInvalid
	}
	encoded, _ := json.Marshal(canonical)
	op, _, err := s.repo.PrepareOperation(ctx, lease, OfficeOperationPrepare{ID: operationID, Kind: OfficeOperationTool,
		InputHash: officeDigest(encoded), Input: encoded, RequestID: "office-tool-" + officeDigest([]byte(lease.Run.ID + ":" + operationID))[:32]})
	if err != nil {
		return nil, err
	}
	if op.State != OfficeOperationPrepared && op.State != OfficeOperationCompleted {
		return nil, ErrOfficeResultUnknown
	}
	return op, nil
}

func (s *OfficeAgentService) CompleteTool(ctx context.Context, lease OfficeRunLease, operationID string, result OfficeOperationResult) (*OfficeOperation, error) {
	if !officeIdentifier(operationID, 128) || len(result.Output) > OfficeMaxOperationResultBytes || !json.Valid(result.Output) {
		return nil, ErrOfficeInvalid
	}
	op, err := s.repo.GetOperation(ctx, lease.Run.UserID, lease.Run.ID, operationID)
	if err != nil || op.Kind != OfficeOperationTool {
		return nil, fmt.Errorf("%w: tool operation", ErrOfficeNotFound)
	}
	return s.repo.RecordOperationResult(ctx, lease, operationID, result)
}
