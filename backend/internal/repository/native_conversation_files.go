package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *nativeConversationSyncRepository) NativeConversationFileReady(ctx context.Context, userID int64, id string, input service.NativeConversationFileReady) (service.NativeConversationMutation, error) {
	var result service.NativeConversationMutation
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = officeLockUser(ctx, tx, userID); err != nil {
		return result, err
	}
	if err = officeRequireActiveUser(ctx, tx, userID); err != nil {
		return result, err
	}
	record, err := lockNativeConversation(ctx, tx, userID, id)
	if err != nil {
		return result, err
	}
	if record.Deleted {
		return result, service.ErrNativeConversationNotFound
	}
	digest, err := nativeMutationDigest("file-ready", input)
	if err != nil {
		return result, err
	}
	if prior, conflict, found, err := lookupNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest); err != nil {
		return result, err
	} else if conflict {
		return result, service.ErrNativeConversationOperationConflict
	} else if found {
		return prior, tx.Commit()
	}

	var existingResource, existingVersion sql.NullString
	var file service.NativeConversationFile
	err = tx.QueryRowContext(ctx, `SELECT f.resource_id::text,f.cloud_version_id::text,v.name,v.mime,v.byte_size,v.sha256,
		COALESCE(item->>'source',CASE WHEN r.source='generated' THEN 'generated' ELSE 'upload' END)
		FROM hahacode_browser_conversation_file_refs f
		JOIN hahacode_browser_conversation_changes c ON c.user_id=f.user_id AND c.conversation_id=f.conversation_id AND c.turn_id=f.turn_id AND c.kind='turn'
		JOIN LATERAL jsonb_array_elements(c.payload->'files') item ON item->>'version_id'=f.local_version_id::text
		JOIN office_resource_versions v ON v.user_id=f.user_id AND v.id=$5 AND v.resource_id=$6
		JOIN office_resources r ON r.user_id=f.user_id AND r.id=v.resource_id
		WHERE f.user_id=$1 AND f.conversation_id=$2 AND f.turn_id=$3 AND f.local_version_id=$4
		AND r.deleted_at IS NULL AND v.state='ready' AND v.byte_size=f.byte_size AND v.sha256=f.sha256
		AND (NOT r.hahacode_delivery OR f.cloud_version_id=v.id)`, userID, id, input.TurnID, input.VersionID, input.CloudVersionID, input.ResourceID).
		Scan(&existingResource, &existingVersion, &file.Name, &file.MIME, &file.Bytes, &file.SHA256, &file.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return result, service.ErrNativeConversationInvalid
	}
	if err != nil {
		return result, err
	}
	if input.SHA256 != file.SHA256 || input.Bytes != file.Bytes || (existingVersion.Valid && (existingVersion.String != input.CloudVersionID || existingResource.String != input.ResourceID)) {
		return result, service.ErrNativeConversationOperationConflict
	}
	file.VersionID, file.State = input.VersionID, "synced"
	file.ResourceID, file.CloudVersionID = input.ResourceID, input.CloudVersionID
	var readyRevision int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM hahacode_browser_conversation_changes
		WHERE user_id=$1 AND conversation_id=$2 AND turn_id=$3 AND
		((kind='files' AND payload @> jsonb_build_array(jsonb_build_object('version_id',$4::text,'cloud_version_id',$5::text))) OR
		 (kind='turn' AND payload->'files' @> jsonb_build_array(jsonb_build_object('version_id',$4::text,'cloud_version_id',$5::text))))
		ORDER BY revision DESC LIMIT 1`, userID, id, input.TurnID, input.VersionID, input.CloudVersionID).Scan(&readyRevision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	if readyRevision != 0 {
		// The immutable version is already visible. Confirming it again cannot
		// add a second metadata event or require additional quota.
		return service.NativeConversationMutation{Conversation: record, Revision: readyRevision, TurnID: input.TurnID}, tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, `UPDATE hahacode_browser_conversation_file_refs SET resource_id=$5,cloud_version_id=$6
		WHERE user_id=$1 AND conversation_id=$2 AND turn_id=$3 AND local_version_id=$4`, userID, id, input.TurnID, input.VersionID, input.ResourceID, input.CloudVersionID); err != nil {
		return result, err
	}
	payload, err := json.Marshal([]service.NativeConversationFile{file})
	if err != nil {
		return result, err
	}
	// Allow files reserved before the limit to finish. Each manifest owns at
	// most one bounded confirmation per local version, counted below.
	if err = tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations SET revision=revision+1,updated_at=NOW(),history_bytes=history_bytes+$3
		WHERE user_id=$1 AND id=$2 RETURNING revision,updated_at`, userID, id, len(payload)).Scan(&record.Revision, &record.UpdatedAt); err != nil {
		return result, err
	}
	if err = insertNativeConversationChange(ctx, tx, userID, record, "files", input.TurnID, payload); err != nil {
		return result, err
	}
	result = service.NativeConversationMutation{Conversation: record, Revision: record.Revision, TurnID: input.TurnID}
	if err = recordNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest, result); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// Reservation and conversation deletion share the office storage owner lock.
