package service

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

type incidentWorker struct {
	keys    incidentKeyStore
	gateway http.Handler
	alerts  *OpsAlertEvaluatorService
	busy    atomic.Bool
}

func (s *ChannelMonitorV2Aggregator) evaluateIncidents(ctx, parent context.Context, now time.Time) {
	repo, ok := s.repo.(IncidentRepository)
	if !ok {
		return
	}
	cfg, err := s.repo.GetConfig(ctx)
	if err != nil || cfg == nil || !cfg.Enabled {
		return
	}
	if s.worker != nil && s.worker.alerts != nil && s.worker.alerts.opsService != nil && !s.worker.alerts.opsService.IsMonitoringEnabled(ctx) {
		return
	}
	snapshots, err := repo.RefreshIncidents(ctx, now, *cfg)
	if err != nil {
		logger.LegacyPrintf("service.channel_monitor_v2", "incident refresh failed: %v", err)
		return
	}
	policy := cfg.Incidents
	if s.worker == nil || len(snapshots) == 0 || policy == nil || (!policy.Email && !policy.AutoProbe) || !s.worker.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.worker.busy.Store(false)
		defer func() {
			if recover() != nil {
				logger.LegacyPrintf("service.channel_monitor_v2", "incident action interrupted")
			}
		}()
		actionCtx, cancel := context.WithTimeout(parent, 50*time.Second)
		defer cancel()
		// Re-check runtime and config version before network I/O. An operator may
		// have just disabled monitoring or removed a probe binding.
		fresh, err := s.repo.GetConfig(actionCtx)
		if err != nil || fresh == nil || !fresh.Enabled || fresh.Version != cfg.Version || !s.passiveAggregationAllowed(actionCtx) {
			return
		}
		s.worker.dispatch(actionCtx, repo, snapshots, *policy, now)
	}()
}

func (s *ChannelMonitorV2Aggregator) fillIncidentGap(ctx context.Context, now time.Time) {
	repo, ok := s.repo.(IncidentRepository)
	if !ok {
		return
	}
	start, end, err := repo.IncidentGap(ctx, now)
	if err != nil {
		logger.LegacyPrintf("service.channel_monitor_v2", "coverage inspection failed: %v", err)
		return
	}
	if !start.IsZero() && start.Before(end) {
		if err = s.repo.RecomputeRange(ctx, start, end); err != nil {
			logger.LegacyPrintf("service.channel_monitor_v2", "coverage repair failed: %v", err)
		}
	}
}

// A first hard signal merits a warning, a confirmed event merits one
// escalation. Further failures in the same episode share a reminder window.
func incidentMailDue(x IncidentSnapshot, p IncidentPolicy, at time.Time) (string, int64) {
	c := x.Current
	if !p.Email || c == nil || c.Model != "" {
		return "", 0
	}
	if !c.ResolvedAt.IsZero() {
		if p.RecoveryEmail && x.Notified && !strings.HasPrefix(x.LastMail, "recovery/") {
			return "recovery", 0
		}
		return "", 0
	}
	critical := !c.CriticalAt.IsZero()
	if !critical && c.Cause != "upstream_balance" && c.Cause != "account_pool_unavailable" && c.Cause != "upstream_auth" {
		return "", 0
	}
	if critical && (x.LastMail == "" || strings.HasPrefix(x.LastMail, "warning/")) {
		return "critical", 0
	}
	if x.LastMail == "" {
		return "warning", 0
	}
	if p.ReminderMinutes >= 30 && at.Sub(x.LastNotice) >= time.Duration(p.ReminderMinutes)*time.Minute {
		return "reminder", at.Unix() / int64(p.ReminderMinutes*60)
	}
	return "", 0
}

func probeDue(x IncidentSnapshot, p IncidentPolicy, at time.Time) (ProbeBinding, time.Time, bool) {
	c := x.Current
	if !p.AutoProbe || c == nil || c.Model == "" || !c.ResolvedAt.IsZero() || probePath(c.Protocol) == "" || !validProbeModel(c.Model) {
		return ProbeBinding{}, time.Time{}, false
	}
	var binding ProbeBinding
	for _, b := range p.Bindings {
		if b.GroupID == c.GroupID && slices.Contains(b.Models, c.Model) {
			binding = b
			break
		}
	}
	if binding.KeyID == 0 || binding.OwnerID == 0 {
		return ProbeBinding{}, time.Time{}, false
	}
	// Avoid unnecessary paid calls on busy channels. Real calls take priority.
	since := c.FailedAt
	if c.LastSuccess.After(since) {
		since = c.LastSuccess
	}
	var last time.Time
	failed := 0
	for _, pr := range x.Probes {
		if pr.At.After(last) {
			last = pr.At
		}
		if pr.Result == "pass" {
			failed = 0
		} else if failed < 4 {
			failed++
		}
	}
	next := since.Add(2 * time.Minute)
	wait := [...]time.Duration{2, 5, 10, 20, 30}
	if delay := last.Add(wait[failed] * time.Minute); delay.After(next) {
		next = delay
	}

	if _, ready := incidentRecoveryEvidence(x, *c, at); ready {
		return binding, next, false
	}
	return binding, next, !next.After(at)
}

