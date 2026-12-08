package rawdata

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const (
	maxAttempts = 8
	// A captured call may be large enough to contain multimodal inputs and
	// long streamed responses. The manager-wide memory budget remains the
	// backstop when several calls are captured concurrently.
	maxCall     = 100 << 20
	maxFrames   = 4096
	maxActive   = 16
	maxMemory   = 1 << 30 // Shared in-memory capture budget across active calls.
	maxLifetime = 10 * time.Minute
)

type contextKey struct{}

type capture struct {
	manager *Manager
	snap    *snapshot
	mu      sync.Mutex
	timer   *time.Timer
	done    bool
	broken  string
	final   bool
	record  record
}

type record struct {
	ID              string     `json:"capture_id"`
	RequestID       string     `json:"request_id,omitempty"`
	ClientRequestID string     `json:"client_request_id,omitempty"`
	Schema          int        `json:"schema_version"`
	Started         time.Time  `json:"started_at"`
	Version         int64      `json:"config_version"`
	GroupID         int64      `json:"group_id"`
	RequestedModel  string     `json:"requested_model,omitempty"`
	Omitted         int        `json:"omitted_attempts"`
	Attempts        []*Attempt `json:"-"`
	secrets         []string
	reserved        int64
	size            int
}

type payload struct {
	bytes []byte
	ends  []int
}

type Attempt struct {
	capture     *capture
	batchModel  string
	Ordinal     int    `json:"ordinal"`
	Provider    string `json:"provider"`
	Model       string `json:"upstream_model"`
	Protocol    string `json:"protocol"`
	Boundary    string `json:"capture_boundary"`
	Status      int    `json:"status_code,omitempty"`
	ResponseID  string `json:"response_id,omitempty"`
	Completion  string `json:"completion"`
	request     payload
	response    payload
	requestDone bool
}

func (m *Manager) Begin(ctx context.Context, groupID, userID int64, requestID, requestedModel, credential string) context.Context {
	if m == nil || !m.Ready() || userID < 1 {
		return ctx
	}
	snap := m.config.Load()
	if !snap.valid() || m.suspended.Load() {
		return ctx
	}
	if _, ok := snap.groups[groupID]; !ok {
		return ctx
	}
	_, listed := snap.users[userID]
	if (snap.UserScope == UserScopeExcluded && listed) || (snap.UserScope == UserScopeSelected && !listed) {
		return ctx
	}
	clientID, _ := ctx.Value(ctxkey.ClientRequestID).(string)
	c := &capture{manager: m, snap: snap, record: record{
		Schema: 1, Version: snap.Version, GroupID: groupID, Started: time.Now().UTC(),
		RequestID: correlationID(requestID, 64), ClientRequestID: correlationID(clientID, 64),
	}}
	c.setModel(requestedModel)
	c.addSecrets(credential)
	return context.WithValue(ctx, contextKey{}, c)
}

// Omit malformed identifiers rather than truncating them into a different correlation key.
func correlationID(value string, maxBytes int) string {
	value = strings.TrimSpace(value)
	if len(value) > maxBytes || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return ""
	}
	return value
}

// SetTurnResponseID links the current generation to its observed upstream
// response ID. Turns on one WebSocket connection share handshake request IDs.
func SetTurnResponseID(ctx context.Context, id string) {
	c := session(ctx)
	if c == nil || id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.done && c.final && len(c.record.Attempts) > 0 {
		c.record.Attempts[len(c.record.Attempts)-1].ResponseID = correlationID(id, 192)
	}
}

func session(ctx context.Context) *capture {
	c, _ := ctx.Value(contextKey{}).(*capture)
	return c
}

func Active(ctx context.Context) bool { return session(ctx) != nil }

func SetRequestedModel(ctx context.Context, model string) {
	if c := session(ctx); c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.done {
			c.setModel(model)
		}
	}
}

func (c *capture) setModel(model string) {
	if modelID.MatchString(model) {
		c.record.RequestedModel = model
	}
}

