package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *officeAgentRepository) DeleteConversation(ctx context.Context, userID int64, id string) error {
	if !officeUUID(id) {
		return service.ErrOfficeNotFound
	}
	for {
		err := r.deleteConversation(ctx, userID, id)
		var pg *pq.Error
		if !errors.As(err, &pg) || pg.Code != "55P03" {
			return err
		}
		// An executing run can hold its row while waiting for the user lock,
		// and a search can hold its receipt while settling the user's balance.
		// Release our locks before retrying so either one can finish.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (r *officeAgentRepository) deleteConversation(ctx context.Context, userID int64, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Admission with attachments takes these same locks. This fences new runs
	// as well as new references to existing files throughout the deletion.
	if err = officeLockUser(ctx, tx, userID); err != nil {
		return err
	}
	var owner int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR NO KEY UPDATE`, userID).Scan(&owner); err != nil {
		return officeDBError(err)
	}
	if err = tx.QueryRowContext(ctx, `SELECT user_id FROM office_agent_conversations
		WHERE user_id=$1 AND id=$2 FOR UPDATE NOWAIT`, userID, id).Scan(&owner); err != nil {
		return officeDBError(err)
	}
	// Both active and terminal runs can be locked by other workbench requests.
	// Search receipts use a non-key lock so settlement can keep its existing
	// user accounting and idempotency transaction.
	var locked int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
		SELECT id FROM office_agent_runs WHERE user_id=$1 AND conversation_id=$2
		ORDER BY id FOR UPDATE NOWAIT) runs`, userID, id).Scan(&locked); err != nil {
		return err
	}
	// Share the identity lock with the INSERT trigger, including admissions
	// from another user attempting to reuse the same UUID during deletion.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(1129270851,hashtext($1::uuid::text))`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(1129270850,hashtext(id::text))
		FROM office_agent_runs WHERE user_id=$1 AND conversation_id=$2 ORDER BY hashtext(id::text)`, userID, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO office_agent_retired_ids(object_kind,object_id,user_id,idempotency_hash)
		SELECT 'conversation',$2::uuid,$1::bigint,NULL::bytea
		UNION ALL
		SELECT 'run',id,user_id,sha256(convert_to(idempotency_key,'UTF8'))
		FROM office_agent_runs WHERE user_id=$1 AND conversation_id=$2`, userID, id); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
		SELECT s.operation_id FROM hahacode_search_operations s
		JOIN office_agent_runs run ON run.id=s.workbench_run_id AND run.user_id=s.user_id
		WHERE run.user_id=$1 AND run.conversation_id=$2
		ORDER BY s.operation_id FOR NO KEY UPDATE OF s NOWAIT) receipts`, userID, id).Scan(&locked); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE hahacode_search_operations s
		SET query='',results='[]',payload_purged_at=COALESCE(s.payload_purged_at,NOW())
		FROM office_agent_runs run
		WHERE run.id=s.workbench_run_id AND run.user_id=s.user_id
		AND run.user_id=$1 AND run.conversation_id=$2`, userID, id); err != nil {
		return err
	}

	var resources pq.StringArray
	if err = tx.QueryRowContext(ctx, releaseConversationVersions, userID, id).Scan(&resources); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE office_resources r SET
		latest_version_id=(SELECT v.id FROM office_resource_versions v
			WHERE v.resource_id=r.id AND v.state='ready' ORDER BY v.created_at DESC,v.id DESC LIMIT 1),
		deleted_at=CASE WHEN NOT EXISTS(SELECT 1 FROM office_resource_versions v
			WHERE v.resource_id=r.id AND v.state<>'deleting') THEN COALESCE(r.deleted_at,NOW()) ELSE r.deleted_at END
		WHERE r.user_id=$1 AND r.id=ANY($2::uuid[])
		AND NOT EXISTS(SELECT 1 FROM office_resource_versions latest WHERE latest.id=r.latest_version_id AND latest.state='ready')`,
		userID, resources); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `WITH selected AS (
		SELECT id FROM office_agent_runs WHERE user_id=$1 AND conversation_id=$2
	), removed_versions AS (
		SELECT id FROM office_resource_versions WHERE user_id=$1 AND resource_id=ANY($3::uuid[]) AND state='deleting'
	)
	UPDATE workbench_office_dispatch SET purge_pending=TRUE, receipt=NULL, next_check_at=LEAST(next_check_at,NOW())
	WHERE user_id=$1 AND (run_id IN (SELECT id FROM selected) OR version_id IN (SELECT id FROM removed_versions))`,
		userID, id, resources); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM workbench_office_dispatch
		WHERE user_id=$1 AND purge_pending AND state<>'active'`, userID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE office_workspace_snapshots s
		SET run_id=NULL,state='deleting',updated_at=NOW(),
			cleanup_not_before=CASE WHEN s.state='pending'
				THEN clock_timestamp()+INTERVAL '2 minutes' ELSE s.cleanup_not_before END
		FROM office_agent_runs run
		WHERE run.id=s.run_id AND run.user_id=s.user_id AND run.user_id=$1 AND run.conversation_id=$2`, userID, id); err != nil {
		return err
	}
	// The summary also references a message with no delete cascade. Remove it
	// first, then the conversation cascades to the remaining workbench data.
	if _, err = tx.ExecContext(ctx, `DELETE FROM office_agent_context_summaries WHERE user_id=$1 AND conversation_id=$2`, userID, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM office_agent_conversations WHERE user_id=$1 AND id=$2`, userID, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Uploads and versions owned by other runs stay live. Keep referenced versions
