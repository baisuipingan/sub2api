package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type haHaSearchRepository struct {
	db *sql.DB
}

func NewHaHaSearchRepository(db *sql.DB) service.HaHaSearchRepository {
	return &haHaSearchRepository{db: db}
}

const haHaSearchOperationColumns = `user_id, operation_id::text, api_key_id, query, result_limit, provider, price_usd, status, results, error_code, group_id, expires_at <= NOW(),
	COALESCE(workbench_run_id::text, ''), COALESCE(workbench_operation_id, ''), payload_purged_at IS NOT NULL`

type haHaSearchRecord struct {
	service.HaHaSearchOperation
	groupID sql.NullInt64
	expired bool
}

func scanHaHaSearchRecord(row *sql.Row) (*haHaSearchRecord, error) {
	var record haHaSearchRecord
	var results []byte
	err := row.Scan(&record.UserID, &record.OperationID, &record.APIKeyID, &record.Query, &record.Limit, &record.Provider,
		&record.PriceUSD, &record.Status, &results, &record.ErrorCode, &record.groupID, &record.expired,
		&record.WorkbenchRunID, &record.WorkbenchOperationID, &record.PayloadPurged)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrHaHaSearchNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(results, &record.Results); err != nil {
		return nil, fmt.Errorf("decode search operation results: %w", err)
	}
	return &record, nil
}

func (r *haHaSearchRepository) Get(ctx context.Context, userID int64, operationID string) (*service.HaHaSearchOperation, error) {
	record, err := scanHaHaSearchRecord(r.db.QueryRowContext(ctx, `SELECT `+haHaSearchOperationColumns+`
		FROM hahacode_search_operations WHERE user_id=$1 AND operation_id=$2`, userID, operationID))
	if err != nil {
		return nil, err
	}
	return &record.HaHaSearchOperation, nil
}

