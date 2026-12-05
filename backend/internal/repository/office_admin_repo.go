package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *officeAgentRepository) WorkerSeen(ctx context.Context, id, preset string, ready *bool) error {
	_, e := r.db.ExecContext(ctx, `INSERT INTO office_agent_workers(id,preset,executor_ready) VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET preset=EXCLUDED.preset,executor_ready=EXCLUDED.executor_ready,last_seen_at=NOW()`, id, preset, ready)
	return e
}
func (r *officeAgentRepository) AdminOverview(ctx context.Context, days int) (*service.OfficeAdminOverview, error) {
	if days < 1 || days > 90 {
		return nil, service.ErrOfficeInvalid
	}
	now := time.Now().UTC()
	o := &service.OfficeAdminOverview{Since: now.AddDate(0, 0, -days), Until: now}
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return nil, e
	}
	defer func() { _ = tx.Rollback() }()
	// The period follows run admission, matching the default run-list date filter.
	// Missing usage receipts and blank error rows do not count as settled models.
	e = tx.QueryRowContext(ctx, `WITH selected_runs AS MATERIALIZED (
    SELECT r.id, r.user_id, r.api_key_id, r.status
    FROM office_agent_runs r JOIN users owner ON owner.id=r.user_id
    JOIN office_agent_conversations c ON c.id=r.conversation_id AND c.user_id=r.user_id AND c.deleted_at IS NULL
    WHERE r.browser_driven AND owner.deleted_at IS NULL AND r.created_at >= $1 AND r.created_at < $2
), runs AS (
    SELECT COUNT(*) AS total,
           COUNT(*) FILTER (WHERE status='completed') AS completed,
           COUNT(*) FILTER (WHERE status='partially_completed') AS partially_completed,
           COUNT(*) FILTER (WHERE status='failed') AS failed,
           COUNT(*) FILTER (WHERE status='cancelled') AS cancelled
    FROM selected_runs
), models AS (
    SELECT COUNT(*) AS calls, COALESCE(SUM(u.input_tokens),0) AS input_tokens,
           COALESCE(SUM(u.output_tokens),0) AS output_tokens,
           COALESCE(SUM(u.actual_cost),0) AS cost
    FROM selected_runs r
    JOIN office_agent_operations op ON op.run_id=r.id AND op.user_id=r.user_id AND op.kind='model'
    JOIN usage_logs u ON u.request_id='client:'||op.request_id AND u.user_id=r.user_id AND u.api_key_id=r.api_key_id
    WHERE u.created_at < $2 AND (
        u.actual_cost > 0 OR
        (op.state='completed' AND (op.result_json->>'http_status')::integer BETWEEN 200 AND 299
         AND COALESCE(op.result_json->>'error_code','')='')
    )
), searches AS (
    SELECT COUNT(*) AS calls, COALESCE(SUM(u.actual_cost),0) AS cost
    FROM selected_runs r
    JOIN hahacode_search_operations s ON s.workbench_run_id=r.id AND s.user_id=r.user_id AND s.api_key_id=r.api_key_id
    JOIN usage_logs u ON u.request_id='hahacode-search:'||s.operation_id::text AND u.user_id=s.user_id AND u.api_key_id=s.api_key_id
      AND u.search_provider IS NOT NULL
    WHERE s.status='succeeded' AND u.created_at < $2
)
SELECT runs.total, runs.completed, runs.partially_completed, runs.failed, runs.cancelled,
       models.calls, models.input_tokens, models.output_tokens, models.cost, searches.calls, searches.cost, models.cost+searches.cost
FROM runs CROSS JOIN models CROSS JOIN searches`, o.Since, o.Until).
		Scan(&o.TotalRuns, &o.Completed, &o.PartiallyCompleted, &o.Failed, &o.Cancelled,
			&o.ModelCalls, &o.InputTokens, &o.OutputTokens, &o.ModelCostUSD, &o.SearchCalls, &o.SearchCostUSD, &o.TotalCostUSD)
	if e != nil {
		return nil, e
	}
	storage, e := adminStorageUsage(ctx, tx)
	if e != nil {
		return nil, e
	}
	o.UsedBytes, o.ResourceCount = storage.UsedBytes, storage.ResourceCount
	return o, tx.Commit()
}

