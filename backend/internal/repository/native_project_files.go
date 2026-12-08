package repository

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

type nativeProjectFilesRepository struct{ db *sql.DB }

func NewNativeProjectFilesRepository(db *sql.DB) service.NativeProjectFilesRepository {
	return &nativeProjectFilesRepository{db: db}
}

func lockNativeProjectFileAccess(ctx context.Context, tx *sql.Tx, userID int64, projectID string, write bool) error {
	// Write operations across one user's projects share the existing file quota lock.
	if write {
		if err := officeLockUser(ctx, tx, userID); err != nil {
			return err
		}
		if err := officeRequireActiveUser(ctx, tx, userID); err != nil {
			return err
		}
	}
	lock := " FOR SHARE OF p, u"
	if write {
		lock = " FOR UPDATE OF p"
	}
	var projectEnabled bool
	err := tx.QueryRowContext(ctx, `SELECT p.files_enabled FROM hahacode_browser_projects p JOIN users u ON u.id=p.user_id
		WHERE p.user_id=$1 AND p.id=$2::uuid AND p.deleted_at IS NULL AND u.deleted_at IS NULL AND u.status='active'`+lock,
		userID, projectID).Scan(&projectEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrNativeProjectNotFound
	}
	if err != nil {
		return err
	}
	var globalEnabled sql.NullBool
	err = tx.QueryRowContext(ctx, `SELECT (NULLIF(value,'')::jsonb->>'files_enabled')::boolean FROM settings
		WHERE key=$1 FOR SHARE`, service.SettingKeyWorkbenchConfig).Scan(&globalEnabled)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !projectEnabled || !globalEnabled.Bool {
		return service.ErrNativeProjectFileDisabled
	}
	return nil
}

