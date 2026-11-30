package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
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
	revoked, err := nativeFileRevoked(ctx, tx, userID, input.VersionID, input.CloudVersionID)
	if err != nil {
		return result, err
	}
	if revoked {
		return result, service.ErrNativeConversationFileRevoked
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
		if err := readNativeTurnFiles(ctx, tx, userID, &prior); err != nil {
			return result, err
		}
		for _, file := range prior.Files {
			if file.VersionID == input.VersionID {
				prior.Files = []service.NativeConversationFile{file}
				break
			}
		}
		return prior, tx.Commit()
	}

	var existingResource, existingVersion sql.NullString
	var file service.NativeConversationFile
	err = tx.QueryRowContext(ctx, `SELECT f.resource_id::text,f.cloud_version_id::text,v.name,v.mime,v.byte_size,v.sha256,COALESCE(v.parent_version_id::text,''),
		COALESCE(item->>'source',CASE WHEN r.source='generated' THEN 'generated' ELSE 'upload' END)
		FROM hahacode_browser_conversation_file_refs f
		JOIN hahacode_browser_conversation_changes c ON c.user_id=f.user_id AND c.conversation_id=f.conversation_id AND c.turn_id=f.turn_id AND c.kind='turn'
		JOIN LATERAL jsonb_array_elements(c.payload->'files') item ON item->>'version_id'=f.local_version_id::text
		JOIN office_resource_versions v ON v.user_id=f.user_id AND v.id=$5 AND v.resource_id=$6
		JOIN office_resources r ON r.user_id=f.user_id AND r.id=v.resource_id
		WHERE f.user_id=$1 AND f.conversation_id=$2 AND f.turn_id=$3 AND f.local_version_id=$4
		AND r.deleted_at IS NULL AND v.state='ready' AND v.byte_size=f.byte_size AND v.sha256=f.sha256
		AND (NOT r.hahacode_delivery OR f.cloud_version_id=v.id)`, userID, id, input.TurnID, input.VersionID, input.CloudVersionID, input.ResourceID).
		Scan(&existingResource, &existingVersion, &file.Name, &file.MIME, &file.Bytes, &file.SHA256, &file.ParentVersionID, &file.Source)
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
		return service.NativeConversationMutation{Conversation: record, Revision: readyRevision, TurnID: input.TurnID, Files: []service.NativeConversationFile{file}}, tx.Commit()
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
	result = service.NativeConversationMutation{Conversation: record, Revision: record.Revision, TurnID: input.TurnID, Files: []service.NativeConversationFile{file}}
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
	revoked, err := nativeFileRevoked(ctx, tx, in.UserID, delivery.LocalVersionID, "")
	if err != nil {
		return nil, err
	}
	if revoked {
		return nil, service.ErrOfficeResourceRevoked
	}
	var cloudVersion sql.NullString
	var hash string
	var size int64
	err = tx.QueryRowContext(ctx, `SELECT f.cloud_version_id::text, f.sha256, f.byte_size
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
		existing, err := scanOfficeResource(tx.QueryRowContext(ctx, `SELECT `+officeResourceColumns+`
			FROM hahacode_browser_conversation_file_refs f
			JOIN office_resource_versions v ON v.user_id=f.user_id AND v.id=f.cloud_version_id AND v.state='ready'
			JOIN office_resources r ON r.user_id=v.user_id AND r.id=v.resource_id AND r.deleted_at IS NULL
			WHERE f.user_id=$1 AND f.local_version_id=$2 AND f.sha256=$3 AND f.byte_size=$4 AND v.name=$5 AND v.mime=$6
			AND v.storage_endpoint=$7 AND v.storage_region=$8 AND v.storage_bucket=$9
			ORDER BY v.created_at DESC,v.id DESC LIMIT 1`,
			in.UserID, delivery.LocalVersionID, in.SHA256, in.Bytes, in.Name, in.MIME, in.Endpoint, in.Region, in.Bucket))
		if errors.Is(err, service.ErrOfficeNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE hahacode_browser_conversation_file_refs SET resource_id=$5,cloud_version_id=$6
			WHERE user_id=$1 AND conversation_id=$2 AND turn_id=$3 AND local_version_id=$4`,
			in.UserID, delivery.ConversationID, delivery.TurnID, delivery.LocalVersionID, existing.ID, existing.VersionID)
		return existing, err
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
	if existing.State == "pending" {
		if _, err := tx.ExecContext(ctx, `UPDATE office_resource_versions SET updated_at=NOW()
			WHERE user_id=$1 AND id=$2`, in.UserID, existing.VersionID); err != nil {
			return nil, err
		}
	}
	return existing, nil
}