func (r *officeAgentRepository) AdminStorageUsage(ctx context.Context) (service.OfficeAdminStorageUsage, error) {
	return adminStorageUsage(ctx, r.db)
}

// AdminWorkbenchStats 聚合工作台指定时间窗口内的真实运营数据（活跃用户、云端对话、模型/搜索调用、Token 与费用、按日趋势及模型排行）
func (r *officeAgentRepository) AdminWorkbenchStats(ctx context.Context, days int) (*service.WorkbenchAdminStats, error) {
	if days < 1 || days > 90 {
		return nil, service.ErrOfficeInvalid
	}
	loc := timezone.Location()
	now := time.Now().In(loc)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	since := todayStart.AddDate(0, 0, -(days - 1))

	stats := &service.WorkbenchAdminStats{
		Days:       days,
		Since:      since,
		Until:      now,
		DailyTrend: make([]service.WorkbenchDailyTrendPoint, days),
		TopModels:  []service.WorkbenchModelStat{},
	}
	trendIndex := make(map[string]int, days)
	for i := 0; i < days; i++ {
		dayKey := since.AddDate(0, 0, i).Format("2006-01-02")
		stats.DailyTrend[i] = service.WorkbenchDailyTrendPoint{Date: dayKey}
		trendIndex[dayKey] = i
	}

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var usageModelCalls int64
	err = tx.QueryRowContext(ctx, `WITH conv_stats AS (
		SELECT COUNT(*) AS total_conv,
		       COUNT(*) FILTER (WHERE c.updated_at >= $1 AND c.updated_at < $2) AS period_conv
		FROM hahacode_browser_conversations c
		JOIN users u ON u.id = c.user_id
		WHERE c.deleted_at IS NULL AND u.deleted_at IS NULL
	), usage_agg AS (
		SELECT COUNT(*) FILTER (WHERE ul.search_provider IS NULL) AS model_usage_calls,
		       COALESCE(SUM(ul.input_tokens), 0) AS input_tokens,
		       COALESCE(SUM(ul.output_tokens), 0) AS output_tokens,
		       COALESCE(SUM(ul.cache_creation_tokens + ul.cache_read_tokens), 0) AS cache_tokens,
		       COALESCE(SUM(ul.actual_cost), 0) AS total_cost,
		       COALESCE(SUM(ul.actual_cost) FILTER (WHERE ul.search_provider IS NOT NULL), 0) AS search_cost
		FROM usage_logs ul
		JOIN api_keys k ON k.id = ul.api_key_id AND k.user_id = ul.user_id
		JOIN users u ON u.id = ul.user_id
		WHERE k.purpose = $3 AND u.deleted_at IS NULL AND ul.created_at >= $1 AND ul.created_at < $2
	), active_u AS (
		SELECT COUNT(DISTINCT uid) AS cnt FROM (
			SELECT c.user_id AS uid FROM hahacode_browser_conversations c
			JOIN users u ON u.id = c.user_id
			WHERE c.deleted_at IS NULL AND u.deleted_at IS NULL AND c.updated_at >= $1 AND c.updated_at < $2
			UNION ALL
			SELECT m.user_id AS uid FROM hahacode_browser_model_operations m
			JOIN users u ON u.id = m.user_id
			WHERE u.deleted_at IS NULL AND m.created_at >= $1 AND m.created_at < $2
			UNION ALL
			SELECT s.user_id AS uid FROM hahacode_search_operations s
			JOIN api_keys k ON k.id = s.api_key_id AND k.user_id = s.user_id
			JOIN users u ON u.id = s.user_id
			WHERE k.purpose = $3 AND u.deleted_at IS NULL AND s.created_at >= $1 AND s.created_at < $2
			UNION ALL
			SELECT ul.user_id AS uid FROM usage_logs ul
			JOIN api_keys k ON k.id = ul.api_key_id AND k.user_id = ul.user_id
			JOIN users u ON u.id = ul.user_id
			WHERE k.purpose = $3 AND u.deleted_at IS NULL AND ul.created_at >= $1 AND ul.created_at < $2
		) combined
	)
	SELECT active_u.cnt, conv_stats.total_conv, conv_stats.period_conv,
	       usage_agg.model_usage_calls, usage_agg.input_tokens, usage_agg.output_tokens,
	       usage_agg.cache_tokens, usage_agg.total_cost, usage_agg.search_cost
	FROM active_u
	CROSS JOIN conv_stats
	CROSS JOIN usage_agg`, since, now, service.APIKeyPurposeWorkbench).Scan(
		&stats.ActiveUsers, &stats.TotalConversations, &stats.PeriodConversations,
		&usageModelCalls, &stats.InputTokens, &stats.OutputTokens,
		&stats.CacheTokens, &stats.TotalCostUSD, &stats.SearchCostUSD,
	)
	if err != nil {
		return nil, err
	}
	stats.TotalTokens = stats.InputTokens + stats.OutputTokens + stats.CacheTokens

	// 按日统计对话活跃数
	convRows, err := tx.QueryContext(ctx, `SELECT TO_CHAR(c.updated_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day, COUNT(*)
		FROM hahacode_browser_conversations c
		JOIN users u ON u.id = c.user_id
		WHERE c.deleted_at IS NULL AND u.deleted_at IS NULL AND c.updated_at >= $1 AND c.updated_at < $2
		GROUP BY day`, since, now, loc.String())
	if err != nil {
		return nil, err
	}
	for convRows.Next() {
		var day string
		var cnt int64
		if err = convRows.Scan(&day, &cnt); err != nil {
			_ = convRows.Close()
			return nil, err
		}
		if idx, ok := trendIndex[day]; ok {
			stats.DailyTrend[idx].Conversations = cnt
		}
	}
	if err = convRows.Err(); err != nil {
		_ = convRows.Close()
		return nil, err
	}
	_ = convRows.Close()

	// 按日统计模型调用与失败次数
	opRows, err := tx.QueryContext(ctx, `SELECT TO_CHAR(m.created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
		COUNT(*) AS total,
		COUNT(*) FILTER (WHERE m.status = 'succeeded') AS succeeded,
		COUNT(*) FILTER (WHERE m.status IN ('failed', 'unknown')) AS failed
		FROM hahacode_browser_model_operations m
		JOIN users u ON u.id = m.user_id
		WHERE u.deleted_at IS NULL AND m.created_at >= $1 AND m.created_at < $2
		GROUP BY day`, since, now, loc.String())
	if err != nil {
		return nil, err
	}
	for opRows.Next() {
		var day string
		var total, succeeded, failed int64
		if err = opRows.Scan(&day, &total, &succeeded, &failed); err != nil {
			_ = opRows.Close()
			return nil, err
		}
		stats.ModelCalls += total
		stats.ModelSucceeded += succeeded
		stats.ModelFailed += failed
		if idx, ok := trendIndex[day]; ok {
			stats.DailyTrend[idx].ModelCalls = total
			stats.DailyTrend[idx].FailedCalls = failed
		}
	}
	if err = opRows.Err(); err != nil {
		_ = opRows.Close()
		return nil, err
	}
	_ = opRows.Close()

	// Browser operation receipts use client:hahacode-model-* as the usage ID.
	// Count historical calls without that receipt namespace once, from the ledger.
	usageRows, err := tx.QueryContext(ctx, `SELECT TO_CHAR(ul.created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
		COUNT(*) FILTER (WHERE ul.search_provider IS NULL AND ul.request_id NOT LIKE 'client:hahacode-model-%'
			AND (ul.actual_cost > 0 OR ul.input_tokens > 0 OR ul.output_tokens > 0 OR ul.cache_read_tokens > 0 OR ul.cache_creation_tokens > 0)) AS historical_calls,
		COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0) AS tokens,
		COALESCE(SUM(ul.actual_cost), 0) AS cost_usd
		FROM usage_logs ul
		JOIN api_keys k ON k.id = ul.api_key_id AND k.user_id = ul.user_id
		JOIN users u ON u.id = ul.user_id
		WHERE k.purpose = $4 AND u.deleted_at IS NULL AND ul.created_at >= $1 AND ul.created_at < $2
		GROUP BY day`, since, now, loc.String(), service.APIKeyPurposeWorkbench)
	if err != nil {
		return nil, err
	}
	for usageRows.Next() {
		var day string
		var historicalCalls, tokens int64
		var cost float64
		if err = usageRows.Scan(&day, &historicalCalls, &tokens, &cost); err != nil {
			_ = usageRows.Close()
			return nil, err
		}
		stats.ModelCalls += historicalCalls
		stats.ModelSucceeded += historicalCalls
		if idx, ok := trendIndex[day]; ok {
			stats.DailyTrend[idx].ModelCalls += historicalCalls
			stats.DailyTrend[idx].Tokens = tokens
			stats.DailyTrend[idx].CostUSD = cost
		}
	}
	if err = usageRows.Err(); err != nil {
		_ = usageRows.Close()
		return nil, err
	}
	_ = usageRows.Close()

	searchRows, err := tx.QueryContext(ctx, `SELECT TO_CHAR(s.created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
		COUNT(*) FILTER (WHERE s.status = 'succeeded'), COUNT(*) FILTER (WHERE s.status IN ('failed', 'expired'))
		FROM hahacode_search_operations s
		JOIN api_keys k ON k.id = s.api_key_id AND k.user_id = s.user_id
		JOIN users u ON u.id = s.user_id
		WHERE k.purpose = $4 AND u.deleted_at IS NULL AND s.created_at >= $1 AND s.created_at < $2
		GROUP BY day`, since, now, loc.String(), service.APIKeyPurposeWorkbench)
	if err != nil {
		return nil, err
	}
	for searchRows.Next() {
		var day string
		var succeeded, failed int64
		if err = searchRows.Scan(&day, &succeeded, &failed); err != nil {
			_ = searchRows.Close()
			return nil, err
		}
		stats.SearchCalls += succeeded
		stats.SearchFailed += failed
		if idx, ok := trendIndex[day]; ok {
			stats.DailyTrend[idx].SearchCalls = succeeded
		}
	}
	if err = searchRows.Err(); err != nil {
		_ = searchRows.Close()
		return nil, err
	}
	_ = searchRows.Close()

	// 模型分布 Top 8（仅统计工作台模型调用，排除联网搜索占位记录）
	modelRows, err := tx.QueryContext(ctx, `SELECT ul.model,
		COUNT(*) AS requests,
		COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0) AS tokens,
		COALESCE(SUM(ul.actual_cost), 0) AS cost_usd
		FROM usage_logs ul
		JOIN api_keys k ON k.id = ul.api_key_id AND k.user_id = ul.user_id
		JOIN users u ON u.id = ul.user_id
		WHERE k.purpose = $3 AND ul.search_provider IS NULL AND u.deleted_at IS NULL AND ul.created_at >= $1 AND ul.created_at < $2
		GROUP BY ul.model
		ORDER BY requests DESC, cost_usd DESC
		LIMIT 8`, since, now, service.APIKeyPurposeWorkbench)
	if err != nil {
		return nil, err
	}
	var totalTopRequests int64
	for modelRows.Next() {
		var item service.WorkbenchModelStat
		if err = modelRows.Scan(&item.Model, &item.Requests, &item.Tokens, &item.CostUSD); err != nil {
			_ = modelRows.Close()
			return nil, err
		}
		totalTopRequests += item.Requests
		stats.TopModels = append(stats.TopModels, item)
	}
	if err = modelRows.Err(); err != nil {
		_ = modelRows.Close()
		return nil, err
	}
	_ = modelRows.Close()

	denom := usageModelCalls
	if denom < totalTopRequests {
		denom = totalTopRequests
	}
	if denom > 0 {
		for i := range stats.TopModels {
			stats.TopModels[i].Share = float64(stats.TopModels[i].Requests) * 100.0 / float64(denom)
		}
	}

	storage, err := adminStorageUsage(ctx, tx)
	if err != nil {
		return nil, err
	}
	stats.ResourceCount = storage.ResourceCount
	stats.UsedBytes = storage.UsedBytes

	return stats, tx.Commit()
}

