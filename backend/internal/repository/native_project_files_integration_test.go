//go:build integration

package repository

import (
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeProjectFilesCASIsolationAndCleanup(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	owner := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com"})
	other := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com"})
	preserveWorkbenchSetting(t)
	require.NoError(t, NewSettingRepository(client).Set(ctx, service.SettingKeyWorkbenchConfig, `{"files_enabled":true}`))
	project := uuid.NewString()
	otherProject := uuid.NewString()
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO hahacode_browser_projects(user_id,id,name,files_enabled)
		VALUES($1,$2,'Project',true),($1,$3,'Another project',true)`, owner.ID, project, otherProject)
	require.NoError(t, err)

	repo := NewNativeProjectFilesRepository(integrationDB)
	manifest, err := repo.ListNativeProjectFiles(ctx, owner.ID, project)
	require.NoError(t, err)
	require.Equal(t, service.NativeProjectFileManifest{Files: []service.NativeProjectFile{}}, manifest)
	_, err = repo.ListNativeProjectFiles(ctx, other.ID, project)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)

	first := service.NativeProjectFileChange{Kind: "write", NativeProjectFile: service.NativeProjectFile{
		Path: "源文件/hello.sh", VersionID: uuid.NewString(), SHA256: strings.Repeat("a", 64), Bytes: 9, MIME: "application/x-sh",
	}}
	competing := first
	competing.VersionID = uuid.NewString()
	storage := service.NativeProjectFileStorage{Region: "auto", Bucket: "private"}
	firstBatch := []service.NativeProjectFileChange{first}
	secondBatch := []service.NativeProjectFileChange{competing}
	pending, err := repo.PrepareNativeProjectFiles(ctx, owner.ID, project, 0, firstBatch, storage)
	require.NoError(t, err)
	otherPending, err := repo.PrepareNativeProjectFiles(ctx, owner.ID, project, 0, secondBatch, storage)
	require.NoError(t, err)
	require.NotEqual(t, pending.Objects[first.Path].ID, otherPending.Objects[first.Path].ID)
	manifest, err = repo.CommitNativeProjectFiles(ctx, owner.ID, project, 0, firstBatch, pending.Objects)
	require.NoError(t, err)
	require.Equal(t, service.NativeProjectFileManifest{Revision: 1, Files: []service.NativeProjectFile{first.NativeProjectFile}}, manifest)
	_, err = repo.CommitNativeProjectFiles(ctx, owner.ID, project, 0, secondBatch, otherPending.Objects)
	require.ErrorIs(t, err, service.ErrNativeProjectFileConflict)
	retry, err := repo.PrepareNativeProjectFiles(ctx, owner.ID, project, 0, firstBatch, storage)
	require.NoError(t, err)
	require.True(t, retry.Applied)
	require.Equal(t, manifest, retry.Manifest)
	require.Empty(t, retry.Objects)

	_, _, err = repo.GetNativeProjectFile(ctx, other.ID, project, first.VersionID)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	_, _, err = repo.GetNativeProjectFile(ctx, owner.ID, otherProject, first.VersionID)
	require.ErrorIs(t, err, service.ErrNativeProjectFileNotFound)
	file, object, err := repo.GetNativeProjectFile(ctx, owner.ID, project, first.VersionID)
	require.NoError(t, err)
	require.Equal(t, first.NativeProjectFile, file)
	require.Equal(t, pending.Objects[first.Path], object)

	_, err = integrationDB.ExecContext(ctx, `UPDATE hahacode_browser_projects SET files_enabled=false WHERE user_id=$1 AND id=$2`, owner.ID, project)
	require.NoError(t, err)
	_, _, err = repo.GetNativeProjectFile(ctx, owner.ID, project, first.VersionID)
	require.ErrorIs(t, err, service.ErrNativeProjectFileDisabled)
	_, err = integrationDB.ExecContext(ctx, `UPDATE hahacode_browser_projects SET files_enabled=true WHERE user_id=$1 AND id=$2`, owner.ID, project)
	require.NoError(t, err)
	_, err = repo.ListNativeProjectFiles(ctx, owner.ID, project)
	require.NoError(t, err)

	manifest, err = repo.CommitNativeProjectFiles(ctx, owner.ID, project, 1,
		[]service.NativeProjectFileChange{{Kind: "delete", NativeProjectFile: service.NativeProjectFile{Path: first.Path}}}, nil)
	require.NoError(t, err)
	require.Equal(t, service.NativeProjectFileManifest{Revision: 2, Files: []service.NativeProjectFile{}}, manifest)
	_, _, err = repo.GetNativeProjectFile(ctx, owner.ID, project, first.VersionID)
	require.ErrorIs(t, err, service.ErrNativeProjectFileNotFound)
	_, err = integrationDB.ExecContext(ctx, `UPDATE hahacode_browser_project_objects SET cleanup_after=NOW()-INTERVAL '1 second' WHERE user_id=$1 AND project_id=$2`, owner.ID, project)
	require.NoError(t, err)
	orphans, err := repo.ListNativeProjectFileOrphans(ctx, 32)
	require.NoError(t, err)
	require.Contains(t, orphans, pending.Objects[first.Path])
	require.Contains(t, orphans, otherPending.Objects[first.Path])
	for _, object := range []service.NativeProjectFileObject{pending.Objects[first.Path], otherPending.Objects[first.Path]} {
		require.NoError(t, repo.DeleteNativeProjectFileOrphan(ctx, object))
	}
	var leftover int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM hahacode_browser_project_objects WHERE user_id=$1 AND project_id=$2`, owner.ID, project).Scan(&leftover))
	require.Zero(t, leftover)
}

