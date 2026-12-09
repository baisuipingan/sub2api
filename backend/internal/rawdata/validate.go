package rawdata

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// validateRecord 仅保留完整且成功的大模型请求与响应（HTTP 2xx / 正常结束的 SSE 与 WebSocket），
// 自动跳过故障切换前的失败尝试，丢弃 4xx/5xx、transport_error 及失败终结流。正文脱敏由下游存储处理。
func validateRecord(item *record) string {
	succeeded := make([]*Attempt, 0, len(item.Attempts))
	lastReason := "incomplete"
	for _, a := range item.Attempts {
		if a.Boundary == "plugin_boundary" {
			return "plugin_boundary_unverified"
		}
		reason := validateSuccessfulAttempt(a)
		if reason != "" {
			// 优先保留明确的错误/解析失败原因，避免被泛化的 incomplete 覆盖
			if lastReason == "incomplete" || reason == "unscannable" {
				lastReason = reason
			}
			continue
		}
		succeeded = append(succeeded, a)
	}
	if len(succeeded) == 0 {
		return lastReason
	}
	item.Omitted += len(item.Attempts) - len(succeeded)
	item.Attempts = succeeded
	return ""
}

const completionReadError = "read_error"

func validateSuccessfulAttempt(a *Attempt) string {
	if !a.requestDone || a.Completion == "" {
		return "incomplete"
	}
	if a.Completion == "transport_error" {
		return "upstream_error"
	}
	if a.Protocol == "websocket" {
		if reason := validateFrames(a.request); reason != "" {
			return reason
		}
		if a.Completion != "websocket_terminal" {
			return "incomplete"
		}
		if reason := validateFrames(a.response); reason != "" {
			return reason
		}
		if wsResponseFailed(a.response) {
			return "upstream_error"
		}
		return ""
	}
	isSSE := a.Protocol == "http_sse" || a.Protocol == "sse"
	readError := a.Completion == completionReadError
	if readError && (!isSSE || len(a.response.bytes) == 0) {
		return completionReadError
	}
	// 非 2xx HTTP 状态码（如 400/401/403/429/5xx）属于上游报错，不作为有效样本保存
	if a.Status < 200 || a.Status >= 300 {
		return "upstream_error"
	}
	if reason := validateJSON(a.request.bytes); reason != "" {
		return reason
	}
	if len(a.response.bytes) == 0 {
		return "incomplete"
	}
	if isSSE {
		terminal, failed, reason := validateSSE(a.response.bytes, a.Provider)
		// Some transports return a read error after a complete SSE terminal event.
		// Keep the attempt only if the captured stream validates through that event.
		if readError && (reason != "" || !terminal) {
			return completionReadError
		}
		if reason != "" {
			return reason
		}
		if failed {
			return "upstream_error"
		}
		if !terminal {
			return "incomplete"
		}
		if a.Completion == "closed" || readError {
			a.Completion = "protocol_terminal"
		}
		return ""
	}
	if a.Completion != "eof" && a.Completion != "plugin_end" {
		return "incomplete"
	}
	if reason := validateJSON(a.response.bytes); reason != "" {
		return reason
	}
	return ""
}

func validateJSON(data []byte) string {
	if !utf8.Valid(data) || !json.Valid(data) {
		return "unscannable"
	}
	return ""
}

func validateFrames(value payload) string {
	if len(value.ends) == 0 {
		return "incomplete"
	}
	start := 0
	for _, end := range value.ends {
		part := value.bytes[start:end]
		if reason := validateJSON(part); reason != "" {
			return reason
		}
		start = end
	}
	return ""
}

func wsResponseFailed(value payload) bool {
	start := 0
	for _, end := range value.ends {
		part := value.bytes[start:end]
		if isFailedStreamEvent(part) {
			return true
		}
		start = end
	}
	return false
}

func validateSSE(body []byte, provider string) (bool, bool, string) {
	if !utf8.Valid(body) {
		return false, false, "unscannable"
	}
	terminal := false
	failed := false
	reason := visitSSE(body, func(name string, event []byte) bool {
		if bytes.Equal(event, []byte("[DONE]")) {
			terminal = true
		} else {
			kind := gjson.GetBytes(event, "type").String()
			if kind == "" {
				kind = name
			}
			failed = failed || failedEventKind(kind)
			terminal = terminal || terminalEvent(event, kind, provider)
		}
		return true
	})
	return terminal, failed, reason
}

func visitSSE(body []byte, visit func(string, []byte) bool) string {
	var event []byte
	var name string
	for len(body) > 0 {
		line, rest, ok := bytes.Cut(body, []byte{'\n'})
		if !ok {
			return "incomplete"
		}
		body = rest
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(line) == 0 {
			if len(event) == 0 {
				name = ""
				continue
			}
			if !bytes.Equal(event, []byte("[DONE]")) {
				if reason := validateJSON(event); reason != "" {
					return reason
				}
			}
			if !visit(name, event) {
				return ""
			}
			event = event[:0]
			name = ""
			continue
		}
		if field, ok := bytes.CutPrefix(line, []byte("event:")); ok {
			name = string(bytes.TrimPrefix(field, []byte(" ")))
		}
		if after, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			after = bytes.TrimPrefix(after, []byte{' '})
			if len(event) > 0 {
				event = append(event, '\n')
			}
			event = append(event, after...)
		}
	}
	if len(event) != 0 {
		return "incomplete"
	}
	return ""
}

func isFailedStreamEvent(event []byte) bool {
	return failedEventKind(gjson.GetBytes(event, "type").String())
}

func failedEventKind(kind string) bool {
	switch kind {
	case "error", "response.failed", "response.cancelled", "response.canceled":
		return true
	}
	return false
}

func terminalEvent(event []byte, kind, provider string) bool {
	switch kind {
	case "message_stop", "response.completed", "response.done", "response.incomplete":
		return true
	}
	if provider == "gemini" || provider == "antigravity" {
		return gjson.GetBytes(event, "candidates.#(finishReason).finishReason").Exists() ||
			gjson.GetBytes(event, "response.candidates.#(finishReason).finishReason").Exists()
	}
	return false
}
