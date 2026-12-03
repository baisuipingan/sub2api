package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

const (
	nativeConversationPageBytes     = 1 << 20
	nativeConversationMaxBytes      = 64 << 20
	nativeConversationOwnerMaxBytes = 256 << 20
	nativeConversationMaxRevisions  = 100_000
)

func (r *nativeConversationSyncRepository) GetNativeConversationSummary(ctx context.Context, userID int64, id string) (service.NativeConversationRecord, error) {
	if userID <= 0 || !validNativeConversationID(id) {
		return service.NativeConversationRecord{}, service.ErrNativeConversationNotFound
	}
	return scanNativeConversation(r.db.QueryRowContext(ctx, `SELECT `+nativeConversationMetadataColumns+
		` FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id), false)
}

func lockNativeConversation(ctx context.Context, tx *sql.Tx, userID int64, id string) (service.NativeConversationRecord, error) {
	return scanNativeConversation(tx.QueryRowContext(ctx, `SELECT `+nativeConversationMetadataColumns+
		` FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2 FOR UPDATE`, userID, id), false)
}

func (r *nativeConversationSyncRepository) NativeConversationChanges(ctx context.Context, userID int64, id string, query service.NativeConversationChangeQuery) (service.NativeConversationChanges, error) {
	result := service.NativeConversationChanges{Changes: []service.NativeConversationChange{}}
	if userID <= 0 || !validNativeConversationID(id) || query.Limit < 1 || query.Limit > 50 {
		return result, service.ErrNativeConversationInvalid
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()
	result.Conversation, err = scanNativeConversation(tx.QueryRowContext(ctx, `SELECT `+nativeConversationMetadataColumns+
		` FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id), false)
	if err != nil {
		return result, err
	}
	if result.Conversation.Deleted {
		return result, tx.Commit()
	}
	through := result.Conversation.Revision
	if query.Through > 0 {
		through = min(through, query.Through)
	}
	backward := query.Tail || query.Before > 0
	var rows *sql.Rows
	if backward {
		before := through + 1
		if query.Before > 0 {
			before = min(before, query.Before)
		}
		rows, err = tx.QueryContext(ctx, `SELECT revision,kind,COALESCE(turn_id::text,''),payload
			FROM hahacode_browser_conversation_changes WHERE user_id=$1 AND conversation_id=$2 AND revision<$3
			ORDER BY revision DESC LIMIT $4`, userID, id, before, query.Limit+1)
	} else {
		rows, err = tx.QueryContext(ctx, `SELECT revision,kind,COALESCE(turn_id::text,''),payload
			FROM hahacode_browser_conversation_changes WHERE user_id=$1 AND conversation_id=$2 AND revision>$3 AND revision<=$4
			ORDER BY revision LIMIT $5`, userID, id, query.After, through, query.Limit+1)
	}
	if err != nil {
		return result, err
	}
	changes, hasMore, err := scanNativeConversationChanges(rows, query.Limit)
	if err != nil {
		return result, err
	}
	if hasMore {
		cursor := changes[len(changes)-1].Revision
		if backward {
			result.PreviousBefore = cursor
		} else {
			result.NextAfter = cursor
		}
	}
	if backward {
		slices.Reverse(changes)
	}
	result.Changes = changes
	if !backward || !hasMore {
		var encoded []byte
		err := tx.QueryRowContext(ctx, `SELECT snapshot FROM hahacode_browser_conversations
			WHERE user_id=$1 AND id=$2 AND COALESCE(legacy_revision,revision)<=$3
			AND ($4=0 OR EXISTS(SELECT 1 FROM hahacode_browser_conversation_changes
				WHERE user_id=$1 AND conversation_id=$2 AND kind='files' AND turn_id=$2
				AND revision>$4 AND revision<=$3 AND payload='[]'::jsonb))`,
			userID, id, through, query.After).Scan(&encoded)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		if len(encoded) > 0 {
			var legacy service.NativeConversationSnapshot
			if err := json.Unmarshal(encoded, &legacy); err != nil {
				return result, err
			}
			if legacy.Version == 1 {
				if err := projectLegacyRevocations(ctx, tx, userID, &legacy); err != nil {
					return result, err
				}
				result.LegacySnapshot = &legacy
			}
		}
	}
	return result, tx.Commit()
}

