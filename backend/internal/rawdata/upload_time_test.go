package rawdata

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func beforeMidnight(t *testing.T) {
	t.Helper()
	now := time.Now().In(archiveZone)
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, archiveZone)
	time.Sleep(next.Add(-time.Second).Sub(now))
	require.Equal(t, "235959", time.Now().In(archiveZone).Format("150405"))
}

func TestPausedFileUsesFirstUploadDayAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		beforeMidnight(t)
		store := newRecordingStore(func(_ int, _ string) bool { return true })
		first := testManager(t, dir, store.upload)
		cfg := testConfig()
		cfg.Destination, cfg.PauseUpload, cfg.SealBytes = "bucket-a", true, 1
		first.Configure(cfg)
		captureOne(first, "openai", "gpt-6-astra")
		waitWritten(t, first, 1)
		pending := modelFiles(t, first.Overview(), testModel).Pending
		require.Len(t, pending, 1)
		id := pending[0].ID
		batch, ok := sealedBatch(first, id)
		require.True(t, ok)
		require.True(t, batch.UploadAt.IsZero())
		first.Close()
		require.Empty(t, store.snapshot())

		time.Sleep(2 * time.Second)
		second := testManager(t, dir, store.upload)
		defer second.Close()
		cfg.Version, cfg.PauseUpload = 2, false
		second.Configure(cfg)
		store.waitStarted(t)
		at := time.Now()
		day := captureDate(at)
		require.NotEqual(t, batch.DataDate, day)
		want := day + "/openai~3Agpt-6-astra/openai~3Agpt-6-astra-" + day + "-000001.jsonl"
		require.Equal(t, want, store.snapshot()[0].filename)
		current := modelFiles(t, second.Overview(), testModel).Pending
		require.Len(t, current, 1)
		require.Equal(t, day, current[0].DataDate)
		require.Equal(t, filepath.Base(want), current[0].Filename)
		require.FileExists(t, filepath.Join(dir, "spool", id, batch.Filename))
		second.Close()

		// An interrupted multipart upload resumes at the pinned key even days later.
		time.Sleep(48 * time.Hour)
		resume := newRecordingStore(nil)
		third := testManager(t, dir, resume.upload)
		defer third.Close()
		third.Configure(cfg)
		resume.waitStarted(t)
		require.Equal(t, want, resume.snapshot()[0].filename)
		require.Equal(t, store.snapshot()[0].body, resume.snapshot()[0].body)
		waitUntil(t, func() bool { return third.Overview().DiskBytes == 0 })
	})
}

func TestManualUploadAndRetryKeepSameDateAcrossMidnight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		store := newRecordingStore(nil)
		sink := func(ctx context.Context, dest, key, path, checksum string) error {
			if err := store.upload(ctx, dest, key, path, checksum); err != nil {
				return err
			}
			if len(store.snapshot()) == 1 {
				return errors.New("temporary failure")
			}
			return nil
		}
		first := testManager(t, dir, sink)
		cfg := testConfig()
		cfg.Destination = "bucket-a"
		first.Configure(cfg)
		captureOne(first, "openai", "gpt-6-astra")
		waitWritten(t, first, 1)
		writing := modelFiles(t, first.Overview(), testModel).Writing
		require.NotNil(t, writing)
		first.Close()
		time.Sleep(48 * time.Hour)
		beforeMidnight(t)
		next := testManager(t, dir, sink)
		defer next.Close()
		next.Configure(cfg)
		now := time.Now()
		require.NoError(t, next.RequestUpload(writing.ID))
		waitUntil(t, func() bool { return next.Overview().DiskBytes == 0 })
		calls := store.snapshot()
		require.Len(t, calls, 2)
		day := captureDate(now)
		require.NotEqual(t, writing.DataDate, day)
		require.NotEqual(t, day, captureDate(time.Now()))
		require.True(t, strings.HasPrefix(calls[0].filename, day+"/"))
		require.True(t, strings.HasSuffix(calls[0].filename, "-"+day+"-235959.jsonl"))
		require.Equal(t, calls[0].filename, calls[1].filename)
	})
}

func TestSameSecondRestartDoesNotReuseUploadedKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		store := newRecordingStore(nil)
		cfg := testConfig()
		cfg.Destination, cfg.SealBytes = "bucket-a", 1
		beforeMidnight(t)
		for range 2 {
			m := testManager(t, dir, store.upload)
			m.Configure(cfg)
			captureOne(m, "openai", "gpt-6-astra")
			waitWritten(t, m, 1)
			waitUntil(t, func() bool { return m.Overview().DiskBytes == 0 })
			m.Close()
		}
		calls := store.snapshot()
		require.Len(t, calls, 2)
		require.True(t, strings.HasSuffix(calls[0].filename, "-235959.jsonl"))
		require.True(t, strings.HasSuffix(calls[1].filename, "-000000.jsonl"))
		require.NotEqual(t, calls[0].filename[:10], calls[1].filename[:10])
	})
}

func TestRecoveryKeepsMultipleOldPartialsUntilFullOrManual(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := openSpool(dir)
	require.NoError(t, err)
	var ids []string
	cfg := testConfig()
	for _, age := range []int{3, 2} {
		w, err := s.create(cfg, testModel, captureDate(time.Now().AddDate(0, 0, -age)))
		require.NoError(t, err)
		require.NoError(t, w.append([]byte(`{"line":1}`)))
		w.park()
		ids = append(ids, w.ID)
	}
	require.NoError(t, s.lock.Close())
	store := newRecordingStore(nil)
	m := New(dir, store.upload)
	defer m.Close()
	cfg.Destination, cfg.SealBytes = "bucket-a", 15
	m.Configure(cfg)
	captureOne(m, "openai", "gpt-6-astra")
	waitWritten(t, m, 1)
	waitUntil(t, func() bool { return len(modelFiles(t, m.Overview(), testModel).Pending) == 0 })
	remaining := modelFiles(t, m.Overview(), testModel).Writing
	require.NotNil(t, remaining)
	require.Equal(t, ids[1], remaining.ID)
	require.Len(t, store.snapshot(), 1)
	require.Equal(t, 2, strings.Count(store.snapshot()[0].body, "\n"))
}

func TestUploadNamePersistenceFailureDoesNotSendFile(t *testing.T) {
	dir := t.TempDir()
	store := newRecordingStore(nil)
	m := testManager(t, dir, store.upload)
	cfg := testConfig()
	cfg.Destination, cfg.PauseUpload, cfg.SealBytes = "bucket-a", true, 1
	m.Configure(cfg)
	captureOne(m, "openai", "gpt-6-astra")
	waitWritten(t, m, 1)
	id := modelFiles(t, m.Overview(), testModel).Pending[0].ID
	temp := filepath.Join(m.spool.dir, id, "manifest.json.tmp")
	require.NoError(t, os.Mkdir(temp, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(temp, "block"), nil, 0600))
	cfg.Version, cfg.PauseUpload = 2, false
	m.Configure(cfg)
	waitUntil(t, func() bool { return m.Overview().LastUploadError == "upload_name_failed" })
	require.Empty(t, store.snapshot())
	data, err := os.ReadFile(filepath.Join(m.spool.dir, id, "manifest.json"))
	require.NoError(t, err)
	var manifest Batch
	require.NoError(t, json.Unmarshal(data, &manifest))
	require.True(t, manifest.UploadAt.IsZero())
	require.NoError(t, os.RemoveAll(temp))
	require.NoError(t, m.RequestUpload(id))
	waitUntil(t, func() bool { return m.Overview().DiskBytes == 0 })
	require.Len(t, store.snapshot(), 1)
}
