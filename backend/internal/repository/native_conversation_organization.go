package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

func (r *nativeConversationSyncRepository) ArchiveNativeConversation(ctx context.Context, userID int64, id string, input service.NativeConversationArchive) (result service.NativeConversationMutation, conflict bool, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return result, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return result, false, err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return result, false, err
	}
	record, err := lockNativeConversation(ctx, tx, userID, id)
	if err != nil {
		return result, false, err
	}
	result = service.NativeConversationMutation{Conversation: record, Revision: record.Revision}
	if record.Deleted {
		return result, true, nil
	}
	if record.Archived == *input.Archived {
		return result, false, nil
	}
	if record.ArchiveRevision != input.ExpectedArchiveRevision {
		return result, true, nil
	}
	// 归档会话时同步取消置顶状态，避免已归档会话继续出现在置顶区。
	result.Conversation, err = scanNativeConversation(tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations
		SET archived=$3,
			archive_revision=archive_revision+1,
			pinned=CASE WHEN $3 THEN FALSE ELSE pinned END,
			pinned_at=CASE WHEN $3 THEN NULL ELSE pinned_at END,
			pin_revision=CASE WHEN $3 AND pinned THEN pin_revision+1 ELSE pin_revision END,
			updated_at=NOW()
		WHERE user_id=$1 AND id=$2 RETURNING `+nativeConversationMetadataColumns, userID, id, *input.Archived), false)
	if err != nil {
		return result, false, err
	}
	return result, false, tx.Commit()
}

// PinNativeConversation 持久化更新会话的多端置顶状态与乐观锁版本（pin_revision）。
func (r *nativeConversationSyncRepository) PinNativeConversation(ctx context.Context, userID int64, id string, input service.NativeConversationPin) (result service.NativeConversationMutation, conflict bool, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return result, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return result, false, err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return result, false, err
	}
	record, err := lockNativeConversation(ctx, tx, userID, id)
	if err != nil {
		return result, false, err
	}
	result = service.NativeConversationMutation{Conversation: record, Revision: record.Revision}
	if record.Deleted {
		return result, true, nil
	}
	if record.Archived && *input.Pinned {
		return result, false, service.ErrNativeConversationInvalid
	}
	if record.Pinned == *input.Pinned {
		return result, false, nil
	}
	if record.PinRevision != input.ExpectedPinRevision {
		return result, true, nil
	}
	// 故意不改写 updated_at，避免取消置顶后扰乱会话原本的最近对话时间排序。
	result.Conversation, err = scanNativeConversation(tx.QueryRowContext(ctx, `UPDATE hahacode_browser_conversations
		SET pinned=$3,
			pinned_at=CASE WHEN $3 THEN NOW() ELSE NULL END,
			pin_revision=pin_revision+1
		WHERE user_id=$1 AND id=$2 RETURNING `+nativeConversationMetadataColumns, userID, id, *input.Pinned), false)
	if err != nil {
		return result, false, err
	}
	return result, false, tx.Commit()
}

func (r *nativeConversationSyncRepository) ForkNativeConversation(ctx context.Context, userID int64, id string, input service.NativeConversationFork) (result service.NativeConversationMutation, conflict bool, err error) {
	digest, err := nativeMutationDigest("fork", input)
	if err != nil {
		return result, false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return result, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return result, false, err
	}
	if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
		return result, false, err
	}
	source, err := lockNativeConversation(ctx, tx, userID, id)
	if err != nil {
		return result, false, err
	}
	if source.Deleted {
		return service.NativeConversationMutation{Conversation: source}, true, nil
	}
	if previous, conflict, found, err := lookupNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest); found || err != nil {
		return previous, conflict, err
	}
	var revision int64
	var contextVersion string
	err = tx.QueryRowContext(ctx, `SELECT c.revision,c.context_version
		FROM hahacode_browser_conversation_changes c
		WHERE c.user_id=$1 AND c.conversation_id=$2 AND c.kind='turn' AND c.turn_id=$3
		AND NOT EXISTS (SELECT 1 FROM hahacode_browser_conversation_changes replacement
			WHERE replacement.user_id=c.user_id AND replacement.conversation_id=c.conversation_id
			AND replacement.kind='turn' AND replacement.revision>c.revision
			AND replacement.payload->>'replace_turn_id'=c.turn_id::text)`, userID, id, input.TurnID).Scan(&revision, &contextVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return service.NativeConversationMutation{Conversation: source}, true, nil
	}
	if err != nil {
		return result, false, err
	}
	var pendingFiles bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM hahacode_browser_conversation_file_refs f
		JOIN hahacode_browser_conversation_changes c ON c.user_id=f.user_id AND c.conversation_id=f.conversation_id
			AND c.turn_id=f.turn_id AND c.kind='turn'
		LEFT JOIN office_resource_versions v ON v.user_id=f.user_id AND v.resource_id=f.resource_id AND v.id=f.cloud_version_id
		WHERE f.user_id=$1 AND f.conversation_id=$2 AND c.revision<=$3
			AND (v.id IS NULL OR v.state<>'ready')
			AND NOT EXISTS (SELECT 1 FROM hahacode_browser_conversation_changes replacement
				WHERE replacement.user_id=c.user_id AND replacement.conversation_id=c.conversation_id
				AND replacement.kind='turn' AND replacement.revision<= $3 AND replacement.payload->>'replace_turn_id'=c.turn_id::text)
		)`, userID, id, revision).Scan(&pendingFiles)
	if err != nil {
		return result, false, err
	}
	if pendingFiles {
		return result, false, service.ErrNativeConversationForkFilesPending
	}
	if err := checkNativeConversationCapacity(ctx, tx, userID, id, revision, revision, 0, true); err != nil {
		return result, false, err
	}
	title := []rune(source.Title)
	const suffix = "（分支）"
	title = title[:min(len(title), 200-len([]rune(suffix)))]
	target, err := scanNativeConversation(tx.QueryRowContext(ctx, `INSERT INTO hahacode_browser_conversations
		(user_id,id,title,revision,branch_from,snapshot,sync_version,legacy_revision,head_turn_id,context_version,history_bytes)
		SELECT $1,$2,$3,$4,$5,
			CASE WHEN legacy_revision<=$4 THEN snapshot ELSE '{}' END,2,
			CASE WHEN legacy_revision<=$4 THEN legacy_revision ELSE NULL END,$6,$7,
			CASE WHEN legacy_revision<=$4 THEN octet_length(snapshot::text) ELSE 0 END+
				COALESCE((SELECT SUM(octet_length(payload::text)) FROM hahacode_browser_conversation_changes
					WHERE user_id=$1 AND conversation_id=$5 AND revision<=$4),0)
		FROM hahacode_browser_conversations WHERE user_id=$1 AND id=$5
		RETURNING `+nativeConversationMetadataColumns, userID, uuid.NewString(), strings.TrimSpace(string(title))+suffix,
		revision, id, input.TurnID, contextVersion), false)
	if err != nil {
		return result, false, err
	}
	if err := copyNativeConversationBranch(ctx, tx, userID, id, target.ID, revision, true); err != nil {
		return result, false, err
	}
	if err := inheritNativeProjectMembership(ctx, tx, userID, id, target.ID); err != nil {
		return result, false, err
	}
	result = service.NativeConversationMutation{Conversation: target, Revision: revision, TurnID: input.TurnID, Branched: true}
	if err := recordNativeConversationMutation(ctx, tx, userID, id, input.OperationID, digest, result); err != nil {
		return result, false, err
	}
	return result, false, tx.Commit()
}
