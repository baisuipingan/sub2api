package rawdata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestOpenFileContinuesAcrossConfigChangeAndRestart(t *testing.T) {
	dir := t.TempDir()
	first := New(filepath.Join(dir, "spool"), nil)
	t.Cleanup(first.Close)
	cfg := testConfig()
	first.Configure(cfg)
	captureOne(first, "openai", "gpt-6-astra")
	waitWritten(t, first, 1)
	writing := modelFiles(t, first.Overview(), testModel).Writing
	require.NotNil(t, writing)

	// Scope, limit, destination and pause changes keep the file open.
	cfg.Version, cfg.ExcludedUserIDs, cfg.Destination, cfg.PauseUpload, cfg.SealBytes = 2, []int64{5}, "bucket-b", true, 5*BytesPerGB
	first.Configure(cfg)
	captureOne(first, "openai", "gpt-6-astra")
	waitWritten(t, first, 2)
	got := modelFiles(t, first.Overview(), testModel).Writing
	require.NotNil(t, got)
	require.Equal(t, writing.ID, got.ID)
	require.Equal(t, 2, got.Records)
	first.Close()

	// A crash can leave an incomplete final line, here one longer than the read buffer.
	path := filepath.Join(dir, "spool", writing.ID+".partial", writing.Filename)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	require.NoError(t, err)
	_, err = file.WriteString(`{"incomplete":"` + strings.Repeat("x", 200<<10))
	require.NoError(t, err)
	require.NoError(t, file.Close())

	second := testManager(t, dir, nil)
	second.Configure(cfg)
	got = modelFiles(t, second.Overview(), testModel).Writing
	require.NotNil(t, got)
	require.Equal(t, writing.ID, got.ID)
	require.Equal(t, 2, got.Records)
	captureOne(second, "openai", "gpt-6-astra")
	waitWritten(t, second, 1)
	require.NoError(t, second.seal(writing.ID))

	batch, ok := sealedBatch(second, writing.ID)
	require.True(t, ok)
	body, err := os.ReadFile(filepath.Join(dir, "spool", writing.ID, batch.Filename))
	require.NoError(t, err)
	sum := sha256.Sum256(body)
	require.Equal(t, hex.EncodeToString(sum[:]), batch.Checksum, "continued hash state must match the file")
	require.Equal(t, int64(len(body)), batch.Bytes)
	require.Equal(t, 3, batch.Records)
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	require.Len(t, lines, 3)
	for _, line := range lines {
		require.True(t, json.Valid([]byte(line)))
	}
}

func TestMidnightKeepsOneWriterUntilThreshold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Use a real local midnight in virtual time. A request started before
		// midnight may also complete after the first request of the new day.
		beforeMidnight(t)
		store := newRecordingStore(nil)
		manager := testManager(t, t.TempDir(), store.upload)
		defer manager.Close()
		cfg := testConfig()
		cfg.Destination = "bucket-a"
		manager.Configure(cfg)
		captureOne(manager, "openai", "gpt-6-astra")
		waitWritten(t, manager, 1)
		first := modelFiles(t, manager.Overview(), testModel).Writing
		require.NotNil(t, first)
		long := manager.Begin(context.Background(), 12, 9)
		sendAttempt(long, "openai", "gpt-6-astra", "{}", "{}")
		time.Sleep(3 * time.Second)
		require.NotEqual(t, first.DataDate, captureDate(time.Now()))
		captureOne(manager, "openai", "gpt-6-astra")
		waitWritten(t, manager, 2)
		Finish(long)
		waitWritten(t, manager, 3)
		captureOne(manager, "gemini", "gemini-4-carbon")
		waitWritten(t, manager, 4)
		files := modelFiles(t, manager.Overview(), testModel)
		require.NotNil(t, files.Writing)
		require.Equal(t, first.ID, files.Writing.ID)
		require.Equal(t, 3, files.Writing.Records)
		require.Empty(t, files.Pending)
		require.Empty(t, store.snapshot())

		// Lowering the limit to exactly the existing size seals the file.
		cfg.Version, cfg.SealBytes = 2, files.Writing.Bytes
		manager.Configure(cfg)
		store.waitStarted(t)
		got := store.snapshot()[0]
		_, want := jsonlNames(testModel, captureDate(time.Now()), time.Now(), first.ID)
		require.Equal(t, want, got.filename)
		require.Equal(t, 3, strings.Count(got.body, "\n"))
		var dates []string
		for line := range strings.SplitSeq(strings.TrimSpace(got.body), "\n") {
			var rec deliveryRecord
			require.NoError(t, json.Unmarshal([]byte(line), &rec))
			dates = append(dates, captureDate(rec.Timestamp))
		}
		// The object name changes, but each record keeps its request time.
		require.Equal(t, []string{first.DataDate, captureDate(time.Now()), first.DataDate}, dates)
		other := modelFiles(t, manager.Overview(), "gemini-4-carbon")
		require.NotNil(t, other.Writing)
		require.Equal(t, 1, other.Writing.Records)
		require.Empty(t, other.Pending)
	})
}

func TestEarlierDayFileContinuesOnRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := openSpool(dir)
	require.NoError(t, err)
	yesterday := captureDate(time.Now().Add(-24 * time.Hour))
	writer, err := s.create(testConfig(), testModel, yesterday)
	require.NoError(t, err)
	require.NoError(t, writer.append([]byte(`{"line":1}`)))
	writer.park()
	require.NoError(t, s.lock.Close())

	manager := New(dir, nil)
	t.Cleanup(manager.Close)
	require.True(t, manager.Ready())
	files := modelFiles(t, manager.Overview(), testModel)
	require.NotNil(t, files.Writing)
	require.Empty(t, files.Pending)
	require.Equal(t, writer.ID, files.Writing.ID)
	require.Equal(t, yesterday, files.Writing.DataDate)
	manager.Configure(testConfig())
	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 1)
	files = modelFiles(t, manager.Overview(), testModel)
	require.NotNil(t, files.Writing)
	require.Equal(t, writer.ID, files.Writing.ID)
	require.Equal(t, 2, files.Writing.Records)
	require.Empty(t, files.Pending)
}

func TestSealSizeSealsFileAndNextRecordStartsNewFile(t *testing.T) {
	line := probeLineSize(t)
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.SealBytes = 2*line + line/2
	manager.Configure(cfg)
	for i := range 4 {
		captureOne(manager, "openai", "gpt-6-astra")
		waitWritten(t, manager, uint64(i+1))
	}
	files := modelFiles(t, manager.Overview(), testModel)
	require.Len(t, files.Pending, 1)
	require.Equal(t, 3, files.Pending[0].Records)
	require.GreaterOrEqual(t, files.Pending[0].Bytes, cfg.SealBytes)
	require.NotNil(t, files.Writing)
	require.Equal(t, 1, files.Writing.Records)
}

func TestUploadNowSealsOpenFileAndNextRecordStartsNewFile(t *testing.T) {
	store := newRecordingStore(nil)
	manager := testManager(t, t.TempDir(), store.upload)
	cfg := testConfig()
	cfg.Destination = "bucket-a"
	manager.Configure(cfg)
	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 1)
	writing := modelFiles(t, manager.Overview(), testModel).Writing
	require.NotNil(t, writing)

	require.NoError(t, manager.RequestUpload(writing.ID))
	waitUntil(t, func() bool {
		files := modelFiles(t, manager.Overview(), testModel)
		return files.Writing == nil && len(files.Pending) == 0 && len(store.snapshot()) == 1
	})
	call := store.snapshot()[0]
	require.Equal(t, "bucket-a", call.destination)
	require.Contains(t, call.filename, "/"+modelSegment(testModel)+"/")
	require.Equal(t, 1, strings.Count(call.body, "\n"))

	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 2)
	next := modelFiles(t, manager.Overview(), testModel).Writing
	require.NotNil(t, next)
	require.NotEqual(t, writing.ID, next.ID)
	require.Equal(t, 1, next.Records)
	require.ErrorIs(t, manager.RequestUpload(uuid.NewString()), os.ErrNotExist)
}

