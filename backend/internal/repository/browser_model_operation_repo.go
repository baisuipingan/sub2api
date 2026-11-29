package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type browserModelOperationRepository struct{ db *sql.DB }

func NewBrowserModelOperationRepository(db *sql.DB) service.BrowserModelOperationRepository {
	return &browserModelOperationRepository{db: db}
}

const browserModelReceiptColumns = `operation_id::text, COALESCE(api_key_id,0), body_digest, request_id,
	CASE WHEN status = 'running' AND abandon_at <= NOW() THEN 'unknown' ELSE status END,
	http_status, CASE WHEN status = 'running' AND abandon_at <= NOW() THEN 'MODEL_OPERATION_INTERRUPTED' ELSE error_code END,
	retryable, retry_after_ms, last_event_id, cancel_requested_at IS NOT NULL,
	replay_purged_at IS NOT NULL OR COALESCE(replay_expires_at <= NOW(), FALSE)`

func scanBrowserModelReceipt(row *sql.Row, includeEvents bool) (service.BrowserModelReceipt, error) {
	var receipt service.BrowserModelReceipt
	dest := []any{&receipt.OperationID, &receipt.APIKeyID, &receipt.Digest, &receipt.RequestID, &receipt.Status,
		&receipt.HTTPStatus, &receipt.ErrorCode, &receipt.Retryable, &receipt.RetryAfterMillis, &receipt.LastEventID,
		&receipt.CancelRequested, &receipt.ReplayExpired}
	if includeEvents {
		dest = append(dest, &receipt.Events)
	}
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return receipt, service.ErrBrowserModelNotFound
	}
	return receipt, err
}

func (r *browserModelOperationRepository) Get(ctx context.Context, userID int64, operationID string, includeEvents bool) (service.BrowserModelReceipt, error) {
	columns := browserModelReceiptColumns
	if includeEvents {
		columns += `, CASE WHEN replay_purged_at IS NULL AND replay_expires_at > NOW() THEN events ELSE ''::bytea END`
	}
	return scanBrowserModelReceipt(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM hahacode_browser_model_operations
		WHERE user_id=$1 AND operation_id=$2`, userID, operationID), includeEvents)
}

func (r *browserModelOperationRepository) Admit(ctx context.Context, userID, groupID int64, receipt service.BrowserModelReceipt) (service.BrowserModelReceipt, bool, error) {
	// The gateway authentication cache does not carry key purpose. Enforce the
	// ordinary-key restriction and the selected group against the current row.
	created, err := scanBrowserModelReceipt(r.db.QueryRowContext(ctx, `INSERT INTO hahacode_browser_model_operations
		(user_id,operation_id,api_key_id,body_digest,request_id,status,abandon_at)
		SELECT k.user_id,$2::uuid,k.id,$4,$5,'running',NOW()+INTERVAL '6 minutes' FROM api_keys k
		WHERE k.user_id=$1 AND k.id=$3 AND k.group_id=$6 AND k.deleted_at IS NULL AND k.purpose <> 'workbench'
		ON CONFLICT DO NOTHING RETURNING `+browserModelReceiptColumns, userID, receipt.OperationID, receipt.APIKeyID, receipt.Digest, receipt.RequestID, groupID), false)
	if !errors.Is(err, service.ErrBrowserModelNotFound) {
		return created, err == nil, err
	}
	prior, err := r.Get(ctx, userID, receipt.OperationID, false)
	if errors.Is(err, service.ErrBrowserModelNotFound) {
		err = service.ErrBrowserModelKey
	}
	return prior, false, err
}

func (r *browserModelOperationRepository) Dispatch(ctx context.Context, userID int64, receipt service.BrowserModelReceipt) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE hahacode_browser_model_operations SET dispatched_at=NOW()
		WHERE user_id=$1 AND operation_id=$2 AND status='running' AND dispatched_at IS NULL AND cancel_requested_at IS NULL
		AND request_id=$3 AND abandon_at > NOW()`, userID, receipt.OperationID, receipt.RequestID)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}

