package repository

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type incidentHistoryRow struct {
	counts    []service.IncidentCounts
	episodes  []*service.ChannelIncident
	diag      service.IncidentDiagnostics
	lastProbe *service.IncidentProbe
}
type incidentHistory map[service.IncidentKey]*incidentHistoryRow

func (h incidentHistory) get(k service.IncidentKey, n int) *incidentHistoryRow {
	if h[k] == nil {
		h[k] = &incidentHistoryRow{counts: make([]service.IncidentCounts, n)}
	}
	return h[k]
}
func (r *incidentHistoryRow) latest() *service.ChannelIncident {
	if len(r.episodes) == 0 {
		return nil
	}
	return r.episodes[len(r.episodes)-1]
}

func loadIncidentCoverage(ctx context.Context, tx *sql.Tx, f service.ChannelMonitorV2Filter, report *service.IncidentReport, now time.Time) ([]bool, error) {
	var through, evaluated sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT max(bucket_start)+interval '1 minute',
 (SELECT evaluated_through FROM channel_monitor_v2_incident_progress WHERE id=1)
 FROM channel_monitor_v2_service_coverage WHERE bucket_start < $1`, now).Scan(&through, &evaluated)
	if err != nil {
		return nil, err
	}
	n := int(f.End.Sub(f.Start) / f.Bucket)
	covered := make([]bool, n)
	if !through.Valid {
		report.Delayed = true
		return covered, nil
	}
	end := through.Time.UTC()
	report.Through = &end
	grace := time.Duration(report.Interval*2+60) * time.Second
	report.Delayed = now.Sub(end) > grace || !evaluated.Valid || now.Sub(evaluated.Time) > grace
	rows, err := tx.QueryContext(ctx, `SELECT date_bin($3::interval,bucket_start,$1::timestamptz),count(*)
  FROM channel_monitor_v2_service_coverage WHERE bucket_start >= $1 AND bucket_start < $2 GROUP BY 1`, f.Start, f.End, fmt.Sprintf("%d seconds", int(f.Bucket/time.Second)))
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		var at time.Time
		var count int
		if err := rows.Scan(&at, &count); err != nil {
			return nil, err
		}
		idx := int(at.Sub(f.Start) / f.Bucket)
		to := at.Add(f.Bucket)
		if to.After(end) {
			to = end
		}
		if idx >= 0 && idx < n && to.After(at) {
			covered[idx] = count == int(to.Sub(at)/time.Minute)
		}
	}
	return covered, rows.Err()
}

func loadIncidentHistory(ctx context.Context, tx *sql.Tx, f service.ChannelMonitorV2Filter, ids []int64, platforms []string) (incidentHistory, error) {
	h := incidentHistory{}
	n := int(f.End.Sub(f.Start) / f.Bucket)
	rows, err := tx.QueryContext(ctx, `SELECT group_id,platform,model,date_bin($3::interval,bucket_start,$1::timestamptz),
  sum(ok),sum(failed),sum(excluded),sum(uncertain),max((evidence->>'ok_at')::timestamptz)
  FROM channel_monitor_v2_service_minutes WHERE bucket_start>=$1 AND bucket_start<$2
  AND group_id=ANY($4) AND platform=ANY($5) GROUP BY 1,2,3,4`, f.Start, f.End, fmt.Sprintf("%d seconds", int(f.Bucket/time.Second)), pq.Array(ids), pq.Array(platforms))
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		var k service.IncidentKey
		var at time.Time
		var c service.IncidentCounts
		var last sql.NullTime
		if err = rows.Scan(&k.GroupID, &k.Platform, &k.Model, &at, &c.OK, &c.Failed, &c.Excluded, &c.Uncertain, &last); err != nil {
			return nil, err
		}
		r := h.get(k, n)
		idx := int(at.Sub(f.Start) / f.Bucket)
		if idx < 0 || idx >= n {
			continue
		}
		r.counts[idx] = c
		r.diag.Add(c)
		if last.Valid && (r.diag.LastSuccess == nil || last.Time.After(*r.diag.LastSuccess)) {
			r.diag.LastSuccess = incidentTime(last.Time)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT `+incidentColumns+` FROM channel_monitor_v2_incidents
 WHERE group_id=ANY($1) AND platform=ANY($2) AND opened_at<$3 AND (resolved_at IS NULL OR resolved_at>=$4)
 ORDER BY opened_at,id`, pq.Array(ids), pq.Array(platforms), f.End, f.Start)
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		c, err := readIncident(rows)
		if err != nil {
			return nil, err
		}
		r := h.get(c.IncidentKey, n)
		r.episodes = append(r.episodes, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	byID := map[int64]*incidentHistoryRow{}
	active := []int64{}
	for _, r := range h {
		c := r.latest()
		if c == nil {
			continue
		}
		r.diag.IncidentID = c.ID
		r.diag.StartedAt = incidentTime(c.OpenedAt)
		r.diag.FailedAt = incidentTime(c.FailedAt)
		r.diag.ResolvedAt = incidentTime(c.ResolvedAt)
		r.diag.Cause = c.Cause
		if r.diag.LastSuccess == nil || c.LastSuccess.After(*r.diag.LastSuccess) {
			r.diag.LastSuccess = incidentTime(c.LastSuccess)
		}
		byID[c.ID] = r
		active = append(active, c.ID)
	}
	if len(active) == 0 {
		return h, nil
	}
	rows, err = tx.QueryContext(ctx, `SELECT DISTINCT ON (incident_id,action='probe') incident_id,action,started_at,result,
 count(*) OVER (PARTITION BY incident_id,action) FROM channel_monitor_v2_actions WHERE incident_id=ANY($1)
 ORDER BY incident_id,action='probe',started_at DESC,id DESC`, pq.Array(active))
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		var id int64
		var action string
		var p service.IncidentProbe
		var count int
		if err = rows.Scan(&id, &action, &p.At, &p.Result, &count); err != nil {
			return nil, err
		}
		r := byID[id]
		if action == "probe" {
			r.lastProbe = &p
			r.diag.LastProbe = &p.At
			r.diag.ProbeResult = p.Result
			r.diag.ProbeCount = count
		} else {
			r.diag.LastMail = action + "/" + p.Result
		}
	}
	return h, rows.Err()
}

