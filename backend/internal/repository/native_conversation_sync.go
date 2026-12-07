package repository

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

type nativeConversationSyncRepository struct{ db *sql.DB }

func NewNativeConversationSyncRepository(db *sql.DB) service.NativeConversationSyncRepository {
	return &nativeConversationSyncRepository{db: db}
}

func validNativeConversationID(raw string) bool {
	id, err := uuid.Parse(raw)
	return err == nil && id.Version() == 4 && id.String() == strings.ToLower(raw)
}

const nativeConversationMetadataColumns = `id::text,title,revision,COALESCE(branch_from::text,''),deleted_at,created_at,updated_at,
	COALESCE(head_turn_id::text,''),context_version,sync_version,archived,archive_revision,pinned,pin_revision,pinned_at`

const nativeConversationColumns = nativeConversationMetadataColumns + `,snapshot`

func scanNativeConversation(row interface{ Scan(...any) error }, includeSnapshot bool) (service.NativeConversationRecord, error) {
	var (
		record   service.NativeConversationRecord
		payload  []byte
		deleted  sql.NullTime
		pinnedAt sql.NullTime
	)
	fields := []any{&record.ID, &record.Title, &record.Revision, &record.BranchFrom, &deleted, &record.CreatedAt, &record.UpdatedAt,
		&record.HeadTurnID, &record.ContextVersion, &record.SyncVersion, &record.Archived, &record.ArchiveRevision,
		&record.Pinned, &record.PinRevision, &pinnedAt}
	if includeSnapshot {
		fields = append(fields, &payload)
	}
	if err := row.Scan(fields...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return record, service.ErrNativeConversationNotFound
		}
		return record, err
	}
	record.Deleted = deleted.Valid
	if pinnedAt.Valid {
		t := pinnedAt.Time
		record.PinnedAt = &t
	}
	if includeSnapshot && !record.Deleted {
		var snapshot service.NativeConversationSnapshot
		if err := json.Unmarshal(payload, &snapshot); err != nil {
			return record, err
		}
		if snapshot.Version == 1 {
			record.Snapshot = &snapshot
		}
	}
	return record, nil
}