func readNativeProjectFileManifest(ctx context.Context, tx *sql.Tx, userID int64, projectID string) (service.NativeProjectFileManifest, error) {
	manifest := service.NativeProjectFileManifest{Files: []service.NativeProjectFile{}}
	err := tx.QueryRowContext(ctx, `SELECT revision FROM hahacode_browser_project_file_states WHERE user_id=$1 AND project_id=$2::uuid`,
		userID, projectID).Scan(&manifest.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return manifest, nil
	}
	if err != nil {
		return manifest, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT h.path,h.version_id,h.sha256,o.bytes,h.mime
		FROM hahacode_browser_project_file_heads h JOIN hahacode_browser_project_objects o
		ON (o.user_id,o.project_id,o.id)=(h.user_id,h.project_id,h.object_id)
		WHERE h.user_id=$1 AND h.project_id=$2::uuid ORDER BY h.path`, userID, projectID)
	if err != nil {
		return manifest, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var file service.NativeProjectFile
		if err = rows.Scan(&file.Path, &file.VersionID, &file.SHA256, &file.Bytes, &file.MIME); err != nil {
			return manifest, err
		}
		manifest.Files = append(manifest.Files, file)
	}
	return manifest, rows.Err()
}

func (r *nativeProjectFilesRepository) ListNativeProjectFiles(ctx context.Context, userID int64, projectID string) (service.NativeProjectFileManifest, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.NativeProjectFileManifest{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectFileAccess(ctx, tx, userID, projectID, false); err != nil {
		return service.NativeProjectFileManifest{}, err
	}
	return readNativeProjectFileManifest(ctx, tx, userID, projectID)
}

func (r *nativeProjectFilesRepository) GetNativeProjectFile(ctx context.Context, userID int64, projectID, versionID string) (service.NativeProjectFile, service.NativeProjectFileObject, error) {
	var file service.NativeProjectFile
	object := service.NativeProjectFileObject{UserID: userID, ProjectID: projectID}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return file, object, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectFileAccess(ctx, tx, userID, projectID, false); err != nil {
		return file, object, err
	}
	err = tx.QueryRowContext(ctx, `SELECT h.path,h.version_id,h.sha256,o.bytes,h.mime,o.id,o.storage_endpoint,o.storage_region,o.storage_bucket
		FROM hahacode_browser_project_file_heads h JOIN hahacode_browser_project_objects o
		ON (o.user_id,o.project_id,o.id)=(h.user_id,h.project_id,h.object_id)
		WHERE h.user_id=$1 AND h.project_id=$2::uuid AND h.version_id=$3::uuid`, userID, projectID, versionID).
		Scan(&file.Path, &file.VersionID, &file.SHA256, &file.Bytes, &file.MIME, &object.ID,
			&object.Storage.Endpoint, &object.Storage.Region, &object.Storage.Bucket)
	if errors.Is(err, sql.ErrNoRows) {
		err = service.ErrNativeProjectFileNotFound
	}
	return file, object, err
}

type nativeProjectFilePlan struct {
	files   []service.NativeProjectFile
	touched []service.NativeProjectFileChange
	bytes   int64
}

func planNativeProjectFiles(manifest service.NativeProjectFileManifest, revision int64, changes []service.NativeProjectFileChange) (nativeProjectFilePlan, error) {
	plan := nativeProjectFilePlan{}
	if revision > manifest.Revision {
		return plan, service.ErrNativeProjectFileConflict
	}
	files := make(map[string]service.NativeProjectFile, len(manifest.Files))
	versions := make(map[string]service.NativeProjectFile, len(manifest.Files))
	for _, file := range manifest.Files {
		files[file.Path] = file
		versions[file.VersionID] = file
	}
	for _, change := range changes {
		file, exists := files[change.Path]
		if change.Kind == "delete" {
			if !exists {
				continue
			}
			delete(files, change.Path)
		} else {
			if exists && file == change.NativeProjectFile {
				continue
			}
			if _, exists := versions[change.VersionID]; exists {
				return nativeProjectFilePlan{}, service.ErrNativeProjectFileConflict
			}
			files[change.Path] = change.NativeProjectFile
		}
		plan.touched = append(plan.touched, change)
	}
	// If all requested paths already match, the original update can be acknowledged
	// even when another device committed an unrelated change in the meantime.
	if len(plan.touched) == 0 {
		return plan, nil
	}
	if revision != manifest.Revision {
		return nativeProjectFilePlan{}, service.ErrNativeProjectFileConflict
	}
	if len(files) > service.NativeProjectFilesMaxCount {
		return nativeProjectFilePlan{}, service.ErrNativeProjectFileQuota
	}
	plan.files = make([]service.NativeProjectFile, 0, len(files))
	for path, file := range files {
		for i := strings.IndexByte(path, '/'); i >= 0; {
			if _, conflict := files[path[:i]]; conflict {
				return nativeProjectFilePlan{}, service.ErrNativeProjectFileInvalid
			}
			next := strings.IndexByte(path[i+1:], '/')
			if next < 0 {
				break
			}
			i += next + 1
		}
		plan.bytes += file.Bytes
		plan.files = append(plan.files, file)
	}
	if plan.bytes > service.NativeProjectFilesMaxBytes {
		return nativeProjectFilePlan{}, service.ErrNativeProjectFileQuota
	}
	sort.Slice(plan.files, func(i, j int) bool { return plan.files[i].Path < plan.files[j].Path })
	return plan, nil
}

func checkNativeProjectAccountQuota(ctx context.Context, tx *sql.Tx, userID int64, projectID string, plan nativeProjectFilePlan) error {
	var bytes int64
	var count int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(o.bytes),0),COUNT(*)
		FROM hahacode_browser_project_file_heads h JOIN hahacode_browser_project_objects o
		ON (o.user_id,o.project_id,o.id)=(h.user_id,h.project_id,h.object_id)
		WHERE h.user_id=$1 AND h.project_id<>$2::uuid`, userID, projectID).Scan(&bytes, &count)
	if err != nil {
		return err
	}
	if bytes+plan.bytes > service.NativeProjectAccountMaxBytes || count+len(plan.files) > service.NativeProjectAccountMaxCount {
		return service.ErrNativeProjectFileQuota
	}
	return nil
}