// addSecrets keeps observed credentials in memory only, so captured bodies can
// be checked before archiving. Repeated headers do not consume additional slots.
func (c *capture) addSecrets(values ...string) {
	for _, value := range values {
		if value == "" || slices.Contains(c.record.secrets, value) {
			continue
		}
		if len(value) > maxCredentialBytes || len(c.record.secrets) >= maxCredentials {
			c.breakLocked("credential_limit")
			return
		}
		c.record.secrets = append(c.record.secrets, value)
	}
}

func Start(ctx context.Context, provider, model, protocol, boundary string, credentials ...string) *Attempt {
	c := session(ctx)
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done || c.broken != "" {
		return nil
	}
	if !c.manager.accepts(c.snap.Version) {
		c.breakLocked("config_changed")
		return nil
	}
	ordinal := len(c.record.Attempts) + c.record.Omitted + 1
	batchModel := c.snap.matchModel(provider, model)
	c.final = batchModel != ""
	if !c.final {
		c.record.Omitted++
		return nil
	}
	if ordinal > maxAttempts {
		c.breakLocked("attempt_limit")
		return nil
	}
	if c.timer == nil {
		if c.manager.active.Add(1) > maxActive {
			c.manager.active.Add(-1)
			c.breakLocked("active_limit")
			return nil
		}
		c.timer = time.AfterFunc(maxLifetime, func() { c.finish("expired") })
	}
	c.addSecrets(credentials...)
	if c.broken != "" {
		return nil
	}
	a := &Attempt{capture: c, batchModel: batchModel, Ordinal: ordinal, Provider: provider, Model: model, Protocol: protocol, Boundary: boundary}
	c.record.Attempts = append(c.record.Attempts, a)
	return a
}

func Finish(ctx context.Context) {
	if c := session(ctx); c != nil {
		c.finish("")
	}
}

func (c *capture) finish(reason string) {
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return
	}
	c.done = true
	if c.timer != nil {
		c.timer.Stop()
		defer c.manager.active.Add(-1)
	}
	entry := c.record
	c.record = record{}
	broken := c.broken
	c.mu.Unlock()
	switch {
	case len(entry.Attempts) == 0 && broken == "":
	case reason != "":
		c.manager.drop(reason)
	case broken != "":
		c.manager.drop(broken)
	case !c.final:
		c.manager.drop("final_model_excluded")
	case !c.manager.accepts(c.snap.Version):
		c.manager.drop("config_changed")
	default:
		if c.manager.submit(queuedRecord{entry, c.snap.Config}) {
			return
		}
		c.manager.drop("queue_full")
	}
	c.manager.release(&entry)
}

func (c *capture) breakLocked(reason string) {
	if c.broken == "" {
		c.broken = reason
		c.manager.release(&c.record)
		c.record.Attempts = nil
	}
}

func (a *Attempt) Request(p []byte) {
	if a != nil {
		a.copy(&a.request, p)
	}
}

func (a *Attempt) Response(p []byte) {
	if a != nil {
		a.copy(&a.response, p)
	}
}

func (a *Attempt) copy(dst *payload, data []byte) {
	if len(data) == 0 {
		return
	}
	c := a.capture
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done || c.broken != "" || a.Completion != "" {
		return
	}
	isFrame := a.Protocol == "websocket"
	if c.record.size+len(data) > maxCall || isFrame && len(dst.ends) >= maxFrames {
		c.breakLocked("payload_limit")
		return
	}
	if needed := len(dst.bytes) + len(data); needed > cap(dst.bytes) {
		capacity := min(maxCall, max(4096, needed, 2*cap(dst.bytes)))
		if !c.manager.reserve(int64(capacity)) {
			c.breakLocked("memory_limit")
			return
		}
		replacement := make([]byte, len(dst.bytes), capacity)
		copy(replacement, dst.bytes)
		clear(dst.bytes)
		c.manager.memory.Add(-int64(cap(dst.bytes)))
		c.record.reserved += int64(capacity - cap(dst.bytes))
		dst.bytes = replacement
	}
	if isFrame {
		if len(dst.ends) == cap(dst.ends) {
			capacity := max(16, 2*cap(dst.ends))
			if !c.manager.reserve(int64(capacity * 8)) {
				c.breakLocked("memory_limit")
				return
			}
			ends := make([]int, len(dst.ends), capacity)
			copy(ends, dst.ends)
			c.manager.memory.Add(-int64(cap(dst.ends) * 8))
			c.record.reserved += int64((capacity - cap(dst.ends)) * 8)
			dst.ends = ends
		}
		dst.ends = append(dst.ends, len(dst.bytes)+len(data))
	}
	dst.bytes = append(dst.bytes, data...)
	c.record.size += len(data)
}

