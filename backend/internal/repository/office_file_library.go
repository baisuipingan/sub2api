package repository

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const officeLibraryKind = `CASE
	WHEN v.mime LIKE 'image/%' THEN 'image'
	WHEN v.mime='application/pdf' THEN 'pdf'
	WHEN v.mime='application/vnd.openxmlformats-officedocument.wordprocessingml.document' THEN 'document'
	WHEN v.mime IN ('text/csv','application/vnd.openxmlformats-officedocument.spreadsheetml.sheet') THEN 'spreadsheet'
	WHEN v.mime='application/vnd.openxmlformats-officedocument.presentationml.presentation' THEN 'presentation'
	WHEN v.mime='application/zip' THEN 'archive'
	WHEN v.mime LIKE 'text/%' OR v.mime='application/json' THEN 'text'
	ELSE 'other' END`

const officeLibraryConversationCount = `(SELECT COUNT(*) FROM (
	SELECT f.conversation_id FROM hahacode_browser_conversation_file_refs f
	WHERE f.user_id=r.user_id AND f.resource_id=r.id
	UNION
	SELECT f.conversation_id FROM hahacode_browser_legacy_file_refs f
	WHERE f.user_id=r.user_id AND f.resource_id=r.id
	UNION
	SELECT f.conversation_id FROM office_resource_refs f JOIN office_resource_versions ref ON ref.id=f.version_id
	JOIN office_agent_conversations c ON c.id=f.conversation_id AND c.user_id=f.user_id
	WHERE f.user_id=r.user_id AND ref.resource_id=r.id AND c.deleted_at IS NULL
) AS refs)`

const officeLibrarySourceConversation = `COALESCE((
	SELECT refs.conversation_id::text FROM (
		SELECT f.conversation_id,c.created_at FROM hahacode_browser_conversation_file_refs f
			JOIN hahacode_browser_conversations c ON c.user_id=f.user_id AND c.id=f.conversation_id
			WHERE f.user_id=r.user_id AND f.resource_id=r.id AND c.deleted_at IS NULL
		UNION SELECT f.conversation_id,c.created_at FROM hahacode_browser_legacy_file_refs f
			JOIN hahacode_browser_conversations c ON c.user_id=f.user_id AND c.id=f.conversation_id
			WHERE f.user_id=r.user_id AND f.resource_id=r.id AND c.deleted_at IS NULL
	) refs ORDER BY refs.created_at,refs.conversation_id LIMIT 1
),'')`

const officeLibraryColumns = officeResourceColumns + "," + officeLibraryConversationCount + "," + officeLibraryKind + "," + officeLibrarySourceConversation

func scanOfficeLibraryResource(row officeScanner) (*service.OfficeResource, error) {
	var count int64
	var kind, origin string
	resource, err := scanOfficeResource(row, &count, &kind, &origin)
	if err != nil {
		return nil, err
	}
	resource.ConversationCount = count
	resource.CanDelete = count == 0
	resource.FileKind = kind
	resource.OriginConversationID = origin
	return resource, nil
}

