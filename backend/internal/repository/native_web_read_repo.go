package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type nativeWebReadRepository struct{ db *sql.DB }

func NewNativeWebReadRepository(db *sql.DB) service.NativeWebReadRepository {
	return &nativeWebReadRepository{db: db}
}

const nativeWebReadColumns = `operation_id::text, api_key_id, request_digest,
	CASE WHEN status='running' AND lease_expires_at <= NOW() THEN 'unknown' ELSE status END,
	CASE WHEN status='running' AND lease_expires_at <= NOW() THEN 'WEB_READ_INTERRUPTED' ELSE error_code END,
	CASE WHEN expires_at <= NOW() OR payload_purged_at IS NOT NULL THEN '' ELSE result_url END,
	CASE WHEN expires_at <= NOW() OR payload_purged_at IS NOT NULL THEN '' ELSE result_text END,
	expires_at <= NOW()`

func scanNativeWebRead(row *sql.Row) (service.NativeWebReadReceipt, error) {
	var receipt service.NativeWebReadReceipt
	var expired bool
	err := row.Scan(&receipt.OperationID, &receipt.APIKeyID, &receipt.Digest, &receipt.Status,
		&receipt.ErrorCode, &receipt.URL, &receipt.Text, &expired)
	if errors.Is(err, sql.ErrNoRows) || expired {
		return service.NativeWebReadReceipt{}, service.ErrNativeWebReadNotFound
	}
	return receipt, err
}

func (r *nativeWebReadRepository) Get(ctx context.Context, userID, keyID int64, operationID string) (service.NativeWebReadReceipt, error) {
	receipt, err := scanNativeWebRead(r.db.QueryRowContext(ctx, `SELECT `+nativeWebReadColumns+`
		FROM hahacode_native_web_read_operations
		WHERE user_id=$1 AND api_key_id=$2 AND operation_id=$3`, userID, keyID, operationID))
	return receipt, err
}

func (r *nativeWebReadRepository) Purge(ctx context.Context, userID, keyID int64, operationID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE hahacode_native_web_read_operations
		SET result_url='',result_text='',payload_purged_at=COALESCE(payload_purged_at,NOW())
		WHERE user_id=$1 AND api_key_id=$2 AND operation_id=$3`, userID, keyID, operationID)
	return err
}

func (r *nativeWebReadRepository) PurgeForUser(ctx context.Context, userID int64, operationID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE hahacode_native_web_read_operations
		SET result_url='',result_text='',payload_purged_at=COALESCE(payload_purged_at,NOW())
		WHERE user_id=$1 AND operation_id=$2`, userID, operationID)
	return err
}

func (r *nativeWebReadRepository) Cleanup(ctx context.Context) (int64, error) {
	result, err := r.db.ExecContext(ctx, `WITH expired AS (
		SELECT user_id,api_key_id,operation_id FROM hahacode_native_web_read_operations
		WHERE expires_at <= NOW() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED
	) DELETE FROM hahacode_native_web_read_operations op USING expired e
		WHERE op.user_id=e.user_id AND op.api_key_id=e.api_key_id AND op.operation_id=e.operation_id`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (r *nativeWebReadRepository) Admit(ctx context.Context, userID, keyID, workbenchGroupID int64, operationID string, digest []byte) (service.NativeWebReadReceipt, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.NativeWebReadReceipt{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if workbenchGroupID > 0 {
		err := lockWorkbenchWebToolAccess(ctx, tx, userID, workbenchGroupID, true)
		switch {
		case errors.Is(err, service.ErrInsufficientPerms):
			return service.NativeWebReadReceipt{}, false, service.ErrNativeWebReadKey
		case errors.Is(err, service.ErrHaHaSearchUnavailable):
			return service.NativeWebReadReceipt{}, false, service.ErrNativeWebReadDisabled
		case err != nil:
			return service.NativeWebReadReceipt{}, false, err
		}
	}
	var activeKey int64
	err = tx.QueryRowContext(ctx, `SELECT k.id FROM api_keys k JOIN users u ON u.id=k.user_id
		WHERE k.user_id=$1 AND k.id=$2 AND k.deleted_at IS NULL AND k.status='active'
			AND (k.expires_at IS NULL OR k.expires_at > NOW()) AND u.deleted_at IS NULL AND u.status='active'
			AND (($4::bigint=0 AND k.purpose <> $3) OR ($4>0 AND k.purpose=$3 AND k.group_id=$4))
		FOR UPDATE OF k`, userID, keyID, service.APIKeyPurposeWorkbench, workbenchGroupID).Scan(&activeKey)
	if errors.Is(err, sql.ErrNoRows) {
		return service.NativeWebReadReceipt{}, false, service.ErrNativeWebReadKey
	}
	if err != nil {
		return service.NativeWebReadReceipt{}, false, err
	}
	prior, priorErr := scanNativeWebRead(tx.QueryRowContext(ctx, `SELECT `+nativeWebReadColumns+`
		FROM hahacode_native_web_read_operations WHERE user_id=$1 AND api_key_id=$2 AND operation_id=$3`, userID, keyID, operationID))
	if priorErr == nil {
		return prior, false, nil
	}
	if !errors.Is(priorErr, service.ErrNativeWebReadNotFound) {
		return service.NativeWebReadReceipt{}, false, priorErr
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM hahacode_native_web_read_operations
		WHERE user_id=$1 AND api_key_id=$2 AND operation_id=$3 AND expires_at <= NOW()`, userID, keyID, operationID); err != nil {
		return service.NativeWebReadReceipt{}, false, err
	}
	var recent int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hahacode_native_web_read_operations
		WHERE api_key_id=$1 AND created_at >= NOW()-INTERVAL '1 minute'`, keyID).Scan(&recent); err != nil {
		return service.NativeWebReadReceipt{}, false, err
	}
	if recent >= service.NativeWebReadMaxPerMinute {
		return service.NativeWebReadReceipt{}, false, service.ErrNativeWebReadRateLimit
	}
	receipt, err := scanNativeWebRead(tx.QueryRowContext(ctx, `INSERT INTO hahacode_native_web_read_operations
		(user_id,api_key_id,operation_id,request_digest,status,lease_expires_at,expires_at)
		VALUES($1,$2,$3::uuid,$4,'running',NOW()+INTERVAL '45 seconds',NOW()+INTERVAL '24 hours')
		ON CONFLICT (user_id,api_key_id,operation_id) DO NOTHING
		RETURNING `+nativeWebReadColumns, userID, keyID, operationID, digest))
	if err != nil {
		return service.NativeWebReadReceipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return service.NativeWebReadReceipt{}, false, err
	}
	return receipt, true, nil
}

func (r *nativeWebReadRepository) Finish(ctx context.Context, userID, keyID int64, operationID string, digest []byte, result service.NativeWebReadReceipt) (service.NativeWebReadReceipt, error) {
	receipt, err := scanNativeWebRead(r.db.QueryRowContext(ctx, `UPDATE hahacode_native_web_read_operations SET
		status=$5,error_code=$6,
		result_url=CASE WHEN payload_purged_at IS NULL THEN $7 ELSE '' END,
		result_text=CASE WHEN payload_purged_at IS NULL THEN $8 ELSE '' END,
		lease_expires_at=NOW()
		WHERE user_id=$1 AND api_key_id=$2 AND operation_id=$3 AND request_digest=$4 AND status='running'
			AND lease_expires_at > NOW()
	RETURNING `+nativeWebReadColumns, userID, keyID, operationID, digest, result.Status,
		result.ErrorCode, result.URL, result.Text))
	return receipt, err
}