func TestDestinationChangeCancelsUploadAndRestartsAtNewBucket(t *testing.T) {
	store := newRecordingStore(func(_ int, destination string) bool { return destination == "bucket-a" })
	manager := testManager(t, t.TempDir(), store.upload)
	cfg := testConfig()
	cfg.Destination, cfg.SealBytes = "bucket-a", 1
	manager.Configure(cfg)
	captureOne(manager, "openai", "gpt-6-astra")
	store.waitStarted(t)
	require.Equal(t, "uploading", modelFiles(t, manager.Overview(), testModel).Pending[0].State)

	cfg.Version, cfg.Destination = 2, "bucket-b"
	manager.Configure(cfg)
	waitUntil(t, func() bool {
		return len(modelFiles(t, manager.Overview(), testModel).Pending) == 0 && len(store.snapshot()) == 2
	})
	calls := store.snapshot()
	require.Equal(t, "bucket-a", calls[0].destination)
	require.ErrorIs(t, calls[0].err, context.Canceled)
	require.Equal(t, "bucket-b", calls[1].destination)
	require.Equal(t, calls[0].filename, calls[1].filename)
	require.NoError(t, calls[1].err)
	require.Empty(t, manager.Overview().LastUploadError)
}

func TestPauseCancelsUploadBlocksManualUploadAndResumeRestarts(t *testing.T) {
	store := newRecordingStore(func(call int, _ string) bool { return call == 0 })
	manager := testManager(t, t.TempDir(), store.upload)
	cfg := testConfig()
	cfg.Destination, cfg.SealBytes = "bucket-a", 1
	manager.Configure(cfg)
	captureOne(manager, "openai", "gpt-6-astra")
	store.waitStarted(t)

	cfg.Version, cfg.PauseUpload = 2, true
	manager.Configure(cfg)
	waitUntil(t, func() bool { return store.snapshot()[0].err != nil && manager.Overview().Upload == nil })
	overview := manager.Overview()
	require.True(t, overview.Paused)
	pending := modelFiles(t, overview, testModel).Pending
	require.Len(t, pending, 1)
	require.Equal(t, "paused", pending[0].State)
	require.Empty(t, pending[0].Error)
	require.ErrorIs(t, manager.RequestUpload(pending[0].ID), ErrUploadPaused)

	// Writing continues while paused, but nothing uploads.
	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 2)
	time.Sleep(1200 * time.Millisecond)
	require.Len(t, store.snapshot(), 1)

	cfg.Version, cfg.PauseUpload = 3, false
	manager.Configure(cfg)
	waitUntil(t, func() bool { return len(modelFiles(t, manager.Overview(), testModel).Pending) == 0 })
	calls := store.snapshot()
	require.Len(t, calls, 3)
	require.Equal(t, calls[0].filename, calls[1].filename, "the cancelled file restarts first")
	require.NoError(t, calls[1].err)
	require.NoError(t, calls[2].err)
}