func (a *Attempt) update(fn func()) {
	if a != nil {
		c := a.capture
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.done && c.broken == "" {
			fn()
		}
	}
}

func (a *Attempt) RequestEnd() { a.update(func() { a.requestDone = true }) }
func (a *Attempt) AddCredentials(values ...string) {
	a.update(func() { a.capture.addSecrets(values...) })
}
func (a *Attempt) SetProtocol(protocol string) {
	a.update(func() { a.Protocol = protocol })
}
func (a *Attempt) SetStatus(status int) { a.update(func() { a.Status = status }) }

func (a *Attempt) End(status int, completion string) {
	a.update(func() {
		if a.Completion == "" {
			if status != 0 {
				a.Status = status
			}
			a.Completion = completion
		}
	})
}

func (a *Attempt) Fail(_ string) { a.End(0, "transport_error") }

func (a *Attempt) Incomplete(reason string) {
	a.update(func() { a.capture.breakLocked(reason) })
}

// Credentials returns transport credentials for in-memory matching only.
func Credentials(req *http.Request) []string {
	if req == nil {
		return nil
	}
	var values []string
	// Several providers intentionally write noncanonical header names to
	// preserve wire casing. Header.Get and Header.Values miss those entries.
	for name, entries := range req.Header {
		lower := strings.ToLower(name)
		if !credentialKey(lower) && !customAuthHeader(lower) {
			continue
		}
		for _, value := range entries {
			values = append(values, value)
			switch lower {
			case "authorization", "proxy-authorization", "x-authorization":
				if separator := strings.IndexAny(value, " \t"); separator != -1 {
					values = append(values, strings.TrimSpace(value[separator+1:]))
				}
			case "cookie":
				// Parse each pair independently so one malformed pair does
				// not hide neighboring cookies from credential matching.
				for part := range strings.SplitSeq(value, ";") {
					if cookies, err := http.ParseCookie(strings.TrimSpace(part)); err == nil {
						values = append(values, cookies[0].Value)
					}
				}
			case "set-cookie":
				if cookie, err := http.ParseSetCookie(value); err == nil {
					values = append(values, cookie.Value)
				}
			}
		}
	}
	if req.URL != nil {
		if password, ok := req.URL.User.Password(); ok {
			values = append(values, password)
		}
		for name, items := range req.URL.Query() {
			if credentialKey(name) || strings.EqualFold(name, "key") || strings.EqualFold(name, "signature") || strings.EqualFold(name, "sig") {
				values = append(values, items...)
			}
		}
	}
	return values
}

// customAuthHeader covers common credential names used by upstream relays and
// configurable account header overrides.
func customAuthHeader(name string) bool {
	switch name {
	case "x-authorization", "token", "x-token", "x-auth-token", "x-access-token", "x-session-token", "x-auth-key":
		return true
	}
	return false
}

// ProxyCredentials are checked against captured bodies, never archived.
func ProxyCredentials(proxyURL string) []string {
	if proxyURL == "" {
		return nil
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil || parsed.User == nil {
		return nil
	}
	password, ok := parsed.User.Password()
	if !ok || password == "" {
		return nil
	}
	return []string{password, base64.StdEncoding.EncodeToString([]byte(parsed.User.Username() + ":" + password))}
}