func (r *officeResourcesRepository) ListLibrary(ctx context.Context, userID int64, filter service.OfficeLibraryFilter) (service.OfficeLibraryPage, error) {
	page := service.OfficeLibraryPage{Items: []service.OfficeResource{}}
	limit := officeLimit(filter.Limit)
	var cursor officeResourceCursor
	if filter.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(filter.Cursor)
		if err != nil || len(raw) > 256 || json.Unmarshal(raw, &cursor) != nil || !officeUUID(cursor.ID) || cursor.At.IsZero() {
			return page, service.ErrOfficeInvalid
		}
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	page.Quota, err = officeFileQuota(ctx, tx, userID)
	if err != nil {
		return page, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+officeLibraryColumns+`
		FROM office_resources r JOIN office_resource_versions v ON v.id=r.latest_version_id
		WHERE r.user_id=$1 AND r.deleted_at IS NULL AND NOT r.library_hidden AND v.state='ready'
		AND ($2::timestamptz IS NULL OR (v.created_at,r.id)<($2,$3::uuid))
		AND ($4='' OR v.name ILIKE '%' || $4 || '%')
		AND ($5='' OR r.source=$5) AND ($6='' OR (`+officeLibraryKind+`)=$6)
		ORDER BY v.created_at DESC,r.id DESC LIMIT $7`, userID, officeNullableTime(cursor.At), officeNullableUUID(cursor.ID), escapeLikePattern(filter.Query), filter.Source, filter.FileKind, limit+1)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		resource, err := scanOfficeLibraryResource(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			last := page.Items[limit-1]
			raw, err := json.Marshal(officeResourceCursor{At: last.CreatedAt, ID: last.ID})
			if err != nil {
				return page, err
			}
			page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
			break
		}
		page.Items = append(page.Items, *resource)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if err := rows.Close(); err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func (r *officeResourcesRepository) ListFileVersions(ctx context.Context, userID int64, id, cursor string, limit int) ([]service.OfficeResource, string, error) {
	if !officeUUID(id) || (cursor != "" && !officeUUID(cursor)) || limit < 1 || limit > 100 {
		return nil, "", service.ErrOfficeInvalid
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM office_resources r
		WHERE r.user_id=$1 AND r.id=$2 AND r.deleted_at IS NULL AND r.latest_version_id IS NOT NULL)`,
		userID, id).Scan(&exists); err != nil {
		return nil, "", err
	}
	if !exists {
		return nil, "", service.ErrOfficeNotFound
	}
	var before time.Time
	if cursor != "" {
		if err := tx.QueryRowContext(ctx, `SELECT created_at FROM office_resource_versions
			WHERE user_id=$1 AND resource_id=$2 AND id=$3 AND state='ready'`, userID, id, cursor).Scan(&before); err != nil {
			return nil, "", officeDBError(err)
		}
	}
	items := make([]service.OfficeResource, 0, limit)
	rows, err := tx.QueryContext(ctx, `SELECT `+officeLibraryColumns+`
		FROM office_resources r JOIN office_resource_versions v ON v.user_id=r.user_id AND v.resource_id=r.id
		WHERE r.user_id=$1 AND r.id=$2 AND v.state='ready'
		AND ($3::timestamptz IS NULL OR (v.created_at,v.id)<($3,$4::uuid))
		ORDER BY v.created_at DESC,v.id DESC LIMIT $5`, userID, id, officeNullableTime(before), officeNullableUUID(cursor), limit+1)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()
	next := ""
	for rows.Next() {
		if len(items) == limit {
			next = items[len(items)-1].VersionID
			break
		}
		resource, err := scanOfficeLibraryResource(rows)
		if err != nil {
			return nil, "", err
		}
		items = append(items, *resource)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if err := rows.Close(); err != nil {
		return nil, "", err
	}
	return items, next, tx.Commit()
}

func (r *officeResourcesRepository) SetLibraryMembership(ctx context.Context, userID int64, versionID string, keep bool) (*service.OfficeResource, error) {
	if !officeUUID(versionID) {
		return nil, service.ErrOfficeNotFound
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return nil, err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return nil, err
	}
	resource, err := scanOfficeLibraryResource(tx.QueryRowContext(ctx, `SELECT `+officeLibraryColumns+`
		FROM office_resources r JOIN office_resource_versions v ON v.id=r.latest_version_id
		WHERE r.user_id=$1 AND v.id=$2 AND r.deleted_at IS NULL AND v.state='ready'
		FOR UPDATE OF r`, userID, versionID))
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE office_resources SET in_library=$3,library_hidden=NOT $3
		WHERE user_id=$1 AND id=$2`, userID, resource.ID, keep)
	if err != nil {
		return nil, err
	}
	resource.InLibrary = keep
	return resource, tx.Commit()
}

func (r *officeResourcesRepository) PermanentlyDeleteResource(ctx context.Context, userID int64, id, expectedVersionID string) error {
	if !officeUUID(id) || !officeUUID(expectedVersionID) {
		return service.ErrOfficeInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return err
	}
	var latest sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT latest_version_id::text
		FROM office_resources WHERE user_id=$1 AND id=$2 FOR UPDATE`, userID, id).Scan(&latest)
	if errors.Is(err, sql.ErrNoRows) {
		var revoked bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hahacode_browser_revoked_file_versions
			WHERE user_id=$1 AND version_id=$2 AND resource_id=$3)`, userID, expectedVersionID, id).Scan(&revoked)
		if err != nil {
			return err
		}
		if !revoked {
			return service.ErrOfficeNotFound
		}
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if latest.String != expectedVersionID {
		return service.ErrOfficeConflict
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO hahacode_browser_revoked_file_versions(user_id,version_id,resource_id)
		SELECT user_id,id,resource_id FROM office_resource_versions WHERE user_id=$1 AND resource_id=$2
		UNION SELECT user_id,local_version_id,resource_id FROM hahacode_browser_conversation_file_refs WHERE user_id=$1 AND resource_id=$2
		UNION SELECT user_id,local_version_id,resource_id FROM hahacode_browser_legacy_file_refs WHERE user_id=$1 AND resource_id=$2
		ON CONFLICT (user_id,version_id) DO NOTHING`, userID, id); err != nil {
		return err
	}
	if err := revokeNativeConversationResource(ctx, tx, userID, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM office_resource_refs f USING office_resource_versions v
		WHERE f.user_id=$1 AND v.user_id=f.user_id AND v.id=f.version_id AND v.resource_id=$2`, userID, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE office_resources SET in_library=FALSE,library_hidden=TRUE,deleted_at=COALESCE(deleted_at,NOW())
		WHERE user_id=$1 AND id=$2`, userID, id); err != nil {
		return err
	}
	return tx.Commit()
}