func scanNativeConversationChanges(rows *sql.Rows, limit int) ([]service.NativeConversationChange, bool, error) {
	defer func() { _ = rows.Close() }()
	changes := make([]service.NativeConversationChange, 0, limit)
	bytesRead := 0
	for rows.Next() {
		var change service.NativeConversationChange
		var payload []byte
		if err := rows.Scan(&change.Revision, &change.Kind, &change.TurnID, &payload); err != nil {
			return nil, false, err
		}
		if len(changes) == limit || (len(changes) > 0 && bytesRead+len(payload) > nativeConversationPageBytes) {
			return changes, true, nil
		}
		switch change.Kind {
		case "turn":
			change.Turn = &service.NativeConversationTurn{}
			if err := json.Unmarshal(payload, change.Turn); err != nil {
				return nil, false, err
			}
		case "rename":
			if err := json.Unmarshal(payload, &change.Title); err != nil {
				return nil, false, err
			}
		case "files":
			if err := json.Unmarshal(payload, &change.Files); err != nil {
				return nil, false, err
			}
		}
		bytesRead += len(payload)
		changes = append(changes, change)
	}
	return changes, false, rows.Err()
}

func lookupNativeConversationMutation(ctx context.Context, tx *sql.Tx, userID int64, id, operationID string, digest [32]byte) (result service.NativeConversationMutation, conflict, found bool, err error) {
	var storedHash []byte
	var target string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,target_id::text,revision,COALESCE(turn_id::text,''),branched
		FROM hahacode_browser_conversation_operations
		WHERE user_id=$1 AND conversation_id=$2 AND operation_id=$3`, userID, id, operationID).
		Scan(&storedHash, &target, &result.Revision, &result.TurnID, &result.Branched)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, false, nil
	}
	if err != nil {
		return result, false, false, err
	}
	if !bytes.Equal(storedHash, digest[:]) {
		return result, false, true, service.ErrNativeConversationOperationConflict
	}
	result.Conversation, err = scanNativeConversation(tx.QueryRowContext(ctx, `SELECT `+nativeConversationMetadataColumns+
		` FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, target), false)
	return result, result.Conversation.Deleted, true, err
}

func recordNativeConversationMutation(ctx context.Context, tx *sql.Tx, userID int64, id, operationID string, digest [32]byte, result service.NativeConversationMutation) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_conversation_operations
		(user_id,conversation_id,operation_id,request_hash,target_id,revision,turn_id,branched)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,$8)`, userID, id, operationID, digest[:], result.Conversation.ID, result.Revision, result.TurnID, result.Branched)
	return err
}

func insertNativeConversationChange(ctx context.Context, tx *sql.Tx, userID int64, record service.NativeConversationRecord, kind, turnID string, payload []byte) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_conversation_changes
		(user_id,conversation_id,revision,kind,turn_id,payload,head_turn_id,context_version)
		VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,NULLIF($7,'')::uuid,$8)`, userID, record.ID, record.Revision,
		kind, turnID, payload, record.HeadTurnID, record.ContextVersion)
	return err
}

func nativeMutationDigest(kind string, value any) ([32]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(append(append([]byte(kind), 0), encoded...)), nil
}

