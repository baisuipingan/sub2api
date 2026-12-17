package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

var _ service.IncidentRepository = (*channelMonitorV2Repository)(nil)

const incidentColumns = `id,group_id,platform,model,opened_at,failed_at,critical_at,last_success_at,resolved_at,cause,protocol,affected_model,wide`

func readIncident(rows *sql.Rows) (*service.ChannelIncident, error) {
	c := new(service.ChannelIncident)
	var critical, success, resolved sql.NullTime
	if err := rows.Scan(&c.ID, &c.GroupID, &c.Platform, &c.Model, &c.OpenedAt, &c.FailedAt, &critical, &success, &resolved, &c.Cause, &c.Protocol, &c.AffectedModel, &c.Wide); err != nil {
		return nil, err
	}
	c.CriticalAt = critical.Time
	c.LastSuccess = success.Time
	c.ResolvedAt = resolved.Time
	return c, nil
}

func incidentTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func saveIncident(ctx context.Context, tx *sql.Tx, c *service.ChannelIncident) error {
	args := []any{c.GroupID, c.Platform, c.Model, c.OpenedAt, c.FailedAt, incidentTime(c.CriticalAt), incidentTime(c.LastSuccess), incidentTime(c.ResolvedAt), c.Cause, c.Protocol, c.AffectedModel, c.Wide}
	if c.ID == 0 {
		return tx.QueryRowContext(ctx, `INSERT INTO channel_monitor_v2_incidents
    (group_id,platform,model,opened_at,failed_at,critical_at,last_success_at,resolved_at,cause,protocol,affected_model,wide)
    VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`, args...).Scan(&c.ID)
	}
	_, err := tx.ExecContext(ctx, `UPDATE channel_monitor_v2_incidents SET
  opened_at=$4,failed_at=$5,critical_at=$6,last_success_at=$7,resolved_at=$8,cause=$9,protocol=$10,affected_model=$11,wide=$12
  WHERE group_id=$1 AND platform=$2 AND model=$3 AND id=$13 AND resolved_at IS NULL`, append(args, c.ID)...)
	return err
}

type incidentSet map[service.IncidentKey]*service.IncidentSnapshot

func (set incidentSet) get(k service.IncidentKey) *service.IncidentSnapshot {
	if set[k] == nil {
		set[k] = &service.IncidentSnapshot{IncidentKey: k}
	}
	return set[k]
}

// Only recently resolved episodes are needed for overlapping aggregation and
// recovery notifications. Unresolved episodes survive arbitrary idle periods.
func loadRecentIncidents(ctx context.Context, tx *sql.Tx, at time.Time, ids []int64) (incidentSet, error) {
	set := incidentSet{}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT ON (group_id,platform,model) `+incidentColumns+` FROM channel_monitor_v2_incidents
 WHERE group_id=ANY($1) AND (resolved_at IS NULL OR resolved_at >= $2)
 ORDER BY group_id,platform,model,id DESC`, pq.Array(ids), at.Add(-30*time.Minute))
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		c, err := readIncident(rows)
		if err != nil {
			return nil, err
		}
		set.get(c.IncidentKey).Current = c
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT bucket_start,platform,group_id,model,ok,failed,excluded,uncertain,evidence
 FROM channel_monitor_v2_service_minutes WHERE group_id=ANY($1) AND bucket_start >= $2 AND bucket_start < $3
 ORDER BY bucket_start`, pq.Array(ids), at.Add(-15*time.Minute), at)
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		var m service.IncidentMinute
		var evidence []byte
		if err = rows.Scan(&m.At, &m.Platform, &m.GroupID, &m.Model, &m.OK, &m.Failed, &m.Excluded, &m.Uncertain, &evidence); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(evidence, &m.IncidentEvidence); err != nil {
			return nil, err
		}
		x := set.get(m.IncidentKey)
		x.Recent = append(x.Recent, m)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	byID := map[int64]*service.IncidentSnapshot{}
	keys := []int64{}
	for _, x := range set {
		if x.Current != nil {
			byID[x.Current.ID] = x
			keys = append(keys, x.Current.ID)
		}
	}
	if len(keys) == 0 {
		return set, nil
	}
	rows, err = tx.QueryContext(ctx, `SELECT incident_id,action,started_at,result FROM channel_monitor_v2_actions
 WHERE incident_id=ANY($1) AND (action<>'probe' OR started_at>=$2) ORDER BY started_at`, pq.Array(keys), at.Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	for rows.Next() {
		var id int64
		var action string
		var p service.IncidentProbe
		if err = rows.Scan(&id, &action, &p.At, &p.Result); err != nil {
			return nil, err
		}
		x := byID[id]
		if action == "probe" {
			x.Probes = append(x.Probes, p)
			parent := set.get(x.Parent())
			if parent.Current != nil && !p.At.Before(parent.Current.OpenedAt) {
				parent.Probes = append(parent.Probes, p)
			}
		} else {
			x.LastMail = action + "/" + p.Result
			x.LastNotice = p.At
			if p.Result == "sent" {
				x.Notified = true
			}
		}
	}
	return set, rows.Err()
}

