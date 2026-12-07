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

func (r *nativeProjectsRepository) ListNativeProjects(ctx context.Context, userID int64) (service.NativeProjects, error) {
	catalog := service.NativeProjects{Projects: []service.NativeProject{}, Memberships: []service.NativeProjectMembership{}}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return catalog, err
	}
	defer func() { _ = tx.Rollback() }()

	projects, err := tx.QueryContext(ctx, `SELECT `+nativeProjectColumns+`
		FROM hahacode_browser_projects WHERE user_id=$1 ORDER BY updated_at DESC,id`, userID)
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

	project, err = scanNativeProject(tx.QueryRowContext(ctx, `SELECT `+nativeProjectColumns+`
		FROM hahacode_browser_projects WHERE user_id=$1 AND id=$2`, userID, id))
	if errors.Is(err, sql.ErrNoRows) {
		if input.ExpectedRevision != 0 {
			return project, false, service.ErrNativeProjectNotFound
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hahacode_browser_projects WHERE user_id=$1`, userID).Scan(&count); err != nil {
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
		err := tx.QueryRowContext(ctx, `SELECT id::text FROM hahacode_browser_projects WHERE user_id=$1 AND id=$2`,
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