func nativeTurnMutationDigest(input service.NativeConversationAppend) ([32]byte, error) {
	// Optional tool presentation is independent of the committed turn. Older
	// images hash the same JSON without these fields. Keep that digest across a
	// rollback so retrying a lost receipt with the original ID cannot branch.
	input.Turn.Tools = slices.Clone(input.Turn.Tools)
	for i := range input.Turn.Tools {
		input.Turn.Tools[i].ToolName = ""
		input.Turn.Tools[i].ParametersSummary = ""
	}
	return nativeMutationDigest("turn", input)
}

func (r *nativeConversationSyncRepository) AppendNativeConversationTurn(ctx context.Context, userID int64, id string, input service.NativeConversationAppend) (service.NativeConversationMutation, bool, error) {
	if userID <= 0 || !validNativeConversationID(id) {
		return service.NativeConversationMutation{}, false, service.ErrNativeConversationInvalid
	}
	digest, err := nativeTurnMutationDigest(input)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	source, err := lockNativeConversation(ctx, tx, userID, id)
	if err != nil && !errors.Is(err, service.ErrNativeConversationNotFound) {
		return service.NativeConversationMutation{}, false, err
	}
	if source.Deleted {
		return service.NativeConversationMutation{Conversation: source}, true, nil
	}
	if source.ID != "" {
		if previous, conflict, found, err := lookupNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest); found || err != nil {
			if err == nil && !conflict && len(input.Turn.Files) > 0 {
				err = readNativeTurnFiles(ctx, tx, userID, &previous)
			}
			return previous, conflict, err
		}
	}
	validBase, err := nativeConversationBaseMatches(ctx, tx, userID, source, input)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	if !validBase {
		if source.ID == "" {
			return service.NativeConversationMutation{}, false, service.ErrNativeConversationNotFound
		}
		return service.NativeConversationMutation{Conversation: source}, true, nil
	}
	if valid, err := validateNativeConversationParent(ctx, tx, userID, source, input); err != nil || !valid {
		if err != nil {
			return service.NativeConversationMutation{}, false, err
		}
		return service.NativeConversationMutation{Conversation: source}, true, nil
	}
	var payload bytes.Buffer
	input.Turn.Files = slices.Clone(input.Turn.Files)
	if err := normalizeNativeTurnFiles(ctx, tx, userID, input.Turn.Files); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	encoder := json.NewEncoder(&payload)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(input.Turn); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	target := source
	branched := source.ID != "" && (source.HeadTurnID != input.BaseHead || source.ContextVersion != input.BaseContextVersion)
	switch {
	case source.ID == "":
		target.ID = id
		target.Title = strings.TrimSpace(input.Title)
		if target.Title == "" {
			target.Title = "新对话"
		}
	case branched:
		target.ID = uuid.NewString()
		target.Revision = input.BaseRevision
		target.BranchFrom = source.ID
		target.HeadTurnID = input.BaseHead
		target.ContextVersion = input.BaseContextVersion
		if input.Title != "" {
			target.Title = strings.TrimSpace(input.Title)
		}
	}
	if input.Turn.ContextVersion != "" {
		target.ContextVersion = input.Turn.ContextVersion
	}
	if err := checkNativeConversationCapacity(ctx, tx, userID, source.ID, input.BaseRevision, target.Revision, payload.Len(), branched); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	target, err = writeNativeConversationTurn(ctx, tx, userID, source, target, input, payload.Bytes())
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	result := service.NativeConversationMutation{
		Conversation: target, Revision: target.Revision, TurnID: input.Turn.ID, Branched: branched, Files: input.Turn.Files,
	}
	if err := recordNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest, result); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	return result, false, tx.Commit()
}

