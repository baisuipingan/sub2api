package rawdata

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// credentialKey recognizes auth headers and URL parameters for in-memory matching.
func credentialKey(key string) bool {
	switch normalizeCredentialKey(key) {
	case "authorization", "proxyauthorization", "cookie", "setcookie", "apikey", "xapikey",
		"xgoogapikey", "accesstoken", "refreshtoken", "idtoken", "authtoken", "bearertoken",
		"secretaccesskey", "accesskeyid", "clientsecret", "password", "privatekey", "proxycredentials",
		"xamzcredential", "xamzsignature", "xamzsecuritytoken", "xgoogcredential", "xgoogsignature":
		return true
	default:
		return false
	}
}

// validateRecord 仅保留完整且成功的大模型请求与响应（HTTP 2xx / 正常结束的 SSE 与 WebSocket），
// 自动跳过故障切换前的失败尝试，丢弃 4xx/5xx、transport_error 及失败终结流。
func validateRecord(item *record) string {
	scanner := credentialScanner{known: item.secrets}
	if scanner.metadata(item.RequestID, item.ClientRequestID, item.RequestedModel) {
		return "credential_detected"
	}
	succeeded := make([]*Attempt, 0, len(item.Attempts))
	lastReason := "incomplete"
	for _, a := range item.Attempts {
		if a.Boundary == "plugin_boundary" {
			return "plugin_boundary_unverified"
		}
		reason := validateSuccessfulAttempt(a, scanner)
		if reason == "credential_detected" {
			return reason
		}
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

func validateSuccessfulAttempt(a *Attempt, scanner credentialScanner) string {
	if !a.requestDone || a.Completion == "" {
		return "incomplete"
	}
	if a.Completion == "transport_error" {
		return "upstream_error"
	}
	if scanner.metadata(a.Provider, a.Model, a.batchModel, a.ResponseID, a.Protocol, a.Boundary, a.Completion) {
		return "credential_detected"
	}
	if a.Protocol == "websocket" {
		if reason := scanner.validateFrames(a.request); reason != "" {
			return reason
		}
		if a.Completion != "websocket_terminal" {
			return "incomplete"
		}
		if reason := scanner.validateFrames(a.response); reason != "" {
			return reason
		}
		if wsResponseFailed(a.response) {
			return "upstream_error"
		}
		return ""
	}
	// 非 2xx HTTP 状态码（如 400/401/403/429/5xx）属于上游报错，不作为有效样本保存
	if a.Status < 200 || a.Status >= 300 {
		return "upstream_error"
	}
	if reason := scanner.validateJSON(a.request.bytes); reason != "" {
		return reason
	}
	if len(a.response.bytes) == 0 {
		return "incomplete"
	}
	if a.Protocol == "http_sse" || a.Protocol == "sse" {
		terminal, failed, reason := scanner.validateSSE(a.response.bytes, a.Provider)
		if reason != "" {
			return reason
		}
		if failed {
			return "upstream_error"
		}
		if !terminal {
			return "incomplete"
		}
		if a.Completion == "closed" {
			a.Completion = "protocol_terminal"
		}
		return ""
	}
	if a.Completion != "eof" && a.Completion != "plugin_end" {
		return "incomplete"
	}
	if reason := scanner.validateJSON(a.response.bytes); reason != "" {
		return reason
	}
	return ""
}

func (s credentialScanner) validateJSON(data []byte) string {
	if !utf8.Valid(data) || !json.Valid(data) {
		return "unscannable"
	}
	if s.json(data) {
		return "credential_detected"
	}
	return ""
}

func (s credentialScanner) validateFrames(value payload) string {
	if len(value.ends) == 0 {
		return "incomplete"
	}
	start := 0
	stream := s.stream()
	for _, end := range value.ends {
		part := value.bytes[start:end]
		if reason := s.validateJSON(part); reason != "" {
			return reason
		}
		if stream.inspectEvent(part) {
			return "credential_detected"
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

func (s credentialScanner) validateSSE(body []byte, provider string) (bool, bool, string) {
	if !utf8.Valid(body) {
		return false, false, "unscannable"
	}
	if s.inspect(body) {
		return false, false, "credential_detected"
	}
	var event []byte
	stream := s.stream()
	terminal := false
	failed := false
	for len(body) > 0 {
		line, rest, ok := bytes.Cut(body, []byte{'\n'})
		if !ok {
			return false, false, "incomplete"
		}
		body = rest
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(line) == 0 {
			if len(event) == 0 {
				continue
			}
			if bytes.Equal(event, []byte("[DONE]")) {
				terminal = true
			} else {
				if reason := s.validateJSON(event); reason != "" {
					return false, false, reason
				}
				if stream.inspectEvent(event) {
					return false, false, "credential_detected"
				}
				if isFailedStreamEvent(event) {
					failed = true
				}
				terminal = terminal || terminalEvent(event, provider)
			}
			event = event[:0]
			continue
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
		return false, false, "incomplete"
	}
	return terminal, failed, ""
}

func isFailedStreamEvent(event []byte) bool {
	switch gjson.GetBytes(event, "type").String() {
	case "error", "response.failed", "response.cancelled", "response.canceled":
		return true
	}
	return false
}

func terminalEvent(event []byte, provider string) bool {
	switch gjson.GetBytes(event, "type").String() {
	case "message_stop", "response.completed", "response.done", "response.incomplete":
		return true
	}
	if provider == "gemini" || provider == "antigravity" {
		return gjson.GetBytes(event, "candidates.#(finishReason).finishReason").Exists() ||
			gjson.GetBytes(event, "response.candidates.#(finishReason).finishReason").Exists()
	}
	return false
}