func resolveNativeDeliveryVersion(ctx context.Context, tx *sql.Tx, in *service.OfficeResource) error {
	delivery := in.Delivery
	var source string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(item->>'source','upload')
		FROM hahacode_browser_conversation_changes c
		CROSS JOIN LATERAL jsonb_array_elements(c.payload->'files') item
		WHERE c.user_id=$1 AND c.conversation_id=$2 AND c.turn_id=$3 AND c.kind='turn'
			AND item->>'version_id'=$4::text`, in.UserID, delivery.ConversationID, delivery.TurnID, delivery.LocalVersionID).Scan(&source)
	if err != nil {
		return officeDBError(err)
	}
	in.Source = source
	if source != "generated" {
		return nil
	}
	var parentID, resourceID string
	err = tx.QueryRowContext(ctx, `WITH child AS (
		SELECT (item->>'parent_version_id')::uuid AS parent_id,(item->>'parent_local_version_id')::uuid AS parent_local_id
		FROM hahacode_browser_conversation_changes c
		CROSS JOIN LATERAL jsonb_array_elements(c.payload->'files') item
		WHERE c.user_id=$1 AND c.conversation_id=$2 AND c.turn_id=$3 AND c.kind='turn'
			AND item->>'version_id'=$4::text
	)
	SELECT v.id::text,r.id::text FROM child
	JOIN office_resource_versions v ON v.user_id=$1 AND v.state='ready'
	JOIN office_resources r ON r.user_id=v.user_id AND r.id=v.resource_id AND r.latest_version_id=v.id
	WHERE r.deleted_at IS NULL
	AND (v.id=child.parent_id OR (child.parent_id IS NULL AND EXISTS (
		SELECT 1 FROM hahacode_browser_conversation_file_refs f
		WHERE f.user_id=v.user_id AND f.cloud_version_id=v.id AND f.local_version_id=child.parent_local_id)))
	AND NOT EXISTS (SELECT 1 FROM office_resource_versions pending
		WHERE pending.user_id=v.user_id AND pending.resource_id=r.id AND pending.state='pending')
	ORDER BY v.created_at DESC,v.id DESC LIMIT 1`, in.UserID, delivery.ConversationID, delivery.TurnID, delivery.LocalVersionID).
		Scan(&parentID, &resourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	in.ID, in.ParentVersionID = resourceID, parentID
	return nil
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
	legacy, err := tx.QueryContext(ctx, `DELETE FROM hahacode_browser_legacy_file_refs
		WHERE user_id=$1 AND conversation_id=$2 RETURNING resource_id::text`, userID, conversationID)
	if err != nil {
		return err
	}
	defer func() { _ = legacy.Close() }()
	for legacy.Next() {
		var id string
		if err := legacy.Scan(&id); err != nil {
			return err
		}
		ids[id] = struct{}{}
	}
	if err := legacy.Err(); err != nil {
		return err
	}
	for id := range ids {
		_, err = tx.ExecContext(ctx, `UPDATE office_resources r SET deleted_at=COALESCE(deleted_at,NOW())
			WHERE r.user_id=$1 AND r.id=$2 AND NOT r.in_library
			AND NOT EXISTS(SELECT 1 FROM hahacode_browser_conversation_file_refs f WHERE f.resource_id=r.id)
			AND NOT EXISTS(SELECT 1 FROM hahacode_browser_legacy_file_refs f WHERE f.resource_id=r.id)
			AND NOT EXISTS(SELECT 1 FROM office_resource_refs f JOIN office_resource_versions v ON v.id=f.version_id
				JOIN office_agent_conversations c ON c.user_id=f.user_id AND c.id=f.conversation_id
				WHERE v.resource_id=r.id AND c.deleted_at IS NULL)`, userID, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func nativeFileRevoked(ctx context.Context, tx *sql.Tx, userID int64, local, cloud string) (bool, error) {
	var revoked bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hahacode_browser_revoked_file_versions
		WHERE user_id=$1 AND version_id IN ($2::uuid,NULLIF($3,'')::uuid))`, userID, local, cloud).Scan(&revoked)
	return revoked, err
}

