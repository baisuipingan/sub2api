package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const nativeProjectColumns = `id::text,name,revision,files_enabled,created_at,updated_at`

type nativeProjectsRepository struct {
	db *sql.DB
}

func NewNativeProjectsRepository(db *sql.DB) service.NativeProjectsRepository {
	return &nativeProjectsRepository{db: db}
}

func scanNativeProject(row officeScanner) (project service.NativeProject, err error) {
	err = row.Scan(&project.ID, &project.Name, &project.Revision, &project.FilesEnabled, &project.CreatedAt, &project.UpdatedAt)
	return
}

func scanNativeProjectMembership(row officeScanner) (membership service.NativeProjectMembership, err error) {
	err = row.Scan(&membership.ConversationID, &membership.ProjectID, &membership.Revision)
	return
}

func readNativeProjectForUpdate(ctx context.Context, tx *sql.Tx, userID int64, id string) (project service.NativeProject, deleted bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT `+nativeProjectColumns+`,deleted_at IS NOT NULL
		FROM hahacode_browser_projects WHERE user_id=$1 AND id=$2 FOR UPDATE`, userID, id).
		Scan(&project.ID, &project.Name, &project.Revision, &project.FilesEnabled, &project.CreatedAt, &project.UpdatedAt, &deleted)
	return
}

func (r *nativeProjectsRepository) ListNativeProjects(ctx context.Context, userID int64) (service.NativeProjects, error) {
	catalog := service.NativeProjects{Projects: []service.NativeProject{}, Memberships: []service.NativeProjectMembership{}}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return catalog, err
	}
	defer func() { _ = tx.Rollback() }()

	projects, err := tx.QueryContext(ctx, `SELECT `+nativeProjectColumns+`
		FROM hahacode_browser_projects WHERE user_id=$1 AND deleted_at IS NULL ORDER BY updated_at DESC,id`, userID)
	if err != nil {
		return catalog, err
	}
	defer func() { _ = projects.Close() }()
	for projects.Next() {
		record, err := scanNativeProject(projects)
		if err != nil {
			return catalog, err
		}
		catalog.Projects = append(catalog.Projects, record)
	}
	if err := projects.Err(); err != nil {
		return catalog, err
	}

	memberships, err := tx.QueryContext(ctx, `SELECT m.conversation_id::text,m.project_id::text,m.revision
		FROM hahacode_browser_project_memberships m
		JOIN hahacode_browser_conversations c ON c.user_id=m.user_id AND c.id=m.conversation_id
		WHERE m.user_id=$1 AND c.deleted_at IS NULL ORDER BY m.conversation_id`, userID)
	if err != nil {
		return catalog, err
	}
	defer func() { _ = memberships.Close() }()
	for memberships.Next() {
		record, err := scanNativeProjectMembership(memberships)
		if err != nil {
			return catalog, err
		}
		catalog.Memberships = append(catalog.Memberships, record)
	}
	if err := memberships.Err(); err != nil {
		return catalog, err
	}
	return catalog, tx.Commit()
}

func (r *nativeProjectsRepository) PutNativeProject(ctx context.Context, userID int64, id string, input service.NativeProjectPut) (service.NativeProject, bool, error) {
	var project service.NativeProject
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return project, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectUser(ctx, tx, userID); err != nil {
		return project, false, err
	}

	project, deleted, err := readNativeProjectForUpdate(ctx, tx, userID, id)
	if deleted {
		return service.NativeProject{}, false, service.ErrNativeProjectNotFound
	}
	if errors.Is(err, sql.ErrNoRows) {
		if input.ExpectedRevision != 0 {
			return project, false, service.ErrNativeProjectNotFound
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hahacode_browser_projects WHERE user_id=$1 AND deleted_at IS NULL`, userID).Scan(&count); err != nil {
			return project, false, err
		}
		if count >= service.NativeProjectLimit {
			return project, false, service.ErrNativeProjectCapacity
		}
		project, err = scanNativeProject(tx.QueryRowContext(ctx, `INSERT INTO hahacode_browser_projects
			(user_id,id,name,files_enabled) VALUES ($1,$2,$3,$4) RETURNING `+nativeProjectColumns,
			userID, id, input.Name, input.FilesEnabled))
	} else if err == nil {
		same := project.Name == input.Name && project.FilesEnabled == input.FilesEnabled
		if same && (input.ExpectedRevision == project.Revision || input.ExpectedRevision == project.Revision-1) {
			return project, false, nil
		}
		if input.ExpectedRevision != project.Revision {
			return project, true, nil
		}
		project, err = scanNativeProject(tx.QueryRowContext(ctx, `UPDATE hahacode_browser_projects
			SET name=$3,files_enabled=$4,revision=revision+1,updated_at=NOW()
			WHERE user_id=$1 AND id=$2 RETURNING `+nativeProjectColumns,
			userID, id, input.Name, input.FilesEnabled))
	}
	if err != nil {
		return project, false, err
	}
	return project, false, tx.Commit()
}