func (r *nativeProjectFilesRepository) PrepareNativeProjectFiles(ctx context.Context, userID int64, projectID string, revision int64, changes []service.NativeProjectFileChange, target service.NativeProjectFileStorage) (service.NativeProjectFilePreparation, error) {
	var prepared service.NativeProjectFilePreparation
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return prepared, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectFileAccess(ctx, tx, userID, projectID, true); err != nil {
		return prepared, err
	}
	prepared.Manifest, err = readNativeProjectFileManifest(ctx, tx, userID, projectID)
	if err != nil {
		return prepared, err
	}
	plan, err := planNativeProjectFiles(prepared.Manifest, revision, changes)
	if err != nil {
		return prepared, err
	}
	if len(plan.touched) == 0 {
		prepared.Applied = true
		return prepared, nil
	}
	if err := checkNativeProjectAccountQuota(ctx, tx, userID, projectID, plan); err != nil {
		return prepared, err
	}
	var bytes int64
	var count int
	for _, change := range plan.touched {
		if change.Kind == "write" {
			bytes += change.Bytes
			count++
		}
	}
	if count == 0 {
		return prepared, nil
	}
	var reservedBytes int64
	var reservedCount int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(bytes),0),COUNT(*) FROM hahacode_browser_project_objects WHERE user_id=$1`, userID).
		Scan(&reservedBytes, &reservedCount); err != nil {
		return prepared, err
	}
	if bytes+reservedBytes > service.NativeProjectReservedMaxBytes || count+reservedCount > service.NativeProjectReservedMaxCount {
		return prepared, service.ErrNativeProjectFileQuota
	}
	prepared.Objects = make(map[string]service.NativeProjectFileObject, count)
	for _, change := range plan.touched {
		if change.Kind != "write" {
			continue
		}
		object := service.NativeProjectFileObject{UserID: userID, ProjectID: projectID, ID: uuid.NewString(), Storage: target}
		if _, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_project_objects (user_id,project_id,id,bytes,storage_endpoint,storage_region,storage_bucket)
			VALUES($1,$2::uuid,$3::uuid,$4,$5,$6,$7)`, userID, projectID, object.ID, change.Bytes, target.Endpoint, target.Region, target.Bucket); err != nil {
			return prepared, err
		}
		prepared.Objects[change.Path] = object
	}
	return prepared, tx.Commit()
}

func (r *nativeProjectFilesRepository) CommitNativeProjectFiles(ctx context.Context, userID int64, projectID string, revision int64, changes []service.NativeProjectFileChange, objects map[string]service.NativeProjectFileObject) (service.NativeProjectFileManifest, error) {
	var manifest service.NativeProjectFileManifest
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return manifest, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNativeProjectFileAccess(ctx, tx, userID, projectID, true); err != nil {
		return manifest, err
	}
	manifest, err = readNativeProjectFileManifest(ctx, tx, userID, projectID)
	if err != nil {
		return manifest, err
	}
	plan, err := planNativeProjectFiles(manifest, revision, changes)
	if err != nil || len(plan.touched) == 0 {
		return manifest, err
	}
	if err := checkNativeProjectAccountQuota(ctx, tx, userID, projectID, plan); err != nil {
		return manifest, err
	}
	next := revision + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_project_file_states (user_id,project_id,revision)
		VALUES($1,$2::uuid,$3) ON CONFLICT (user_id,project_id) DO UPDATE SET revision=EXCLUDED.revision`, userID, projectID, next); err != nil {
		return manifest, err
	}
	for _, change := range plan.touched {
		// The previous version may be in the middle of an authenticated download.
		// Retain its object for the cleanup grace period without exposing its ID.
		if _, err := tx.ExecContext(ctx, `WITH dropped AS (
			DELETE FROM hahacode_browser_project_file_heads WHERE user_id=$1 AND project_id=$2::uuid AND path=$3 RETURNING object_id
		) UPDATE hahacode_browser_project_objects SET cleanup_after=NOW()+INTERVAL '10 minutes'
		  WHERE user_id=$1 AND project_id=$2::uuid AND id=(SELECT object_id FROM dropped)`, userID, projectID, change.Path); err != nil {
			return manifest, err
		}
		if change.Kind != "write" {
			continue
		}
		object, ok := objects[change.Path]
		if !ok || object.UserID != userID || object.ProjectID != projectID {
			return manifest, service.ErrNativeProjectFileConflict
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO hahacode_browser_project_file_heads (user_id,project_id,path,version_id,object_id,sha256,mime)
			SELECT user_id,project_id,$4,$5::uuid,id,$6,$7 FROM hahacode_browser_project_objects
			WHERE user_id=$1 AND project_id=$2::uuid AND id=$3::uuid AND bytes=$8 AND cleanup_after>NOW()`,
			userID, projectID, object.ID, change.Path, change.VersionID, change.SHA256, change.MIME, change.Bytes)
		if err != nil {
			return manifest, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return manifest, err
		}
		if count != 1 {
			return manifest, service.ErrNativeProjectFileConflict
		}
	}
	return service.NativeProjectFileManifest{Revision: next, Files: plan.files}, tx.Commit()
}

