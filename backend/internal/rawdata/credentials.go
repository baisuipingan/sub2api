package rawdata

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
)

const (
	maxCredentials     = 128
	maxCredentialBytes = 8192
)

type credentialScanner struct {
	known []string
}

func (s credentialScanner) inspect(data []byte) bool {
	for _, value := range s.known {
		if bytes.Contains(data, []byte(value)) {
			return true
		}
	}
	return false
}

func (s credentialScanner) metadata(values ...string) bool {
	for _, value := range values {
		for _, credential := range s.known {
			if strings.Contains(value, credential) {
				return true
			}
		}
	}
	return false
}

// bodyCredentialKey recognizes explicit API credential fields. An object
// (e.g. a tool schema defining api_key) is not a credential value.
func bodyCredentialKey(key string) bool {
	switch normalizeCredentialKey(key) {
	case "apikey", "xapikey", "xgoogapikey", "secretaccesskey", "clientsecret", "privatekey", "proxycredentials",
		"xamzcredential", "xamzsignature", "xamzsecuritytoken", "xgoogcredential", "xgoogsignature":
		return true
	default:
		return false
	}
}

func normalizeCredentialKey(key string) string {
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
			return ""
		}
		normalized[size] = ch
		size++
	}
	return string(normalized[:size])
}

// json inspects already-validated JSON without altering its original bytes.
// Raw values (including images) are checked directly, so large unescaped
// strings need no decoded copy.
func (s credentialScanner) json(data []byte) bool {
	if s.inspect(data) {
		return true
	}
	for start := 0; start < len(data); start++ {
		if data[start] != '"' {
			continue
		}
		end, escaped := credentialStringEnd(data, start)
		value := data[start+1 : end]
		next := bytes.TrimLeft(data[end+1:], " \r\n\t")
		key := len(next) > 0 && next[0] == ':'
		if escaped && (len(s.known) > 0 || key) {
			// The payload itself is bounded by maxCall. Decoding is only
			// needed when JSON escape sequences hide a known value or key.
			var decoded string
			if err := json.Unmarshal(data[start:end+1], &decoded); err == nil {
				if s.metadata(decoded) {
					return true
				}
				value = []byte(decoded)
			}
		}
		if key && bodyCredentialKey(string(value)) {
			field := bytes.TrimLeft(next[1:], " \r\n\t")
			if len(field) >= 2 && field[0] == '"' && field[1] != '"' {
				return true
			}
		}
		start = end
	}
	return false
}

func credentialStringEnd(data []byte, start int) (int, bool) {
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
	return len(data) - 1, escaped // Only called with valid JSON.
}

// streamCredentials detects known values split across successive text deltas.
// The retained tail is bounded by the longest known credential.
type streamCredentials struct {
	scanner credentialScanner
	tail    string
	overlap int
}

func (s credentialScanner) stream() streamCredentials {
	var overlap int
	for _, value := range s.known {
		overlap = max(overlap, len(value)-1)
	}
	return streamCredentials{scanner: s, overlap: overlap}
}

func (s *streamCredentials) append(value string) bool {
	if s.overlap == 0 {
		return false // A one-byte credential is already covered by JSON inspection.
	}
	if s.scanner.metadata(value) {
		return true
	}
	if len(s.tail) > 0 && s.scanner.metadata(s.tail+value[:min(len(value), s.overlap)]) {
		return true
	}
	if len(value) >= s.overlap {
		s.tail = strings.Clone(value[len(value)-s.overlap:])
	} else {
		s.tail += value
		if len(s.tail) > s.overlap {
			s.tail = strings.Clone(s.tail[len(s.tail)-s.overlap:])
		}
	}
	return false
}

func (s *streamCredentials) inspectEvent(data []byte) bool {
	if s.overlap == 0 {
		return false
	}
	for _, path := range []string{
		"delta", "delta.text", "delta.thinking", "delta.partial_json",
		"choices.#.delta.content", "choices.#.delta.reasoning_content",
		"candidates.#.content.parts.#.text", "response.candidates.#.content.parts.#.text",
	} {
		if s.inspectDelta(gjson.GetBytes(data, path)) {
			return true
		}
	}
	return false
}

func (s *streamCredentials) inspectDelta(value gjson.Result) bool {
	if value.Type == gjson.String {
		return s.append(value.Str)
	}
	if value.IsArray() {
		detected := false
		value.ForEach(func(_, part gjson.Result) bool {
			detected = s.inspectDelta(part)
			return !detected
		})
		return detected
	}
	return false
}
