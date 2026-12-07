package repository

import (
	"context"
	"database/sql"
	"path"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Cleanup is a durable two-phase outbox: mark under the same owner lock used
// by admission, delete S3 objects, then remove metadata. Failed S3 deletes keep
// their targets/bytes reserved and are retried on the next pass.
func (r *officeResourcesRepository) ListCleanup(ctx context.Context, limit int) ([]service.OfficeResourceCleanup, error) {
	limit = officeLimit(limit)
	// Releasing expired conversation references must make progress even when
	// their resources remain visible in My Files and never enter the deletion
	// candidate set. Deleted conversations/users cannot admit new references.
	_, err := r.db.ExecContext(ctx, `DELETE FROM office_resource_refs f USING (
 SELECT f.user_id,f.version_id,f.conversation_id FROM office_resource_refs f
 JOIN office_agent_conversations c ON c.id=f.conversation_id JOIN users u ON u.id=f.user_id
 WHERE c.deleted_at IS NOT NULL OR u.deleted_at IS NOT NULL
 ORDER BY f.created_at,f.user_id,f.version_id,f.conversation_id LIMIT $1
 ) expired WHERE (f.user_id,f.version_id,f.conversation_id)=(expired.user_id,expired.version_id,expired.conversation_id)`, limit*4)
	if err != nil {
		return nil, err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM hahacode_browser_conversation_file_refs f USING (
 SELECT f.user_id,f.conversation_id,f.turn_id,f.local_version_id FROM hahacode_browser_conversation_file_refs f
 JOIN users u ON u.id=f.user_id WHERE u.deleted_at IS NOT NULL
 LIMIT $1
 ) expired WHERE (f.user_id,f.conversation_id,f.turn_id,f.local_version_id)=
 (expired.user_id,expired.conversation_id,expired.turn_id,expired.local_version_id)`, limit*4)
	if err != nil {
		return nil, err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM hahacode_browser_legacy_file_refs f USING (
		SELECT f.user_id,f.conversation_id,f.local_version_id FROM hahacode_browser_legacy_file_refs f
		JOIN users u ON u.id=f.user_id WHERE u.deleted_at IS NOT NULL LIMIT $1
	) expired WHERE (f.user_id,f.conversation_id,f.local_version_id)=(expired.user_id,expired.conversation_id,expired.local_version_id)`, limit*4)
	if err != nil {
		return nil, err
	}
	// Metadata-only tombstones do not need an object-storage request. Collect
	// them in a separate bounded batch so they cannot starve file deletions.
	_, err = r.db.ExecContext(ctx, `DELETE FROM office_resources r USING (
 SELECT r.id FROM office_resources r JOIN users u ON u.id=r.user_id
 WHERE (u.deleted_at IS NOT NULL OR r.deleted_at IS NOT NULL OR (r.latest_version_id IS NULL AND r.created_at<NOW()-INTERVAL '1 hour'))
 AND NOT EXISTS(SELECT 1 FROM office_resource_versions v WHERE v.resource_id=r.id)
 ORDER BY r.created_at,r.id LIMIT $1 FOR UPDATE OF r SKIP LOCKED
 ) stale WHERE r.id=stale.id
 AND NOT EXISTS(SELECT 1 FROM office_resource_versions v WHERE v.resource_id=r.id)`, limit*4)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT r.user_id,r.id::text FROM office_resources r JOIN users u ON u.id=r.user_id WHERE
 (u.deleted_at IS NOT NULL OR r.deleted_at IS NOT NULL OR (r.latest_version_id IS NULL AND r.created_at<NOW()-INTERVAL '1 hour'))
 AND NOT EXISTS(SELECT 1 FROM office_resource_refs f JOIN office_resource_versions v ON v.id=f.version_id WHERE v.resource_id=r.id)
 AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.resource_id=r.id)
 AND NOT EXISTS(SELECT 1 FROM hahacode_browser_legacy_file_refs f WHERE f.resource_id=r.id)
 AND EXISTS(SELECT 1 FROM office_resource_versions v WHERE v.resource_id=r.id AND v.state<>'deleting')
 ORDER BY r.created_at,r.id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		user int64
		id   string
	}
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err = rows.Scan(&c.user, &c.id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		candidates = append(candidates, c)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	result := []service.OfficeResourceCleanup{}
	for _, c := range candidates {
		tx, e := r.db.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		if e = officeLockUser(ctx, tx, c.user); e != nil {
			_ = tx.Rollback()
			return nil, e
		}
		var eligible bool
		e = tx.QueryRowContext(ctx, `SELECT (u.deleted_at IS NOT NULL OR r.deleted_at IS NOT NULL OR (r.latest_version_id IS NULL AND r.created_at<NOW()-INTERVAL '1 hour'))
		 AND NOT EXISTS(SELECT 1 FROM office_resource_refs f JOIN office_resource_versions v ON v.id=f.version_id WHERE v.resource_id=r.id)
		 AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.resource_id=r.id)
		 AND NOT EXISTS(SELECT 1 FROM hahacode_browser_legacy_file_refs f WHERE f.resource_id=r.id)
		 FROM office_resources r JOIN users u ON u.id=r.user_id WHERE r.user_id=$1 AND r.id=$2 FOR UPDATE OF r`, c.user, c.id).Scan(&eligible)
		if e == sql.ErrNoRows {
			_ = tx.Rollback()
			continue
		}
		if e != nil {
			_ = tx.Rollback()
			return nil, e
		}
		if !eligible {
			_ = tx.Rollback()
			continue
		}
		_, e = tx.ExecContext(ctx, `UPDATE office_resources SET deleted_at=COALESCE(deleted_at,NOW()) WHERE id=$1`, c.id)
		if e != nil {
			_ = tx.Rollback()
			return nil, e
		}
		_, e = tx.ExecContext(ctx, `UPDATE office_resource_versions SET state='deleting',updated_at=NOW(),
			cleanup_not_before=CASE WHEN preview_key='' AND mime='application/vnd.openxmlformats-officedocument.wordprocessingml.document'
				THEN GREATEST(cleanup_not_before,clock_timestamp()+INTERVAL '5 minutes')
				WHEN state='pending' THEN GREATEST(cleanup_not_before,updated_at+INTERVAL '5 minutes')
				ELSE cleanup_not_before END WHERE resource_id=$1 AND state<>'deleting'`, c.id)
		if e != nil {
			_ = tx.Rollback()
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
	}
	if err := r.releaseStaleNativeDeliveries(ctx, limit); err != nil {
		return nil, err
	}
	// A cancelled/stale publication into an otherwise live resource is safe to
	// discard. No ready version ever points to a pending parent.
	_, err = r.db.ExecContext(ctx, `UPDATE office_resource_versions v SET state='deleting',updated_at=NOW()
		WHERE state='pending' AND updated_at<NOW()-INTERVAL '1 hour'
		AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.cloud_version_id=v.id)`)
	if err != nil {
		return nil, err
	}
	more, err := r.db.QueryContext(ctx, `SELECT v.id::text,v.user_id,v.storage_endpoint,v.storage_region,v.storage_bucket,
		v.object_key,v.preview_key,v.mime FROM office_resource_versions v
		WHERE v.state='deleting' AND v.cleanup_not_before<=clock_timestamp()
		AND NOT EXISTS(SELECT 1 FROM office_resource_refs f WHERE f.version_id=v.id)
		AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.cloud_version_id=v.id)
		AND NOT EXISTS(SELECT 1 FROM hahacode_browser_legacy_file_refs f WHERE f.cloud_version_id=v.id)
		AND NOT EXISTS(SELECT 1 FROM office_resource_versions child WHERE child.parent_version_id=v.id)
		ORDER BY v.updated_at,v.id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	for more.Next() {
		v := service.OfficeResourceCleanup{Kind: "version"}
		var key, preview, mime string
		if err = more.Scan(&v.ID, &v.UserID, &v.Endpoint, &v.Region, &v.Bucket, &key, &preview, &mime); err != nil {
			_ = more.Close()
			return nil, err
		}
		v.Keys = []string{key}
		if preview != "" {
			v.Keys = append(v.Keys, preview)
		}
		if mime == "application/vnd.openxmlformats-officedocument.wordprocessingml.document" {
			// A print preview upload can succeed before its metadata commits.
			print := path.Join(path.Dir(key), "print.pdf")
			if preview != print {
				v.Keys = append(v.Keys, print)
			}
		}
		result = append(result, v)
	}
	err = more.Err()
	_ = more.Close()
	if err != nil {
		return nil, err
	}
	// All snapshots of an unfinished/uncertain run stay immutable and available
	// for checkpoint recovery. After termination, a seven-day grace period applies.
	_, err = r.db.ExecContext(ctx, `UPDATE office_workspace_snapshots s SET state='deleting',updated_at=NOW() FROM office_agent_runs r,users u WHERE r.id=s.run_id AND u.id=s.user_id AND (u.deleted_at IS NOT NULL OR (r.finished_at<NOW()-INTERVAL '7 days' AND r.status IN('completed','partially_completed','failed','cancelled'))) AND s.state<>'deleting'`)
	if err != nil {
		return nil, err
	}
	snaps, err := r.db.QueryContext(ctx, `SELECT id::text,user_id,storage_endpoint,storage_region,storage_bucket,object_key FROM office_workspace_snapshots WHERE state='deleting' AND cleanup_not_before<=clock_timestamp() ORDER BY created_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = snaps.Close() }()
	for snaps.Next() {
		v := service.OfficeResourceCleanup{Kind: "snapshot"}
		var key string
		if err = snaps.Scan(&v.ID, &v.UserID, &v.Endpoint, &v.Region, &v.Bucket, &key); err != nil {
			return nil, err
		}
		v.Keys = []string{key}
		result = append(result, v)
	}
	return result, snaps.Err()
}

func (r *officeResourcesRepository) releaseStaleNativeDeliveries(ctx context.Context, limit int) error {
	rows, err := r.db.QueryContext(ctx, `SELECT v.user_id,v.id::text FROM office_resource_versions v
		WHERE v.state='pending' AND v.updated_at<NOW()-INTERVAL '1 hour'
		AND EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.cloud_version_id=v.id)
		ORDER BY v.updated_at,v.id LIMIT $1`, limit)
	if err != nil {
		return err
	}
	type pendingDelivery struct {
		owner   int64
		version string
	}
	var pending []pendingDelivery
	for rows.Next() {
		var item pendingDelivery
		if err := rows.Scan(&item.owner, &item.version); err != nil {
			_ = rows.Close()
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range pending {
		if err := r.releaseStaleNativeDelivery(ctx, item.owner, item.version); err != nil {
			return err
		}
	}
	return nil
}

func (r *officeResourcesRepository) releaseStaleNativeDelivery(ctx context.Context, userID int64, versionID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return err
	}
	// The owner lock and updated_at recheck protect an upload retried after
	// candidate selection. Preserve the manifest so the original browser may
	// submit its bytes again if it still has them.
	_, err = tx.ExecContext(ctx, `WITH expired AS (
		UPDATE office_resource_versions SET state='deleting',updated_at=NOW(),
			publication_id='expired:' || id::text
		WHERE user_id=$1 AND id=$2 AND state='pending' AND updated_at<NOW()-INTERVAL '1 hour'
		RETURNING id
	)
	UPDATE hahacode_browser_conversation_file_refs f SET resource_id=NULL,cloud_version_id=NULL
	FROM expired WHERE f.user_id=$1 AND f.cloud_version_id=expired.id`, userID, versionID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *officeResourcesRepository) FinalizeCleanup(ctx context.Context, item service.OfficeResourceCleanup) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = officeLockUser(ctx, tx, item.UserID); err != nil {
		return err
	}
	switch item.Kind {
	case "snapshot":
		_, err = tx.ExecContext(ctx, `DELETE FROM office_workspace_snapshots WHERE id=$1 AND user_id=$2 AND state='deleting'`, item.ID, item.UserID)
	case "version":
		// Child versions are removed first; an interrupted pass is retryable.
		_, err = tx.ExecContext(ctx, `DELETE FROM office_resource_versions v WHERE v.id=$1 AND v.user_id=$2 AND v.state='deleting'
			AND NOT EXISTS(SELECT 1 FROM office_resource_refs f WHERE f.version_id=v.id)
			AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.cloud_version_id=v.id)
			AND NOT EXISTS(SELECT 1 FROM hahacode_browser_legacy_file_refs f WHERE f.cloud_version_id=v.id)
			AND NOT EXISTS(SELECT 1 FROM office_resource_versions child WHERE child.parent_version_id=v.id)`, item.ID, item.UserID)
		if err == nil {
			_, err = tx.ExecContext(ctx, `DELETE FROM office_resources r WHERE r.user_id=$1 AND NOT EXISTS(SELECT 1 FROM office_resource_versions v WHERE v.resource_id=r.id)`, item.UserID)
		}
	default:
		return service.ErrOfficeInvalid
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
