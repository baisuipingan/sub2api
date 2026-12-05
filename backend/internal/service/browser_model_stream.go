package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type browserModelStream struct {
	mu      sync.Mutex
	receipt BrowserModelReceipt
	frames  []string
	changed chan struct{}
	cancel  context.CancelFunc
}

func newBrowserModelStream(receipt BrowserModelReceipt, cancel context.CancelFunc) *browserModelStream {
	return &browserModelStream{receipt: receipt, changed: make(chan struct{}), cancel: cancel}
}

func (s *browserModelStream) signal() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *browserModelStream) publish(frame string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if frame == "" || s.receipt.ReplayExpired {
		return
	}
	s.frames = append(s.frames, frame)
	s.receipt.LastEventID = len(s.frames)
	s.signal()
}

func (s *browserModelStream) markCancelled(purge bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receipt.CancelRequested = true
	if purge {
		s.receipt.ReplayExpired = true
		s.frames = nil
	}
	s.signal()
}

func (s *browserModelStream) finish(receipt BrowserModelReceipt, terminal string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.receipt.ReplayExpired || receipt.ReplayExpired {
		receipt.ReplayExpired = true
		s.frames = nil
	} else if terminal != "" {
		s.frames = append(s.frames, terminal)
	}
	receipt.CancelRequested = receipt.CancelRequested || s.receipt.CancelRequested
	receipt.Events = ""
	s.receipt = receipt
	s.signal()
}

func (s *browserModelStream) eventsAfter(after int) (BrowserModelReceipt, string, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.receipt, strings.Join(s.frames[min(after, len(s.frames)):], ""), s.changed
}

func (s *browserModelStream) replay() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.frames, "")
}

// This writer sits at the ordinary gateway boundary. It does not execute
// tools or reconstruct upstream response items. Upstream errors without a
// completed event remain distinguishable from successful EOF.
type browserModelWriter struct {
	stream              *browserModelStream
	requestID           string
	operationID         string
	header              http.Header
	status              int
	streaming           bool
	totalBytes          int
	frameBytes          int
	framesWritten       int
	overflow            bool
	semanticOutput      bool
	firstSemanticOutput time.Time
	httpError           bytes.Buffer
	line                []byte
	frame               strings.Builder
	data                strings.Builder
	eventType           string
	terminal            browserModelTerminal
	bareError           browserModelTerminal
	receipt             BrowserModelReceipt
	committedTerminal   string
}

type browserModelTerminal struct {
	status            BrowserModelStatus
	code              string
	frame             string
	explicitRetryable bool
}

func newBrowserModelWriter(stream *browserModelStream) *browserModelWriter {
	return &browserModelWriter{stream: stream, requestID: stream.receipt.RequestID, operationID: stream.receipt.OperationID, header: make(http.Header)}
}

func (w *browserModelWriter) Header() http.Header { return w.header }

func (w *browserModelWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.streaming = status < 300 && strings.HasPrefix(w.header.Get("Content-Type"), "text/event-stream")
	}
}

func (w *browserModelWriter) Flush() { w.WriteHeader(http.StatusOK) }

func (w *browserModelWriter) Write(payload []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	n := len(payload)
	if !w.streaming {
		_, _ = w.httpError.Write(payload[:min(n, 32<<10-w.httpError.Len())])
		return n, nil
	}
	if w.overflow || n > browserModelMaxReplayBytes-w.totalBytes {
		// Continue draining usage through the normal gateway after the replay
		// limit. Our bounded reply cannot represent the rest of this operation.
		w.overflow = true
		return n, nil
	}
	w.totalBytes += n
	for len(payload) > 0 {
		end := bytes.IndexByte(payload, '\n')
		if end < 0 {
			w.line = append(w.line, payload...)
			break
		}
		w.line = append(w.line, payload[:end]...)
		w.readLine(bytes.TrimSuffix(w.line, []byte{'\r'}))
		w.line = w.line[:0]
		payload = payload[end+1:]
	}
	return n, nil
}