func nativeConversationBaseMatches(ctx context.Context, tx *sql.Tx, userID int64, source service.NativeConversationRecord, input service.NativeConversationAppend) (bool, error) {
	switch {
	case source.ID == "":
		return input.BaseRevision == 0 && input.BaseHead == "" && input.BaseContextVersion == "", nil
	case input.BaseRevision > source.Revision:
		return false, nil
	case input.BaseRevision == source.Revision:
		return input.BaseHead == source.HeadTurnID && input.BaseContextVersion == source.ContextVersion, nil
	case source.SyncVersion == 1:
		return false, nil
	case input.BaseRevision == 0:
		var noLegacy bool
		err := tx.QueryRowContext(ctx, `SELECT legacy_revision IS NULL FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, source.ID).Scan(&noLegacy)
		return noLegacy && input.BaseHead == "" && input.BaseContextVersion == "", err
	default:
		var head, version string
		err := tx.QueryRowContext(ctx, `SELECT head,context_version FROM (
			SELECT COALESCE(head_turn_id::text,'') head,context_version
			FROM hahacode_browser_conversation_changes WHERE user_id=$1 AND conversation_id=$2 AND revision=$3
			UNION ALL
			SELECT '', '' FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2 AND legacy_revision=$3
		) base LIMIT 1`, userID, source.ID, input.BaseRevision).Scan(&head, &version)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return head == input.BaseHead && version == input.BaseContextVersion, err
	}
}

func validateNativeConversationParent(ctx context.Context, tx *sql.Tx, userID int64, source service.NativeConversationRecord, input service.NativeConversationAppend) (bool, error) {
	if source.ID != "" {
		var turnExists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hahacode_browser_conversation_changes
			WHERE user_id=$1 AND conversation_id=$2 AND kind='turn' AND turn_id=$3)`, userID, source.ID, input.Turn.ID).Scan(&turnExists)
		if err != nil || turnExists {
			return false, err
		}
	}
	if input.Turn.ReplaceTurnID == "" {
		return input.Turn.ParentTurnID == input.BaseHead, nil
	}
	if input.BaseHead == "" || input.Turn.ReplaceTurnID != input.BaseHead {
		return false, nil
	}
	var parent string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(payload->>'parent_turn_id','') FROM hahacode_browser_conversation_changes
		WHERE user_id=$1 AND conversation_id=$2 AND kind='turn' AND turn_id=$3`, userID, source.ID, input.BaseHead).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return parent == input.Turn.ParentTurnID, err
}

func checkNativeConversationCapacity(ctx context.Context, tx *sql.Tx, userID int64, sourceID string, baseRevision, currentRevision int64, payloadBytes int, branched bool) error {
	if currentRevision >= nativeConversationMaxRevisions || payloadBytes > service.NativeConversationMutationMaxBytes {
		return service.ErrNativeConversationCapacity
	}
	var ownerBytes, currentBytes int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(history_bytes),0) FROM hahacode_browser_conversations
		WHERE user_id=$1 AND deleted_at IS NULL`, userID).Scan(&ownerBytes); err != nil {
		return err
	}
	if sourceID != "" {
		var row *sql.Row
		if branched {
			row = tx.QueryRowContext(ctx, `SELECT nativeBranchBytes +
				COALESCE((SELECT octet_length(snapshot::text) FROM hahacode_browser_conversations
					WHERE user_id=$1 AND id=$2 AND legacy_revision<=$3),0)
				FROM (SELECT COALESCE(SUM(octet_length(payload::text)),0) nativeBranchBytes
					FROM hahacode_browser_conversation_changes
					WHERE user_id=$1 AND conversation_id=$2 AND revision<=$3) size`, userID, sourceID, baseRevision)
		} else {
			row = tx.QueryRowContext(ctx, `SELECT history_bytes FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, sourceID)
		}
		if err := row.Scan(&currentBytes); err != nil {
			return err
		}
	}
	if branched {
		ownerBytes += currentBytes
	}
	if currentBytes+int64(payloadBytes) > nativeConversationMaxBytes || ownerBytes+int64(payloadBytes) > nativeConversationOwnerMaxBytes {
		return service.ErrNativeConversationCapacity
	}
	return nil
}

func writeNativeConversationTurn(ctx context.Context, tx *sql.Tx, userID int64, source, target service.NativeConversationRecord, input service.NativeConversationAppend, payload []byte) (service.NativeConversationRecord, error) {
	var row *sql.Row
	switch {
	case source.ID == "":
		row = tx.QueryRowContext(ctx, `INSERT INTO hahacode_browser_conversations
			(user_id,id,title,snapshot,sync_version,head_turn_id,context_version,history_bytes)
			VALUES ($1,$2,$3,'{}',2,$4,$5,$6) RETURNING `+nativeConversationMetadataColumns, userID, target.ID, target.Title, input.Turn.ID, target.ContextVersion, len(payload))
	case source.ID != target.ID:
		row = tx.QueryRowContext(ctx, `INSERT INTO hahacode_browser_conversations
			(user_id,id,title,revision,branch_from,snapshot,sync_version,legacy_revision,head_turn_id,context_version,history_bytes)
			SELECT $1,$2,$3,$4+1,$5,
				CASE WHEN legacy_revision<=$4 THEN snapshot ELSE '{}' END,2,
				CASE WHEN legacy_revision<=$4 THEN legacy_revision ELSE NULL END,$6,$7,
				$8+CASE WHEN legacy_revision<=$4 THEN octet_length(snapshot::text) ELSE 0 END+
					COALESCE((SELECT SUM(octet_length(payload::text)) FROM hahacode_browser_conversation_changes
						WHERE user_id=$1 AND conversation_id=$5 AND revision<=$4),0)
			FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$5
			RETURNING `+nativeConversationMetadataColumns, userID, target.ID, target.Title, target.Revision, source.ID, input.Turn.ID, target.ContextVersion, len(payload))
	default:
		row = tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations SET legacy_revision=CASE
			WHEN sync_version=1 THEN revision ELSE legacy_revision END,sync_version=2,revision=revision+1,
			head_turn_id=$3,context_version=$4,history_bytes=history_bytes+$5,updated_at=NOW()
			WHERE user_id=$1 AND id=$2 RETURNING `+nativeConversationMetadataColumns, userID, target.ID, input.Turn.ID, target.ContextVersion, len(payload))
	}
	record, err := scanNativeConversation(row, false)
	if err != nil {
		return record, err
	}
	if source.ID != "" && source.ID != target.ID {
		if err := copyNativeConversationBranch(ctx, tx, userID, source.ID, target.ID, input.BaseRevision, false); err != nil {
			return record, err
		}
		// A completed concurrent turn must still sync when this account
		// has no room for another project membership.
		if err := inheritNativeProjectMembership(ctx, tx, userID, source.ID, target.ID); err != nil &&
			!errors.Is(err, service.ErrNativeProjectCapacity) {
			return record, err
		}
	}
	if err := insertNativeConversationChange(ctx, tx, userID, record, "turn", input.Turn.ID, payload); err != nil {
		return record, err
	}
	return record, insertNativeConversationFiles(ctx, tx, userID, record.ID, input.Turn)
}

