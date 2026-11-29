package repository

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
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

const nativeConversationColumns = `id::text,title,revision,COALESCE(branch_from::text,''),snapshot,deleted_at,created_at,updated_at`

func scanNativeConversation(row interface{ Scan(...any) error }, includeSnapshot bool) (service.NativeConversationRecord, error) {
	var (
		record  service.NativeConversationRecord
		payload []byte
		deleted sql.NullTime
	)
	if err := row.Scan(&record.ID, &record.Title, &record.Revision, &record.BranchFrom, &payload, &deleted, &record.CreatedAt, &record.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return record, service.ErrNativeConversationNotFound
		}
		return record, err
	}
	record.Deleted = deleted.Valid
	if includeSnapshot && !record.Deleted {
		var snapshot service.NativeConversationSnapshot
		if err := json.Unmarshal(payload, &snapshot); err != nil {
			return record, err
		}
		record.Snapshot = &snapshot
	}
	return record, nil
}

func (r *nativeConversationSyncRepository) Get(ctx context.Context, userID int64, id string) (service.NativeConversationRecord, error) {
	if userID <= 0 || !validNativeConversationID(id) {
		return service.NativeConversationRecord{}, service.ErrNativeConversationNotFound
	}
	record, err := scanNativeConversation(r.db.QueryRowContext(ctx, `SELECT `+nativeConversationColumns+
		` FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id), true)
	return record, err
}

func nativeConversationCursor(raw string) (time.Time, string, error) {
	if raw == "" || len(raw) > 256 {
		return time.Time{}, "", service.ErrNativeConversationInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, "", service.ErrNativeConversationInvalid
	}
	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 || !validNativeConversationID(parts[1]) {
		return time.Time{}, "", service.ErrNativeConversationInvalid
	}
	created, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", service.ErrNativeConversationInvalid
	}
	return created, parts[1], nil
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
		rows, err = r.db.QueryContext(ctx, `SELECT `+nativeConversationColumns+
			` FROM hahacode_browser_conversations WHERE user_id=$1 ORDER BY updated_at DESC,id DESC LIMIT $2`, userID, limit+1)
	} else {
		created, id, parseErr := nativeConversationCursor(cursor)
		if parseErr != nil {
			return nil, "", parseErr
		}
		rows, err = r.db.QueryContext(ctx, `SELECT `+nativeConversationColumns+
			` FROM hahacode_browser_conversations WHERE user_id=$1 AND (updated_at,id)<($2,$3) ORDER BY updated_at DESC,id DESC LIMIT $4`, userID, created, id, limit+1)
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
		next = base64.RawURLEncoding.EncodeToString([]byte(last.UpdatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID))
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
	if branchFrom != "" {
		var exists bool
		if err = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2)`, userID, branchFrom).Scan(&exists); err != nil {
			return service.NativeConversationRecord{}, false, err
		}
		if !exists {
			return service.NativeConversationRecord{}, false, service.ErrNativeConversationNotFound
		}
	}
	for _, file := range snapshot.Files {
		if file.State != "synced" {
			continue
		}
		var exists bool
		if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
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
	query := `INSERT INTO hahacode_browser_conversations(user_id,id,title,revision,branch_from,snapshot)
 SELECT $1,$2,$3,1,NULLIF($4,'')::uuid,$5::jsonb
 FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active'
   AND ($6=0 OR EXISTS(SELECT 1 FROM hahacode_browser_conversations current WHERE current.user_id=$1 AND current.id=$2))
 ON CONFLICT (user_id,id) DO UPDATE SET
   title=EXCLUDED.title,revision=hahacode_browser_conversations.revision+1,
   branch_from=EXCLUDED.branch_from,snapshot=EXCLUDED.snapshot,updated_at=NOW()
 WHERE $6 > 0 AND hahacode_browser_conversations.deleted_at IS NULL
   AND hahacode_browser_conversations.revision=$6
 RETURNING ` + nativeConversationColumns
	record, err := scanNativeConversation(r.db.QueryRowContext(ctx, query, userID, id, snapshot.Title, branchFrom, encoded, expected), true)
	if err == nil {
		return record, false, nil
	}
	if !errors.Is(err, service.ErrNativeConversationNotFound) {
		return service.NativeConversationRecord{}, false, err
	}
	current, currentErr := r.Get(ctx, userID, id)
	if currentErr != nil {
		return service.NativeConversationRecord{}, false, currentErr
	}
	return current, true, nil
}

func (r *nativeConversationSyncRepository) Delete(ctx context.Context, userID int64, id string, expected int64) (service.NativeConversationRecord, bool, error) {
	if userID <= 0 || !validNativeConversationID(id) || expected < 0 {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationInvalid
	}
	query := `UPDATE hahacode_browser_conversations SET
 revision=revision+1,title='Deleted',snapshot='{}'::jsonb,deleted_at=NOW(),updated_at=NOW()
 WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL AND revision=$3
 RETURNING ` + nativeConversationColumns
	record, err := scanNativeConversation(r.db.QueryRowContext(ctx, query, userID, id, expected), false)
	if err == nil {
		return record, false, nil
	}
	if !errors.Is(err, service.ErrNativeConversationNotFound) {
		return service.NativeConversationRecord{}, false, err
	}
	current, err := r.Get(ctx, userID, id)
	if err != nil {
		return service.NativeConversationRecord{}, false, err
	}
	if current.Deleted {
		return current, false, nil
	}
	return current, true, nil
}
