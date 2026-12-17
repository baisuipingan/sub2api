package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/tidwall/gjson"
)

// No general-purpose URL, token, headers or prompt are accepted from settings.
// Each binding is checked when saved and fetched again just before dispatch.
type incidentKeyStore interface {
	GetByID(context.Context, int64) (*APIKey, error)
	List(context.Context, int64, pagination.PaginationParams, APIKeyListFilters) ([]APIKey, *pagination.PaginationResult, error)
}
type MonitorProbeOption struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
}
type MonitorProbeOptions struct {
	Keys            []MonitorProbeOption `json:"keys"`
	OpsEnabled      bool                 `json:"ops_enabled"`
	Recipients      int                  `json:"recipient_count"`
	RecoveryEnabled bool                 `json:"recovery_enabled"`
}

func (s *ChannelMonitorV2Service) ProbeOptions(ctx context.Context, actorID int64) (MonitorProbeOptions, error) {
	out := MonitorProbeOptions{Keys: []MonitorProbeOption{}}
	if actorID <= 0 || s.keys == nil {
		return out, ErrChannelMonitorV2InvalidConfig
	}
	if s.ops != nil {
		cfg, err := s.ops.GetEmailNotificationConfig(ctx)
		if err == nil && cfg != nil {
			out.OpsEnabled = cfg.Alert.Enabled && s.ops.IsMonitoringEnabled(ctx)
			out.RecoveryEnabled = cfg.Alert.IncludeResolvedAlerts
			out.Recipients = len(cfg.Alert.Recipients)
		}
	}
	for page := 1; page <= 10; page++ {
		keys, info, err := s.keys.List(ctx, actorID, pagination.PaginationParams{Page: page, PageSize: 100}, APIKeyListFilters{Status: StatusAPIKeyActive})
		if err != nil {
			return out, err
		}
		for i := range keys {
			k := &keys[i]
			if k.UserID != actorID || !probeKeyEligible(k) {
				continue
			}
			out.Keys = append(out.Keys, MonitorProbeOption{ID: k.ID, Name: k.Name, GroupID: *k.GroupID, GroupName: k.Group.Name})
		}
		if info == nil || page >= info.Pages || len(keys) == 0 {
			break
		}
	}
	return out, nil
}
func probeKeyEligible(k *APIKey) bool {
	return k != nil && k.IsActive() && !k.IsExpired() && !k.IsQuotaExhausted() && k.Purpose == "" && k.GroupID != nil && *k.GroupID > 0 && k.Group != nil && k.Group.ID == *k.GroupID && k.Group.IsActive()
}
func getIncidentKey(ctx context.Context, keys incidentKeyStore, b ProbeBinding, owner int64) (*APIKey, error) {
	if keys != nil && owner > 0 {
		k, err := keys.GetByID(ctx, b.KeyID)
		if err == nil && probeKeyEligible(k) && k.ID == b.KeyID && *k.GroupID == b.GroupID && k.UserID == owner && k.User != nil && k.User.ID == owner && k.User.IsAdmin() && k.User.IsActive() && k.Key != "" {
			return k, nil
		}
	}
	return nil, fmt.Errorf("%w: select your own active administrator key for the selected group", ErrChannelMonitorV2InvalidConfig)
}

func (s *ChannelMonitorV2Service) validateBindings(ctx context.Context, cfg ChannelMonitorV2Config, actorID int64) error {
	if cfg.Incidents == nil {
		return nil
	}
	for i, b := range cfg.Incidents.Bindings {
		if len(cfg.GroupIDs) > 0 && !slices.Contains(cfg.GroupIDs, b.GroupID) {
			return fmt.Errorf("%w: probe group outside monitored groups", ErrChannelMonitorV2InvalidConfig)
		}
		if _, err := getIncidentKey(ctx, s.keys, b, actorID); err != nil {
			return err
		}
		cfg.Incidents.Bindings[i].OwnerID = actorID
	}
	return nil
}

// This context key cannot be supplied over HTTP. Even during an auth cache
// refresh the in-process request may not silently land on a different binding.
type probeIdentityKey struct{}

func MonitorProbeBindingChanged(ctx context.Context, k *APIKey) bool {
	b, ok := ctx.Value(probeIdentityKey{}).(ProbeBinding)
	return ok && (k == nil || k.ID != b.KeyID || k.UserID != b.OwnerID || k.GroupID == nil || *k.GroupID != b.GroupID)
}

const maxProbeStreamBytes = 128 * 1024