func (r *nativeProjectFilesRepository) HasNativeProjectStorage(ctx context.Context) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hahacode_browser_project_objects)`).Scan(&exists)
	return exists, err
}

func (r *nativeProjectFilesRepository) ReleaseDeletedNativeProjectFiles(ctx context.Context, maximumUsers, maximumFiles int) error {
	rows, err := r.db.QueryContext(ctx, `SELECT u.id FROM users u WHERE u.deleted_at IS NOT NULL AND EXISTS (
		SELECT 1 FROM hahacode_browser_project_file_heads h WHERE h.user_id=u.id
	) ORDER BY u.id LIMIT $1`, maximumUsers)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var owners []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		owners = append(owners, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Drain the row set before taking another connection for a write transaction.
	if err := rows.Close(); err != nil {
		return err
	}
	for _, owner := range owners {
		if err := r.releaseDeletedNativeProjectFiles(ctx, owner, maximumFiles); err != nil {
			return err
		}
	}
	return nil
}

func (r *nativeProjectFilesRepository) releaseDeletedNativeProjectFiles(ctx context.Context, owner int64, maximumFiles int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := officeLockUser(ctx, tx, owner); err != nil {
		return err
	}
	var deleted bool
	err = tx.QueryRowContext(ctx, `SELECT deleted_at IS NOT NULL FROM users WHERE id=$1 FOR SHARE`, owner).Scan(&deleted)
	// Physical deletion already cascades the heads. The object registry is not cascaded.
	if errors.Is(err, sql.ErrNoRows) || err == nil && !deleted {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH candidates AS (
		SELECT project_id,path FROM hahacode_browser_project_file_heads WHERE user_id=$1 ORDER BY project_id,path LIMIT $2
	), dropped AS (
		DELETE FROM hahacode_browser_project_file_heads h USING candidates c
		WHERE h.user_id=$1 AND (h.project_id,h.path)=(c.project_id,c.path)
		RETURNING h.project_id,h.object_id
	) UPDATE hahacode_browser_project_objects o SET cleanup_after=NOW()+INTERVAL '10 minutes'
	  FROM dropped d WHERE o.user_id=$1 AND (o.project_id,o.id)=(d.project_id,d.object_id)`, owner, maximumFiles)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *nativeProjectFilesRepository) ListNativeProjectFileOrphans(ctx context.Context, maximum int) ([]service.NativeProjectFileObject, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.user_id,o.project_id,o.id,o.storage_endpoint,o.storage_region,o.storage_bucket
		FROM hahacode_browser_project_objects o WHERE o.cleanup_after<=NOW() AND NOT EXISTS (
			SELECT 1 FROM hahacode_browser_project_file_heads h WHERE (h.user_id,h.project_id,h.object_id)=(o.user_id,o.project_id,o.id)
		) ORDER BY o.cleanup_after LIMIT $1`, maximum)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var items []service.NativeProjectFileObject
	for rows.Next() {
		var object service.NativeProjectFileObject
		if err := rows.Scan(&object.UserID, &object.ProjectID, &object.ID, &object.Storage.Endpoint, &object.Storage.Region, &object.Storage.Bucket); err != nil {
			return nil, err
		}
		items = append(items, object)
	}
	return items, rows.Err()
}

func (r *nativeProjectFilesRepository) DeleteNativeProjectFileOrphan(ctx context.Context, object service.NativeProjectFileObject) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM hahacode_browser_project_objects o
		WHERE o.user_id=$1 AND o.project_id=$2::uuid AND o.id=$3::uuid AND o.cleanup_after<=NOW() AND NOT EXISTS (
			SELECT 1 FROM hahacode_browser_project_file_heads h WHERE (h.user_id,h.project_id,h.object_id)=(o.user_id,o.project_id,o.id)
		)`, object.UserID, object.ProjectID, object.ID)
	return err
}

func (r *nativeProjectFilesRepository) DeferNativeProjectFileOrphan(ctx context.Context, object service.NativeProjectFileObject) error {
	_, err := r.db.ExecContext(ctx, `UPDATE hahacode_browser_project_objects o SET cleanup_after=NOW()+INTERVAL '5 minutes'
		WHERE o.user_id=$1 AND o.project_id=$2::uuid AND o.id=$3::uuid AND o.cleanup_after<=NOW() AND NOT EXISTS (
			SELECT 1 FROM hahacode_browser_project_file_heads h WHERE (h.user_id,h.project_id,h.object_id)=(o.user_id,o.project_id,o.id)
		)`, object.UserID, object.ProjectID, object.ID)
	return err
}