func (w *incidentWorker) dispatch(ctx context.Context, repo IncidentRepository, items []IncidentSnapshot, p IncidentPolicy, now time.Time) {
	type candidate struct {
		x   IncidentSnapshot
		b   ProbeBinding
		due time.Time
	}
	candidates := []candidate{}
	for _, x := range items {
		if ctx.Err() != nil {
			return
		}
		if kind, slot := incidentMailDue(x, p, now); kind != "" && w.alerts != nil {
			id, _, err := repo.ClaimAction(ctx, *x.Current, kind, slot, 0, 0)
			if err != nil {
				logger.LegacyPrintf("service.channel_monitor_v2", "reserve notice: %v", err)
			}
			if id > 0 && err == nil {
				result := "not_sent"
				if w.alerts.sendChannelIncident(ctx, x, kind, id) {
					result = "sent"
				}
				finishIncidentAction(repo, id, result)
			}
		}
		if b, due, ok := probeDue(x, p, now); ok {
			candidates = append(candidates, candidate{x, b, due})
		}
	}
	// Oldest due first, with one in-flight stream per worker at most. A saturated
	// group does not consume another group's verification opportunity.
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].due.Equal(candidates[j].due) {
			return candidates[i].x.Current.ID < candidates[j].x.Current.ID
		}
		return candidates[i].due.Before(candidates[j].due)
	})
	if w.gateway == nil {
		return
	}
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return
		}
		c := *cand.x.Current
		key, err := getIncidentKey(ctx, w.keys, cand.b, cand.b.OwnerID)
		if err != nil {
			logger.LegacyPrintf("service.channel_monitor_v2", "inactive monitor binding for group %d", c.GroupID)
			continue
		}
		id, rid, err := repo.ClaimAction(ctx, c, "probe", now.Unix()/60, key.ID, p.DailyLimit)
		if err != nil {
			logger.LegacyPrintf("service.channel_monitor_v2", "reserve verification: %v", err)
			continue
		}
		if id == 0 {
			continue
		}
		result := runStreamingProbe(ctx, w.gateway, key, c, rid, generateChallenge())
		finishIncidentAction(repo, id, result)
		return
	}
}
func finishIncidentAction(repo IncidentRepository, id int64, result string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := repo.FinishAction(ctx, id, result); err != nil {
		logger.LegacyPrintf("service.channel_monitor_v2", "record action %d: %v", id, err)
	}
}
func (s *OpsAlertEvaluatorService) sendChannelIncident(ctx context.Context, x IncidentSnapshot, kind string, id int64) bool {
	if s == nil || s.opsService == nil {
		return false
	}
	cfg, err := s.opsService.GetOpsAlertRuntimeSettings(ctx)
	if err != nil || cfg == nil {
		return false
	}
	// Ignore silences for unrelated Ops rule IDs, but observe global and
	// dimension-level mute windows. Do not mutate shared runtime settings.
	runtime := *cfg
	runtime.Silencing.Entries = slices.DeleteFunc(slices.Clone(cfg.Silencing.Entries), func(e OpsAlertSilenceEntry) bool { return e.RuleID != nil })
	c := x.Current
	severity, status := "P1", "firing"
	if !c.CriticalAt.IsZero() {
		severity = "P0"
	}
	if kind == "recovery" {
		status = "resolved"
	}
	label := map[string]string{"warning": "异常预警", "critical": "服务异常", "reminder": "仍待恢复", "recovery": "恢复确认"}[kind]
	cause := map[string]string{"upstream_balance": "上游余额或额度不足", "upstream_auth": "上游凭据异常", "account_pool_unavailable": "账号池不可用", "timeout": "上游超时", "rate_or_capacity": "上游限流或容量不足", "upstream_5xx": "上游服务异常", "transport_or_stream": "连接或流中断", "internal": "平台错误"}[c.Cause]
	if cause == "" {
		cause = "服务请求失败"
	}
	name := fmt.Sprintf("渠道%s · %s", label, strings.Join(strings.Fields(x.GroupName), " "))
	description := fmt.Sprintf("分组 #%d（%s），事件 #%d。%s。首次发现 %s，最近失败 %s。请查看后台渠道监控。", c.GroupID, c.Platform, c.ID, cause, c.OpenedAt.UTC().Format(time.RFC3339), c.FailedAt.UTC().Format(time.RFC3339))
	rule := &OpsAlertRule{Name: name, Severity: severity, NotifyEmail: true, MetricType: "channel_incident", Description: description}
	event := &OpsAlertEvent{Title: name, Description: description, Severity: severity, Status: status, FiredAt: c.OpenedAt, Dimensions: map[string]any{"platform": c.Platform, "group_id": c.GroupID}}
	return s.deliverAlertEmail(ctx, &runtime, rule, event, "channel_incident", fmt.Sprintf("%d", id))
}