type probeWriter struct {
	header http.Header
	status int
	data   bytes.Buffer
	done   <-chan struct{}
	cancel context.CancelFunc
	over   bool
}

func (w *probeWriter) Header() http.Header { return w.header }
func (w *probeWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *probeWriter) Write(p []byte) (int, error) {
	select {
	case <-w.done:
		return 0, io.ErrClosedPipe
	default:
	}
	if len(p) > maxProbeStreamBytes-w.data.Len() {
		w.over = true
		w.cancel()
		return 0, io.ErrShortWrite
	}
	w.WriteHeader(http.StatusOK)
	return w.data.Write(p)
}
func (w *probeWriter) Flush() { w.WriteHeader(http.StatusOK) }

// Gin's SSE helpers may call CloseNotify on the wrapped writer.
func (w *probeWriter) CloseNotify() <-chan bool {
	ch := make(chan bool, 1)
	go func() { <-w.done; ch <- true; close(ch) }()
	return ch
}

func probePath(protocol string) string {
	switch protocol {
	case "messages":
		return "/v1/messages"
	case "chat":
		return "/v1/chat/completions"
	case "responses":
		return "/v1/responses"
	}
	return ""
}

// Exactly one streaming POST through the site's ordinary auth, group routing,
// metering and limits. No synchronous fallback and no probe-layer retry.
func runStreamingProbe(ctx context.Context, gateway http.Handler, k *APIKey, c ChannelIncident, rid string, challenge monitorChallenge) (outcome string) {
	path := probePath(c.Protocol)
	if gateway == nil || path == "" || !validProbeModel(c.Model) || k == nil || k.GroupID == nil || *k.GroupID != c.GroupID || rid == "" {
		return "unsupported"
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	defer func() {
		if recover() != nil {
			outcome = "gateway_error"
		}
	}()
	ctx = context.WithValue(ctx, ctxkey.ClientRequestID, rid)
	ctx = context.WithValue(ctx, probeIdentityKey{}, ProbeBinding{GroupID: c.GroupID, KeyID: k.ID, OwnerID: k.UserID})
	body := map[string]any{"model": c.Model, "stream": true}
	if c.Protocol == "responses" {
		body["input"] = []map[string]string{{"role": "user", "content": challenge.Prompt}}
		body["max_output_tokens"] = 64
		body["store"] = false
	} else {
		body["messages"] = []map[string]string{{"role": "user", "content": challenge.Prompt}}
		body["max_tokens"] = 64
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "invalid_request"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(raw))
	if err != nil {
		return "invalid_request"
	}
	req.Host = "localhost"
	req.RemoteAddr = "127.0.0.1:0"
	req.RequestURI = path
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "MiloRouter-Monitor/"+rid)
	req.Header.Set("Authorization", "Bearer "+k.Key)
	if c.Protocol == "messages" {
		req.Header.Set("Anthropic-Version", "2023-06-01")
	}
	w := &probeWriter{header: make(http.Header), cancel: cancel, done: ctx.Done()}
	gateway.ServeHTTP(w, req)
	if w.over {
		return "too_large"
	}
	if ctx.Err() != nil {
		return "timeout"
	}
	if w.status != http.StatusOK {
		return fmt.Sprintf("http_%d", w.status)
	}
	media, _, err := mime.ParseMediaType(w.Header().Get("Content-Type"))
	if err != nil || media != "text/event-stream" {
		return "not_stream"
	}
	return parseProbeStream(c.Protocol, w.data.Bytes(), challenge.Expected)
}