func TestPausedFilesAccumulateUntilDiskLimitAndResumeDrains(t *testing.T) {
	line := probeLineSize(t)
	store := newRecordingStore(nil)
	manager := testManager(t, t.TempDir(), store.upload)
	cfg := testConfig()
	cfg.Destination, cfg.PauseUpload = "bucket-a", true
	cfg.SealBytes = line + line/2
	cfg.DiskLimitBytes = 5*line + line/2
	manager.Configure(cfg)

	// Crossing the seal size twice while paused: two pending files and one being written.
	for i := range 5 {
		captureOne(manager, "openai", "gpt-6-astra")
		waitWritten(t, manager, uint64(i+1))
	}
	overview := manager.Overview()
	files := modelFiles(t, overview, testModel)
	require.NotNil(t, files.Writing)
	require.Equal(t, 1, files.Writing.Records)
	require.Len(t, files.Pending, 2)
	used := files.Writing.Bytes
	for _, file := range files.Pending {
		require.Equal(t, "paused", file.State)
		used += file.Bytes
	}
	require.Equal(t, used, overview.DiskBytes)

	// The next records would cross the disk limit: they are dropped, pending files stay.
	for range 2 {
		captureOne(manager, "openai", "gpt-6-astra")
	}
	waitUntil(t, func() bool { return manager.Overview().Dropped["disk_limit"] == 2 })
	overview = manager.Overview()
	require.Equal(t, uint64(5), overview.Written)
	require.Equal(t, used, overview.DiskBytes)
	require.Len(t, modelFiles(t, overview, testModel).Pending, 2)
	require.Empty(t, store.snapshot())

	// Resume: pending files upload oldest first and their local copies go.
	cfg.Version, cfg.PauseUpload = 2, false
	manager.Configure(cfg)
	waitUntil(t, func() bool {
		o := manager.Overview()
		return len(modelFiles(t, o, testModel).Pending) == 0 && o.DiskBytes == files.Writing.Bytes
	})
	calls := store.snapshot()
	require.Len(t, calls, 2)
	require.NotEqual(t, calls[0].filename, calls[1].filename)
	for i, file := range files.Pending {
		require.Equal(t, file.Bytes, int64(len(calls[i].body)))
		require.GreaterOrEqual(t, file.Bytes, cfg.SealBytes)
	}

	captureOne(manager, "openai", "gpt-6-astra")
	waitWritten(t, manager, 6)
	overview = manager.Overview()
	require.Equal(t, uint64(2), overview.Dropped["disk_limit"])
	require.Empty(t, overview.Dropped["spool_write"])
}

func TestLegacySpoolFilesRecoverAndUpload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	require.NoError(t, os.MkdirAll(dir, 0700))
	created := time.Now().Add(-48 * time.Hour).UTC()
	jsonID, zipID, jsonlID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	// A local-mode multi-model JSON batch, a ZIP batch for an earlier bucket and
	// a pending JSONL file, all written by earlier versions and long expired.
	writeLegacyBatch(t, dir, jsonID, jsonID+".json", "", "", map[string]int{testModel: 1, "gemini-4-carbon": 1}, "[{},{}]\n", created, "")
	writeLegacyBatch(t, dir, zipID, zipID+".zip", "", "", map[string]int{"gemini-4-carbon": 1}, "PK\x03\x04legacy", created.Add(time.Second), "bucket-old")
	day := captureDate(created)
	// 模拟升级前遗留在本地磁盘的带 UUID 旧批次文件，重启后应无损恢复且上传时自动去掉 UUID 后缀。
	name, key := legacyJSONLNames(testModel, day, created.Add(2*time.Second), jsonlID)
	_, wantKey := jsonlNames(testModel, day, created.Add(2*time.Second), jsonlID)
	writeLegacyBatch(t, dir, jsonlID, name, key, day, map[string]int{testModel: 1}, "{}\n", created.Add(2*time.Second), "bucket-old")

	store := newRecordingStore(nil)
	manager := New(dir, store.upload)
	t.Cleanup(manager.Close)
	require.True(t, manager.Ready())
	cfg := testConfig()
	cfg.Destination, cfg.PauseUpload = "bucket-new", true
	manager.Configure(cfg)
	overview := manager.Overview()
	names := make([]string, 0, len(overview.Models))
	for _, files := range overview.Models {
		names = append(names, files.Model)
		require.Len(t, files.Pending, 1, files.Model)
	}
	require.Equal(t, []string{testModel, "gemini-4-carbon", ""}, names)
	require.Equal(t, jsonlID, modelFiles(t, overview, testModel).Pending[0].ID)
	require.Equal(t, zipID, modelFiles(t, overview, "gemini-4-carbon").Pending[0].ID)
	require.Equal(t, jsonID, modelFiles(t, overview, "").Pending[0].ID)

	cfg.Version, cfg.PauseUpload = 2, false
	manager.Configure(cfg)
	waitUntil(t, func() bool {
		for _, id := range []string{jsonID, zipID, jsonlID} {
			if _, err := os.Stat(filepath.Join(dir, id)); !errors.Is(err, os.ErrNotExist) {
				return false
			}
		}
		return len(store.snapshot()) == 3
	})
	calls := store.snapshot()
	for i, want := range []string{jsonID + ".json", zipID + ".zip", wantKey} {
		require.Equal(t, "bucket-new", calls[i].destination)
		require.Equal(t, want, calls[i].filename)
	}
	require.Zero(t, manager.Overview().DiskBytes)
}