func (w *browserModelWriter) readLine(line []byte) {
	if len(line) == 0 {
		w.readFrame()
		return
	}
	switch {
	case bytes.HasPrefix(line, []byte("data:")):
		if w.data.Len() > 0 {
			_ = w.data.WriteByte('\n')
		}
		_, _ = w.data.Write(bytes.TrimPrefix(line[len("data:"):], []byte{' '}))
	case bytes.HasPrefix(line, []byte("event:")):
		w.eventType = strings.TrimSpace(string(line[len("event:"):]))
	default:
		// Ignore keepalive, retry and upstream cursor lines. The browser-facing
		// transport supplies its own keepalive and monotonically increasing IDs.
		return
	}
	_, _ = w.frame.Write(line)
	_ = w.frame.WriteByte('\n')
}

func (w *browserModelWriter) readFrame() {
	raw, data := w.frame.String(), w.data.String()
	w.frame.Reset()
	w.data.Reset()
	eventHeader := w.eventType
	w.eventType = ""
	if w.terminal.status != "" || data == "" || data == "[DONE]" || !gjson.Valid(data) {
		return
	}
	event := gjson.Get(data, "type").String()
	if event == "" {
		event = eventHeader
		if event != "" {
			// Keep the browser-facing JSON envelope consistent across
			// providers that encode the type only in the SSE event header.
			normalized, err := sjson.Set(data, "type", event)
			if err != nil {
				return
			}
			raw = "event: " + event + "\ndata: " + normalized + "\n"
		}
	}
	terminal := browserModelTerminal{frame: raw}
	switch event {
	case "response.completed", "response.done":
		if !gjson.Get(data, "response").IsObject() {
			return
		}
		switch gjson.Get(data, "response.status").String() {
		case "completed", "":
			terminal.status = BrowserModelSucceeded
		case "incomplete":
			terminal.status, terminal.code = BrowserModelFailed, "MODEL_RESPONSE_INCOMPLETE"
		case "failed":
			code := classifyWorkbenchStreamError([]byte(data))
			if code == "" {
				code = "MODEL_RESPONSE_FAILED"
			}
			terminal.status, terminal.code = BrowserModelFailed, code
			terminal.explicitRetryable = code == "MODEL_UPSTREAM_UNAVAILABLE" || code == "MODEL_UPSTREAM_RATE_LIMITED"
		case "cancelled", "canceled":
			terminal.status, terminal.code = BrowserModelCancelled, "MODEL_OPERATION_CANCELLED"
		default:
			return
		}
	case "response.incomplete":
		terminal.status, terminal.code = BrowserModelFailed, "MODEL_RESPONSE_INCOMPLETE"
	case "response.failed":
		code := classifyWorkbenchStreamError([]byte(data))
		if code == "" {
			code = "MODEL_RESPONSE_FAILED"
		}
		terminal.status, terminal.code = BrowserModelFailed, code
		terminal.explicitRetryable = code == "MODEL_UPSTREAM_UNAVAILABLE" || code == "MODEL_UPSTREAM_RATE_LIMITED"
	case "response.cancelled", "response.canceled":
		terminal.status, terminal.code = BrowserModelCancelled, "MODEL_OPERATION_CANCELLED"
	case "error":
		// The gateway can recover after a Codex bare error. Commit this error
		// only if the gateway produces no later authoritative terminal.
		code := classifyWorkbenchStreamError([]byte(data))
		if code == "" {
			code = "MODEL_RESPONSE_FAILED"
		}
		w.bareError = browserModelTerminal{
			status:            BrowserModelFailed,
			code:              code,
			frame:             raw,
			explicitRetryable: code == "MODEL_UPSTREAM_UNAVAILABLE" || code == "MODEL_UPSTREAM_RATE_LIMITED",
		}
		return
	default:
		if !w.semanticOutput && (strings.Contains(event, ".delta") || strings.HasPrefix(event, "response.output_item.")) {
			w.semanticOutput = true
			w.firstSemanticOutput = time.Now()
		}
		w.stream.publish(w.withCursor(raw))
		return
	}
	w.terminal = terminal
}

func (w *browserModelWriter) withCursor(raw string) string {
	frame := fmt.Sprintf("id: %d\n%s\n", w.framesWritten+1, raw)
	if len(frame) > browserModelMaxReplayBytes-w.frameBytes {
		w.overflow = true
		return ""
	}
	w.frameBytes += len(frame)
	w.framesWritten++
	return frame
}