func (r *haHaSearchRepository) PurgeOperation(ctx context.Context, userID int64, operationID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE hahacode_search_operations
		SET query='',results='[]',payload_purged_at=COALESCE(payload_purged_at,NOW())
		WHERE user_id=$1 AND operation_id=$2`, userID, operationID)
	return err
}

func (r *haHaSearchRepository) Reserve(ctx context.Context, input service.HaHaSearchInput, price float64, expiresAt time.Time) (*service.HaHaSearchOperation, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	managed := input.WorkbenchGroupID > 0 || input.WorkbenchRunID != ""
	browser := input.WorkbenchGroupID > 0 && input.WorkbenchRunID == ""
	if browser {
		if err := lockHaHaSearchWorkbenchAccess(ctx, tx, input, true); err != nil {
			return nil, false, err
		}
	}
	if input.WorkbenchRunID != "" {
		// Hold the run through reservation. Deletion removes its payloads and
		// cannot race a delayed browser step into opening another paid search.
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM office_agent_runs run
			JOIN office_agent_conversations c ON c.id=run.conversation_id AND c.user_id=run.user_id
			WHERE run.id=$1 AND run.user_id=$2 AND run.api_key_id=$3 AND c.deleted_at IS NULL
			FOR KEY SHARE OF run`, input.WorkbenchRunID, input.UserID, input.APIKeyID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			prior, err := scanHaHaSearchRecord(tx.QueryRowContext(ctx, `SELECT `+haHaSearchOperationColumns+`
				FROM hahacode_search_operations WHERE user_id=$1 AND operation_id=$2 AND api_key_id=$3
				AND workbench_run_id=$4 AND workbench_operation_id=$5`, input.UserID, input.OperationID,
				input.APIKeyID, input.WorkbenchRunID, input.WorkbenchOperationID))
			if errors.Is(err, service.ErrHaHaSearchNotFound) {
				return nil, false, service.ErrOfficeLeaseLost
			}
			if err != nil {
				return nil, false, err
			}
			return &prior.HaHaSearchOperation, false, nil
		}
		if err != nil {
			return nil, false, err
		}
	}
	record, err := scanHaHaSearchRecord(tx.QueryRowContext(ctx, `INSERT INTO hahacode_search_operations
		(user_id, operation_id, api_key_id, group_id, query, result_limit, provider, price_usd, status, expires_at,
		 workbench_run_id, workbench_operation_id)
		SELECT k.user_id, $2, k.id, k.group_id, $4, $5, $6, $7, 'running', $8,
		 NULLIF($9, '')::uuid, NULLIF($10, '')
		FROM api_keys k JOIN users u ON u.id=k.user_id
		WHERE k.user_id=$1 AND k.id=$3 AND k.deleted_at IS NULL AND k.status='active'
			AND (k.expires_at IS NULL OR k.expires_at > NOW()) AND u.deleted_at IS NULL AND u.status='active'
			AND ($11 = (k.purpose=$12))
		ON CONFLICT (user_id, operation_id) DO NOTHING
		RETURNING `+haHaSearchOperationColumns, input.UserID, input.OperationID, input.APIKeyID, input.Query,
		input.Limit, input.Provider, price, expiresAt, input.WorkbenchRunID, input.WorkbenchOperationID, managed, service.APIKeyPurposeWorkbench))
	if errors.Is(err, service.ErrHaHaSearchNotFound) {
		existing, getErr := scanHaHaSearchRecord(tx.QueryRowContext(ctx, `SELECT `+haHaSearchOperationColumns+`
			FROM hahacode_search_operations WHERE user_id=$1 AND operation_id=$2`, input.UserID, input.OperationID))
		if errors.Is(getErr, service.ErrHaHaSearchNotFound) {
			return nil, false, service.ErrHaHaSearchKey
		}
		if getErr != nil {
			return nil, false, getErr
		}
		return &existing.HaHaSearchOperation, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if input.WorkbenchGroupID > 0 && !browser {
		if record.groupID.Int64 != input.WorkbenchGroupID {
			return nil, false, service.ErrOfficeRouteChanged
		}
		if err := lockHaHaSearchWorkbenchAccess(ctx, tx, input, false); err != nil {
			return nil, false, err
		}
	}
	if price > 0 {
		result, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance-$2::numeric, frozen_balance=frozen_balance+$2::numeric,
			updated_at=NOW() WHERE id=$1 AND deleted_at IS NULL AND status='active' AND balance >= $2::numeric`, input.UserID, price)
		if err != nil {
			return nil, false, err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return nil, false, err
		}
		if rows != 1 {
			return nil, false, service.ErrHaHaSearchInsufficient
		}
		if err := checkHaHaSearchKeyBudget(ctx, tx, input.UserID, input.APIKeyID); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &record.HaHaSearchOperation, true, nil
}

// The browser gateway checks entitlement at tool dispatch. Fence the paid
// reservation too, in the same lock order as managed key issuance.
func lockHaHaSearchWorkbenchAccess(ctx context.Context, tx *sql.Tx, input service.HaHaSearchInput, requireBrowser bool) error {
	if err := lockWorkbenchWebToolAccess(ctx, tx, input.UserID, input.WorkbenchGroupID, requireBrowser); err != nil {
		if errors.Is(err, service.ErrInsufficientPerms) {
			return service.ErrHaHaSearchKey
		}
		return err
	}
	var found int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM api_keys WHERE id=$1 AND user_id=$2 AND group_id=$3
		AND purpose=$4 AND status='active' AND deleted_at IS NULL AND (expires_at IS NULL OR expires_at > NOW()) FOR SHARE`,
		input.APIKeyID, input.UserID, input.WorkbenchGroupID, service.APIKeyPurposeWorkbench).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrHaHaSearchKey
	}
	return err
}

