//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChannelIncidentResponsibility(t *testing.T) {
	for _, tc := range []struct {
		owner, source, msg string
		code, up           int
		category, outcome  string
	}{
		{"client", "gateway", "insufficient balance", 403, 0, "quota_or_balance", "excluded"},
		{"client", "", "insufficient account balance", 403, 0, "quota_or_balance", "excluded"},
		{"provider", "upstream_http", "INSUFFICIENT ACCOUNT BALANCE", 403, 403, "upstream_balance", "upstream_balance"},
		{"", "upstream_http", "余额不足", 403, 0, "upstream_balance", "upstream_balance"},
		{"", "", "insufficient balance", 502, 403, "upstream_balance", "upstream_balance"},
		{"provider", "", "insufficient balance", 499, 403, "client_cancelled", "excluded"},
		{"provider", "", "forbidden", 403, 403, "upstream_forbidden", "unknown"},
		{"provider", "", "invalid API key", 502, 401, "upstream_auth", "upstream_auth"},
		{"client", "", "invalid API key", 401, 0, "authentication", "excluded"},
		{"system", "", "no healthy upstream account", 503, 0, "account_pool_unavailable", "account_pool_unavailable"},
		{"provider", "", "invalid request", 400, 400, "invalid_request", "excluded"},
		{"client", "", "rate limit", 429, 0, "rate_or_capacity", "excluded"},
		{"provider", "", "rate limit", 429, 429, "rate_or_capacity", "rate_or_capacity"},
		{"provider", "", "timeout", 504, 504, "timeout", "timeout"},
	} {
		in := ChannelMonitorV2ErrorInput{ErrorOwner: tc.owner, ErrorSource: tc.source, Message: tc.msg, StatusCode: tc.code, UpstreamStatusCode: tc.up}
		require.Equal(t, tc.category, ClassifyChannelMonitorV2Error(in), tc.msg)
		require.Equal(t, tc.outcome, ServiceFailure(in), tc.msg)
	}
}

func TestChannelIncidentKiroReplay(t *testing.T) {
	zone := time.FixedZone("CST", 8*3600)
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 17, h, m, s, 0, zone) }
	var x IncidentSnapshot
	th := DefaultChannelMonitorV2HealthThresholds()
	x.IncidentKey = IncidentKey{GroupID: 1, Platform: "anthropic"}
	add := func(when time.Time, model, cause string, account int64) {
		minute := when.Truncate(time.Minute)
		if len(x.Recent) == 0 || x.Recent[len(x.Recent)-1].At != minute {
			x.Recent = append(x.Recent, IncidentMinute{At: minute, IncidentKey: x.IncidentKey})
		}
		x.Recent[len(x.Recent)-1].Observe(when, model, "messages", cause, account)
	}
	add(at(8, 55, 37), "opus", "upstream_balance", 1)
	x.Current = AssessIncident(x, at(8, 56, 0), th)
	require.NotNil(t, x.Current)
	x.Current.ID = 101
	require.Equal(t, IncidentDegraded, IncidentState(at(8, 56, 0), x.Current, time.Time{}, nil))
	p := *DefaultIncidentPolicy()
	p.Email = true
	kind, _ := incidentMailDue(x, p, at(8, 56, 0))
	require.Equal(t, "warning", kind)
	x.LastMail = "warning/sent"
	x.LastNotice = at(8, 56, 0)
	x.Notified = true
	add(at(8, 57, 19), "opus", "ok", 1)
	add(at(8, 57, 33), "opus", "upstream_balance", 1)
	add(at(8, 57, 41), "sonnet", "upstream_balance", 2)
	add(at(8, 57, 56), "opus", "upstream_balance", 1)
	add(at(8, 58, 5), "sonnet", "upstream_balance", 2)
	add(at(8, 58, 26), "opus", "upstream_balance", 1)
	x.Current = AssessIncident(x, at(8, 59, 0), th)
	require.True(t, x.Current.Wide)
	require.Equal(t, IncidentDown, IncidentState(at(8, 59, 0), x.Current, x.Current.LastSuccess, nil))
	kind, _ = incidentMailDue(x, p, at(8, 59, 0))
	require.Equal(t, "critical", kind)
	x.LastMail = "critical/sent"
	x.LastNotice = at(8, 59, 0)
	kind, _ = incidentMailDue(x, p, at(9, 5, 0))
	require.Empty(t, kind)
	kind, _ = incidentMailDue(x, p, at(9, 30, 0))
	require.Equal(t, "reminder", kind)
	require.Equal(t, IncidentDown, IncidentSlot(IncidentCounts{Failed: 37}, th))
	require.Equal(t, IncidentClear, IncidentSlot(IncidentCounts{Excluded: 100}, th))
	x.Current = AssessIncident(x, at(14, 0, 0), th)
	require.Equal(t, IncidentPending, IncidentState(at(14, 0, 0), x.Current, x.Current.LastSuccess, nil))
	add(at(14, 51, 1), "opus", "upstream_balance", 1)
	x.Current = AssessIncident(x, at(14, 52, 0), th)
	require.Equal(t, IncidentDown, IncidentState(at(14, 52, 0), x.Current, x.Current.LastSuccess, nil))
	add(at(16, 17, 1), "opus", "upstream_balance", 1)
	x.Current = AssessIncident(x, at(16, 18, 0), th)
	add(at(16, 30, 45), "opus", "ok", 1)
	x.Current = AssessIncident(x, at(16, 31, 0), th)
	require.Equal(t, IncidentRecovering, IncidentState(at(16, 31, 0), x.Current, x.Current.LastSuccess, nil))
	add(at(16, 41, 0), "opus", "ok", 1)
	add(at(16, 41, 35), "sonnet", "ok", 2)
	x.Current = AssessIncident(x, at(16, 42, 0), th)
	require.Equal(t, IncidentRecovered, IncidentState(at(16, 42, 0), x.Current, x.Current.LastSuccess, nil))
	p.RecoveryEmail = true
	kind, _ = incidentMailDue(x, p, at(16, 42, 0))
	require.Equal(t, "recovery", kind)
	require.Nil(t, AssessIncident(x, at(16, 43, 0), th))
}