// Durable reconnect preserves the original cursor positions. Provider
// continuation plaintext is only available on the live stream.
func redactBrowserModelReplay(replay string, privateReasoning bool) string {
	var result strings.Builder
	for frame := range strings.SplitSeq(replay, "\n\n") {
		if frame == "" {
			continue
		}
		var headers, data strings.Builder
		event := ""
		for line := range strings.SplitSeq(frame, "\n") {
			switch {
			case strings.HasPrefix(line, "data:"):
				if data.Len() > 0 {
					_ = data.WriteByte('\n')
				}
				_, _ = data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			case strings.HasPrefix(line, "id:"):
				_, _ = headers.WriteString(line + "\n")
			case strings.HasPrefix(line, "event:"):
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
				_, _ = headers.WriteString(line + "\n")
			}
		}
		original := data.String()
		payload := redactBrowserModelReplayPayload(original, event, privateReasoning)
		if payload == original {
			_, _ = result.WriteString(frame + "\n\n")
			continue
		}
		_, _ = result.WriteString(headers.String())
		for line := range strings.SplitSeq(payload, "\n") {
			_, _ = result.WriteString("data: " + line + "\n")
		}
		_ = result.WriteByte('\n')
	}
	return result.String()
}

func redactBrowserModelReplayPayload(payload, event string, privateReasoning bool) string {
	const redacted = `{"type":"response.workbench_replay_redacted"}`
	if !gjson.Valid(payload) {
		return redacted
	}
	if value := gjson.Get(payload, "type").String(); value != "" {
		event = value
	}
	if strings.HasPrefix(event, "response.reasoning_text.") ||
		privateReasoning && strings.HasPrefix(event, "response.reasoning_") {
		return markBrowserModelReplayRedacted(payload, event)
	}
	if gjson.Get(payload, "part.type").String() == "reasoning_text" && gjson.Get(payload, "part.text").String() != "" {
		return markBrowserModelReplayRedacted(payload, event)
	}
	var itemPaths []string
	if item := gjson.Get(payload, "item"); item.Get("type").String() == "reasoning" {
		itemPaths = append(itemPaths, "item")
	}
	for index, item := range gjson.Get(payload, "response.output").Array() {
		if item.Get("type").String() == "reasoning" {
			itemPaths = append(itemPaths, fmt.Sprintf("response.output.%d", index))
		}
	}
	for _, path := range itemPaths {
		item := gjson.Get(payload, path)
		content := item.Get("content")
		if !privateReasoning && !content.Exists() {
			continue
		}
		// Empty content arrays are common in output_item.added and do not
		// indicate that continuation data is missing.
		requiresContinuation := content.Type != gjson.Null && (!content.IsArray() || len(content.Array()) > 0)
		var err error
		payload, err = sjson.Delete(payload, path+".content")
		if err == nil && privateReasoning {
			payload, err = sjson.Delete(payload, path+".summary")
			if err == nil {
				payload, err = sjson.Delete(payload, path+".encrypted_content")
			}
		}
		if err == nil && requiresContinuation {
			payload, err = sjson.Set(payload, path+".workbench_replay_redacted", true)
		}
		if err != nil {
			return redacted
		}
	}
	return payload
}

func markBrowserModelReplayRedacted(payload, event string) string {
	fields := struct {
		Type       string `json:"type"`
		SourceType string `json:"source_type"`
		Index      *int64 `json:"output_index,omitempty"`
		ItemID     string `json:"item_id,omitempty"`
		PartIndex  *int64 `json:"content_index,omitempty"`
	}{Type: "response.workbench_replay_redacted", SourceType: event}
	if index := gjson.Get(payload, "output_index"); index.Type == gjson.Number && index.Int() >= 0 {
		value := index.Int()
		fields.Index = &value
	}
	if id := gjson.Get(payload, "item_id").String(); len(id) <= 256 {
		fields.ItemID = id
	}
	if index := gjson.Get(payload, "content_index"); index.Type == gjson.Number && index.Int() >= 0 {
		value := index.Int()
		fields.PartIndex = &value
	}
	data, _ := json.Marshal(fields)
	return string(data)
}

