package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Monitoring policies never carry bearer credentials. Probe bindings are limited
// to a consenting administrator's own key and explicit text models in its group.
type IncidentPolicy struct {
	Email           bool           `json:"email"`
	RecoveryEmail   bool           `json:"recovery_email"`
	ReminderMinutes int            `json:"reminder_minutes"`
	AutoProbe       bool           `json:"auto_probe"`
	DailyLimit      int            `json:"daily_limit"`
	Bindings        []ProbeBinding `json:"bindings"`
}
type ProbeBinding struct {
	OwnerID int64    `json:"owner_id,omitempty"`
	GroupID int64    `json:"group_id"`
	KeyID   int64    `json:"key_id"`
	Models  []string `json:"models"`
}

func DefaultIncidentPolicy() *IncidentPolicy {
	return &IncidentPolicy{DailyLimit: 12, ReminderMinutes: 30, Bindings: []ProbeBinding{}}
}

var probeModelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]{0,127}$`)

func validProbeModel(name string) bool {
	return probeModelName.MatchString(name) && !channelMonitorV2ContainsAny(strings.ToLower(name),
		"image", "audio", "transcri", "video", "dall-e", "sora", "flux", "imagine", "embedding", "rerank", "tts", "realtime", "voice", "speech", "whisper", "veo", "seedance", "music", "moderation")
}

func (p *IncidentPolicy) normalize() error {
	if p == nil {
		return nil
	}
	if p.DailyLimit == 0 {
		p.DailyLimit = 12
	}
	if p.Bindings == nil {
		p.Bindings = []ProbeBinding{}
	}
	if p.DailyLimit < 1 || p.DailyLimit > 48 || (p.ReminderMinutes != 0 && (p.ReminderMinutes < 30 || p.ReminderMinutes > 1440)) || len(p.Bindings) > 64 || (p.AutoProbe && len(p.Bindings) == 0) {
		return fmt.Errorf("%w: invalid probe budget, notification interval or bindings", ErrChannelMonitorV2InvalidConfig)
	}
	seen := map[int64]bool{}
	for i := range p.Bindings {
		b := &p.Bindings[i]
		b.Models = normalizeOrderedStringList(b.Models)
		if b.GroupID <= 0 || b.KeyID <= 0 || seen[b.GroupID] || len(b.Models) == 0 || len(b.Models) > 32 {
			return fmt.Errorf("%w: select one administrator key and explicit models per probe group", ErrChannelMonitorV2InvalidConfig)
		}
		seen[b.GroupID] = true
		for _, m := range b.Models {
			if !validProbeModel(m) {
				return fmt.Errorf("%w: only explicit text model names can be probed", ErrChannelMonitorV2InvalidConfig)
			}
		}
	}
	return nil
}

type IncidentKey struct {
	Platform string `json:"platform"`
	GroupID  int64  `json:"group_id"`
	Model    string `json:"model"`
}

func (k IncidentKey) Parent() IncidentKey { k.Model = ""; return k }

const (
	IncidentClear      = "clear"
	IncidentDegraded   = "degraded"
	IncidentDown       = "down"
	IncidentPending    = "pending"
	IncidentRecovering = "recovering"
	IncidentRecovered  = "recovered"
	IncidentStale      = "stale"
	IncidentPartial    = "partial"
)

type IncidentCounts struct {
	OK        int64 `json:"ok"`
	Failed    int64 `json:"failed"`
	Excluded  int64 `json:"excluded"`
	Uncertain int64 `json:"uncertain"`
}

func (c *IncidentCounts) Add(b IncidentCounts) {
	c.OK += b.OK
	c.Failed += b.Failed
	c.Excluded += b.Excluded
	c.Uncertain += b.Uncertain
}

type IncidentEvidence struct {
	LastOK      time.Time `json:"ok_at,omitzero"`
	LastBad     time.Time `json:"bad_at,omitzero"`
	LastUnknown time.Time `json:"uncertain_at,omitzero"`
	FirstBad    time.Time `json:"first_bad,omitzero"`
	Reason      string    `json:"reason,omitempty"`
	Endpoint    string    `json:"endpoint,omitempty"`
	LastModel   string    `json:"last_model,omitempty"`
	// Bounded witnesses, never forwarded to a public client.
	Account         int64     `json:"account,omitempty"`
	SeveralAccounts bool      `json:"several_accounts,omitempty"`
	SeveralModels   bool      `json:"several_models,omitempty"`
	BadTail         int       `json:"bad_tail,omitempty"`
	GoodTail        int       `json:"good_tail,omitempty"`
	FirstTail       time.Time `json:"tail_at,omitzero"`
	QuotaAt         time.Time `json:"quota_at,omitzero"`
	PoolAt          time.Time `json:"pool_at,omitzero"`
}
type IncidentMinute struct {
	IncidentKey
	At time.Time
	IncidentCounts
	IncidentEvidence
}

// Observe consumes terminal request outcomes in timestamp order. Exclusions do
// not interrupt a streak, and unknown outcomes cannot confirm recovery.
func (m *IncidentMinute) Observe(at time.Time, model, endpoint, reason string, account int64) {
	switch reason {
	case "ok":
		m.OK++
		m.LastOK = at
		m.GoodTail++
		m.BadTail = 0
	case "excluded":
		m.Excluded++
	case "unknown":
		m.Uncertain++
		m.LastUnknown = at
		m.GoodTail = 0
		m.BadTail = 0
	default:
		m.Failed++
		if m.FirstBad.IsZero() {
			m.FirstBad = at
		}
		if reason == "upstream_balance" {
			m.QuotaAt = at
		}
		if reason == "account_pool_unavailable" {
			m.PoolAt = at
		}
		if m.BadTail == 0 || reason != m.Reason {
			m.BadTail = 0
			m.FirstTail = at
			m.Account = 0
			m.SeveralAccounts = false
			m.SeveralModels = false
		} else if m.LastModel != model {
			m.SeveralModels = true
		}
		if account > 0 {
			if m.Account != 0 && account != m.Account {
				m.SeveralAccounts = true
			}
			m.Account = account
		}
		m.GoodTail = 0
		m.BadTail++
		m.LastBad = at
		m.Reason = reason
		m.LastModel = model
		m.Endpoint = endpoint
	}
}

// ServiceFailure separates responsibility from the operator's optional chart
// filters. A generic 403 alone cannot establish a provider balance failure.
func ServiceFailure(in ChannelMonitorV2ErrorInput) string {
	category := ClassifyChannelMonitorV2Error(in)
	upstream := hasMonitorUpstream(in)
	if strings.EqualFold(in.ErrorOwner, "client") && !upstream {
		return "excluded"
	}
	switch category {
	case "upstream_balance", "upstream_auth", "account_pool_unavailable":
		return category
	case "client_cancelled", "context_limit", "invalid_request", "content_policy", "model_unsupported", "group_access":
		return "excluded"
	case "authentication", "quota_or_balance":
		if upstream {
			return "unknown"
		}
		return "excluded"
	}
	if in.StatusCode == 499 {
		return "excluded"
	}
	if category == "timeout" || category == "transport_or_stream" || category == "upstream_5xx" || category == "internal" {
		return category
	}
	if category == "rate_or_capacity" && (upstream || in.ErrorOwner == "platform") {
		return category
	}
	if in.StatusCode >= 500 {
		return "internal"
	}
	return "unknown"
}

type ChannelIncident struct {
	IncidentKey
	ID                                         int64
	OpenedAt, FailedAt, CriticalAt, ResolvedAt time.Time
	LastSuccess                                time.Time
	Cause, Protocol, AffectedModel             string
	Wide                                       bool
}

type IncidentProbe struct {
	At     time.Time
	Result string
}
type IncidentSnapshot struct {
	IncidentKey
	GroupName     string
	Current       *ChannelIncident
	Recent        []IncidentMinute
	Probes        []IncidentProbe
	SingleAccount bool
	LastMail      string
	LastNotice    time.Time
	Notified      bool
}

// These methods are implemented by the PostgreSQL V2 repository. Keeping this
// interface separate lets legacy diagnostic readers remain read-only.
type IncidentRepository interface {
	OpenIncident(context.Context, int64) (*ChannelIncident, error)
	IncidentStatus(context.Context, ChannelMonitorV2Filter, ChannelMonitorV2Config, bool) (*IncidentReport, error)
	IncidentGap(context.Context, time.Time) (time.Time, time.Time, error)
	RefreshIncidents(context.Context, time.Time, ChannelMonitorV2Config) ([]IncidentSnapshot, error)
	ClaimAction(context.Context, ChannelIncident, string, int64, int64, int) (int64, string, error)
	FinishAction(context.Context, int64, string) error
}

type IncidentReport struct {
	Through       *time.Time    `json:"data_through"`
	Delayed       bool          `json:"delayed"`
	Interval      int           `json:"refresh_interval_seconds"`
	BucketSeconds int           `json:"bucket_seconds"`
	Start         time.Time     `json:"start"`
	Rows          []IncidentRow `json:"items"`
}
type IncidentRow struct {
	Inherited bool `json:"inherited,omitempty"`
	IncidentKey
	GroupName   string               `json:"group_name"`
	Status      string               `json:"status"`
	Slots       []string             `json:"slots"`
	Diagnostics *IncidentDiagnostics `json:"diagnostics,omitempty"`
}
type IncidentDiagnostics struct {
	ProbeKeyID int64 `json:"probe_key_id,omitempty"`
	IncidentCounts
	IncidentID  int64      `json:"incident_id,omitempty"`
	Cause       string     `json:"cause,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FailedAt    *time.Time `json:"failed_at,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
	LastProbe   *time.Time `json:"last_probe,omitempty"`
	ProbeResult string     `json:"probe_result,omitempty"`
	ProbeCount  int        `json:"probe_count"`
	LastMail    string     `json:"last_mail,omitempty"`
}

func (s *ChannelMonitorV2Service) Availability(ctx context.Context, filter ChannelMonitorV2Filter, admin bool) (*IncidentReport, error) {
	cfg, err := s.getEnabledConfig(ctx)
	if err != nil {
		return nil, err
	}
	repo, ok := s.repo.(IncidentRepository)
	if !ok {
		return nil, ErrChannelMonitorDisabled
	}
	report, err := repo.IncidentStatus(ctx, filter, *cfg, admin)
	if err != nil || report == nil {
		return report, err
	}
	if s.ops != nil && !s.ops.IsMonitoringEnabled(ctx) {
		report.Delayed = true
		for i := range report.Rows {
			r := &report.Rows[i]
			if r.Status == IncidentClear || r.Status == IncidentRecovered {
				r.Status = IncidentStale
			}
			for j, state := range r.Slots {
				if state == IncidentClear {
					r.Slots[j] = IncidentStale
				}
			}
		}
	}
	return report, nil
}
