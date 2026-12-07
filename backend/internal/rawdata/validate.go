package rawdata

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// credentialKey 仅供 session.go 解析认证类请求头名称时使用，不再用于丢弃请求/响应正文。
func credentialKey(key string) bool {
	var normalized [64]byte
	size := 0
	for i := 0; i < len(key); i++ {
		ch := key[i]
		switch {
		case ch >= 'A' && ch <= 'Z':
			ch += 'a' - 'A'
		case ch == '-' || ch == '_' || ch == ' ':
			continue
		}
		if size == len(normalized) {
			return false
		}
		normalized[size] = ch
		size++
	}
	switch string(normalized[:size]) {
	case "authorization", "proxyauthorization", "cookie", "setcookie", "apikey", "xapikey",
		"xgoogapikey", "accesstoken", "refreshtoken", "idtoken", "authtoken", "bearertoken",
		"secretaccesskey", "accesskeyid", "clientsecret", "password", "privatekey", "proxycredentials",
		"xamzcredential", "xamzsignature", "xamzsecuritytoken", "xgoogcredential", "xgoogsignature":
		return true
	default:
		return false
	}
}

// validateRecord 仅校验协议与正文完整性（完整 JSON / 合法 SSE 终结事件 / 合法 WebSocket 帧），
// 不在网关侧对正文做任何敏感词/凭据/图片过滤（脱敏交由下游专门服务统一处理；HTTP 请求头本身不落盘）。
func validateRecord(item *record) string {
	for _, a := range item.Attempts {
		if a.Boundary == "plugin_boundary" {
			return "plugin_boundary_unverified"
		}
		if !a.requestDone || a.Completion == "" {
			return "incomplete"
		}
		if a.Protocol == "websocket" {
			if reason := validateFrames(a.request); reason != "" {
				return reason
			}
			if a.Completion == "transport_error" && len(a.response.bytes) == 0 {
				continue
			}
			if a.Completion != "websocket_terminal" {
				return "incomplete"
			}
			if reason := validateFrames(a.response); reason != "" {
				return reason
			}
			continue
		}
		if reason := validateJSON(a.request.bytes); reason != "" {
			return reason
		}
		if a.Completion == "transport_error" {
			if len(a.response.bytes) != 0 || a.Status != 0 {
				return "incomplete"
			}
			continue
		}
		if a.Protocol == "http_sse" || a.Protocol == "sse" {
			terminal, reason := validateSSE(a.response.bytes, a.Provider)
			if reason != "" {
				return reason
			}
			if !terminal {
				return "incomplete"
			}
			if a.Completion == "closed" {
				a.Completion = "protocol_terminal"
			}
			continue
		}
		if a.Completion != "eof" && a.Completion != "plugin_end" {
			return "incomplete"
		}
		if len(a.response.bytes) != 0 {
			if reason := validateJSON(a.response.bytes); reason != "" {
				return reason
			}
		}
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

func validateSSE(body []byte, provider string) (bool, string) {
	if !utf8.Valid(body) {
		return false, "unscannable"
	}
	var event []byte
	terminal := false
	for len(body) > 0 {
		line, rest, ok := bytes.Cut(body, []byte{'\n'})
		if !ok {
			return false, "incomplete"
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
				if reason := validateJSON(event); reason != "" {
					return false, reason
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
		return false, "incomplete"
	}
	return terminal, ""
}

func terminalEvent(event []byte, provider string) bool {
	switch gjson.GetBytes(event, "type").String() {
	case "message_stop", "response.completed", "response.done", "response.failed", "response.incomplete", "response.cancelled", "response.canceled":
		return true
	}
	if provider == "gemini" || provider == "antigravity" {
		return gjson.GetBytes(event, "candidates.#(finishReason).finishReason").Exists() ||
			gjson.GetBytes(event, "response.candidates.#(finishReason).finishReason").Exists()
	}
	return false
}