func (r *nativeProjectsRepository) DeleteNativeProject(ctx context.Context, userID int64, id string, input service.NativeProjectDelete) (service.NativeProjectDeletion, *service.NativeProject, error) {
	var empty service.NativeProjectDeletion
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectUser(ctx, tx, userID); err != nil {
		return empty, nil, err
	}
	project, deleted, err := readNativeProjectForUpdate(ctx, tx, userID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, nil, service.ErrNativeProjectNotFound
	}
	if err != nil {
		return empty, nil, err
	}
	if deleted {
		result, err := readNativeProjectDeletion(ctx, tx, userID, id)
		return result, nil, err
	}
	if project.Revision != input.ExpectedRevision {
		return empty, &project, nil
	}
	active, err := nativeProjectConversationIDs(ctx, tx, userID, id, false)
	if err != nil {
		return empty, nil, err
	}
	for _, conversationID := range active {
		if _, err := deleteNativeConversationInTransaction(ctx, tx, userID, conversationID, input.KeepFiles); err != nil {
			return empty, nil, err
		}
	}
	// Leave recent downloads time to finish. The object cleanup worker removes
	// these objects after the file heads are released by the state FK.
	if _, err := tx.ExecContext(ctx, `UPDATE hahacode_browser_project_objects o SET cleanup_after=NOW()+INTERVAL '10 minutes'
		FROM hahacode_browser_project_file_heads h
		WHERE h.user_id=$1 AND h.project_id=$2 AND (o.user_id,o.project_id,o.id)=(h.user_id,h.project_id,h.object_id)`, userID, id); err != nil {
		return empty, nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM hahacode_browser_project_file_states WHERE user_id=$1 AND project_id=$2`, userID, id); err != nil {
		return empty, nil, err
	}
	// Keep membership tombstones with the deleted project. Catalog queries
	// already omit deleted conversations, and these IDs support replay after
	// a lost response or an offline device reconnects.
	if _, err := tx.ExecContext(ctx, `UPDATE hahacode_browser_projects SET deleted_at=NOW(),files_enabled=false,name='Deleted',delete_keep_files=$3
		WHERE user_id=$1 AND id=$2`, userID, id, input.KeepFiles); err != nil {
		return empty, nil, err
	}
	result, err := readNativeProjectDeletion(ctx, tx, userID, id)
	if err != nil {
		return empty, nil, err
	}
	return result, nil, tx.Commit()
}

func nativeProjectConversationIDs(ctx context.Context, tx *sql.Tx, userID int64, id string, includeDeleted bool) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id::text FROM hahacode_browser_project_memberships m
		JOIN hahacode_browser_conversations c ON (c.user_id,c.id)=(m.user_id,m.conversation_id)
		WHERE m.user_id=$1 AND m.project_id=$2 AND ($3 OR c.deleted_at IS NULL) ORDER BY c.id`, userID, id, includeDeleted)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func readNativeProjectDeletion(ctx context.Context, tx *sql.Tx, userID int64, id string) (result service.NativeProjectDeletion, err error) {
	err = tx.QueryRowContext(ctx, `SELECT delete_keep_files FROM hahacode_browser_projects
		WHERE user_id=$1 AND id=$2 AND deleted_at IS NOT NULL`, userID, id).Scan(&result.KeptFiles)
	if errors.Is(err, sql.ErrNoRows) {
		return result, service.ErrNativeProjectNotFound
	}
	if err != nil {
		return result, err
	}
	result.Deleted = true
	result.ConversationIDs, err = nativeProjectConversationIDs(ctx, tx, userID, id, true)
	return result, err
}

func (r *nativeProjectsRepository) GetNativeProjectDeletion(ctx context.Context, userID int64, id string) (service.NativeProjectDeletion, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return service.NativeProjectDeletion{}, err
	}
	defer func() { _ = tx.Rollback() }()
	return readNativeProjectDeletion(ctx, tx, userID, id)
}