// History is computed independently of the current badge. A later successful
// probe changes the badge but can never erase a prior failed time interval.
func (r *incidentHistoryRow) slots(f service.ChannelMonitorV2Filter, covered []bool, th service.ChannelMonitorV2HealthThresholds) []string {
	out := make([]string, len(covered))
	pending := false
	for i, ok := range covered {
		if !ok {
			out[i] = service.IncidentStale
			continue
		}
		from := f.Start.Add(time.Duration(i) * f.Bucket)
		to := from.Add(f.Bucket)
		c := r.counts[i]
		state := service.IncidentSlot(c, th)
		if c.OK > 0 && c.Failed > 0 && state == service.IncidentDown {
			state = service.IncidentDegraded
		}
		if pending && c.OK+c.Failed == 0 {
			state = service.IncidentPending
		}
		if c.Failed > 0 && c.OK == 0 {
			pending = true
		}
		if c.OK >= 3 && c.Failed == 0 {
			pending = false
		}
		for _, episode := range r.episodes {
			if !episode.OpenedAt.Before(to) || !episode.ResolvedAt.IsZero() && episode.ResolvedAt.Before(from) {
				continue
			}
			if !episode.ResolvedAt.IsZero() && episode.ResolvedAt.Before(to) {
				pending = false
				if c.Failed == 0 {
					state = service.IncidentRecovered
				}
			} else if c.Failed == 0 {
				if c.OK > 0 {
					state = service.IncidentRecovering
				} else {
					state = service.IncidentPending
				}
			} else if !episode.CriticalAt.IsZero() && episode.CriticalAt.Before(to) && c.OK == 0 {
				state = service.IncidentDown
				if episode.Model == "" && !episode.Wide {
					state = service.IncidentPartial
				}
			} else {
				state = service.IncidentDegraded
			}
		}
		out[i] = state
	}
	return out
}

func (h incidentHistory) status(k service.IncidentKey, now time.Time) string {
	r := h[k]
	if r == nil {
		return service.IncidentClear
	}
	c := r.latest()
	var last time.Time
	if c != nil {
		last = c.LastSuccess
	}
	status := service.IncidentState(now, c, last, r.lastProbe)
	if k.Model == "" {
		for child, other := range h {
			if child.Model == "" || child.Parent() != k {
				continue
			}
			open := other.latest()
			if open != nil && open.ResolvedAt.IsZero() {
				if status == service.IncidentClear || status == service.IncidentRecovered || (status == service.IncidentDegraded && !open.CriticalAt.IsZero()) {
					return service.IncidentPartial
				}
				if status == service.IncidentRecovering && !open.LastSuccess.After(open.FailedAt) {
					return service.IncidentPartial
				}
			}
		}
	}
	return status
}

