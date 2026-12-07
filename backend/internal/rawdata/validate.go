package rawdata

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

const maxScanValue = 1 << 20

// 仅匹配带左边界、大小写精确的真实密钥/凭据特征，避免将 task-xxx / disk-xxx / risk-xxx 等正常代码词误判为 sk- 密钥
var credentialPattern = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(?:sk-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{30,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|(?:AKIA|ASIA)[A-Z0-9]{16}|eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})|(?i:[?&](?:api[-_]?key|access_token|x-amz-(?:credential|signature|security-token)|x-goog-(?:credential|signature))=)|-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`)

// bodyCredentialKey 仅拦截正文中明确的密钥字段（且要求值为非空字符串，不误杀 tool schema 的对象定义或普通 password/cookie/authorization 字段）
func bodyCredentialKey(key string) bool {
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
	case "apikey", "xapikey", "xgoogapikey", "secretaccesskey", "clientsecret", "privatekey", "proxycredentials",
		"xamzcredential", "xamzsignature", "xamzsecuritytoken", "xgoogcredential", "xgoogsignature":
		return true
	default:
		return false
	}
}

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

func validateRecord(item *record) string {
	scanner := credentialScanner{known: item.secrets}
	if scanner.inspect([]byte(item.RequestedModel)) {
		return "credential_detected"
	}
	for _, a := range item.Attempts {
		if a.Boundary == "plugin_boundary" {
			return "plugin_boundary_unverified"
		}
		if !a.requestDone || a.Completion == "" {
			return "incomplete"
		}
		if scanner.inspect([]byte(a.Provider)) || scanner.inspect([]byte(a.Model)) {
			return "credential_detected"
		}
		if a.Protocol == "websocket" {
			if reason := scanner.frames(a.request, false); reason != "" {
				return reason
			}
			if a.Completion == "transport_error" && len(a.response.bytes) == 0 {
				continue
			}
			if a.Completion != "websocket_terminal" {
				return "incomplete"
			}
			if reason := scanner.frames(a.response, true); reason != "" {
				return reason
			}
			continue
		}
		if reason := scanner.json(a.request.bytes); reason != "" {
			return reason
		}
		if a.Completion == "transport_error" {
			if len(a.response.bytes) != 0 || a.Status != 0 {
				return "incomplete"
			}
			continue
		}
		if a.Protocol == "http_sse" || a.Protocol == "sse" {
			terminal, reason := scanner.sse(a.response.bytes, a.Provider)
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
			if reason := scanner.json(a.response.bytes); reason != "" {
				return reason
			}
		}
	}
	return ""
}

type credentialScanner struct {
	known []string
}

func (s credentialScanner) inspect(data []byte) bool {
	// The gateway's rotating AgentAssertion wraps a signed JSON envelope in
	// base64url. Detect the envelope prefix even if an upstream omits the scheme.
	if bytes.Contains(data, []byte("eyJhZ2VudF9ydW50aW1lX2lkIjoi")) {
		return true
	}
	for _, value := range s.known {
		if bytes.Contains(data, []byte(value)) {
			return true
		}
	}
	return credentialPattern.Match(data)
}

func (s credentialScanner) json(data []byte) string {
	if !utf8.Valid(data) || !json.Valid(data) {
		return "unscannable"
	}
	if s.inspect(data) {
		return "credential_detected"
	}
	for start := 0; start < len(data); start++ {
		if data[start] != '"' {
			continue
		}
		end, escaped := stringEnd(data, start)
		if end-start > maxScanValue {
			return "unscannable"
		}
		value := data[start+1 : end]
		if escaped {
			var decoded string
			if err := json.Unmarshal(data[start:end+1], &decoded); err != nil {
				return "unscannable"
			}
			value = []byte(decoded)
			if s.inspect(value) {
				return "credential_detected"
			}
		}
		if next := bytes.TrimLeft(data[end+1:], " \r\n\t"); len(next) > 0 && next[0] == ':' {
			key := string(value)
			if bodyCredentialKey(key) {
				field := bytes.TrimLeft(next[1:], " \r\n\t")
				// 仅当值为非空字符串字面量时拦截，避免把工具定义里的 JSON Schema 对象误判为凭据泄漏
				if len(field) >= 3 && field[0] == '"' && !bytes.HasPrefix(field, []byte("\"\"")) {
					return "credential_detected"
				}
			}
			if (strings.EqualFold(key, "mime_type") || strings.EqualFold(key, "mimeType")) &&
				!bytes.HasPrefix(bytes.TrimLeft(next[1:], " \r\n\t"), []byte("\"text/")) {
				return "unscannable"
			}
		}
		if bytes.HasPrefix(value, []byte("data:")) && bytes.Contains(value, []byte(";base64,")) {
			return "unscannable"
		}
		start = end
	}
	return ""
}

func stringEnd(data []byte, start int) (int, bool) {
	escaped := false
	for end := start + 1; end < len(data); end++ {
		switch data[end] {
		case '\\':
			escaped = true
			end++
		case '"':
			return end, escaped
		}
	}
	return len(data), escaped
}

func (s credentialScanner) frames(value payload, response bool) string {
	if len(value.ends) == 0 {
		return "incomplete"
	}
	start := 0
	var deltas []byte
	for _, end := range value.ends {
		part := value.bytes[start:end]
		if reason := s.json(part); reason != "" {
			return reason
		}
		if response && !appendDeltas(&deltas, part) {
			return "unscannable"
		}
		start = end
	}
	if s.inspect(deltas) {
		return "credential_detected"
	}
	return ""
}

func (s credentialScanner) sse(body []byte, provider string) (bool, string) {
	if !utf8.Valid(body) {
		return false, "unscannable"
	}
	if s.inspect(body) {
		return false, "credential_detected"
	}
	var event, deltas []byte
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
				if reason := s.json(event); reason != "" {
					return false, reason
				}
				if !appendDeltas(&deltas, event) {
					return false, "unscannable"
				}
				terminal = terminal || terminalEvent(event, provider)
			}
			event = event[:0]
			continue
		}
		if after, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			after = bytes.TrimPrefix(after, []byte{' '})
			if len(event)+len(after)+1 > maxScanValue {
				return false, "unscannable"
			}
			if len(event) > 0 {
				event = append(event, '\n')
			}
			event = append(event, after...)
		}
	}
	if len(event) != 0 {
		return false, "incomplete"
	}
	if s.inspect(deltas) {
		return false, "credential_detected"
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

func appendDeltas(out *[]byte, data []byte) bool {
	for _, path := range []string{
		"delta", "delta.text", "delta.thinking", "delta.partial_json",
		"choices.#.delta.content", "choices.#.delta.reasoning_content",
		"candidates.#.content.parts.#.text", "response.candidates.#.content.parts.#.text",
	} {
		value := gjson.GetBytes(data, path)
		switch {
		case value.Type == gjson.String:
			if !appendDelta(out, value.Str) {
				return false
			}
		case value.IsArray():
			if !appendDeltaArray(out, value) {
				return false
			}
		}
	}
	return true
}

func appendDeltaArray(out *[]byte, array gjson.Result) bool {
	valid := true
	array.ForEach(func(_, item gjson.Result) bool {
		if item.IsArray() {
			valid = appendDeltaArray(out, item)
		} else if item.Type == gjson.String {
			valid = appendDelta(out, item.Str)
		}
		return valid
	})
	return valid
}

func appendDelta(out *[]byte, value string) bool {
	if len(*out)+len(value) > maxScanValue {
		return false
	}
	*out = append(*out, value...)
	return true
}