func lockWorkbenchWebToolAccess(ctx context.Context, tx *sql.Tx, userID, groupID int64, requireBrowser bool) error {
	var restricted bool
	err := tx.QueryRowContext(ctx, `SELECT restrict_public_groups FROM users
		WHERE id=$1 AND deleted_at IS NULL AND status='active' FOR NO KEY UPDATE`, userID).Scan(&restricted)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrInsufficientPerms
	}
	if err != nil {
		return err
	}
	var config string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1 FOR SHARE`, service.SettingKeyWorkbenchConfig).Scan(&config)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrOfficeRouteChanged
	}
	if err != nil {
		return err
	}
	var cfg service.WorkbenchConfig
	if err := json.Unmarshal([]byte(config), &cfg); err != nil {
		return err
	}
	if cfg.AgentGroupID != groupID {
		return service.ErrOfficeRouteChanged
	}
	if !cfg.ChatEnabled || !cfg.SearchEnabled || (requireBrowser && !cfg.BrowserNativeEnabled) {
		return service.ErrHaHaSearchUnavailable
	}
	var exclusive bool
	err = tx.QueryRowContext(ctx, `SELECT is_exclusive FROM groups WHERE id=$1 AND deleted_at IS NULL
		AND status='active' AND subscription_type='standard' AND platform IN ('openai','composite') FOR SHARE`,
		groupID).Scan(&exclusive)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrOfficeRouteChanged
	}
	if err != nil {
		return err
	}
	if exclusive || restricted {
		var found int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM user_allowed_groups
			WHERE user_id=$1 AND group_id=$2 FOR SHARE`, userID, groupID).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return service.ErrGroupNotAllowed
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func checkHaHaSearchKeyBudget(ctx context.Context, tx *sql.Tx, userID, keyID int64) error {
	var allowed bool
	err := tx.QueryRowContext(ctx, `
		WITH pending AS (
			SELECT COALESCE(SUM(price_usd), 0) AS cost FROM hahacode_search_operations
			WHERE user_id=$1 AND api_key_id=$2 AND status='running'
		)
		SELECT (k.quota <= 0 OR k.quota_used + p.cost <= k.quota)
			AND (k.rate_limit_5h <= 0 OR p.cost + CASE WHEN k.window_5h_start + INTERVAL '5 hours' <= NOW() THEN 0 ELSE k.usage_5h END <= k.rate_limit_5h)
			AND (k.rate_limit_1d <= 0 OR p.cost + CASE WHEN k.window_1d_start + INTERVAL '24 hours' <= NOW() THEN 0 ELSE k.usage_1d END <= k.rate_limit_1d)
			AND (k.rate_limit_7d <= 0 OR p.cost + CASE WHEN k.window_7d_start + INTERVAL '7 days' <= NOW() THEN 0 ELSE k.usage_7d END <= k.rate_limit_7d)
		FROM api_keys k CROSS JOIN pending p WHERE k.id=$2 AND k.user_id=$1 AND k.deleted_at IS NULL AND k.status='active'`, userID, keyID).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrHaHaSearchKey
	}
	if err != nil {
		return err
	}
	if !allowed {
		return service.ErrHaHaSearchKeyLimit
	}
	return nil
}

func (r *haHaSearchRepository) Finish(ctx context.Context, userID int64, operationID string, results []websearch.SearchResult, failure string) (*service.HaHaSearchOperation, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	op, err := scanHaHaSearchRecord(tx.QueryRowContext(ctx, `SELECT `+haHaSearchOperationColumns+`
		FROM hahacode_search_operations WHERE user_id=$1 AND operation_id=$2 FOR UPDATE`, userID, operationID))
	if err != nil {
		return nil, err
	}
	if op.Status != service.HaHaSearchRunning {
		return &op.HaHaSearchOperation, nil
	}

	status := service.HaHaSearchSucceeded
	if op.expired {
		status, failure = service.HaHaSearchExpired, "SEARCH_EXPIRED"
	} else if failure != "" {
		status = service.HaHaSearchFailed
	}
	refund := op.PriceUSD
	if status == service.HaHaSearchSucceeded {
		refund = 0
	} else {
		results = nil
	}
	if op.PriceUSD > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$2::numeric, frozen_balance=frozen_balance-$3::numeric,
			updated_at=NOW() WHERE id=$1 AND frozen_balance >= $3::numeric`, op.UserID, refund, op.PriceUSD)
		if err != nil {
			return nil, err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if rows != 1 {
			return nil, errors.New("search reservation balance is inconsistent")
		}
	}
	if status == service.HaHaSearchSucceeded {
		if op.PriceUSD > 0 {
			if err := applyHaHaSearchKeyUsage(ctx, tx, op.APIKeyID, op.PriceUSD); err != nil {
				return nil, err
			}
		}
		if err := insertHaHaSearchUsage(ctx, tx, op); err != nil {
			return nil, err
		}
	}
	if results == nil || op.PayloadPurged {
		results = []websearch.SearchResult{}
	}
	encodedResults, err := json.Marshal(results)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE hahacode_search_operations SET status=$3, results=$4, error_code=$5
		WHERE user_id=$1 AND operation_id=$2`, userID, operationID, status, string(encodedResults), failure)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	op.Status, op.Results, op.ErrorCode = status, results, failure
	return &op.HaHaSearchOperation, nil
}