func TestChannelIncidentStreamingOnly(t *testing.T) {
	gid := int64(5)
	key := &APIKey{ID: 3, UserID: 7, Key: "unit-test-only", GroupID: &gid}
	for _, tc := range []struct{ protocol, path, stream string }{
		{"messages", "/v1/messages", "event: content_block_delta\r\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"42\"}}\r\n\r\nevent: message_stop\r\ndata: {\"type\":\"message_stop\"}\r\n\r\n"},
		{"chat", "/v1/chat/completions", "data: {\"choices\":[{\"delta\":{\"content\":\"42\"}}]}\n\ndata: [DONE]\n\n"},
		{"responses", "/v1/responses", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"42\"}\n\ndata: {\"type\":\"response.completed\"}\n\n"},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			calls := 0
			gateway := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				require.Equal(t, "POST", r.Method)
				require.Equal(t, tc.path, r.URL.Path)
				require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				require.Equal(t, "Bearer unit-test-only", r.Header.Get("Authorization"))
				require.Equal(t, "MiloRouter-Monitor/request", r.UserAgent())
				require.Equal(t, "request", r.Context().Value(ctxkey.ClientRequestID))
				require.False(t, MonitorProbeBindingChanged(r.Context(), key))
				require.True(t, MonitorProbeBindingChanged(r.Context(), &APIKey{ID: 3, UserID: 7}))
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.True(t, gjson.GetBytes(body, "stream").Bool())
				require.Equal(t, "text-model", gjson.GetBytes(body, "model").String())
				require.NotContains(t, string(body), "tools")
				require.Contains(t, string(body), "64")
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				for _, s := range []string{": ping\n\n", tc.stream[:2], tc.stream[2:]} {
					_, err := io.WriteString(w, s)
					require.NoError(t, err)
					w.(http.Flusher).Flush()
				}
			})
			c := ChannelIncident{IncidentKey: IncidentKey{Model: "text-model", GroupID: gid}, Protocol: tc.protocol}
			require.Equal(t, "pass", runStreamingProbe(context.Background(), gateway, key, c, "request", monitorChallenge{Prompt: "21+21", Expected: "42"}))
			require.Equal(t, 1, calls)
			for _, response := range []struct {
				code              int
				media, body, want string
			}{
				{403, "application/json", "{}", "http_403"},
				{200, "application/json", "{\"text\":\"42\"}", "not_stream"},
				{200, "text/event-stream", ": ping\n\n", "incomplete"},
				{200, "text/event-stream", strings.ReplaceAll(tc.stream, "42", ""), "empty"},
				{200, "text/event-stream", strings.ReplaceAll(tc.stream, "42", "12"), "wrong_answer"},
				{200, "text/event-stream", tc.stream[:len(tc.stream)-4], "incomplete"},
				{200, "text/event-stream", "event: error\ndata: {\"error\":{}}\n\n" + tc.stream, "stream_error"},
				{200, "text/event-stream", strings.Repeat("x", maxProbeStreamBytes+1), "too_large"},
			} {
				calls = 0
				handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Content-Type", response.media)
					w.WriteHeader(response.code)
					_, _ = fmt.Fprint(w, response.body)
				})
				require.Equal(t, response.want, runStreamingProbe(context.Background(), handler, key, c, "request", monitorChallenge{Expected: "42"}))
				require.Equal(t, 1, calls, "must never fall back to a second, non-streaming request")
			}
		})
	}
}

