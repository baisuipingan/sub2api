package repository

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const nativeAdminSelect = `c.id::text,c.title,c.revision,COALESCE(c.head_turn_id::text,''),c.context_version,c.sync_version,
	COALESCE(c.branch_from::text,''),c.created_at,c.updated_at,c.user_id,u.email,u.username`

func scanNativeAdminEntry(row officeScanner) (service.NativeConversationAdminEntry, error) {
	var e service.NativeConversationAdminEntry
	err := row.Scan(&e.ID, &e.Title, &e.Revision, &e.HeadTurnID, &e.ContextVersion, &e.SyncVersion,
		&e.BranchFrom, &e.CreatedAt, &e.UpdatedAt, &e.UserID, &e.UserEmail, &e.UserName)
	if errors.Is(err, sql.ErrNoRows) {
		err = service.ErrNativeConversationNotFound
	}
	return e, err
}

type nativeAdminCursor struct {
	At     time.Time `json:"at"`
	UserID int64     `json:"user_id"`
	ID     string    `json:"id"`
}

func (r *nativeConversationSyncRepository) ListNativeConversationAdmin(ctx context.Context, userID int64, cursor string, limit int) (service.NativeConversationAdminList, error) {
	result := service.NativeConversationAdminList{Items: []service.NativeConversationAdminEntry{}}
	var after nativeAdminCursor
	if userID < 0 || limit < 1 || limit > 50 || len(cursor) > 256 {
		return result, service.ErrNativeConversationInvalid
	}
	if cursor != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &after) != nil || after.At.IsZero() || after.UserID <= 0 || !validNativeConversationID(after.ID) {
			return result, service.ErrNativeConversationInvalid
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+nativeAdminSelect+`
		FROM hahacode_browser_conversations c JOIN users u ON u.id=c.user_id
		WHERE c.deleted_at IS NULL AND u.deleted_at IS NULL AND ($1::bigint=0 OR c.user_id=$1)
		AND ($2::timestamptz IS NULL OR (c.updated_at,c.user_id,c.id)<($2,$3,$4::uuid))
		ORDER BY c.updated_at DESC,c.user_id DESC,c.id DESC LIMIT $5`, userID, officeNullableTime(after.At), after.UserID, officeNullableUUID(after.ID), limit+1)
	if err != nil {
		return result, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if len(result.Items) == limit {
			last := result.Items[limit-1]
			value, err := json.Marshal(nativeAdminCursor{At: last.UpdatedAt, ID: last.ID, UserID: last.UserID})
			if err != nil {
				return result, err
			}
			result.NextCursor = base64.RawURLEncoding.EncodeToString(value)
			break
		}
		item, err := scanNativeAdminEntry(rows)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (r *nativeConversationSyncRepository) NativeConversationAdminDetail(ctx context.Context, userID int64, id string, before int64) (service.NativeConversationAdminDetail, error) {
	result := service.NativeConversationAdminDetail{Turns: []service.NativeConversationTurn{}, Usage: map[string][]service.NativeConversationAdminUsage{}}
	if userID <= 0 || !validNativeConversationID(id) || before < 0 {
		return result, service.ErrNativeConversationInvalid
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()
	result.Entry, err = scanNativeAdminEntry(tx.QueryRowContext(ctx, `SELECT `+nativeAdminSelect+`
		FROM hahacode_browser_conversations c JOIN users u ON u.id=c.user_id
		WHERE c.user_id=$1 AND c.id=$2 AND c.deleted_at IS NULL AND u.deleted_at IS NULL`, userID, id))
	if err != nil {
		return result, err
	}
	const pageSize = 15
	rows, err := tx.QueryContext(ctx, `SELECT revision,kind,turn_id::text,payload-'context'
		FROM hahacode_browser_conversation_changes WHERE user_id=$1 AND conversation_id=$2 AND kind='turn'
		AND ($3::bigint=0 OR revision<$3) ORDER BY revision DESC LIMIT $4`, userID, id, before, pageSize+1)
	if err != nil {
		return result, err
	}
	changes, more, err := scanNativeConversationChanges(rows, pageSize)
	if err != nil {
		return result, err
	}
	if more {
		result.PreviousBefore = changes[len(changes)-1].Revision
	} else {
		var encoded []byte
		if err = tx.QueryRowContext(ctx, `SELECT snapshot FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$2`, userID, id).Scan(&encoded); err != nil {
			return result, err
		}
		var snapshot service.NativeConversationSnapshot
		if err = json.Unmarshal(encoded, &snapshot); err != nil {
			return result, err
		}
		if snapshot.Version == 1 {
			if err := projectLegacyRevocations(ctx, tx, userID, &snapshot); err != nil {
				return result, err
			}
			result.LegacySnapshot = &snapshot
		}
	}
	slices.Reverse(changes)
	for _, entry := range changes {
		result.Turns = append(result.Turns, *entry.Turn)
	}
	if err = loadNativeAdminFiles(ctx, tx, userID, id, result.Turns); err != nil {
		return result, err
	}
	if err = loadNativeAdminUsage(ctx, tx, userID, result.Turns, result.Usage); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func loadNativeAdminFiles(ctx context.Context, tx *sql.Tx, userID int64, id string, turns []service.NativeConversationTurn) error {
	if len(turns) == 0 {
		return nil
	}
	byID := make(map[string]*service.NativeConversationTurn, len(turns))
	turnIDs := make([]string, 0, len(turns))
	for i := range turns {
		turn := &turns[i]
		byID[turn.ID] = turn
		turnIDs = append(turnIDs, turn.ID)
	}
	rows, err := tx.QueryContext(ctx, `SELECT turn_id::text,payload FROM hahacode_browser_conversation_changes
		WHERE user_id=$1 AND conversation_id=$2 AND kind='files' AND turn_id=ANY($3::uuid[]) ORDER BY revision`, userID, id, pq.Array(turnIDs))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var turnID string
		var raw []byte
		if err := rows.Scan(&turnID, &raw); err != nil {
			return err
		}
		var files []service.NativeConversationFile
		if err := json.Unmarshal(raw, &files); err != nil {
			return err
		}
		turn := byID[turnID]
		for _, file := range files {
			if i := slices.IndexFunc(turn.Files, func(previous service.NativeConversationFile) bool { return previous.VersionID == file.VersionID }); i >= 0 {
				turn.Files[i] = file
			}
		}
	}
	return rows.Err()
}

func loadNativeAdminUsage(ctx context.Context, tx *sql.Tx, userID int64, turns []service.NativeConversationTurn, usage map[string][]service.NativeConversationAdminUsage) error {
	var modelIDs, searchIDs []string
	for _, turn := range turns {
		modelIDs = append(modelIDs, turn.ModelOperationIDs...)
		searchIDs = append(searchIDs, turn.RemoteOperationIDs...)
	}
	if len(modelIDs)+len(searchIDs) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `WITH operations AS (
		SELECT operation_id,request_id,api_key_id,status,'model' AS kind,'client:'||request_id AS usage_id
		FROM hahacode_browser_model_operations WHERE user_id=$1 AND operation_id=ANY($2::uuid[])
		UNION ALL
		SELECT operation_id,'hahacode-search:'||operation_id,api_key_id,status,'search','hahacode-search:'||operation_id
		FROM hahacode_search_operations WHERE user_id=$1 AND operation_id=ANY($3::uuid[])
	) SELECT o.operation_id::text,o.request_id,o.kind,o.status,COALESCE(l.input_tokens,0),COALESCE(l.output_tokens,0),
		COALESCE(l.cache_read_tokens,0),COALESCE(l.cache_creation_tokens,0),l.actual_cost,l.duration_ms
		FROM operations o LEFT JOIN LATERAL (SELECT input_tokens,output_tokens,cache_read_tokens,cache_creation_tokens,actual_cost,duration_ms
		FROM usage_logs WHERE user_id=$1 AND api_key_id=o.api_key_id AND request_id=o.usage_id ORDER BY id DESC LIMIT 1) l ON TRUE`,
		userID, pq.Array(modelIDs), pq.Array(searchIDs))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	byOperation := map[string]service.NativeConversationAdminUsage{}
	for rows.Next() {
		var entry service.NativeConversationAdminUsage
		if err = rows.Scan(&entry.OperationID, &entry.RequestID, &entry.Kind, &entry.Status, &entry.InputTokens, &entry.OutputTokens,
			&entry.CacheReadTokens, &entry.CacheWriteTokens, &entry.CostUSD, &entry.DurationMS); err != nil {
			return err
		}
		byOperation[entry.Kind+entry.OperationID] = entry
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, turn := range turns {
		for _, id := range turn.ModelOperationIDs {
			if entry, ok := byOperation["model"+id]; ok {
				usage[turn.ID] = append(usage[turn.ID], entry)
			}
		}
		for _, id := range turn.RemoteOperationIDs {
			if entry, ok := byOperation["search"+id]; ok {
				usage[turn.ID] = append(usage[turn.ID], entry)
			}
		}
	}
	return nil
}