func (r *channelMonitorV2Repository) IncidentStatus(ctx context.Context, f service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config, admin bool) (*service.IncidentReport, error) {
	if f.Bucket < time.Minute || !f.Start.Before(f.End) || f.End.Sub(f.Start)/f.Bucket > 100 {
		return nil, service.ErrChannelMonitorV2InvalidRange
	}
	ids, infos, err := r.incidentGroups(ctx, f, cfg)
	if err != nil {
		return nil, err
	}
	platforms := channelMonitorV2EnabledPlatforms(cfg)
	if len(f.Platforms) > 0 {
		platforms = intersectStrings(platforms, f.Platforms)
	}
	report := &service.IncidentReport{Start: f.Start, Interval: cfg.RefreshIntervalSeconds, BucketSeconds: int(f.Bucket / time.Second), Rows: []service.IncidentRow{}}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	covered, err := loadIncidentCoverage(ctx, tx, f, report, now)
	if err != nil {
		return nil, err
	}
	h, err := loadIncidentHistory(ctx, tx, f, ids, platforms)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	for _, platform := range platforms {
		for _, gid := range ids {
			info := infos[gid]
			parent := service.IncidentKey{Platform: platform, GroupID: gid}
			if info.platform != platform && (info.platform != "composite" || h[parent] == nil) {
				continue
			}
			models := configuredChannelMonitorV2Models(cfg, platform, service.ChannelMonitorV2Filter{})
			if len(models) == 0 || admin {
				extra := []string{}
				for k, row := range h {
					if k.Parent() != parent || k.Model == "" || slices.Contains(models, k.Model) {
						continue
					}
					if !admin && (k.Model == "unknown" || k.Model == service.ChannelMonitorV2OtherModel || row.diag.Failed+row.diag.OK == 0) {
						continue
					}
					extra = append(extra, k.Model)
				}
				sort.Strings(extra)
				models = append(models, extra...)
			}
			if len(f.Models) > 0 {
				models = intersectStrings(models, f.Models)
			}
			var group service.IncidentRow
			for _, model := range append([]string{""}, models...) {
				k := parent
				k.Model = model
				detail := h.get(k, len(covered))
				state := h.status(k, now)
				item := service.IncidentRow{IncidentKey: k, GroupName: info.name, Status: state, Slots: detail.slots(f, covered, cfg.HealthThresholds)}
				if admin {
					item.Diagnostics = &detail.diag
					if binding, ok := cfg.ProbeFor(detail.latest()); ok {
						item.Diagnostics.ProbeKeyID = binding.KeyID
					}
				}
				if report.Delayed && (item.Status == service.IncidentClear || item.Status == service.IncidentRecovered) {
					item.Status = service.IncidentStale
				}
				if model == "" {
					group = item
				} else {
					g := h[parent].latest()
					if g != nil && g.Wide && g.ResolvedAt.IsZero() && (detail.diag.LastSuccess == nil || detail.diag.LastSuccess.Before(g.FailedAt) || now.Sub(*detail.diag.LastSuccess) >= 15*time.Minute) {
						if item.Status == service.IncidentClear || item.Status == service.IncidentRecovered || item.Status == service.IncidentStale {
							item.Status = group.Status
							item.Inherited = true
						}
					}
					for i, status := range group.Slots {
						if (status == service.IncidentDown || status == service.IncidentPending || status == service.IncidentRecovering) && item.Slots[i] == service.IncidentClear && detail.counts[i].OK == 0 {
							from := f.Start.Add(time.Duration(i) * f.Bucket)
							for _, ep := range h[parent].episodes {
								if ep.Wide && ep.CriticalAt.Before(from.Add(f.Bucket)) && (ep.ResolvedAt.IsZero() || ep.ResolvedAt.After(from)) {
									item.Slots[i] = status
									break
								}
							}
						}
					}
				}
				report.Rows = append(report.Rows, item)
			}
		}
	}
	return report, nil
}