func applyHaHaSearchKeyUsage(ctx context.Context, tx *sql.Tx, keyID int64, price float64) error {
	var quota, limited bool
	err := tx.QueryRowContext(ctx, `SELECT quota > 0, rate_limit_5h > 0 OR rate_limit_1d > 0 OR rate_limit_7d > 0
		FROM api_keys WHERE id=$1 AND deleted_at IS NULL`, keyID).Scan(&quota, &limited)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if quota {
		if _, err := incrementUsageBillingAPIKeyQuota(ctx, tx, keyID, price); err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
			return err
		}
	}
	if limited {
		if err := incrementUsageBillingAPIKeyRateLimit(ctx, tx, keyID, price); err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
			return err
		}
	}
	return nil
}

func insertHaHaSearchUsage(ctx context.Context, tx *sql.Tx, record *haHaSearchRecord) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO usage_logs
		(user_id, api_key_id, request_id, model, requested_model, group_id, search_provider, total_cost, actual_cost,
		account_stats_cost, billing_type, billing_mode, request_type, inbound_endpoint)
		VALUES($1, $2, $3, 'workbench-web-search', 'workbench-web-search', (SELECT id FROM groups WHERE id=$4), $5, $6, $6, 0, $7, $8, $9, '/hahacode/search')`,
		record.UserID, record.APIKeyID, "hahacode-search:"+record.OperationID, record.groupID, record.Provider, record.PriceUSD,
		service.BillingTypeBalance, service.BillingModePerRequest, service.RequestTypeSync)
	return err
}

func (r *haHaSearchRepository) Expire(ctx context.Context, limit int) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT user_id, operation_id::text FROM hahacode_search_operations
		WHERE status='running' AND expires_at <= NOW() ORDER BY expires_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	type expiredSearch struct {
		userID      int64
		operationID string
	}
	var expired []expiredSearch
	for rows.Next() {
		var item expiredSearch
		if err := rows.Scan(&item.userID, &item.operationID); err != nil {
			return nil, err
		}
		expired = append(expired, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var users []int64
	var failures []error
	for _, item := range expired {
		operation, err := r.Finish(ctx, item.userID, item.operationID, nil, "SEARCH_EXPIRED")
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if operation.Status == service.HaHaSearchExpired && operation.PriceUSD > 0 {
			users = append(users, item.userID)
		}
	}
	return users, errors.Join(failures...)
}

func (r *haHaSearchRepository) PurgePayloads(ctx context.Context, olderThan time.Time, limit int) error {
	_, err := r.db.ExecContext(ctx, `WITH candidates AS (
		SELECT user_id, operation_id FROM hahacode_search_operations
		WHERE status <> 'running' AND payload_purged_at IS NULL AND expires_at < $1
		ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED
	)
	UPDATE hahacode_search_operations o SET query='', results='[]', payload_purged_at=NOW()
	FROM candidates c WHERE o.user_id=c.user_id AND o.operation_id=c.operation_id`, olderThan, limit)
	return err
}