func (r *nativeConversationSyncRepository) Get(ctx context.Context, userID int64, id string) (service.NativeConversationRecord, error) {
	if userID <= 0 || !validNativeConversationID(id) {
		return service.NativeConversationRecord{}, service.ErrNativeConversationNotFound
	}
	record, err := scanNativeConversation(r.db.QueryRowContext(ctx, `SELECT `+nativeConversationColumns+
		` FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id), true)
	if err == nil && record.Snapshot != nil {
		err = projectLegacyRevocations(ctx, r.db, userID, record.Snapshot)
	}
	return record, err
}

func nativeConversationCursor(raw string) (bool, time.Time, string, error) {
	if raw == "" || len(raw) > 256 {
		return false, time.Time{}, "", service.ErrNativeConversationInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return false, time.Time{}, "", service.ErrNativeConversationInvalid
	}
	parts := strings.Split(string(decoded), "|")
	switch len(parts) {
	case 2:
		if !validNativeConversationID(parts[1]) {
			return false, time.Time{}, "", service.ErrNativeConversationInvalid
		}
		created, err := time.Parse(time.RFC3339Nano, parts[0])
		if err != nil {
			return false, time.Time{}, "", service.ErrNativeConversationInvalid
		}
		return false, created, parts[1], nil
	case 3:
		if (parts[0] != "0" && parts[0] != "1") || !validNativeConversationID(parts[2]) {
			return false, time.Time{}, "", service.ErrNativeConversationInvalid
		}
		created, err := time.Parse(time.RFC3339Nano, parts[1])
		if err != nil {
			return false, time.Time{}, "", service.ErrNativeConversationInvalid
		}
		return parts[0] == "1", created, parts[2], nil
	default:
		return false, time.Time{}, "", service.ErrNativeConversationInvalid
	}
}

func (r *nativeConversationSyncRepository) List(ctx context.Context, userID int64, cursor string, limit int) ([]service.NativeConversationRecord, string, error) {
	if userID <= 0 {
		return nil, "", service.ErrNativeConversationInvalid
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if cursor == "" {
		rows, err = r.db.QueryContext(ctx, `SELECT `+nativeConversationMetadataColumns+
			` FROM hahacode_browser_conversations WHERE user_id=$1 ORDER BY pinned DESC,updated_at DESC,id DESC LIMIT $2`, userID, limit+1)
	} else {
		pinned, created, id, parseErr := nativeConversationCursor(cursor)
		if parseErr != nil {
			return nil, "", parseErr
		}
		rows, err = r.db.QueryContext(ctx, `SELECT `+nativeConversationMetadataColumns+
			` FROM hahacode_browser_conversations WHERE user_id=$1 AND (pinned,updated_at,id)<($2,$3,$4) ORDER BY pinned DESC,updated_at DESC,id DESC LIMIT $5`, userID, pinned, created, id, limit+1)
	}
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.NativeConversationRecord, 0, limit+1)
	for rows.Next() {
		record, scanErr := scanNativeConversation(rows, false)
		if scanErr != nil {
			return nil, "", scanErr
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		pinFlag := "0"
		if last.Pinned {
			pinFlag = "1"
		}
		next = base64.RawURLEncoding.EncodeToString([]byte(pinFlag + "|" + last.UpdatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID))
	}
	return items, next, nil
}

func (r *nativeConversationSyncRepository) Put(ctx context.Context, userID int64, id string, expected int64, branchFrom string, snapshot service.NativeConversationSnapshot) (service.NativeConversationRecord, bool, error) {
	if userID <= 0 || !validNativeConversationID(id) || expected < 0 || (branchFrom != "" && (!validNativeConversationID(branchFrom) || branchFrom == id)) {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationInvalid
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil || len(encoded) > service.NativeConversationSnapshotMaxBytes {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	var otherHistoryBytes int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(history_bytes),0) FROM hahacode_browser_conversations
		WHERE user_id=$1 AND id<>$2 AND deleted_at IS NULL`, userID, id).Scan(&otherHistoryBytes); err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	if otherHistoryBytes+int64(len(encoded)) > nativeConversationOwnerMaxBytes {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationCapacity
	}
	if branchFrom != "" {
		var exists bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL AND sync_version=1)`, userID, branchFrom).Scan(&exists); err != nil {
			return service.NativeConversationRecord{}, false, err
		}
		if !exists {
			return service.NativeConversationRecord{}, false, service.ErrNativeConversationNotFound
		}
	}
	snapshot.Files = slices.Clone(snapshot.Files)
	for i := range snapshot.Files {
		file := &snapshot.Files[i]
		if file.State != "synced" {
			continue
		}
		if revoked, err := nativeFileRevoked(ctx, tx, userID, file.VersionID, file.CloudVersionID); err != nil {
			return service.NativeConversationRecord{}, false, err
		} else if revoked {
			file.State, file.CloudVersionID, file.SHA256, file.Bytes = "revoked", "", "", 0
			file.ParentVersionID, file.ParentLocalVersionID = "", ""
			continue
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM office_resource_versions v
 JOIN office_resources resource ON resource.user_id=v.user_id AND resource.id=v.resource_id
 WHERE v.user_id=$1 AND resource.id=$2 AND v.id=$3 AND v.state='ready'
 AND v.sha256=$4 AND v.byte_size=$5 AND resource.deleted_at IS NULL
)`, userID, file.ResourceID, file.CloudVersionID, file.SHA256, file.Bytes).Scan(&exists); err != nil {
			return service.NativeConversationRecord{}, false, err
		}
		if !exists {
			return service.NativeConversationRecord{}, false, service.ErrNativeConversationInvalid
		}
	}
	encoded, err = json.Marshal(snapshot)
	if err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	query := `INSERT INTO hahacode_browser_conversations(user_id,id,title,revision,branch_from,snapshot,history_bytes)
 SELECT $1,$2,$3,1,NULLIF($4,'')::uuid,$5::jsonb,octet_length(($5::jsonb)::text)
 FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active'
   AND ($6=0 OR EXISTS(SELECT 1 FROM hahacode_browser_conversations current WHERE current.user_id=$1 AND current.id=$2))
 ON CONFLICT (user_id,id) DO UPDATE SET
   title=EXCLUDED.title,revision=hahacode_browser_conversations.revision+1,
   branch_from=EXCLUDED.branch_from,snapshot=EXCLUDED.snapshot,history_bytes=EXCLUDED.history_bytes,updated_at=NOW()
 WHERE $6 > 0 AND hahacode_browser_conversations.deleted_at IS NULL AND hahacode_browser_conversations.sync_version=1
   AND hahacode_browser_conversations.revision=$6
 RETURNING ` + nativeConversationColumns
	record, err := scanNativeConversation(tx.QueryRowContext(ctx, query, userID, id, snapshot.Title, branchFrom, encoded, expected), true)
	if err == nil {
		if err := setNativeLegacyFileRefs(ctx, tx, userID, id, snapshot.Files); err != nil {
			return record, false, err
		}
		return record, false, tx.Commit()
	}
	if !errors.Is(err, service.ErrNativeConversationNotFound) {
		return service.NativeConversationRecord{}, false, err
	}
	current, currentErr := scanNativeConversation(tx.QueryRowContext(ctx, `SELECT `+nativeConversationColumns+`
		FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id), true)
	if currentErr != nil {
		return service.NativeConversationRecord{}, false, currentErr
	}
	return current, true, nil
}

func (r *nativeConversationSyncRepository) Delete(ctx context.Context, userID int64, id string, expected int64, keepFiles ...bool) (service.NativeConversationRecord, bool, error) {
	if userID <= 0 || !validNativeConversationID(id) || expected < 0 {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	current, err := lockNativeConversation(ctx, tx, userID, id)
	if errors.Is(err, service.ErrNativeConversationNotFound) && expected == 0 {
		if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
			return current, false, err
		}
		record, err := scanNativeConversation(tx.QueryRowContext(ctx, `INSERT INTO hahacode_browser_conversations
			(user_id,id,title,snapshot,deleted_at,sync_version) VALUES ($1,$2,'Deleted','{}',NOW(),2)
			RETURNING `+nativeConversationMetadataColumns, userID, id), false)
		if err != nil {
			return record, false, err
		}
		return record, false, tx.Commit()
	}
	if err != nil || current.Deleted {
		return current, false, err
	}
	if current.Revision != expected {
		return current, true, nil
	}
	record, err := deleteNativeConversationInTransaction(ctx, tx, userID, id, len(keepFiles) > 0 && keepFiles[0])
	if err != nil {
		return record, false, err
	}
	return record, false, tx.Commit()
}

// The caller holds the account lock and has verified the conversation owner.
func deleteNativeConversationInTransaction(ctx context.Context, tx *sql.Tx, userID int64, id string, keepFiles bool) (service.NativeConversationRecord, error) {
	record, err := scanNativeConversation(tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations SET
		revision=revision+1,title='Deleted',snapshot='{}',head_turn_id=NULL,context_version='',history_bytes=0,
		branch_from=NULL,legacy_revision=NULL,deleted_at=NOW(),updated_at=NOW()
		WHERE user_id=$1 AND id=$2 RETURNING `+nativeConversationMetadataColumns, userID, id), false)
	if err != nil {
		return record, err
	}
	if keepFiles {
		if err := retainNativeConversationResources(ctx, tx, userID, id); err != nil {
			return record, err
		}
	}
	if err := trashUnreferencedNativeConversationResources(ctx, tx, userID, id); err != nil {
		return record, err
	}
	if err := purgeNativeConversationOperations(ctx, tx, userID, id); err != nil {
		return record, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM hahacode_browser_conversation_changes WHERE user_id=$1 AND conversation_id=$2`, userID, id); err != nil {
		return record, err
	}
	return record, nil
}