// Ignore comments/heartbeats and private reasoning. Require a public text
// delta, a valid protocol terminal event and the exact answer to the challenge.
func parseProbeStream(protocol string, data []byte, want string) string {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), maxProbeStreamBytes)
	var text, payload strings.Builder
	var event string
	terminal := false
	read := func() bool {
		if event == "error" || event == "response.failed" || event == "response.incomplete" {
			return false
		}
		if payload.Len() == 0 {
			return true
		}
		raw := strings.TrimSpace(payload.String())
		if raw == "[DONE]" {
			if protocol == "chat" {
				terminal = true
			}
			return true
		}
		if terminal || !gjson.Valid(raw) {
			return false
		}
		obj := gjson.Parse(raw)
		typ := obj.Get("type").String()
		if typ == "" {
			typ = event
		}
		if obj.Get("error").Type != gjson.Null || typ == "error" || typ == "response.failed" || typ == "response.incomplete" {
			return false
		}
		switch protocol {
		case "messages":
			switch typ {
			case "message_delta":
				if reason := obj.Get("delta.stop_reason").String(); reason != "" && reason != "end_turn" && reason != "stop_sequence" {
					return false
				}
			case "content_block_start":
				if obj.Get("content_block.type").String() == "text" {
					_, _ = text.WriteString(obj.Get("content_block.text").String())
				}
			case "content_block_delta":
				if obj.Get("delta.type").String() == "text_delta" {
					_, _ = text.WriteString(obj.Get("delta.text").String())
				}
			case "message_stop":
				terminal = true
			}
		case "chat":
			if finish := obj.Get("choices.0.finish_reason").String(); finish != "" && finish != "stop" {
				return false
			}
			if v := obj.Get("choices.0.delta.content"); v.Type == gjson.String {
				_, _ = text.WriteString(v.String())
			}
		case "responses":
			if typ == "response.output_text.delta" {
				_, _ = text.WriteString(obj.Get("delta").String())
			}
			if typ == "response.completed" {
				if status := obj.Get("response.status").String(); status != "" && status != "completed" {
					return false
				}
				terminal = true
			}
		}
		return true
	}
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if !read() {
				return "stream_error"
			}
			event = ""
			payload.Reset()
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			if payload.Len() != 0 {
				_ = payload.WriteByte('\n')
			}
			_, _ = payload.WriteString(strings.TrimPrefix(line[5:], " "))
		}
	}
	if scanner.Err() != nil || payload.Len() != 0 || !terminal {
		return "incomplete"
	}
	got := strings.TrimSpace(text.String())
	if got == "" {
		return "empty"
	}
	if got != want {
		return "wrong_answer"
	}
	return "pass"
}

// ProbeFor never derives permission from model names submitted by a client.
func (cfg ChannelMonitorV2Config) ProbeFor(c *ChannelIncident) (ProbeBinding, bool) {
	if c == nil || !cfg.Enabled || cfg.Incidents == nil || c.Model == "" || !c.ResolvedAt.IsZero() || !validProbeModel(c.Model) || probePath(c.Protocol) == "" {
		return ProbeBinding{}, false
	}
	if len(cfg.GroupIDs) > 0 && !slices.Contains(cfg.GroupIDs, c.GroupID) {
		return ProbeBinding{}, false
	}
	if !slices.ContainsFunc(cfg.Platforms, func(p ChannelMonitorV2PlatformConfig) bool { return p.Enabled && p.Platform == c.Platform }) {
		return ProbeBinding{}, false
	}
	for _, b := range cfg.Incidents.Bindings {
		if b.GroupID == c.GroupID && b.KeyID > 0 && b.OwnerID > 0 && slices.Contains(b.Models, c.Model) {
			return b, true
		}
	}
	return ProbeBinding{}, false
}

// A manual check is one real request, charged against exactly the same
// reservation, concurrency and rolling cost bounds as automatic checks.
func (s *ChannelMonitorV2Service) VerifyIncident(ctx context.Context, actorID, id, keyID int64) (string, error) {
	repo, ok := s.repo.(IncidentRepository)
	if !ok || s.worker == nil || s.worker.gateway == nil || (s.ops != nil && !s.ops.IsMonitoringEnabled(ctx)) || actorID <= 0 || id <= 0 || keyID <= 0 {
		return "", ErrChannelMonitorV2InvalidConfig
	}
	cfg, err := s.getEnabledConfig(ctx)
	if err != nil {
		return "", err
	}
	c, err := repo.OpenIncident(ctx, id)
	if err != nil {
		return "", err
	}
	b, ok := cfg.ProbeFor(c)
	if !ok || b.OwnerID != actorID || b.KeyID != keyID {
		return "unavailable", nil
	}
	if !s.worker.busy.CompareAndSwap(false, true) {
		return "busy", nil
	}
	defer s.worker.busy.Store(false)
	key, err := getIncidentKey(ctx, s.worker.keys, b, actorID)
	if err != nil {
		return "unavailable", nil
	}
	action, rid, err := repo.ClaimAction(ctx, *c, "probe", time.Now().Unix()/60, key.ID, cfg.Incidents.DailyLimit)
	if err != nil {
		return "", err
	}
	if action == 0 {
		return "limited", nil
	}
	// Do not propagate the administrator's auth context into the model request.
	clean, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	result := runStreamingProbe(clean, s.worker.gateway, key, *c, rid, generateChallenge())
	finishIncidentAction(repo, action, result)
	return result, nil
}