func setNativeLegacyFileRefs(ctx context.Context, tx *sql.Tx, userID int64, id string, files []service.NativeConversationFile) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM hahacode_browser_legacy_file_refs WHERE user_id=$1 AND conversation_id=$2`, userID, id); err != nil {
		return err
	}
	for _, file := range files {
		if file.State != "synced" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_legacy_file_refs
			(user_id,conversation_id,local_version_id,resource_id,cloud_version_id) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (user_id,conversation_id,local_version_id) DO NOTHING`,
			userID, id, file.VersionID, file.ResourceID, file.CloudVersionID); err != nil {
			return err
		}
	}
	return nil
}

func projectLegacyRevocations(ctx context.Context, source interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, userID int64, snapshot *service.NativeConversationSnapshot) error {
	if len(snapshot.Files) == 0 {
		return nil
	}
	ids := make([]string, 0, len(snapshot.Files)*2)
	for _, file := range snapshot.Files {
		ids = append(ids, file.VersionID)
		if file.CloudVersionID != "" {
			ids = append(ids, file.CloudVersionID)
		}
	}
	rows, err := source.QueryContext(ctx, `SELECT version_id::text,COALESCE(resource_id::text,'')
		FROM hahacode_browser_revoked_file_versions WHERE user_id=$1 AND version_id=ANY($2::uuid[])`, userID, pq.Array(ids))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	revoked := make(map[string]string)
	for rows.Next() {
		var version, resource string
		if err := rows.Scan(&version, &resource); err != nil {
			return err
		}
		revoked[version] = resource
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range snapshot.Files {
		file := &snapshot.Files[i]
		resource, removed := revoked[file.VersionID]
		if !removed {
			resource, removed = revoked[file.CloudVersionID]
		}
		if removed {
			file.State, file.ResourceID, file.CloudVersionID, file.SHA256, file.Bytes = "revoked", resource, "", "", 0
			file.ParentVersionID, file.ParentLocalVersionID = "", ""
		}
	}
	return nil
}

func normalizeNativeTurnFiles(ctx context.Context, tx *sql.Tx, userID int64, files []service.NativeConversationFile) error {
	for index := range files {
		file := &files[index]
		var removedResource string
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(resource_id::text,'')
			FROM hahacode_browser_revoked_file_versions
			WHERE user_id=$1 AND version_id IN ($2::uuid,NULLIF($3,'')::uuid)
			ORDER BY resource_id NULLS LAST LIMIT 1`, userID, file.VersionID, file.CloudVersionID).Scan(&removedResource)
		if err == nil {
			file.State, file.ResourceID, file.CloudVersionID, file.SHA256, file.Bytes = "revoked", removedResource, "", "", 0
			file.ParentVersionID, file.ParentLocalVersionID = "", ""
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if file.State == "revoked" {
			return service.ErrNativeConversationInvalid
		}
		if file.State != "synced" {
			continue
		}
		var hash string
		var size int64
		var parentID string
		err = tx.QueryRowContext(ctx, `SELECT v.sha256,v.byte_size,COALESCE(v.parent_version_id::text,'') FROM office_resource_versions v
			JOIN office_resources r ON r.user_id=v.user_id AND r.id=v.resource_id
			WHERE v.user_id=$1 AND r.id=$2 AND v.id=$3 AND v.state='ready' AND r.deleted_at IS NULL`,
			userID, file.ResourceID, file.CloudVersionID).Scan(&hash, &size, &parentID)
		if errors.Is(err, sql.ErrNoRows) {
			file.State, file.ResourceID, file.CloudVersionID = "pending", "", ""
			continue
		}
		if err != nil {
			return err
		}
		if hash != file.SHA256 || size != file.Bytes {
			return service.ErrNativeConversationInvalid
		}
		file.ParentVersionID, file.ParentLocalVersionID = parentID, ""
	}
	return nil
}

func readNativeTurnFiles(ctx context.Context, tx *sql.Tx, userID int64, result *service.NativeConversationMutation) error {
	rows, err := tx.QueryContext(ctx, `SELECT kind,CASE WHEN kind='turn' THEN payload->'files' ELSE payload END
		FROM hahacode_browser_conversation_changes
		WHERE user_id=$1 AND conversation_id=$2 AND turn_id=$3 AND kind IN ('turn','files')
		ORDER BY revision`, userID, result.Conversation.ID, result.TurnID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind string
		var payload []byte
		if err := rows.Scan(&kind, &payload); err != nil {
			return err
		}
		var files []service.NativeConversationFile
		if len(payload) == 0 {
			continue
		}
		if err := json.Unmarshal(payload, &files); err != nil {
			return err
		}
		if kind == "turn" {
			result.Files = files
			continue
		}
		for _, file := range files {
			for i := range result.Files {
				if result.Files[i].VersionID == file.VersionID {
					result.Files[i] = file
					break
				}
			}
		}
	}
	return rows.Err()
}

// Publish unavailable manifests before dropping references so cached clients
// learn about deletion on their next sync while conversation text remains.
func revokeNativeConversationResource(ctx context.Context, tx *sql.Tx, userID int64, resourceID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT f.conversation_id::text,f.turn_id::text,
		f.local_version_id::text,item->>'name',item->>'mime',COALESCE(item->>'source','')
		FROM hahacode_browser_conversation_file_refs f
		JOIN hahacode_browser_conversation_changes change ON change.user_id=f.user_id AND change.conversation_id=f.conversation_id
			AND change.turn_id=f.turn_id AND change.kind='turn'
		JOIN LATERAL jsonb_array_elements(change.payload->'files') item ON item->>'version_id'=f.local_version_id::text
		WHERE f.user_id=$1 AND f.resource_id=$2
		ORDER BY f.conversation_id,f.turn_id,f.local_version_id`, userID, resourceID)
	if err != nil {
		return err
	}
	type turnFiles struct {
		conversationID string
		turnID         string
		files          []service.NativeConversationFile
	}
	var affected []turnFiles
	for rows.Next() {
		var conversationID, turnID string
		file := service.NativeConversationFile{State: "revoked", ResourceID: resourceID}
		if err := rows.Scan(&conversationID, &turnID, &file.VersionID, &file.Name, &file.MIME, &file.Source); err != nil {
			_ = rows.Close()
			return err
		}
		if len(affected) == 0 || affected[len(affected)-1].conversationID != conversationID || affected[len(affected)-1].turnID != turnID {
			affected = append(affected, turnFiles{conversationID: conversationID, turnID: turnID})
		}
		affected[len(affected)-1].files = append(affected[len(affected)-1].files, file)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range affected {
		payload, err := json.Marshal(item.files)
		if err != nil {
			return err
		}
		record, err := scanNativeConversation(tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations
			SET revision=revision+1,history_bytes=history_bytes+$3,updated_at=NOW()
			WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL RETURNING `+nativeConversationMetadataColumns,
			userID, item.conversationID, len(payload)), false)
		if err != nil {
			return err
		}
		if err := insertNativeConversationChange(ctx, tx, userID, record, "files", item.turnID, payload); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM hahacode_browser_conversation_file_refs
		WHERE user_id=$1 AND resource_id=$2`, userID, resourceID); err != nil {
		return err
	}
	return revokeLegacyNativeConversationResource(ctx, tx, userID, resourceID)
}

func revokeLegacyNativeConversationResource(ctx context.Context, tx *sql.Tx, userID int64, resourceID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT c.id::text FROM hahacode_browser_legacy_file_refs f
		JOIN hahacode_browser_conversations c ON c.user_id=f.user_id AND c.id=f.conversation_id
		WHERE f.user_id=$1 AND f.resource_id=$2 AND c.deleted_at IS NULL`, userID, resourceID)
	if err != nil {
		return err
	}
	var sessions []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		sessions = append(sessions, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range sessions {
		var revision int64
		var syncVersion int
		err := tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations SET
			revision=revision+1,history_bytes=history_bytes+2,updated_at=NOW()
			WHERE user_id=$1 AND id=$2 RETURNING revision,sync_version`, userID, id).Scan(&revision, &syncVersion)
		if err != nil {
			return err
		}
		if syncVersion == 2 {
			// A normal revision reaches clients even when a V1 snapshot is
			// already cached. Changes carries the newly projected legacy files.
			if _, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_conversation_changes
				(user_id,conversation_id,revision,kind,turn_id,payload,head_turn_id,context_version)
				SELECT user_id,id,$3,'files',id,'[]',head_turn_id,context_version
				FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id, revision); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM hahacode_browser_legacy_file_refs
		WHERE user_id=$1 AND resource_id=$2`, userID, resourceID)
	return err
}

func retainNativeConversationResources(ctx context.Context, tx *sql.Tx, userID int64, conversationID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE office_resources r SET in_library=TRUE,library_hidden=FALSE
		WHERE r.user_id=$1 AND r.deleted_at IS NULL AND (EXISTS (
			SELECT 1 FROM hahacode_browser_conversation_file_refs f
			JOIN office_resource_versions v ON v.user_id=f.user_id AND v.id=f.cloud_version_id AND v.state='ready'
			WHERE f.user_id=r.user_id AND f.resource_id=r.id AND f.conversation_id=$2)
		OR EXISTS (SELECT 1 FROM hahacode_browser_legacy_file_refs f
			WHERE f.user_id=r.user_id AND f.resource_id=r.id AND f.conversation_id=$2))`, userID, conversationID)
	return err
}

func (r *nativeConversationSyncRepository) DeletePreview(ctx context.Context, userID int64, id string) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT resource.id)
		FROM hahacode_browser_conversations c
		LEFT JOIN LATERAL (
			SELECT user_id,resource_id,cloud_version_id FROM hahacode_browser_conversation_file_refs
			WHERE user_id=c.user_id AND conversation_id=c.id
			UNION SELECT user_id,resource_id,cloud_version_id FROM hahacode_browser_legacy_file_refs
			WHERE user_id=c.user_id AND conversation_id=c.id
		) f ON TRUE
		LEFT JOIN office_resources resource ON resource.user_id=f.user_id AND resource.id=f.resource_id
			AND NOT resource.in_library AND resource.deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM hahacode_browser_conversation_file_refs other
				WHERE other.user_id=c.user_id AND other.resource_id=resource.id AND other.conversation_id<>c.id)
			AND NOT EXISTS (SELECT 1 FROM hahacode_browser_legacy_file_refs other
				WHERE other.user_id=c.user_id AND other.resource_id=resource.id AND other.conversation_id<>c.id)
			AND NOT EXISTS (SELECT 1 FROM office_resource_refs other
				JOIN office_resource_versions v ON v.id=other.version_id AND v.resource_id=resource.id
				JOIN office_agent_conversations old ON old.id=other.conversation_id AND old.user_id=other.user_id
				WHERE other.user_id=c.user_id AND old.deleted_at IS NULL)
			AND EXISTS (SELECT 1 FROM office_resource_versions v
				WHERE v.user_id=c.user_id AND v.id=f.cloud_version_id AND v.state='ready')
		WHERE c.user_id=$1 AND c.id=$2 AND c.deleted_at IS NULL GROUP BY c.id`, userID, id).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrNativeConversationNotFound
	}
	return count, err
}