type testMonitorKeys struct{ k *APIKey }

func (s testMonitorKeys) GetByID(context.Context, int64) (*APIKey, error) { return s.k, nil }
func (s testMonitorKeys) List(context.Context, int64, pagination.PaginationParams, APIKeyListFilters) ([]APIKey, *pagination.PaginationResult, error) {
	return []APIKey{*s.k}, nil, nil
}

func TestChannelIncidentProbePolicy(t *testing.T) {
	gid := int64(3)
	key := &APIKey{ID: 2, Key: "private", Status: StatusActive, GroupID: &gid, Group: &Group{ID: gid, Status: StatusActive}, UserID: 1, User: &User{ID: 1, Role: RoleAdmin, Status: StatusActive}}
	s := ChannelMonitorV2Service{keys: testMonitorKeys{key}}
	p := DefaultIncidentPolicy()
	require.False(t, p.AutoProbe)
	require.False(t, p.Email)
	p.AutoProbe = true
	require.Error(t, p.normalize())
	p.Bindings = []ProbeBinding{{GroupID: gid, KeyID: 2, Models: []string{"opus"}}}
	require.NoError(t, p.normalize())
	cfg := ChannelMonitorV2Config{Incidents: p, GroupIDs: []int64{gid}}
	require.Error(t, s.validateBindings(context.Background(), cfg, 2))
	require.NoError(t, s.validateBindings(context.Background(), cfg, 1))
	key.Purpose = APIKeyPurposeWorkbench
	require.Error(t, s.validateBindings(context.Background(), cfg, 1))
	key.Purpose = ""
	key.User.Role = "user"
	require.Error(t, s.validateBindings(context.Background(), cfg, 1))
	for _, name := range []string{"*", "a*", "gpt-image-2", "audio-preview", "foo\nbar", "video-v1"} {
		require.False(t, validProbeModel(name))
	}
	now := time.Now().UTC().Truncate(time.Minute)
	c := &ChannelIncident{ID: 12, IncidentKey: IncidentKey{Model: "opus", GroupID: gid}, Protocol: "messages", FailedAt: now}
	x := IncidentSnapshot{IncidentKey: c.IncidentKey, Current: c}
	_, _, due := probeDue(x, *p, now.Add(time.Minute))
	require.False(t, due)
	_, _, due = probeDue(x, *p, now.Add(2*time.Minute))
	require.True(t, due)
	x.Probes = []IncidentProbe{{At: now.Add(2 * time.Minute), Result: "empty"}}
	_, _, due = probeDue(x, *p, now.Add(5*time.Minute))
	require.False(t, due)
	_, _, due = probeDue(x, *p, now.Add(7*time.Minute))
	require.True(t, due)
	x.Probes = append(x.Probes, IncidentProbe{At: now.Add(7 * time.Minute), Result: "pass"}, IncidentProbe{At: now.Add(9 * time.Minute), Result: "pass"})
	require.False(t, CanResolveIncident(x, *c, now.Add(10*time.Minute)))
	x.Probes = append(x.Probes, IncidentProbe{At: now.Add(11 * time.Minute), Result: "pass"})
	require.True(t, CanResolveIncident(x, *c, now.Add(12*time.Minute)))
}

