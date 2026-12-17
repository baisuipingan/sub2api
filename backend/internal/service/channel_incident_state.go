package service

import (
	"time"
)

// AssessRecentIncident also observes late terminal writes in the aggregator's
// trailing overlap. Older historical backfill can never dispatch live alerts.
func AssessRecentIncident(x IncidentSnapshot, at time.Time, th ChannelMonitorV2HealthThresholds) *ChannelIncident {
	var latest time.Time
	for _, m := range x.Recent {
		if m.LastBad.After(latest) && m.LastBad.Before(at) {
			latest = m.LastBad
		}
	}
	if !latest.IsZero() && !latest.Before(at.Add(-channelMonitorV2RecentOverlap)) && latest.Before(at.Add(-5*time.Minute)) &&
		(x.Current == nil || latest.After(x.Current.FailedAt) && latest.After(x.Current.ResolvedAt)) {
		sample := latest.Truncate(time.Minute).Add(time.Minute)
		if late := AssessIncident(x, sample, th); late != nil {
			x.Current = late
		}
	}
	return AssessIncident(x, at, th)
}

// AssessIncident receives ordered, already deduplicated minute summaries. The
// same rule applies to arbitrarily small groups. A customer count is never a gate.
func AssessIncident(x IncidentSnapshot, at time.Time, th ChannelMonitorV2HealthThresholds) *ChannelIncident {
	th = NormalizeChannelMonitorV2HealthThresholds(th)
	var inc ChannelIncident
	inc.IncidentKey = x.IncidentKey
	if x.Current != nil {
		inc = *x.Current
	}
	var total IncidentCounts
	var last, first, quota, pool, streakStart time.Time
	var reason, model, protocol string
	var streak int
	var account int64
	var manyAccounts, manyModels bool
	for _, m := range x.Recent {
		if !inc.ResolvedAt.IsZero() && m.At.Before(inc.ResolvedAt) {
			continue
		}
		if !m.At.Before(at) || m.At.Before(at.Add(-5*time.Minute)) {
			continue
		}
		total.Add(m.IncidentCounts)
		if !m.QuotaAt.IsZero() {
			quota = m.QuotaAt
		}
		if !m.PoolAt.IsZero() {
			pool = m.PoolAt
		}
		if m.Failed > 0 {
			if first.IsZero() {
				first = m.FirstBad
			}
			last = m.LastBad
		}
		if m.OK > 0 || m.Uncertain > 0 || m.BadTail < int(m.Failed) || m.Failed > 0 && m.Reason != reason {
			streak = 0
			manyAccounts = false
			manyModels = false
			account = 0
			streakStart = time.Time{}
		}
		if m.Failed == 0 {
			continue
		}
		if streak > 0 && m.LastModel != model {
			manyModels = true
		}
		manyModels = manyModels || m.SeveralModels
		manyAccounts = manyAccounts || m.SeveralAccounts || account > 0 && m.Account > 0 && account != m.Account
		if m.Account > 0 {
			account = m.Account
		}
		if m.BadTail > 0 && streakStart.IsZero() {
			streakStart = m.FirstTail
		}
		streak += m.BadTail
		reason = m.Reason
		model = m.LastModel
		protocol = m.Endpoint
	}
	// Do not revive a closed episode by replaying the overlapping aggregate.
	if !inc.ResolvedAt.IsZero() {
		if !last.After(inc.ResolvedAt) {
			return nil
		}
		inc = ChannelIncident{IncidentKey: x.IncidentKey}
		if first.Before(x.Current.ResolvedAt) {
			first = last
		}
	}
	n := total.OK + total.Failed
	rate := 0.0
	if n > 0 {
		rate = float64(total.Failed) / float64(n)
	}
	exhausted := !pool.IsZero() || (!quota.IsZero() && x.SingleAccount)
	hard := !quota.IsZero() || !pool.IsZero() || reason == "upstream_auth"
	consecutive := streak >= 5 && !streakStart.IsZero() && last.Truncate(time.Minute).After(streakStart.Truncate(time.Minute)) && (manyAccounts || exhausted)
	critical := consecutive || exhausted && streak > 0 || n >= 20 && total.Failed >= 5 && rate >= th.CriticalErrorRate
	warn := total.Failed > 0 && (hard || n < 20 || rate >= th.WarningErrorRate)
	if !last.IsZero() && (warn || critical || inc.ID > 0) {
		if inc.OpenedAt.IsZero() {
			inc.OpenedAt = first
		}
		if !last.Before(inc.FailedAt) {
			inc.FailedAt = last
			inc.AffectedModel = model
			inc.Protocol = protocol
			inc.Cause = reason
			if !quota.IsZero() {
				inc.Cause = "upstream_balance"
			} else if !pool.IsZero() {
				inc.Cause = "account_pool_unavailable"
			}
		}
		if critical && inc.CriticalAt.IsZero() {
			inc.CriticalAt = last
		}
		if x.Model == "" && critical && (manyModels || exhausted) {
			inc.Wide = true
		}
	}
	if inc.OpenedAt.IsZero() {
		return nil
	}
	for _, m := range x.Recent {
		if m.LastOK.After(inc.FailedAt) && m.LastOK.After(inc.LastSuccess) && m.LastOK.Before(at) {
			inc.LastSuccess = m.LastOK
		}
	}
	for _, p := range x.Probes {
		if p.Result == "pass" && p.At.After(inc.FailedAt) && p.At.After(inc.LastSuccess) && p.At.Before(at) {
			inc.LastSuccess = p.At
		}
	}
	if CanResolveIncident(x, inc, at) {
		inc.ResolvedAt = at
	}
	return &inc
}