func (r *browserModelOperationRepository) Cancel(ctx context.Context, userID int64, receipt service.BrowserModelReceipt, purge bool) (service.BrowserModelReceipt, error) {
	return scanBrowserModelReceipt(r.db.QueryRowContext(ctx, `INSERT INTO hahacode_browser_model_operations AS op
		(user_id,operation_id,request_id,status,error_code,abandon_at,cancel_requested_at,replay_purged_at)
		VALUES ($1,$2,$3,'cancelled','MODEL_OPERATION_CANCELLED',NOW(),NOW(),CASE WHEN $4 THEN NOW() END)
		ON CONFLICT (user_id,operation_id) DO UPDATE SET
			cancel_requested_at=COALESCE(op.cancel_requested_at,NOW()),
			status=CASE WHEN op.status='running' AND op.dispatched_at IS NULL THEN 'cancelled' ELSE op.status END,
			error_code=CASE WHEN op.status='running' AND op.dispatched_at IS NULL THEN 'MODEL_OPERATION_CANCELLED' ELSE op.error_code END,
			retryable=FALSE,
			replay_purged_at=CASE WHEN $4 THEN COALESCE(op.replay_purged_at,NOW()) ELSE op.replay_purged_at END,
			events=CASE WHEN $4 THEN ''::bytea ELSE op.events END
		RETURNING `+browserModelReceiptColumns, userID, receipt.OperationID, receipt.RequestID, purge), false)
}

func (r *browserModelOperationRepository) Finish(ctx context.Context, userID int64, receipt service.BrowserModelReceipt) (service.BrowserModelReceipt, error) {
	return scanBrowserModelReceipt(r.db.QueryRowContext(ctx, `UPDATE hahacode_browser_model_operations SET
		status=$4, http_status=$5, error_code=$6,
		retryable=$7 AND cancel_requested_at IS NULL, retry_after_ms=$8, last_event_id=$9,
		events=CASE WHEN replay_purged_at IS NULL THEN $10::bytea ELSE ''::bytea END,
		replay_expires_at=CASE WHEN $9 > 0 THEN NOW()+INTERVAL '24 hours' END
		WHERE user_id=$1 AND operation_id=$2 AND request_id=$3 AND status='running'
		RETURNING `+browserModelReceiptColumns, userID, receipt.OperationID, receipt.RequestID, receipt.Status,
		receipt.HTTPStatus, receipt.ErrorCode, receipt.Retryable, receipt.RetryAfterMillis, receipt.LastEventID, []byte(receipt.Events)), false)
}

func (r *browserModelOperationRepository) Cleanup(ctx context.Context) (int64, error) {
	if _, err := r.db.ExecContext(ctx, `WITH abandoned AS (
		SELECT user_id,operation_id FROM hahacode_browser_model_operations
		WHERE status='running' AND abandon_at <= NOW() ORDER BY abandon_at LIMIT 100 FOR UPDATE SKIP LOCKED
	) UPDATE hahacode_browser_model_operations op SET status='unknown', error_code='MODEL_OPERATION_INTERRUPTED'
	FROM abandoned a WHERE op.user_id=a.user_id AND op.operation_id=a.operation_id`); err != nil {
		return 0, err
	}
	result, err := r.db.ExecContext(ctx, `WITH candidates AS (
		SELECT user_id,operation_id FROM hahacode_browser_model_operations
		WHERE replay_purged_at IS NULL AND replay_expires_at <= NOW()
		ORDER BY replay_expires_at LIMIT 100 FOR UPDATE SKIP LOCKED
	) UPDATE hahacode_browser_model_operations op SET events=''::bytea, replay_purged_at=NOW()
	FROM candidates c WHERE op.user_id=c.user_id AND op.operation_id=c.operation_id`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