type incidentTestRepo struct {
	ChannelMonitorV2Repository
	IncidentRepository
	cfg      *ChannelMonitorV2Config
	incident *ChannelIncident
	claims   int
	result   string
}

func (r *incidentTestRepo) GetConfig(context.Context) (*ChannelMonitorV2Config, error) {
	return r.cfg, nil
}
func (r *incidentTestRepo) OpenIncident(_ context.Context, id int64) (*ChannelIncident, error) {
	if r.incident.ID != id || !r.incident.ResolvedAt.IsZero() {
		return nil, nil
	}
	return r.incident, nil
}
func (r *incidentTestRepo) ClaimAction(_ context.Context, _ ChannelIncident, action string, slot, keyID int64, limit int) (int64, string, error) {
	if keyID != 2 || action != "probe" || slot < 1 || limit != 12 {
		return 0, "", nil
	}
	r.claims++
	if r.claims > 1 {
		return 0, "", nil
	}
	return 23, "probe-id", nil
}
func (r *incidentTestRepo) FinishAction(_ context.Context, _ int64, result string) error {
	r.result = result
	return nil
}

func TestChannelIncidentDispatchAndManualShareStreamingBudget(t *testing.T) {
	gid := int64(3)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	key := &APIKey{ID: 2, Key: "test-key", Status: StatusActive, GroupID: &gid, Group: &Group{ID: gid, Platform: "anthropic", Status: StatusActive}, UserID: 1, User: &User{ID: 1, Role: RoleAdmin, Status: StatusActive}}
	c := &ChannelIncident{ID: 8, IncidentKey: IncidentKey{Platform: "anthropic", GroupID: gid, Model: "example-model"}, Protocol: "messages", FailedAt: now.Add(-3 * time.Minute)}
	x := IncidentSnapshot{IncidentKey: c.IncidentKey, Current: c}
	p := DefaultIncidentPolicy()
	p.Bindings = []ProbeBinding{{GroupID: gid, KeyID: 2, OwnerID: 1, Models: []string{"example-model"}}}
	store := &incidentTestRepo{incident: c, cfg: &ChannelMonitorV2Config{Enabled: true, Incidents: p, GroupIDs: []int64{gid}, Platforms: []ChannelMonitorV2PlatformConfig{{Platform: "anthropic", Enabled: true}}}}
	calls := 0
	worker := &incidentWorker{keys: testMonitorKeys{key}, gateway: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.True(t, gjson.GetBytes(raw, "stream").Bool())
		require.Equal(t, "example-model", gjson.GetBytes(raw, "model").String())
		require.Equal(t, "probe-id", r.Context().Value(ctxkey.ClientRequestID))
		require.Contains(t, gjson.GetBytes(raw, "messages.0.content").String(), "Calculate")
		// A valid terminal with no text must not count as a successful check.
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	})}
	s := &ChannelMonitorV2Service{repo: store, worker: worker}
	worker.dispatch(ctx, store, []IncidentSnapshot{x}, *p, now)
	require.Zero(t, calls)
	p.AutoProbe = true
	key.GroupID = nil
	worker.dispatch(ctx, store, []IncidentSnapshot{x}, *p, now)
	require.Zero(t, calls)
	key.GroupID = &gid
	worker.dispatch(ctx, store, []IncidentSnapshot{x}, *p, now)
	require.Equal(t, 1, calls)
	require.Equal(t, "empty", store.result)
	p.AutoProbe = false
	result, err := s.VerifyIncident(ctx, 77, 8, 2)
	require.NoError(t, err)
	require.Equal(t, "unavailable", result)
	result, err = s.VerifyIncident(ctx, 1, 8, 3)
	require.NoError(t, err)
	require.Equal(t, "unavailable", result)
	result, err = s.VerifyIncident(ctx, 1, 8, 2)
	require.NoError(t, err)
	require.Equal(t, "limited", result)
	require.Equal(t, 1, calls)
	store.claims = 0
	result, err = s.VerifyIncident(ctx, 1, 8, 2)
	require.NoError(t, err)
	require.Equal(t, "empty", result)
	require.Equal(t, 2, calls)
	c.ResolvedAt = now
	result, err = s.VerifyIncident(ctx, 1, 8, 2)
	require.NoError(t, err)
	require.Equal(t, "unavailable", result)
	require.Equal(t, 2, calls)
}