func adminStorageUsage(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (service.OfficeAdminStorageUsage, error) {
	var storage service.OfficeAdminStorageUsage
	// Count the ready files visible in the admin file list. Storage also includes earlier versions and snapshots.
	err := queryer.QueryRowContext(ctx, `SELECT
    (SELECT COUNT(*) FROM office_resources r JOIN office_resource_versions v ON v.id=r.latest_version_id
      JOIN users u ON u.id=r.user_id WHERE r.source IN ('upload','generated')
      AND r.deleted_at IS NULL AND v.state='ready' AND u.deleted_at IS NULL),
    (SELECT COALESCE(SUM(v.byte_size+v.preview_bytes),0) FROM office_resource_versions v
      JOIN office_resources r ON r.id=v.resource_id JOIN users u ON u.id=r.user_id
      WHERE u.deleted_at IS NULL) +
    (SELECT COALESCE(SUM(s.byte_size),0) FROM office_workspace_snapshots s JOIN users u ON u.id=s.user_id
      WHERE u.deleted_at IS NULL)`).Scan(&storage.ResourceCount, &storage.UsedBytes)
	return storage, err
}

// officeAdminRunJSON excludes credentials and implementation-only dispatch fields.
// The model is always the public model on the historical run; usage comes only
// from exact existing ledger correlations, never from a newly calculated price.
const officeAdminRunJSON = `(to_jsonb(r)-'lease_token'-'lease_owner'-'lease_until'-'api_key_id'-'idempotency_key'-'request_hash'-'limits_json'-'resume_value') || jsonb_build_object('limits',r.limits_json)`

func validOfficeAdminPage(f service.OfficeAdminFilter) bool {
	return f.Page >= 1 && f.Page <= 10000 && f.PageSize >= 1 && f.PageSize <= 100 && f.Days >= 0 && f.Days <= 90 && f.UserID >= 0
}

func (r *officeAgentRepository) AdminRuns(ctx context.Context, f service.OfficeAdminFilter) (*service.OfficeAdminRunPage, error) {
	if !validOfficeAdminPage(f) || (f.Execution != "" && f.Execution != "browser" && f.Execution != "historical") {
		return nil, service.ErrOfficeInvalid
	}
	p := &service.OfficeAdminRunPage{Items: []service.OfficeAdminRun{}, Page: f.Page, PageSize: f.PageSize}
	var since any
	if f.Days > 0 {
		since = time.Now().AddDate(0, 0, -f.Days)
	}
	// One MVCC snapshot covers count, page and ledger totals, including an empty
	// or out-of-range page. Aggregate only operations on the bounded page.
	const query = `WITH filtered AS MATERIALIZED (
 SELECT r.id,r.created_at FROM office_agent_runs r JOIN users u ON u.id=r.user_id
 JOIN office_agent_conversations c ON c.id=r.conversation_id AND c.user_id=r.user_id AND c.deleted_at IS NULL
 WHERE u.deleted_at IS NULL AND ($1::bigint=0 OR r.user_id=$1) AND ($2::text='' OR r.mode=$2)
 AND ($3::text='' OR r.status=$3) AND ($4::text='' OR r.model=$4) AND ($5::timestamptz IS NULL OR r.created_at>=$5)
 AND ($8::text='' OR r.browser_driven=($8='browser'))
), page AS MATERIALIZED (
 SELECT r.*,u.email AS user_email,u.username AS user_name
 FROM (SELECT id FROM filtered ORDER BY created_at DESC,id DESC LIMIT $6 OFFSET $7) selected
 JOIN office_agent_runs r ON r.id=selected.id JOIN users u ON u.id=r.user_id
),
 usage AS (SELECT op.run_id,COALESCE(SUM(u.input_tokens),0) AS input_tokens,COALESCE(SUM(u.output_tokens),0) AS output_tokens,
 COALESCE(SUM(u.actual_cost),0) AS cost
 FROM page r JOIN office_agent_operations op ON op.run_id=r.id AND op.user_id=r.user_id AND op.kind='model'
 JOIN usage_logs u ON u.request_id='client:'||op.request_id AND u.user_id=r.user_id AND u.api_key_id=r.api_key_id GROUP BY op.run_id),
 searches AS (SELECT r.id AS run_id,COALESCE(SUM(u.actual_cost),0) AS cost
 FROM page r JOIN hahacode_search_operations s ON s.workbench_run_id=r.id AND s.user_id=r.user_id AND s.api_key_id=r.api_key_id
 JOIN usage_logs u ON u.request_id='hahacode-search:'||s.operation_id::text AND u.user_id=s.user_id AND u.api_key_id=s.api_key_id
   AND u.search_provider IS NOT NULL
 WHERE s.status='succeeded' GROUP BY r.id)
 SELECT totals.total,COALESCE(jsonb_agg((` + officeAdminRunJSON + `) || jsonb_build_object(
 'input_tokens',COALESCE(usage.input_tokens,0),'output_tokens',COALESCE(usage.output_tokens,0),'cost_usd',COALESCE(usage.cost,0)+COALESCE(searches.cost,0))
 ORDER BY r.created_at DESC,r.id DESC) FILTER(WHERE r.id IS NOT NULL),'[]'::jsonb)
 FROM (SELECT COUNT(*) AS total FROM filtered) totals LEFT JOIN page r ON TRUE LEFT JOIN usage ON usage.run_id=r.id LEFT JOIN searches ON searches.run_id=r.id GROUP BY totals.total`
	var raw []byte
	if err := r.db.QueryRowContext(ctx, query, f.UserID, f.Mode, f.Status, f.Model, since, f.PageSize, (f.Page-1)*f.PageSize, f.Execution).Scan(&p.Total, &raw); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &p.Items); err != nil {
		return nil, fmt.Errorf("decode office run page: %w", err)
	}
	p.Pages = (p.Total + int64(f.PageSize) - 1) / int64(f.PageSize)
	return p, nil
}