func (w *browserModelWriter) result(ctx context.Context, outcome workbenchGatewayOutcome) BrowserModelReceipt {
	if w.streaming && !w.overflow {
		w.readLine(w.line)
		w.readFrame()
	}
	result := w.receipt
	result.OperationID, result.RequestID, result.HTTPStatus = w.operationID, w.requestID, w.status
	result.RetryAfterMillis = min(workbenchModelRetryAfter(w.header.Get("Retry-After"), time.Now()), time.Hour.Milliseconds())
	terminal := w.terminal
	if terminal.status == "" {
		terminal = w.bareError
	}
	switch {
	case result.Status != "":
	case w.overflow:
		result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_RESPONSE_TOO_LARGE"
	case outcome.settlementFailed:
		result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_OPERATION_SETTLEMENT_UNCONFIRMED"
	case outcome.upstreamUncertain:
		result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_OPERATION_UPSTREAM_UNCONFIRMED"
	case terminal.status != "":
		result.Status, result.ErrorCode = terminal.status, terminal.code
		if result.Status == BrowserModelFailed && outcome.code != "" {
			result.ErrorCode, result.HTTPStatus = outcome.code, outcome.status
			if isWorkbenchModelStreamReadError(outcome.code) {
				result.Status = BrowserModelUnknown
			}
		}
		if result.Status != BrowserModelUnknown {
			w.committedTerminal = w.withCursor(terminal.frame)
			if w.overflow {
				result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_RESPONSE_TOO_LARGE"
			}
		}
	case ctx.Err() == context.Canceled && w.stream.cancelRequested():
		result.Status, result.ErrorCode = BrowserModelCancelled, "MODEL_OPERATION_CANCELLED"
	case ctx.Err() == context.Canceled:
		result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_OPERATION_INTERRUPTED"
	case ctx.Err() == context.DeadlineExceeded:
		result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_STREAM_TIMEOUT"
	case outcome.code != "" || w.status >= 400:
		result.Status, result.ErrorCode = BrowserModelFailed, officeGatewayErrorCode(w.httpError.Bytes())
		if outcome.code != "" {
			result.ErrorCode, result.HTTPStatus = outcome.code, outcome.status
		}
		if result.ErrorCode == "" {
			result.ErrorCode = "MODEL_REQUEST_FAILED"
		}
		if isWorkbenchModelStreamReadError(result.ErrorCode) {
			result.Status = BrowserModelUnknown
		}
	default:
		result.Status, result.ErrorCode = BrowserModelUnknown, "MODEL_STREAM_FINISH_MISSING"
	}
	// 当上游 SSE 明确返回繁忙/限流终态、网关未报未知错误、且尚未产生任何输出或扣费时，
	// 允许工作台安全自动退避重试，避免瞬时 "service is busy" 直接甩给用户失败。
	explicitRetryable := terminal.status == BrowserModelFailed && terminal.explicitRetryable && outcome.code == ""
	if result.Status == BrowserModelFailed {
		result.Retryable = !outcome.hasUsage && !w.semanticOutput && result.RetryAfterMillis <= workbenchMaxRetryAfter.Milliseconds() &&
			(explicitRetryable || browserModelMayRetry(result.ErrorCode, result.HTTPStatus, outcome.upstreamAttempted))
	}
	result.LastEventID = w.framesWritten
	result.Events = w.stream.replay() + w.committedTerminal
	return result
}

func (s *browserModelStream) cancelRequested() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.receipt.CancelRequested
}

func browserModelMayRetry(code string, status int, sentUpstream bool) bool {
	switch code {
	case "GATEWAY_QUEUE_FULL", "GATEWAY_CONCURRENCY_LIMIT", "MODEL_UPSTREAM_RATE_LIMITED":
		return true
	case "MODEL_UPSTREAM_UNAVAILABLE":
		return !sentUpstream
	case "RATE_LIMIT_EXCEEDED":
		return status == http.StatusTooManyRequests
	default:
		return false
	}
}