// and their ancestors so surviving conversations can still open their files.
// Revisit detached versions when the last conversation using a file is deleted.
const releaseConversationVersions = `
WITH RECURSIVE removed_runs AS MATERIALIZED (
	SELECT id FROM office_agent_runs WHERE user_id=$1 AND conversation_id=$2
), affected AS MATERIALIZED (
	SELECT v.resource_id FROM office_resource_versions v JOIN removed_runs run ON run.id=v.run_id WHERE v.user_id=$1
	UNION
	SELECT v.resource_id FROM office_resource_refs f JOIN office_resource_versions v ON v.id=f.version_id AND v.user_id=f.user_id
	WHERE f.user_id=$1 AND f.conversation_id=$2 AND v.run_released
), versions AS MATERIALIZED (
	SELECT v.id,v.resource_id,v.parent_version_id,v.state,(v.run_released OR run.id IS NOT NULL) AS released
	FROM office_resource_versions v JOIN affected a ON a.resource_id=v.resource_id
	LEFT JOIN removed_runs run ON run.id=v.run_id WHERE v.user_id=$1
), retained(id,parent_version_id) AS (
	SELECT v.id,v.parent_version_id FROM versions v
	WHERE v.state<>'deleting' AND (NOT v.released OR EXISTS (
		SELECT 1 FROM office_resource_refs f
		JOIN office_agent_conversations c ON c.id=f.conversation_id AND c.user_id=f.user_id
		WHERE f.user_id=$1 AND f.version_id=v.id AND f.conversation_id<>$2 AND c.deleted_at IS NULL
	))
	UNION
	SELECT v.id,v.parent_version_id FROM versions v JOIN retained child ON v.id=child.parent_version_id
), released AS (
	UPDATE office_resource_versions v SET
		run_id=NULL,run_released=TRUE,
		state=CASE WHEN keep.id IS NULL THEN 'deleting' ELSE v.state END,
		updated_at=CASE WHEN keep.id IS NULL THEN NOW() ELSE v.updated_at END,
		cleanup_not_before=CASE WHEN keep.id IS NULL AND (v.state='pending'
			OR (v.state='ready' AND v.preview_key='' AND v.mime='application/vnd.openxmlformats-officedocument.wordprocessingml.document'))
			THEN clock_timestamp()+INTERVAL '5 minutes' ELSE v.cleanup_not_before END
	FROM versions target LEFT JOIN retained keep ON keep.id=target.id
	WHERE v.id=target.id AND target.released
	AND (v.run_id IS NOT NULL OR (keep.id IS NULL AND v.state<>'deleting'))
	RETURNING v.resource_id
)
SELECT ARRAY(SELECT DISTINCT resource_id::text FROM released)`