func (r *officeAgentRepository) AdminRun(ctx context.Context, id string) (*service.OfficeAdminRunDetail, error) {
	if !officeUUID(id) {
		return nil, service.ErrOfficeNotFound
	}
	d := &service.OfficeAdminRunDetail{}
	var raw []byte
	var key int64
	err := r.db.QueryRowContext(ctx, `SELECT `+officeAdminRunJSON+`,r.api_key_id,u.email,u.username FROM office_agent_runs r JOIN users u ON u.id=r.user_id
 JOIN office_agent_conversations c ON c.id=r.conversation_id AND c.user_id=r.user_id AND c.deleted_at IS NULL
 WHERE r.id=$1 AND u.deleted_at IS NULL`, id).Scan(&raw, &key, &d.UserEmail, &d.UserName)
	if err != nil {
		return nil, officeDBError(err)
	}
	if err = json.Unmarshal(raw, &d.Run); err != nil {
		return nil, err
	}
	d.Run.APIKeyID = key
	d.Operations, err = r.runUsage(ctx, d.Run)
	if err != nil {
		return nil, err
	}
	if err := r.loadAdminRunUpstreams(ctx, d.Run, d.Operations); err != nil {
		return nil, err
	}
	tools, err := r.WorkbenchToolOperations(ctx, d.Run.UserID, d.Run.ID)
	if err != nil {
		return nil, err
	}
	summaries := make(map[string]service.WorkbenchToolSummary, len(tools))
	for _, operation := range tools {
		summaries[operation.ID] = service.WorkbenchToolOperationSummary(d.Run, operation)
	}
	for i := range d.Operations {
		if summary, ok := summaries[d.Operations[i].ID]; ok {
			d.Operations[i].Tool = &summary
		}
	}
	return d, nil
}