func CanResolveIncident(x IncidentSnapshot, incident ChannelIncident, at time.Time) bool {
	cutoff, ready := incidentRecoveryEvidence(x, incident, at)
	return ready && at.Sub(cutoff) >= 5*time.Minute
}

func incidentRecoveryEvidence(x IncidentSnapshot, incident ChannelIncident, at time.Time) (time.Time, bool) {
	cutoff := incident.FailedAt
	if cutoff.IsZero() {
		return cutoff, false
	}
	for _, m := range x.Recent {
		if !m.At.Before(at) {
			continue
		}
		if m.LastBad.After(cutoff) {
			cutoff = m.LastBad
		}
		if m.LastUnknown.After(cutoff) {
			cutoff = m.LastUnknown
		}
	}
	for _, p := range x.Probes {
		if p.Result != "pass" && p.At.After(cutoff) && !p.At.After(at) {
			cutoff = p.At
		}
	}
	var first, last time.Time
	successes := 0
	count := func(t time.Time, n int) {
		if n < 1 || !t.After(cutoff) || t.Before(at.Add(-15*time.Minute)) || t.After(at) {
			return
		}
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if t.After(last) {
			last = t
		}
		successes += n
	}
	for _, m := range x.Recent {
		if !m.At.Before(cutoff.Truncate(time.Minute)) && m.At.Before(at) {
			count(m.LastOK, m.GoodTail)
		}
	}
	for _, p := range x.Probes {
		if p.Result == "pass" {
			count(p.At, 1)
		}
	}
	return cutoff, successes >= 3 && last.Truncate(time.Minute).After(first.Truncate(time.Minute))
}

func IncidentState(now time.Time, c *ChannelIncident, lastOK time.Time, lastCheck *IncidentProbe) string {
	if c == nil {
		return IncidentClear
	}
	if !c.ResolvedAt.IsZero() {
		if now.Sub(c.ResolvedAt) < 30*time.Minute {
			return IncidentRecovered
		}
		return IncidentClear
	}
	if lastCheck != nil && lastCheck.At.After(lastOK) && lastCheck.Result == "pass" {
		lastOK = lastCheck.At
	}
	lastBad := c.FailedAt
	// A rejected verification key or a malformed check can block recovery,
	// but it must not turn a silent channel red again on its own.
	if lastCheck != nil && lastCheck.At.After(lastBad) && lastCheck.At.After(lastOK) && lastCheck.Result != "pass" && lastCheck.Result != "pending" {
		lastOK = time.Time{}
	}
	if lastOK.After(lastBad) {
		if now.Sub(lastOK) >= 15*time.Minute {
			return IncidentPending
		}
		return IncidentRecovering
	}
	if now.Sub(lastBad) >= 15*time.Minute {
		return IncidentPending
	}
	if !c.CriticalAt.IsZero() {
		if c.Model == "" && !c.Wide {
			return IncidentPartial
		}
		return IncidentDown
	}
	return IncidentDegraded
}

// Idle buckets represent the absence of a known incident. They carry no success
// samples. Missing coverage, even for an idle group, never renders as green.
func IncidentSlot(c IncidentCounts, th ChannelMonitorV2HealthThresholds) string {
	n := c.OK + c.Failed
	if c.Failed == 0 {
		// An indeterminate refusal does not by itself establish an incident.
		// Details remain visible to operators under "uncertain".
		return IncidentClear
	}
	if n < 20 {
		return IncidentDegraded
	}
	ratio := float64(c.Failed) / float64(n)
	if c.Failed >= 5 && ratio >= th.CriticalErrorRate {
		return IncidentDown
	}
	if ratio >= th.WarningErrorRate {
		return IncidentDegraded
	}
	return IncidentClear
}
