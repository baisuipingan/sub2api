package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Normal requests and synthetic verification use the same gateway, but never
// contribute to one another's success rates. Match the server-created action,
// not a client supplied User-Agent alone.
const excludeMonitorUsage = ` AND NOT EXISTS (
 SELECT 1 FROM channel_monitor_v2_actions proof
 WHERE proof.probe_key_id=ul.api_key_id AND proof.correlation_id IS NOT NULL
 AND ('client:'||proof.correlation_id=ul.request_id OR 'MiloRouter-Monitor/'||proof.correlation_id=ul.user_agent)
 AND proof.started_at BETWEEN ul.created_at-interval '2 hours' AND ul.created_at+interval '1 minute') `
const excludeMonitorError = ` AND NOT EXISTS (
 SELECT 1 FROM channel_monitor_v2_actions proof
 WHERE proof.probe_key_id=current_error.api_key_id AND proof.correlation_id IS NOT NULL
 AND (proof.correlation_id=current_error.client_request_id OR 'MiloRouter-Monitor/'||proof.correlation_id=current_error.user_agent)
 AND proof.started_at BETWEEN current_error.created_at-interval '2 hours' AND current_error.created_at+interval '1 minute') `

// Keep the terminal result for a key/request pair. Client correlation IDs take
// precedence over provider-specific IDs, just as in resolveUsageBillingRequestID.
// The overlap reconciles late usage writes. No request/response body is selected.
const incidentSource = `
WITH calls AS (
 SELECT ul.created_at AS at, ul.group_id AS gid, ` + channelMonitorV2PlatformSQL + ` AS platform,
        ` + channelMonitorV2ModelSQL + ` AS model, COALESCE(ul.account_id,0) account,
        COALESCE(ul.inbound_endpoint,'') endpoint,ul.api_key_id k,
        COALESCE(NULLIF(ul.request_id,''),'usage:'||ul.id::text) rid,
        CASE WHEN COALESCE(ul.output_tokens,0)>0 OR COALESCE(ul.image_count,0)>0 OR COALESCE(ul.video_count,0)>0 OR COALESCE(ul.image_output_tokens,0)>0 THEN 2 ELSE 1 END AS usage_kind,
        0 AS code,0 AS upstream_code,'' AS owner,'' AS source,'' AS kind,'' AS msg
 FROM usage_logs ul JOIN groups g ON g.id=ul.group_id LEFT JOIN accounts a ON a.id=ul.account_id
 WHERE ul.created_at >= $1 AND ul.created_at < $2 AND COALESCE(ul.request_type,0) NOT IN (4,6) ` + excludeMonitorUsage + `
 UNION ALL
 SELECT current_error.created_at, current_error.group_id,
        lower(CASE WHEN g.platform='composite' THEN COALESCE(a.platform,NULLIF(current_error.platform,'composite'),'unknown')
                 ELSE COALESCE(NULLIF(g.platform,''),current_error.platform,'unknown') END),
        COALESCE(NULLIF(TRIM(current_error.requested_model),''),NULLIF(TRIM(current_error.model),''),'unknown'),
        COALESCE(current_error.account_id,0), COALESCE(NULLIF(current_error.inbound_endpoint,''),current_error.request_path,''),
        current_error.api_key_id, COALESCE('client:'||NULLIF(current_error.client_request_id,''),NULLIF(current_error.request_id,''),'error:'||current_error.id::text),
        0, COALESCE(current_error.status_code,0),COALESCE(current_error.upstream_status_code,0),
        COALESCE(current_error.error_owner,''),COALESCE(current_error.error_source,''),current_error.error_type,
        LEFT(CONCAT_WS(' ',LEFT(current_error.upstream_error_message,512),LEFT(current_error.error_message,512),
             LEFT(current_error.upstream_error_detail,512),current_error.provider_error_code,LEFT(current_error.error_body,512)),2200)
 FROM ops_error_logs current_error JOIN groups g ON g.id=current_error.group_id LEFT JOIN accounts a ON a.id=current_error.account_id
 WHERE current_error.created_at >= $1 AND current_error.created_at < $2 AND NOT current_error.is_count_tokens
 AND (current_error.status_code>=400 OR current_error.error_type='cyber_policy'
      OR (current_error.status_code=200 AND current_error.error_type IN ('stream_read_error','stream_error'))) ` + excludeMonitorError + `
), final AS (
 SELECT DISTINCT ON (gid,k,rid) * FROM calls
 ORDER BY gid,k,rid,at DESC,usage_kind DESC
)
SELECT at,gid,COALESCE(platform,'unknown'),model,account,endpoint,usage_kind,code,upstream_code,owner,source,kind,msg
FROM final ORDER BY at,usage_kind,account`