func (r *officeAgentRepository) AdminRunMessages(ctx context.Context, id string, before int64) (*service.OfficeAdminRunMessages, error) {
	if !officeUUID(id) {
		return nil, service.ErrOfficeNotFound
	}
	// Resolve ownership, check deletion and read the page in the same snapshot.
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var userID int64
	var conversationID string
	page := &service.OfficeAdminRunMessages{}
	err = tx.QueryRowContext(ctx, `
SELECT r.user_id,r.conversation_id::text,c.title
FROM office_agent_runs r
JOIN users u ON u.id=r.user_id AND u.deleted_at IS NULL
JOIN office_agent_conversations c ON c.id=r.conversation_id AND c.user_id=r.user_id AND c.deleted_at IS NULL
WHERE r.id=$1`, id).Scan(&userID, &conversationID, &page.ConversationTitle)
	if err != nil {
		return nil, officeDBError(err)
	}
	page.Messages, page.Runs, page.HasMore, page.NextBefore, err = officeMessagePage(ctx, tx, userID, conversationID, before)
	if err != nil {
		return nil, err
	}
	for i := range page.Runs {
		page.Runs[i].ResumeValue = nil
	}

	selected, err := scanOfficeMessage(tx.QueryRowContext(ctx, `SELECT `+officeMessageColumns+`
FROM office_agent_messages WHERE user_id=$1 AND conversation_id=$2 AND run_id=$3 AND role='user'`, userID, conversationID, id))
	if err == nil {
		page.SelectedUserMessage = &selected
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return page, nil
}

func (r *officeAgentRepository) RunUsage(ctx context.Context, user int64, id string) ([]service.OfficeCallDetail, error) {
	run, err := r.GetRun(ctx, user, id)
	if err != nil {
		return nil, err
	}
	return r.runUsage(ctx, *run)
}

func (r *officeAgentRepository) runUsage(ctx context.Context, run service.OfficeRun) ([]service.OfficeCallDetail, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT op.operation_id,op.kind,op.state,op.request_id,op.created_at,op.dispatched_at,op.completed_at,
 COUNT(u.id)>0,COALESCE(SUM(u.input_tokens),0),COALESCE(SUM(u.output_tokens),0),COALESCE(SUM(u.cache_read_tokens),0),
 COALESCE(SUM(u.actual_cost),0),MAX(u.duration_ms)
 FROM office_agent_operations op
 LEFT JOIN hahacode_search_operations s ON op.kind='tool' AND s.workbench_run_id=op.run_id AND s.workbench_operation_id=op.operation_id
   AND s.user_id=op.user_id AND s.api_key_id=$3 AND s.status='succeeded'
 LEFT JOIN usage_logs u ON u.request_id=CASE WHEN op.kind='model' THEN 'client:'||op.request_id ELSE 'hahacode-search:'||s.operation_id::text END
   AND u.user_id=op.user_id AND u.api_key_id=$3 AND (op.kind='model' OR u.search_provider IS NOT NULL)
 WHERE op.user_id=$1 AND op.run_id=$2
 GROUP BY op.run_id,op.operation_id ORDER BY op.created_at,op.operation_id LIMIT 200`, run.UserID, run.ID, run.APIKeyID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []service.OfficeCallDetail{}
	for rows.Next() {
		var op service.OfficeCallDetail
		op.RunID = run.ID
		if err = rows.Scan(&op.ID, &op.Kind, &op.State, &op.RequestID, &op.CreatedAt, &op.DispatchedAt, &op.CompletedAt,
			&op.Usage.Settled, &op.Usage.InputTokens, &op.Usage.OutputTokens, &op.Usage.CacheReadTokens, &op.Usage.ActualCost, &op.Usage.DurationMS); err != nil {
			return nil, err
		}
		result = append(result, op)
	}
	return result, rows.Err()
}

func (r *officeAgentRepository) loadAdminRunUpstreams(ctx context.Context, run service.OfficeRun, operations []service.OfficeCallDetail) error {
	index := make(map[string]int, len(operations))
	requestIDs := make([]string, 0, len(operations))
	for position, op := range operations {
		if op.Kind == "model" && op.RequestID != "" {
			index[op.RequestID] = position
			requestIDs = append(requestIDs, op.RequestID)
		}
	}
	if len(requestIDs) == 0 {
		return nil
	}
	// Match official telemetry to the request, owner and key. The user-facing
	// usage path never loads account names or upstream failure metadata.
	rows, err := r.db.QueryContext(ctx, `WITH selected_ops AS (
 SELECT unnest($3::text[]) AS request_id
), observed_failures AS (
 SELECT op.request_id,
 COALESCE(CASE WHEN ev.value->>'account_id' ~ '^[1-9][0-9]{0,17}$' THEN (ev.value->>'account_id')::bigint END,e.account_id) AS account_id,
 NULLIF(ev.value->>'account_name','') AS account_name,
 NULLIF(COALESCE(ev.value->>'upstream_model',e.upstream_model),'') AS upstream_model,
 NULLIF(COALESCE(CASE WHEN ev.value->>'upstream_status_code' ~ '^[1-5][0-9]{2}$' THEN (ev.value->>'upstream_status_code')::int END,e.upstream_status_code),0) AS status_code,
 e.created_at AS recorded_at
 FROM selected_ops op JOIN ops_error_logs e ON e.client_request_id=op.request_id AND e.user_id=$1 AND e.api_key_id=$2
 LEFT JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(e.upstream_errors)='array' THEN e.upstream_errors ELSE '[{}]'::jsonb END) ev(value) ON TRUE
 WHERE COALESCE(ev.value->>'stage','') NOT IN ('account_auth','auth','routing')
), observations AS (
 SELECT DISTINCT request_id,account_id,account_name,upstream_model,status_code,recorded_at,'failed'::text AS outcome
 FROM observed_failures WHERE account_id>0
 UNION ALL
 SELECT op.request_id,u.account_id,NULL,NULLIF(u.upstream_model,''),NULL,u.created_at,'usage'
 FROM selected_ops op JOIN usage_logs u ON u.request_id='client:'||op.request_id AND u.user_id=$1 AND u.api_key_id=$2
 WHERE u.account_id IS NOT NULL
), ranked AS (
 SELECT *,ROW_NUMBER() OVER(PARTITION BY request_id ORDER BY recorded_at,account_id,outcome,upstream_model,status_code) AS ordinal FROM observations
)
 SELECT ranked.request_id,ranked.account_id,COALESCE(ranked.account_name,a.name,''),ranked.upstream_model,ranked.status_code,ranked.recorded_at,ranked.outcome
 FROM ranked LEFT JOIN accounts a ON a.id=ranked.account_id WHERE ordinal<=30 ORDER BY ranked.request_id,ordinal`,
		run.UserID, run.APIKeyID, pq.Array(requestIDs))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var requestID string
		var upstream service.OfficeCallUpstream
		if err := rows.Scan(&requestID, &upstream.AccountID, &upstream.AccountName, &upstream.UpstreamModel, &upstream.StatusCode, &upstream.RecordedAt, &upstream.Outcome); err != nil {
			return err
		}
		if position, ok := index[requestID]; ok {
			operations[position].Upstreams = append(operations[position].Upstreams, upstream)
		}
	}
	return rows.Err()
}

func (r *officeAgentRepository) AdminResources(ctx context.Context, f service.OfficeAdminFilter) (*service.OfficeAdminResourcePage, error) {
	if !validOfficeAdminPage(f) {
		return nil, service.ErrOfficeInvalid
	}
	p := &service.OfficeAdminResourcePage{Items: []service.OfficeAdminResource{}, Page: f.Page, PageSize: f.PageSize}
	const where = ` FROM office_resources r
		JOIN office_resource_versions v ON v.id=r.latest_version_id
		JOIN users u ON u.id=r.user_id
		WHERE r.source IN ('upload','generated') AND r.deleted_at IS NULL AND v.state='ready'
		AND u.deleted_at IS NULL AND ($1::bigint=0 OR r.user_id=$1)`
	if e := r.db.QueryRowContext(ctx, `SELECT COUNT(*)`+where, f.UserID).Scan(&p.Total); e != nil {
		return nil, e
	}
	p.Pages = (p.Total + int64(f.PageSize) - 1) / int64(f.PageSize)
	rows, e := r.db.QueryContext(ctx, `SELECT r.id::text,v.id::text,COALESCE(v.parent_version_id::text,''),v.name,v.mime,v.byte_size,v.sha256,v.preview_kind,r.source,v.created_at,r.user_id,u.email,u.username`+where+` ORDER BY r.created_at DESC,r.id DESC LIMIT $2 OFFSET $3`, f.UserID, f.PageSize, (f.Page-1)*f.PageSize)
	if e != nil {
		return nil, e
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v service.OfficeAdminResource
		if e = rows.Scan(&v.ID, &v.VersionID, &v.ParentVersionID, &v.Name, &v.MIME, &v.Bytes, &v.SHA256, &v.PreviewKind, &v.Source, &v.CreatedAt, &v.OwnerID, &v.UserEmail, &v.UserName); e != nil {
			return nil, e
		}
		p.Items = append(p.Items, v)
	}
	return p, rows.Err()
}
func (r *officeAgentRepository) AdminResourceOwner(ctx context.Context, version string) (int64, error) {
	if !officeUUID(version) {
		return 0, service.ErrOfficeNotFound
	}
	var user int64
	e := r.db.QueryRowContext(ctx, `SELECT v.user_id FROM office_resource_versions v
		JOIN office_resources r ON r.id=v.resource_id JOIN users u ON u.id=v.user_id
		WHERE v.id=$1 AND v.state='ready'
		AND r.deleted_at IS NULL AND u.deleted_at IS NULL`, version).Scan(&user)
	return user, officeDBError(e)
}