func copyNativeConversationBranch(ctx context.Context, tx *sql.Tx, userID int64, sourceID, targetID string, baseRevision int64, omitOperationIDs bool) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_conversation_changes
		(user_id,conversation_id,revision,kind,turn_id,payload,head_turn_id,context_version)
		SELECT c.user_id,$3,c.revision,c.kind,c.turn_id,
			CASE WHEN $5 AND c.kind='turn' THEN branch.payload-'model_operation_ids'-'remote_operation_ids' ELSE branch.payload END,
			c.head_turn_id,c.context_version
		FROM hahacode_browser_conversation_changes c
		CROSS JOIN LATERAL (SELECT CASE WHEN c.kind='turn' AND c.payload ? 'files' THEN
				jsonb_set(c.payload,'{files}',COALESCE((
					SELECT jsonb_agg(
						CASE WHEN revoked.version_id IS NOT NULL THEN
							(item-'cloud_version_id'-'sha256'-'bytes'-'parent_version_id'-'parent_local_version_id') ||
								jsonb_build_object('state','revoked','resource_id',revoked.resource_id)
						WHEN f.resource_id IS NOT NULL AND r.deleted_at IS NULL AND v.state='ready' THEN
							item || jsonb_build_object('state','synced','resource_id',f.resource_id,'cloud_version_id',f.cloud_version_id)
						WHEN item->>'state'='pending' THEN
							jsonb_set(item - 'bytes' - 'sha256','{state}','"local_unavailable"')
						ELSE item END ORDER BY ord)
					FROM jsonb_array_elements(c.payload->'files') WITH ORDINALITY AS files(item,ord)
					LEFT JOIN hahacode_browser_conversation_file_refs f ON f.user_id=c.user_id AND f.conversation_id=c.conversation_id
						AND f.turn_id=c.turn_id AND f.local_version_id::text=item->>'version_id'
					LEFT JOIN office_resources r ON r.user_id=f.user_id AND r.id=f.resource_id
					LEFT JOIN office_resource_versions v ON v.user_id=f.user_id AND v.resource_id=f.resource_id AND v.id=f.cloud_version_id
					LEFT JOIN hahacode_browser_revoked_file_versions revoked ON revoked.user_id=c.user_id AND revoked.version_id::text=item->>'version_id'
				),'[]'::jsonb))
			ELSE c.payload END AS payload) branch
		WHERE c.user_id=$1 AND c.conversation_id=$2 AND c.revision<=$4`, userID, sourceID, targetID, baseRevision, omitOperationIDs)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO hahacode_browser_conversation_file_refs
		(user_id,conversation_id,turn_id,local_version_id,resource_id,cloud_version_id,sha256,byte_size)
		SELECT f.user_id,$3,f.turn_id,f.local_version_id,f.resource_id,f.cloud_version_id,f.sha256,f.byte_size
		FROM hahacode_browser_conversation_file_refs f
		JOIN hahacode_browser_conversation_changes c ON c.user_id=f.user_id AND c.conversation_id=f.conversation_id AND c.turn_id=f.turn_id AND c.kind='turn'
		JOIN office_resources r ON r.user_id=f.user_id AND r.id=f.resource_id AND r.deleted_at IS NULL
		JOIN office_resource_versions v ON v.user_id=f.user_id AND v.resource_id=f.resource_id AND v.id=f.cloud_version_id AND v.state='ready'
		WHERE f.user_id=$1 AND f.conversation_id=$2 AND c.revision<=$4`, userID, sourceID, targetID, baseRevision)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO hahacode_browser_legacy_file_refs
		(user_id,conversation_id,local_version_id,resource_id,cloud_version_id)
		SELECT f.user_id,$3,f.local_version_id,f.resource_id,f.cloud_version_id
		FROM hahacode_browser_legacy_file_refs f JOIN hahacode_browser_conversations c
		ON c.user_id=f.user_id AND c.id=f.conversation_id
		WHERE f.user_id=$1 AND f.conversation_id=$2 AND c.legacy_revision<=$4`, userID, sourceID, targetID, baseRevision)
	return err
}

func insertNativeConversationFiles(ctx context.Context, tx *sql.Tx, userID int64, id string, turn service.NativeConversationTurn) error {
	for _, file := range turn.Files {
		if file.State == "local_unavailable" || file.State == "revoked" {
			continue
		}
		if file.State == "synced" {
			var owned bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM office_resource_versions v
				JOIN office_resources r ON r.user_id=v.user_id AND r.id=v.resource_id
				WHERE v.user_id=$1 AND r.id=$2 AND v.id=$3 AND v.state='ready' AND r.deleted_at IS NULL
				AND v.sha256=$4 AND v.byte_size=$5)`, userID, file.ResourceID, file.CloudVersionID, file.SHA256, file.Bytes).Scan(&owned)
			if err != nil {
				return err
			}
			if !owned {
				return service.ErrNativeConversationInvalid
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_conversation_file_refs
			(user_id,conversation_id,turn_id,local_version_id,resource_id,cloud_version_id,sha256,byte_size)
			VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,$7,$8)`, userID, id, turn.ID, file.VersionID,
			file.ResourceID, file.CloudVersionID, file.SHA256, file.Bytes); err != nil {
			return err
		}
	}
	return nil
}

// Purge only stored operation payloads. Turn projections on surviving branches
// are independently retained, and the usage ledger is unaffected.
func purgeNativeConversationOperations(ctx context.Context, tx *sql.Tx, userID int64, id string) error {
	const ids = `WITH erased AS (
		SELECT DISTINCT operation_id::uuid AS id
		FROM hahacode_browser_conversation_changes c,
			LATERAL jsonb_array_elements_text(COALESCE(c.payload->$3,'[]')) AS ids(operation_id)
		WHERE c.user_id=$1 AND c.conversation_id=$2 AND c.kind='turn'
	)`
	_, err := tx.ExecContext(ctx, ids+`
		UPDATE hahacode_browser_model_operations m SET events=''::bytea,
			replay_purged_at=COALESCE(m.replay_purged_at,NOW()),
			cancel_requested_at=COALESCE(m.cancel_requested_at,NOW()),retryable=FALSE
		FROM erased e WHERE m.user_id=$1 AND m.operation_id=e.id`, userID, id, "model_operation_ids")
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, ids+`
		UPDATE hahacode_search_operations s SET query='',results='[]',payload_purged_at=COALESCE(s.payload_purged_at,NOW())
		FROM erased e WHERE s.user_id=$1 AND s.operation_id=e.id`, userID, id, "remote_operation_ids")
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, ids+`
		UPDATE hahacode_native_web_read_operations w SET result_url='',result_text='',payload_purged_at=COALESCE(w.payload_purged_at,NOW())
		FROM erased e WHERE w.user_id=$1 AND w.operation_id=e.id`, userID, id, "remote_operation_ids")
	return err
}

func (r *nativeConversationSyncRepository) RenameNativeConversation(ctx context.Context, userID int64, id string, input service.NativeConversationRename) (service.NativeConversationMutation, bool, error) {
	if userID <= 0 || !validNativeConversationID(id) {
		return service.NativeConversationMutation{}, false, service.ErrNativeConversationInvalid
	}
	// A title-only retry can safely rebase after a concurrent answer or file update.
	digest, err := nativeMutationDigest("rename", input.Title)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	record, err := lockNativeConversation(ctx, tx, userID, id)
	if err != nil || record.Deleted {
		return service.NativeConversationMutation{Conversation: record}, record.Deleted, err
	}
	if previous, conflict, found, err := lookupNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest); found || err != nil {
		return previous, conflict, err
	}
	if input.BaseRevision != record.Revision {
		return service.NativeConversationMutation{Conversation: record}, true, nil
	}
	title, err := json.Marshal(input.Title)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	if err := checkNativeConversationCapacity(ctx, tx, userID, id, record.Revision, record.Revision, len(title), false); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	record, err = scanNativeConversation(tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations SET title=$3,
		legacy_revision=CASE WHEN sync_version=1 THEN revision ELSE legacy_revision END,sync_version=2,
		revision=revision+1,history_bytes=history_bytes+$4,updated_at=NOW() WHERE user_id=$1 AND id=$2
		RETURNING `+nativeConversationMetadataColumns, userID, id, input.Title, len(title)), false)
	if err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	if err := insertNativeConversationChange(ctx, tx, userID, record, "rename", "", title); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	result := service.NativeConversationMutation{Conversation: record, Revision: record.Revision}
	if err := recordNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest, result); err != nil {
		return service.NativeConversationMutation{}, false, err
	}
	return result, false, tx.Commit()
}