func TestNativeProjectFilesSoftDeletedAccountCleanup(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	owner := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com"})
	other := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com"})
	preserveWorkbenchSetting(t)
	require.NoError(t, NewSettingRepository(client).Set(ctx, service.SettingKeyWorkbenchConfig, `{"files_enabled":true}`))
	project, otherProject := uuid.NewString(), uuid.NewString()
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO hahacode_browser_projects(user_id,id,name,files_enabled)
		VALUES($1,$2,'Deleted account',true),($3,$4,'Active account',true)`, owner.ID, project, other.ID, otherProject)
	require.NoError(t, err)
	repo := NewNativeProjectFilesRepository(integrationDB)
	file := service.NativeProjectFile{Path: "file.txt", VersionID: uuid.NewString(), SHA256: strings.Repeat("a", 64), Bytes: 1}
	changes := []service.NativeProjectFileChange{{Kind: "write", NativeProjectFile: file}}
	storage := service.NativeProjectFileStorage{Bucket: "private"}
	write := func(userID int64, id string) service.NativeProjectFileObject {
		t.Helper()
		prepared, err := repo.PrepareNativeProjectFiles(ctx, userID, id, 0, changes, storage)
		require.NoError(t, err)
		_, err = repo.CommitNativeProjectFiles(ctx, userID, id, 0, changes, prepared.Objects)
		require.NoError(t, err)
		return prepared.Objects[file.Path]
	}
	object := write(owner.ID, project)
	activeObject := write(other.ID, otherProject)
	_, err = integrationDB.ExecContext(ctx, `UPDATE users SET deleted_at=NOW() WHERE id=$1`, owner.ID)
	require.NoError(t, err)
	_, _, err = repo.GetNativeProjectFile(ctx, owner.ID, project, file.VersionID)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	require.NoError(t, repo.ReleaseDeletedNativeProjectFiles(ctx, 8, 128))
	var count int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM hahacode_browser_project_file_heads WHERE user_id=$1`, owner.ID).Scan(&count))
	require.Zero(t, count)
	_, err = integrationDB.ExecContext(ctx, `UPDATE hahacode_browser_project_objects SET cleanup_after=NOW()-INTERVAL '1 second' WHERE user_id IN ($1,$2)`, owner.ID, other.ID)
	require.NoError(t, err)
	orphans, err := repo.ListNativeProjectFileOrphans(ctx, 32)
	require.NoError(t, err)
	require.Contains(t, orphans, object)
	require.NotContains(t, orphans, activeObject)
	require.NoError(t, repo.DeferNativeProjectFileOrphan(ctx, object))
	orphans, err = repo.ListNativeProjectFileOrphans(ctx, 32)
	require.NoError(t, err)
	require.NotContains(t, orphans, object)
	active, _, err := repo.GetNativeProjectFile(ctx, other.ID, otherProject, file.VersionID)
	require.NoError(t, err)
	require.Equal(t, file, active)
}