func (r *channelMonitorV2Repository) incidentGroups(ctx context.Context, f service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config) ([]int64, map[int64]channelMonitorV2GroupInfo, error) {
	ids, empty := channelMonitorV2ScopedGroupIDs(f, cfg)
	if empty {
		return nil, nil, nil
	}
	var err error
	if len(ids) == 0 {
		ids, err = r.listActiveGroupIDs(ctx)
		if err != nil {
			return nil, nil, err
		}
	}
	info, err := r.loadChannelMonitorV2GroupInfo(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	ids = slices.DeleteFunc(ids, func(id int64) bool { _, ok := info[id]; return !ok })
	return ids, info, nil
}

func singleAccountGroups(ctx context.Context, tx *sql.Tx, ids []int64) (map[int64]bool, error) {
	// Count even temporarily unschedulable accounts: a disabled alternate is
	// insufficient evidence for declaring an entire pool permanently depleted.
	rows, err := tx.QueryContext(ctx, `SELECT ag.group_id FROM account_groups ag JOIN accounts a ON a.id=ag.account_id
 WHERE ag.group_id=ANY($1) AND a.deleted_at IS NULL GROUP BY ag.group_id HAVING count(*)=1`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Runs inside the existing V2 leader's tick. Persist first, never hold a DB
// transaction or the aggregation lock while contacting a model or mail server.
func (r *channelMonitorV2Repository) RefreshIncidents(ctx context.Context, at time.Time, cfg service.ChannelMonitorV2Config) ([]service.IncidentSnapshot, error) {
	ids, info, err := r.incidentGroups(ctx, service.ChannelMonitorV2Filter{}, cfg)
	if err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Never stitch a recovery streak across an unobserved minute.
	var latestGap sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT max(t) FROM generate_series($1::timestamptz,$2::timestamptz-interval '1 minute',interval '1 minute') t
 WHERE NOT EXISTS(SELECT 1 FROM channel_monitor_v2_service_coverage WHERE bucket_start=t)`, at.Add(-15*time.Minute), at).Scan(&latestGap)
	if err != nil {
		return nil, err
	}
	if latestGap.Valid && !latestGap.Time.Before(at.Add(-5*time.Minute)) {
		return nil, nil
	}
	// A worker crash cannot be treated as a success, nor as an invitation
	// to issue the same paid verification again.
	if _, err = tx.ExecContext(ctx, `UPDATE channel_monitor_v2_actions SET result='interrupted',finished_at=NOW()
 WHERE finished_at IS NULL AND started_at<NOW()-interval '3 minutes'`); err != nil {
		return nil, err
	}
	set, err := loadRecentIncidents(ctx, tx, at, ids)
	if err != nil {
		return nil, err
	}
	single, err := singleAccountGroups(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	platforms := channelMonitorV2EnabledPlatforms(cfg)
	out := []service.IncidentSnapshot{}
	// Evaluate model episodes before their group. Unrelated successes must not
	// close a group while any path involved in that incident is still broken.
	blocked := map[service.IncidentKey]bool{}
	for _, groups := range []bool{false, true} {
		for k, x := range set {
			if (k.Model == "") != groups || !slices.Contains(platforms, k.Platform) {
				continue
			}
			x.GroupName = info[k.GroupID].name
			x.SingleAccount = single[k.GroupID]
			prior := x.Current
			if latestGap.Valid {
				x.Recent = slices.DeleteFunc(x.Recent, func(m service.IncidentMinute) bool { return !m.At.After(latestGap.Time) })
				x.Probes = slices.DeleteFunc(x.Probes, func(p service.IncidentProbe) bool { return p.At.Before(latestGap.Time.Add(time.Minute)) })
			}
			c := service.AssessRecentIncident(*x, at, cfg.HealthThresholds)
			if c == nil {
				if prior != nil && !prior.ResolvedAt.IsZero() {
					out = append(out, *x)
				}
				continue
			}
			if blocked[k] {
				c.ResolvedAt = time.Time{}
			}
			if !groups && c.ResolvedAt.IsZero() {
				blocked[k.Parent()] = true
			}
			if prior == nil || *prior != *c {
				if err = saveIncident(ctx, tx, c); err != nil {
					return nil, err
				}
			}
			if prior != nil && c.ID != prior.ID {
				x.LastMail = ""
				x.LastNotice = time.Time{}
				x.Notified = false
				x.Probes = nil
			}
			x.Current = c
			out = append(out, *x)
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO channel_monitor_v2_incident_progress(id,evaluated_through) VALUES (1,$1)
   ON CONFLICT(id) DO UPDATE SET evaluated_through=GREATEST(channel_monitor_v2_incident_progress.evaluated_through,excluded.evaluated_through)`, at); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// ClaimAction is the idempotency and cost boundary across process restarts
// and rolling upgrades. No retry of an ambiguous send after a worker dies.
func (r *channelMonitorV2Repository) ClaimAction(ctx context.Context, c service.ChannelIncident, action string, slot, keyID int64, limit int) (int64, string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = tx.Rollback() }()
	var correlation, probeKey any
	var rid string
	if action == "probe" {
		if limit < 1 || limit > 48 || keyID <= 0 || c.Model == "" {
			return 0, "", nil
		}
		if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('monitor-probe:'||$1::text,0))`, c.GroupID); err != nil {
			return 0, "", err
		}
		var allowed bool
		err = tx.QueryRowContext(ctx, `SELECT count(*) < $2 AND count(*) FILTER(WHERE a.started_at>NOW()-interval '1 minute')=0
    FROM channel_monitor_v2_actions a JOIN channel_monitor_v2_incidents i ON i.id=a.incident_id
    WHERE i.group_id=$1 AND a.action='probe' AND a.started_at>NOW()-interval '24 hours'`, c.GroupID, limit).Scan(&allowed)
		if err != nil || !allowed {
			return 0, "", err
		}
		rid = uuid.NewString()
		correlation = rid
		probeKey = keyID
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO channel_monitor_v2_actions(incident_id,action,slot,probe_key_id,correlation_id)
 SELECT id,$2,$3,$4,$5 FROM channel_monitor_v2_incidents
 WHERE id=$1 AND failed_at=$6 AND (resolved_at IS NOT NULL)=($2='recovery')
 ON CONFLICT DO NOTHING RETURNING id`, c.ID, action, slot, probeKey, correlation, c.FailedAt).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("reserve channel monitor action: %w", err)
	}
	return id, rid, tx.Commit()
}

func (r *channelMonitorV2Repository) FinishAction(ctx context.Context, id int64, result string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE channel_monitor_v2_actions SET result=$2,finished_at=NOW() WHERE id=$1 AND finished_at IS NULL`, id, result)
	return err
}

func (r *channelMonitorV2Repository) OpenIncident(ctx context.Context, id int64) (*service.ChannelIncident, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+incidentColumns+` FROM channel_monitor_v2_incidents WHERE id=$1 AND resolved_at IS NULL AND model<>''`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	return readIncident(rows)
}