func signalProtocol(path string) string {
	switch strings.TrimSpace(path) {
	case "/v1/messages", "/messages":
		return "messages"
	case "/v1/responses", "/responses":
		return "responses"
	case "/v1/chat/completions", "/chat/completions":
		return "chat"
	}
	return ""
}

func collectIncidentFacts(ctx context.Context, tx *sql.Tx, start, end time.Time) ([]service.IncidentMinute, error) {
	rows, err := tx.QueryContext(ctx, incidentSource, start, end)
	if err != nil {
		return nil, err
	}
	defer func(rows *sql.Rows) { _ = rows.Close() }(rows)
	type key struct {
		time.Time
		service.IncidentKey
	}
	index := make(map[key]int)
	out := make([]service.IncidentMinute, 0)
	for rows.Next() {
		var k service.IncidentKey
		var at time.Time
		var acct int64
		var path string
		var usage int
		var in service.ChannelMonitorV2ErrorInput
		if err := rows.Scan(&at, &k.GroupID, &k.Platform, &k.Model, &acct, &path, &usage, &in.StatusCode, &in.UpstreamStatusCode, &in.ErrorOwner, &in.ErrorSource, &in.ErrorType, &in.Message); err != nil {
			return nil, err
		}
		if len(k.Model) > 256 {
			k.Model = "unknown"
		}
		reason := "ok"
		switch usage {
		case 0:
			reason = service.ServiceFailure(in)
		case 1:
			reason = "unknown"
		}
		for _, scope := range []service.IncidentKey{k, k.Parent()} {
			// Unattributed gateway errors still contribute to the group, but should
			// not create an unresolvable, unprobeable "unknown" child episode.
			if scope.Model == "unknown" {
				continue
			}
			id := key{at.UTC().Truncate(time.Minute), scope}
			i, ok := index[id]
			if !ok {
				i = len(out)
				index[id] = i
				out = append(out, service.IncidentMinute{At: id.Time, IncidentKey: scope})
			}
			out[i].Observe(at.UTC(), k.Model, signalProtocol(path), reason, acct)
		}
	}
	return out, rows.Err()
}

func replaceIncidentMinutes(ctx context.Context, tx *sql.Tx, start, end, now time.Time) error {
	cutoff := now.Add(-8 * 24 * time.Hour)
	if start.Before(cutoff) {
		start = cutoff
	}
	if end.After(now) {
		end = now
	}
	if !start.Before(end) {
		return nil
	}
	facts, err := collectIncidentFacts(ctx, tx, start, end)
	if err != nil {
		return fmt.Errorf("collect monitor signals: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM channel_monitor_v2_service_minutes WHERE (bucket_start >= $1 AND bucket_start < $2) OR bucket_start<$3`, start, end, cutoff); err != nil {
		return err
	}
	// Send bounded batches, including with drivers without a COPY implementation.
	for len(facts) > 0 {
		n := len(facts)
		if n > 500 {
			n = 500
		}
		blob, err := json.Marshal(facts[:n])
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO channel_monitor_v2_service_minutes
   (bucket_start,platform,group_id,model,ok,failed,excluded,uncertain,evidence)
    SELECT (item->>'At')::timestamptz,item->>'platform',(item->>'group_id')::bigint,item->>'model',
    (item->>'ok')::bigint,(item->>'failed')::bigint,(item->>'excluded')::bigint,(item->>'uncertain')::bigint,
    item - ARRAY['At','platform','group_id','model','ok','failed','excluded','uncertain']
    FROM jsonb_array_elements($1::jsonb) AS el(item)`, string(blob))
		if err != nil {
			return err
		}
		facts = facts[n:]
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO channel_monitor_v2_service_coverage(bucket_start)
 SELECT generate_series($1::timestamptz,$2::timestamptz-interval '1 minute',interval '1 minute') ON CONFLICT DO NOTHING`, start, end); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM channel_monitor_v2_service_coverage WHERE bucket_start<$1`, cutoff); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM channel_monitor_v2_incidents WHERE resolved_at<$1`, now.Add(-90*24*time.Hour))
	return err
}

// Fill the newest uncovered interval first, including internal holes that a
// high-water mark by itself cannot detect. Work per tick is deliberately bounded.
func (r *channelMonitorV2Repository) IncidentGap(ctx context.Context, until time.Time) (time.Time, time.Time, error) {
	var t sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT max(moment) FROM generate_series($1::timestamptz, $2::timestamptz-interval '1 minute',interval '1 minute') AS moment
 WHERE NOT EXISTS (SELECT 1 FROM channel_monitor_v2_service_coverage WHERE bucket_start=moment)`, until.Add(-7*24*time.Hour), until).Scan(&t)
	if err != nil || !t.Valid {
		return time.Time{}, time.Time{}, err
	}
	end := t.Time.UTC().Add(time.Minute)
	return end.Add(-time.Hour), end, nil
}