// Same-model uploads allocate distinct second-precision names without UUIDs.
func TestSameSecondSealAllocatesUniqueTimestampedFilenames(t *testing.T) {
	line := probeLineSize(t)
	store := newRecordingStore(nil)
	manager := testManager(t, t.TempDir(), store.upload)
	cfg := testConfig()
	cfg.Destination = "bucket-a"
	cfg.SealBytes = line + line/2
	manager.Configure(cfg)

	for range 4 {
		captureOne(manager, "openai", "gpt-6-astra")
	}
	waitUntil(t, func() bool { return len(store.snapshot()) == 2 })
	calls := store.snapshot()
	require.NotEqual(t, calls[0].filename, calls[1].filename)
	// 新格式下文件名只含日期与 HHMMSS 时间戳，末尾不含 36 位 UUID 段。
	for _, call := range calls {
		base := filepath.Base(call.filename)
		require.Regexp(t, `^`+modelSegment(testModel)+`-\d{4}-\d{2}-\d{2}-\d{6}\.jsonl$`, base)
	}
}

func TestOverviewListsEveryAllowlistedModel(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ModelAllowlist = []string{"gpt-6.2-astra", "openai:gpt-x", "gemini-4-carbon"}
	manager.Configure(cfg)
	captureOne(manager, "gemini", "gemini-4-carbon")
	waitWritten(t, manager, 1)

	// A model removed from the allowlist is still listed while it has local files.
	cfg.Version, cfg.ModelAllowlist = 2, []string{"gpt-6.2-astra", "openai:gpt-x"}
	manager.Configure(cfg)
	overview := manager.Overview()
	body, err := json.MarshalIndent(overview, "", "  ")
	require.NoError(t, err)
	t.Logf("overview: %s", body)
	require.Len(t, overview.Models, 3)
	for i, want := range []string{"gpt-6.2-astra", "openai:gpt-x", "gemini-4-carbon"} {
		require.Equal(t, want, overview.Models[i].Model)
		require.NotNil(t, overview.Models[i].Pending)
	}
	require.Nil(t, overview.Models[0].Writing)
	require.Nil(t, overview.Models[1].Writing)
	require.NotNil(t, overview.Models[2].Writing)
	require.Equal(t, 1, overview.Models[2].Writing.Records)
	require.Contains(t, string(body), `"writing": null`)
	require.Contains(t, string(body), `"pending": []`)
}

// probeLineSize measures the JSONL line, newline included, of one captureOne call.
func probeLineSize(t *testing.T) int64 {
	t.Helper()
	probe := testManager(t, t.TempDir(), nil)
	probe.Configure(testConfig())
	captureOne(probe, "openai", "gpt-6-astra")
	waitWritten(t, probe, 1)
	return int64(len(onlyLine(t, probe))) + 1
}

func writeLegacyBatch(t *testing.T, dir, id, filename, objectKey, day string, models map[string]int, body string, created time.Time, destination string) {
	t.Helper()
	path := filepath.Join(dir, id)
	require.NoError(t, os.Mkdir(path, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(path, filename), []byte(body), 0600))
	sum := sha256.Sum256([]byte(body))
	records := 0
	for _, count := range models {
		records += count
	}
	meta := map[string]any{
		"id": id, "filename": filename, "created_at": created, "sealed_at": created,
		"expires_at": created.Add(24 * time.Hour), "records": records, "bytes": len(body),
		"models": models, "status": "local", "checksum": hex.EncodeToString(sum[:]), "config_version": 3,
	}
	if objectKey != "" {
		meta["object_key"], meta["data_date"] = objectKey, day
	}
	if destination != "" {
		meta["destination"], meta["status"] = destination, "pending"
	}
	encoded, err := json.Marshal(meta)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(path, "manifest.json"), encoded, 0600))
}