// Pinning the pending version before writing object bytes gives cleanup a
// durable target even if the browser never receives the upload response.
func findNativeDeliveryResource(ctx context.Context, tx *sql.Tx, in service.OfficeResource) (*service.OfficeResource, error) {
	delivery := in.Delivery
	var cloudVersion sql.NullString
	var hash string
	var size int64
	err := tx.QueryRowContext(ctx, `SELECT f.cloud_version_id::text, f.sha256, f.byte_size
		FROM hahacode_browser_conversation_file_refs f JOIN hahacode_browser_conversations c
		ON c.user_id=f.user_id AND c.id=f.conversation_id
		WHERE f.user_id=$1 AND f.conversation_id=$2 AND f.turn_id=$3 AND f.local_version_id=$4 AND c.deleted_at IS NULL`,
		in.UserID, delivery.ConversationID, delivery.TurnID, delivery.LocalVersionID).Scan(&cloudVersion, &hash, &size)
	if err != nil {
		return nil, officeDBError(err)
	}
	if hash != in.SHA256 || size != in.Bytes {
		return nil, service.ErrOfficeConflict
	}
	if !cloudVersion.Valid {
		return nil, nil
	}
	existing, err := scanOfficeResource(tx.QueryRowContext(ctx, `SELECT `+officeResourceColumns+`
		FROM office_resource_versions v JOIN office_resources r ON r.id=v.resource_id
		WHERE v.user_id=$1 AND v.id=$2 AND r.deleted_at IS NULL`, in.UserID, cloudVersion.String))
	if err != nil {
		return nil, err
	}
	if existing.Name != in.Name || existing.MIME != in.MIME || existing.State == "deleting" {
		return nil, service.ErrOfficeConflict
	}
	return existing, nil
}

func trashUnreferencedNativeConversationResources(ctx context.Context, tx *sql.Tx, userID int64, conversationID string) error {
	rows, err := tx.QueryContext(ctx, `DELETE FROM hahacode_browser_conversation_file_refs
		WHERE user_id=$1 AND conversation_id=$2 RETURNING resource_id::text`, userID, conversationID)
	if err != nil {
		return err
	}
	ids := make(map[string]struct{})
	for rows.Next() {
		var id sql.NullString
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		if id.Valid {
			ids[id.String] = struct{}{}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for id := range ids {
		_, err = tx.ExecContext(ctx, `UPDATE office_resources r SET deleted_at=COALESCE(deleted_at,NOW())
			WHERE r.user_id=$1 AND r.id=$2 AND r.hahacode_delivery
			AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.resource_id=r.id)
			AND NOT EXISTS(SELECT 1 FROM office_resource_refs f JOIN office_resource_versions v ON v.id=f.version_id
				JOIN office_agent_conversations c ON c.user_id=f.user_id AND c.id=f.conversation_id
				WHERE v.resource_id=r.id AND c.deleted_at IS NULL)`, userID, id)
		if err != nil {
			return err
		}
	}
	return nil
}