func (r *nativeProjectsRepository) PreviewNativeProjectDeletion(ctx context.Context, userID int64, id string) (result service.NativeProjectDeletePreview, err error) {
	err = r.db.QueryRowContext(ctx, `WITH project_conversations AS (
		SELECT c.id FROM hahacode_browser_project_memberships m
		JOIN hahacode_browser_conversations c ON (c.user_id,c.id)=(m.user_id,m.conversation_id)
		WHERE m.user_id=$1 AND m.project_id=$2 AND c.deleted_at IS NULL
	), file_refs AS (
		SELECT conversation_id,resource_id,cloud_version_id FROM hahacode_browser_conversation_file_refs WHERE user_id=$1
		UNION ALL
		SELECT conversation_id,resource_id,cloud_version_id FROM hahacode_browser_legacy_file_refs WHERE user_id=$1
	)
	SELECT (SELECT count(*) FROM project_conversations),
		(SELECT count(*) FROM hahacode_browser_project_file_heads WHERE user_id=$1 AND project_id=$2),
		(SELECT count(DISTINCT r.id) FROM file_refs f
		 JOIN project_conversations c ON c.id=f.conversation_id
		 JOIN office_resources r ON r.user_id=$1 AND r.id=f.resource_id AND NOT r.in_library AND r.deleted_at IS NULL
		 JOIN office_resource_versions v ON v.user_id=$1 AND v.id=f.cloud_version_id AND v.state='ready'
		 WHERE NOT EXISTS (SELECT 1 FROM file_refs outside
		                   WHERE outside.resource_id=r.id AND NOT EXISTS (SELECT 1 FROM project_conversations WHERE id=outside.conversation_id))
		   AND NOT EXISTS (SELECT 1 FROM office_resource_refs other
		                   JOIN office_resource_versions ov ON ov.id=other.version_id AND ov.resource_id=r.id
		                   JOIN office_agent_conversations oc ON oc.user_id=other.user_id AND oc.id=other.conversation_id
		                   WHERE other.user_id=$1 AND oc.deleted_at IS NULL))
	FROM hahacode_browser_projects WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL`, userID, id).
		Scan(&result.Conversations, &result.ProjectFiles, &result.ExclusiveFiles)
	if errors.Is(err, sql.ErrNoRows) {
		return result, service.ErrNativeProjectNotFound
	}
	return result, err
}

func (r *nativeProjectsRepository) PutNativeProjectMembership(ctx context.Context, userID int64, conversationID string, input service.NativeProjectMembershipPut) (membership service.NativeProjectMembership, conflict bool, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return membership, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectUser(ctx, tx, userID); err != nil {
		return membership, false, err
	}
	conversation, err := lockNativeConversation(ctx, tx, userID, conversationID)
	if err != nil {
		return membership, false, err
	}
	if conversation.Deleted {
		return membership, false, service.ErrNativeConversationNotFound
	}
	if input.ProjectID != nil {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id::text FROM hahacode_browser_projects WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL`,
			userID, *input.ProjectID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return membership, false, service.ErrNativeProjectNotFound
		}
		if err != nil {
			return membership, false, err
		}
	}
	current, err := scanNativeProjectMembership(tx.QueryRowContext(ctx, `SELECT conversation_id::text,project_id::text,revision
		FROM hahacode_browser_project_memberships WHERE user_id=$1 AND conversation_id=$2`, userID, conversationID))
	if errors.Is(err, sql.ErrNoRows) {
		current.ConversationID = conversationID
	} else if err != nil {
		return membership, false, err
	}
	if current.Revision > 0 && equalNativeProjectIDs(current.ProjectID, input.ProjectID) &&
		(input.ExpectedRevision == current.Revision || input.ExpectedRevision == current.Revision-1) {
		return current, false, nil
	}
	if input.ExpectedRevision != current.Revision {
		return current, true, nil
	}
	if current.Revision == 0 {
		if err := checkNativeProjectMembershipCapacity(ctx, tx, userID); err != nil {
			return membership, false, err
		}
	}

	membership, err = scanNativeProjectMembership(tx.QueryRowContext(ctx, `INSERT INTO hahacode_browser_project_memberships AS m
		(user_id,conversation_id,project_id) VALUES ($1,$2,$3)
		ON CONFLICT (user_id,conversation_id) DO UPDATE SET project_id=EXCLUDED.project_id,revision=m.revision+1
		RETURNING m.conversation_id::text,m.project_id::text,m.revision`, userID, conversationID, input.ProjectID))
	if err != nil {
		return membership, false, err
	}
	return membership, false, tx.Commit()
}

func lockNativeProjectUser(ctx context.Context, tx *sql.Tx, userID int64) error {
	if err := officeLockUser(ctx, tx, userID); err != nil {
		return err
	}
	return officeRequireActiveUser(ctx, tx, userID)
}

func equalNativeProjectIDs(first, second *string) bool {
	if first == nil || second == nil {
		return first == second
	}
	return *first == *second
}

func checkNativeProjectMembershipCapacity(ctx context.Context, tx *sql.Tx, userID int64) error {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hahacode_browser_project_memberships m
		JOIN hahacode_browser_conversations c ON c.user_id=m.user_id AND c.id=m.conversation_id
		WHERE m.user_id=$1 AND c.deleted_at IS NULL`, userID).Scan(&count); err != nil {
		return err
	}
	if count >= service.NativeProjectMembershipLimit {
		return service.ErrNativeProjectCapacity
	}
	return nil
}

func inheritNativeProjectMembership(ctx context.Context, tx *sql.Tx, userID int64, sourceID, targetID string) error {
	var projectID string
	err := tx.QueryRowContext(ctx, `SELECT project_id::text FROM hahacode_browser_project_memberships
		WHERE user_id=$1 AND conversation_id=$2 AND project_id IS NOT NULL`, userID, sourceID).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := checkNativeProjectMembershipCapacity(ctx, tx, userID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO hahacode_browser_project_memberships
		(user_id,conversation_id,project_id) VALUES ($1,$2,$3)`, userID, targetID, projectID)
	return err
}