func TestChannelIncidentRejectsTruncatedReasoningAndErrorFrames(t *testing.T) {
	cases := []struct{ protocol, stream string }{
		{"messages", "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"42\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{"messages", "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"42\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{"chat", "data: {\"choices\":[{\"delta\":{\"content\":\"42\"},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n"},
		{"responses", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"42\"}\n\ndata: {\"type\":\"response.incomplete\"}\n\n"},
	}
	for _, tc := range cases {
		require.NotEqual(t, "pass", parseProbeStream(tc.protocol, []byte(tc.stream), "42"))
	}
}

func TestChannelIncidentIndependentThresholdsAndSilence(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	th := DefaultChannelMonitorV2HealthThresholds()
	for _, tc := range []struct {
		ok, bad      int
		single       bool
		cause, state string
	}{
		{0, 1, false, "upstream_balance", IncidentDegraded},
		{0, 1, true, "upstream_balance", IncidentDown},
		{0, 1, false, "account_pool_unavailable", IncidentDown},
		{0, 5, false, "timeout", IncidentDegraded},
		{95, 5, false, "timeout", IncidentDegraded},
		{80, 20, false, "timeout", IncidentPartial},
		{99, 1, false, "timeout", IncidentClear},
	} {
		m := IncidentMinute{At: now.Add(-time.Minute)}
		for i := 0; i < tc.ok; i++ {
			m.Observe(m.At, "opus", "messages", "ok", 1)
		}
		for i := 0; i < tc.bad; i++ {
			m.Observe(m.At.Add(30*time.Second), "opus", "messages", tc.cause, 1)
		}
		c := AssessIncident(IncidentSnapshot{Recent: []IncidentMinute{m}, SingleAccount: tc.single}, now, th)
		require.Equal(t, tc.state, IncidentState(now, c, time.Time{}, nil), tc)
	}
	c := ChannelIncident{ID: 1, FailedAt: now.Add(-time.Hour)}
	require.Equal(t, IncidentPending, IncidentState(now, &c, now.Add(-20*time.Minute), nil))
}

func TestChannelIncidentLateWriteAndRecoveryGap(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	th := DefaultChannelMonitorV2HealthThresholds()
	key := IncidentKey{Platform: "anthropic", GroupID: 4, Model: "opus"}
	m := IncidentMinute{IncidentKey: key, At: now.Add(-8 * time.Minute)}
	m.Observe(m.At.Add(time.Second), "opus", "messages", "upstream_balance", 7)
	x := IncidentSnapshot{IncidentKey: key, Recent: []IncidentMinute{m}, SingleAccount: true}
	c := AssessRecentIncident(x, now, th)
	require.NotNil(t, c)
	require.Equal(t, IncidentDown, IncidentState(now, c, c.LastSuccess, nil))
	// Old history should never trigger fresh alerts or billable verification.
	require.Nil(t, AssessRecentIncident(x, now.Add(5*time.Minute), th))
	c.ID = 2
	x.Current = c
	x.Probes = []IncidentProbe{{At: now.Add(-5 * time.Minute), Result: "pass"}, {At: now.Add(-4 * time.Minute), Result: "pass"}, {At: now.Add(-3 * time.Minute), Result: "pass"}}
	require.True(t, CanResolveIncident(x, *c, now))
	x.Probes = append(x.Probes, IncidentProbe{At: now.Add(-time.Minute), Result: "incomplete"})
	require.False(t, CanResolveIncident(x, *c, now))
}
