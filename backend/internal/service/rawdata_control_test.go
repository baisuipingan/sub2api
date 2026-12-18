package service

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/stretchr/testify/require"
)

type rawdataTestEncryptor struct{}

func (rawdataTestEncryptor) Encrypt(secret string) (string, error) {
	return "encrypted:" + secret, nil
}

func (rawdataTestEncryptor) Decrypt(ciphertext string) (string, error) {
	return strings.TrimPrefix(ciphertext, "encrypted:"), nil
}

// rawdataPayloadArgument matches a stored configuration that carries no
// plaintext secret and satisfies the predicate.
type rawdataPayloadArgument func(rawdataStoredConfig) bool

func (match rawdataPayloadArgument) Match(value driver.Value) bool {
	data, ok := value.(string)
	if !ok {
		return false
	}
	var stored rawdataStoredConfig
	if err := json.Unmarshal([]byte(data), &stored); err != nil {
		return false
	}
	return stored.S3.SecretAccessKey == "" && match(stored)
}

var (
	rawdataSelectQuery = regexp.QuoteMeta("SELECT value FROM settings WHERE key = $1")
	rawdataLockQuery   = regexp.QuoteMeta(rawdataLockSQL)
	rawdataGroupsQuery = regexp.QuoteMeta("SELECT COUNT(*) FROM groups")
	rawdataUsersQuery  = regexp.QuoteMeta("SELECT id FROM users")
)

// expectRawdataRead expects one read of the stored configuration; "" means none is stored.
func expectRawdataRead(mock sqlmock.Sqlmock, stored string) {
	rows := sqlmock.NewRows([]string{"value"})
	if stored != "" {
		rows.AddRow(stored)
	}
	mock.ExpectQuery(rawdataSelectQuery).WithArgs(rawdataSettingKey).WillReturnRows(rows)
}

func expectRawdataLockedRead(mock sqlmock.Sqlmock, stored string) {
	mock.ExpectBegin()
	mock.ExpectExec(rawdataLockQuery).WithArgs(rawdataConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
	expectRawdataRead(mock, stored)
}

func expectRawdataGroups(mock sqlmock.Sqlmock, ids string, found int) {
	mock.ExpectQuery(rawdataGroupsQuery).WithArgs(ids).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(found))
}

func expectRawdataWrite(mock sqlmock.Sqlmock, payload rawdataPayloadArgument) {
	mock.ExpectExec("INSERT INTO settings").WithArgs(rawdataSettingKey, payload).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

func newRawdataTestManager(t *testing.T) *rawdata.Manager {
	t.Helper()
	manager := rawdata.New(filepath.Join(t.TempDir(), "spool"), nil)
	t.Cleanup(manager.Close)
	require.True(t, manager.Ready())
	return manager
}

// newRawdataTestControl returns a control with a ready spool. Every store it
// opens is store; without one it cannot open any.
func newRawdataTestControl(t *testing.T, store *fakeRawdataStore) (*RawdataControl, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	var factory RawdataStoreFactory
	if store != nil {
		factory = func(context.Context, RawdataS3Config) (RawdataObjectStore, error) { return store, nil }
	}
	control := NewRawdataControl(db, nil, rawdataTestEncryptor{}, true, t.TempDir, "test", factory)
	control.manager.Store(newRawdataTestManager(t))
	return control, mock
}

func TestRawdataConfigVersionAndWriteOnlySecret(t *testing.T) {
	store := &fakeRawdataStore{caps: RawdataS3Capabilities{CanList: true}}
	control, mock := newRawdataTestControl(t, store)
	expectRawdataRead(mock, "")
	defaults, err := control.Config(t.Context())
	require.NoError(t, err)
	require.Equal(t, int64(1), defaults.Version)
	require.False(t, defaults.Enabled)
	require.False(t, defaults.PauseUpload)
	require.Empty(t, defaults.ExcludedUserIDs)
	require.Nil(t, defaults.S3)
	require.Equal(t, 5, defaults.MemoryLimitGB)
	require.Equal(t, 30, defaults.DiskLimitGB)
	require.Equal(t, 10, defaults.SealSizeGB)
	require.Equal(t, 2, defaults.UploadConcurrency)

	s3 := RawdataS3Config{Endpoint: "https://archive.example", AccessKeyID: "writer", Bucket: "rawdata-archive", SecretAccessKey: "canary"}
	req := RawdataUpdateRequest{
		ExpectedVersion: defaults.Version, Enabled: true, GroupIDs: []int64{9, 9}, ExcludedUserIDs: []int64{8, 8},
		ModelAllowlist: []string{"gpt-6-astra", " gpt-6-astra "}, S3: &s3,
	}
	expectRawdataRead(mock, "")
	expectRawdataLockedRead(mock, "")
	expectRawdataGroups(mock, "{9}", 1)
	expectRawdataWrite(mock, func(stored rawdataStoredConfig) bool {
		return stored.Version == 2 && stored.Enabled && stored.SecretCiphertext == "encrypted:canary" &&
			stored.S3.Bucket == "rawdata-archive" && slices.Equal(stored.GroupIDs, []int64{9}) &&
			slices.Equal(stored.ExcludedUserIDs, []int64{8}) && slices.Equal(stored.ModelAllowlist, []string{"gpt-6-astra"}) &&
			stored.LegacyUserScope == "" && stored.LegacyUserIDs == nil
	})
	saved, err := control.Save(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, 1, store.tests, "switching capture on runs the S3 write test")
	require.Equal(t, int64(2), saved.Version)
	require.Equal(t, []int64{8}, saved.ExcludedUserIDs)
	require.True(t, saved.S3.SecretAccessKeyConfigured)
	require.Empty(t, saved.S3.SecretAccessKey)
	view, err := json.Marshal(saved)
	require.NoError(t, err)
	require.NotContains(t, string(view), "canary")

	// The passed write test is the write capability of the applied target,
	// and the overview lists the allowlisted model before it has any file.
	overview := control.Overview(t.Context())
	require.Equal(t, "rawdata-archive", overview.Bucket)
	require.NotNil(t, overview.S3Capabilities)
	require.True(t, overview.S3Capabilities.CanWrite)
	require.True(t, overview.S3Capabilities.CanList)
	require.Len(t, overview.Models, 1)
	require.Equal(t, "gpt-6-astra", overview.Models[0].Model)

	expectRawdataRead(mock, `{"version":2}`)
	_, err = control.Save(t.Context(), req)
	require.ErrorIs(t, err, errRawdataConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataSaveRejectsEnablingWhenS3TestFails(t *testing.T) {
	store := &fakeRawdataStore{testErr: errors.New("access denied")}
	control, mock := newRawdataTestControl(t, store)
	s3 := RawdataS3Config{Endpoint: "https://archive.example", AccessKeyID: "writer", Bucket: "rawdata-archive", SecretAccessKey: "canary"}
	req := RawdataUpdateRequest{ExpectedVersion: 1, Enabled: true, GroupIDs: []int64{9}, ModelAllowlist: []string{"gpt-6-astra"}, S3: &s3}
	expectRawdataRead(mock, "")
	_, err := control.Save(t.Context(), req)
	require.Equal(t, "RAWDATA_S3_TEST_FAILED", infraerrors.Reason(err))
	require.Equal(t, 1, store.tests)

	// With capture off the same target is stored without a test.
	req.Enabled = false
	expectRawdataRead(mock, "")
	expectRawdataLockedRead(mock, "")
	expectRawdataWrite(mock, func(stored rawdataStoredConfig) bool {
		return stored.Version == 2 && !stored.Enabled && stored.SecretCiphertext == "encrypted:canary"
	})
	_, err = control.Save(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, 1, store.tests)

	// With capture already on, changing only the models keeps the tested target.
	target := normalizeRawdataS3(RawdataS3Config{Endpoint: "https://archive.example", AccessKeyID: "writer", Bucket: "rawdata-archive"})
	targetJSON, err := json.Marshal(target)
	require.NoError(t, err)
	enabled := `{"version":3,"enabled":true,"group_ids":[9],"model_allowlist":["gpt-6-astra"],"secret_ciphertext":"encrypted:canary","s3":` + string(targetJSON) + `}`
	req = RawdataUpdateRequest{ExpectedVersion: 3, Enabled: true, GroupIDs: []int64{9}, ModelAllowlist: []string{"gpt-6-astra", "gemini-4-carbon"}, S3: &target}
	expectRawdataRead(mock, enabled)
	expectRawdataLockedRead(mock, enabled)
	expectRawdataGroups(mock, "{9}", 1)
	expectRawdataWrite(mock, func(stored rawdataStoredConfig) bool {
		return stored.Version == 4 && stored.Enabled && len(stored.ModelAllowlist) == 2 && stored.SecretCiphertext == "encrypted:canary"
	})
	_, err = control.Save(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, 1, store.tests)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataEnableRequiresReadyCapture(t *testing.T) {
	req := RawdataUpdateRequest{ExpectedVersion: 1, Enabled: true}
	control := &RawdataControl{}
	_, err := control.Save(t.Context(), req)
	require.Equal(t, "RAWDATA_CAPTURE_NOT_READY", infraerrors.Reason(err))
	control.disabled = true
	_, err = control.Save(t.Context(), req)
	require.Equal(t, "RAWDATA_DISABLED_BY_OPERATOR", infraerrors.Reason(err))
}

func TestRawdataStoredConfigHasOnlyCurrentKeys(t *testing.T) {
	// Even a configuration still carrying an unmigrated scope is stored without it.
	body, err := encodeRawdataConfig(rawdataStoredConfig{
		Version: 7, Enabled: true, ExcludedUserIDs: []int64{3, 5}, LegacyUserScope: "selected", LegacyUserIDs: []int64{9},
	})
	require.NoError(t, err)
	var keys map[string]any
	require.NoError(t, json.Unmarshal(body, &keys))
	require.Equal(t, []any{3.0, 5.0}, keys["excluded_user_ids"])
	for _, key := range []string{"storage_mode", "archive_format", "records_per_file", "retention_hours", "local_quota_gib", "user_scope", "user_ids"} {
		require.NotContains(t, keys, key)
	}
	empty, err := encodeRawdataConfig(rawdataStoredConfig{Version: 1})
	require.NoError(t, err)
	require.Contains(t, string(empty), `"excluded_user_ids":[]`)
	require.NotContains(t, string(empty), "user_scope")
	require.NotContains(t, string(empty), `"user_ids"`)

	// A stored configuration of an earlier version still loads: its user scope
	// is read for the migration, its other keys are ignored.
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	expectRawdataRead(mock, `{"version":8,"enabled":true,"secret_ciphertext":"x","storage_mode":"s3","archive_format":"zip","records_per_file":100,"user_scope":"excluded","user_ids":[4]}`)
	cfg, err := loadRawdataConfig(t.Context(), db)
	require.NoError(t, err)
	require.True(t, cfg.needsMigration())
	require.Equal(t, []int64{4}, cfg.LegacyUserIDs)
	require.NoError(t, mock.ExpectationsWereMet())

	// Any user scope that is not migrated yet captures nobody.
	for _, scope := range []string{"all", "selected", "excluded"} {
		unmigrated := rawdataStoredConfig{Enabled: true, SecretCiphertext: "x", LegacyUserScope: scope}
		require.True(t, unmigrated.needsMigration(), scope)
		require.False(t, unmigrated.runtime().Enabled, scope)
	}
	migrated := rawdataStoredConfig{Enabled: true, SecretCiphertext: "x"}
	require.False(t, migrated.needsMigration())
	require.True(t, migrated.runtime().Enabled)
}

func TestRawdataStartMigratesUserScope(t *testing.T) {
	const prefix = `{"version":2,"enabled":true,"group_ids":[1],"model_allowlist":["gpt-6-astra"],"secret_ciphertext":"encrypted:x",`
	for _, tc := range []struct {
		name     string
		stored   string
		others   []int64 // non-deleted users outside the include list
		excluded []int64
	}{
		{"selected", prefix + `"user_scope":"selected","user_ids":[8]}`, []int64{3, 5}, []int64{3, 5}},
		{"all", prefix + `"user_scope":"all"}`, nil, []int64{}},
		{"excluded", prefix + `"user_scope":"excluded","user_ids":[4,7,4]}`, nil, []int64{4, 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			control, mock := newRawdataTestControl(t, nil)
			expectRawdataRead(mock, tc.stored)
			expectRawdataLockedRead(mock, tc.stored)
			if tc.others != nil {
				rows := sqlmock.NewRows([]string{"id"})
				for _, id := range tc.others {
					rows.AddRow(id)
				}
				mock.ExpectQuery(rawdataUsersQuery).WithArgs("{8}").WillReturnRows(rows)
			}
			expectRawdataWrite(mock, func(stored rawdataStoredConfig) bool {
				return stored.Version == 3 && stored.Enabled && slices.Equal(stored.ExcludedUserIDs, tc.excluded) &&
					stored.LegacyUserScope == "" && stored.LegacyUserIDs == nil
			})
			// The reload after the migration reads the migrated form.
			expectRawdataRead(mock, `{"version":3}`)
			control.reload(t.Context())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestRawdataUpdatePauseKeepsTheRest(t *testing.T) {
	control, mock := newRawdataTestControl(t, nil)
	_, err := control.UpdatePause(t.Context(), RawdataPauseRequest{Paused: true})
	require.Equal(t, "RAWDATA_CONFIG_VERSION_REQUIRED", infraerrors.Reason(err))

	stored := `{"version":4,"group_ids":[1],"model_allowlist":["gpt-6-astra"],"seal_size_gb":2}`
	expectRawdataLockedRead(mock, stored)
	expectRawdataWrite(mock, func(stored rawdataStoredConfig) bool {
		return stored.Version == 5 && stored.PauseUpload && slices.Equal(stored.GroupIDs, []int64{1}) && stored.SealSizeGB == 2
	})
	saved, err := control.UpdatePause(t.Context(), RawdataPauseRequest{ExpectedVersion: 4, Paused: true})
	require.NoError(t, err)
	require.True(t, saved.PauseUpload)
	require.Equal(t, int64(5), saved.Version)

	expectRawdataLockedRead(mock, `{"version":5}`)
	mock.ExpectRollback()
	_, err = control.UpdatePause(t.Context(), RawdataPauseRequest{ExpectedVersion: 4})
	require.ErrorIs(t, err, errRawdataConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataRejectsOutOfRangeCaptureLimits(t *testing.T) {
	control := &RawdataControl{}
	zero, hugeDisk, bigSeal, hugeMemory, bigConcurrency := 0, rawdata.MaxDiskLimitGB+1, rawdata.MaxSealSizeGB+1, rawdata.MaxMemoryLimitGB+1, rawdata.MaxUploadConcurrency+1
	for _, req := range []RawdataUpdateRequest{
		{MemoryLimitGB: &zero}, {MemoryLimitGB: &hugeMemory},
		{DiskLimitGB: &zero}, {DiskLimitGB: &hugeDisk},
		{SealSizeGB: &zero}, {SealSizeGB: &bigSeal},
		{UploadConcurrency: &zero}, {UploadConcurrency: &bigConcurrency},
	} {
		req.ExpectedVersion = 1
		_, err := control.Save(t.Context(), req)
		require.Equal(t, "RAWDATA_CONFIG_INVALID", infraerrors.Reason(err))
	}
}

func TestRawdataDiskLimitMustHoldOneSealedFile(t *testing.T) {
	control, mock := newRawdataTestControl(t, nil)
	// A configuration saved before the limits existed gets the 10 GB seal default.
	expectRawdataRead(mock, `{"version":3}`)
	disk := 5
	_, err := control.Save(t.Context(), RawdataUpdateRequest{ExpectedVersion: 3, DiskLimitGB: &disk})
	require.Equal(t, "RAWDATA_CONFIG_INVALID", infraerrors.Reason(err))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataRuntimeCarriesCaptureLimits(t *testing.T) {
	cfg := rawdataStoredConfig{Enabled: true, MemoryLimitGB: 5, DiskLimitGB: 30, SealSizeGB: 2}
	runtime := cfg.runtime()
	require.Equal(t, int64(5_000_000_000), runtime.MemoryLimitBytes)
	require.Equal(t, int64(30_000_000_000), runtime.DiskLimitBytes)
	require.Equal(t, int64(2_000_000_000), runtime.SealBytes)
	// Without an S3 secret nothing is captured and nothing uploads.
	require.False(t, runtime.Enabled)
	require.Empty(t, runtime.Destination)
}

func TestRawdataClearS3SecretOnlyWhileDisabled(t *testing.T) {
	control, mock := newRawdataTestControl(t, nil)
	_, err := control.Save(t.Context(), RawdataUpdateRequest{ExpectedVersion: 10, Enabled: true, ClearSecretAccessKey: true})
	require.Equal(t, "RAWDATA_S3_CLEAR_REQUIRES_DISABLED", infraerrors.Reason(err))

	stored := `{"version":10,"secret_ciphertext":"encrypted:old","s3":{"bucket":"rawdata-archive"}}`
	expectRawdataRead(mock, stored)
	expectRawdataLockedRead(mock, stored)
	expectRawdataWrite(mock, func(stored rawdataStoredConfig) bool {
		return stored.Version == 11 && stored.SecretCiphertext == "" && stored.S3.Bucket == "rawdata-archive"
	})
	saved, err := control.Save(t.Context(), RawdataUpdateRequest{ExpectedVersion: 10, ClearSecretAccessKey: true})
	require.NoError(t, err)
	require.NotNil(t, saved.S3)
	require.False(t, saved.S3.SecretAccessKeyConfigured)
	require.Equal(t, "rawdata-archive", saved.S3.Bucket)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataS3CredentialsBelongToConfiguredTarget(t *testing.T) {
	service := &RawdataControl{encryptor: rawdataTestEncryptor{}, durableSecretKey: true}
	original := normalizeRawdataS3(RawdataS3Config{
		Endpoint: "https://archive.example", AccessKeyID: "writer", Bucket: "rawdata-archive", Prefix: "gateway/rawdata",
	})
	current := rawdataStoredConfig{S3: original, SecretCiphertext: "encrypted:old"}
	cfg, ciphertext, err := service.prepareS3(current, original)
	require.NoError(t, err)
	require.Equal(t, "encrypted:old", ciphertext)
	require.Empty(t, cfg.SecretAccessKey)

	for _, change := range []func(*RawdataS3Config){
		func(c *RawdataS3Config) { c.Endpoint = "https://other.example" },
		func(c *RawdataS3Config) { c.Bucket = "other-archive" },
		func(c *RawdataS3Config) { c.Prefix = "other/prefix" },
		func(c *RawdataS3Config) { c.AccessKeyID = "other-writer" },
	} {
		next := original
		change(&next)
		_, _, err = service.prepareS3(current, next)
		require.ErrorIs(t, err, errRawdataS3Invalid)
		next.SecretAccessKey = "fresh"
		cfg, ciphertext, err = service.prepareS3(current, next)
		require.NoError(t, err)
		require.Equal(t, "encrypted:fresh", ciphertext)
		require.Empty(t, cfg.SecretAccessKey)
	}
}

func TestRawdataS3ValidatesEndpointAndPrefix(t *testing.T) {
	t.Setenv("GATEWAY_RAWDATA_S3_PRIVATE_HOSTS", "private.minio, SECOND.PRIVATE.")
	for _, tc := range []struct {
		endpoint string
		prefix   string
		valid    bool
	}{
		{"https://archive.example", "gateway/rawdata", true},
		{"https://archive.example", "", true},
		{"http://private.minio:9000", "gateway/rawdata", true},
		{"http://second.private:9000", "gateway/rawdata", true},
		{"http://private.minio.example:9000", "gateway/rawdata", false},
		{"https://user:canary@archive.example", "gateway/rawdata", false},
		{"https://archive.example?token=canary", "gateway/rawdata", false},
		{"https://archive.example/s3/path", "gateway/rawdata", false},
		{"https://archive.example", "../escape", false},
	} {
		cfg := normalizeRawdataS3(RawdataS3Config{
			Endpoint: tc.endpoint, Prefix: tc.prefix, Bucket: "rawdata-archive", AccessKeyID: "writer",
		})
		require.Equal(t, tc.valid, validRawdataS3(cfg), tc.endpoint, tc.prefix)
		if tc.prefix == "" {
			require.Empty(t, cfg.Prefix)
		}
	}
}

type fakeRawdataStore struct {
	probe       func(context.Context) RawdataS3Capabilities
	lists       int
	listErr     error
	onList      func()
	caps        RawdataS3Capabilities
	testErr     error
	tests       int
	objects     []RawdataS3Object
	truncated   bool
	listedUnder string
	deleted     []string
	deleteErr   error
}

func (f *fakeRawdataStore) Upload(context.Context, string, string, string) error { return nil }
func (f *fakeRawdataStore) Test(context.Context) (RawdataS3Capabilities, error) {
	f.tests++
	return f.caps, f.testErr
}
func (f *fakeRawdataStore) ProbeCapabilities(ctx context.Context) RawdataS3Capabilities {
	if f.probe != nil {
		return f.probe(ctx)
	}
	return f.caps
}
func (f *fakeRawdataStore) List(_ context.Context, under string, _ int, keep func(string) bool) ([]RawdataS3Object, bool, error) {
	f.lists++
	if f.onList != nil {
		f.onList()
	}
	if f.listErr != nil {
		return nil, false, f.listErr
	}
	if !f.caps.CanList {
		return nil, false, ErrRawdataS3Forbidden
	}
	f.listedUnder = under
	var out []RawdataS3Object
	for _, object := range f.objects {
		if strings.HasPrefix(object.Key, under) && (keep == nil || keep(object.Key)) {
			out = append(out, object)
		}
	}
	return out, f.truncated, nil
}
func (f *fakeRawdataStore) DownloadURL(context.Context, string) (string, error) {
	return "", ErrRawdataS3Forbidden
}
func (f *fakeRawdataStore) Delete(_ context.Context, filename string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, filename)
	return nil
}
func (f *fakeRawdataStore) Close() {}

func TestRawdataS3CapabilitiesAndPermissionDegradeOnDelete(t *testing.T) {
	// The probe reports delete access, but a real delete answers 403: CanDelete drops at once.
	store := &fakeRawdataStore{
		caps:      RawdataS3Capabilities{Checked: true, CanList: true, CanDelete: true},
		objects:   []RawdataS3Object{{Key: "2026-12-10/gpt-6-astra/a.jsonl", Filename: "a.jsonl", Bytes: 1024}},
		deleteErr: ErrRawdataS3Forbidden,
	}
	control := &RawdataControl{node: "test-node", appliedVersion: 5, destination: "dest-1", store: store, s3CanWrite: true}
	control.manager.Store(newRawdataTestManager(t))
	overview := control.Overview(t.Context())
	require.Equal(t, "test-node", overview.Node)
	require.NotNil(t, overview.S3Capabilities)
	require.True(t, overview.S3Capabilities.CanWrite)
	require.True(t, overview.S3Capabilities.CanList)
	require.True(t, overview.S3Capabilities.CanDelete)

	listed, err := control.ListS3Objects(t.Context(), "", "", 50)
	require.NoError(t, err)
	require.Len(t, listed.Objects, 1)
	require.True(t, listed.S3Capabilities.CanDelete)

	res, err := control.DeleteS3Objects(t.Context(), []string{"a.jsonl", "b.jsonl"})
	require.NoError(t, err)
	require.Empty(t, res.Deleted)
	require.False(t, res.S3Capabilities.CanDelete)
	require.Contains(t, res.Failed, "a.jsonl")

	// After the downgrade the overview and further deletes report no delete access.
	after := control.Overview(t.Context())
	require.NotNil(t, after.S3Capabilities)
	require.False(t, after.S3Capabilities.CanDelete)
	_, err = control.DeleteS3Objects(t.Context(), []string{"a.jsonl"})
	require.ErrorIs(t, err, errRawdataS3DeleteDenied)
}

func TestRawdataS3ListFiltersByDateAndModel(t *testing.T) {
	store := &fakeRawdataStore{
		caps: RawdataS3Capabilities{Checked: true, CanList: true}, truncated: true,
		objects: []RawdataS3Object{
			{Key: "2026-12-10/gpt-6-astra/a.jsonl"}, {Key: "2026-12-10/gemini-4-carbon/b.jsonl"},
			{Key: "2026-12-11/gpt-6-astra/c.jsonl"}, {Key: "legacy.zip"},
		},
	}
	control := &RawdataControl{appliedVersion: 1, store: store}
	keys := func(res RawdataS3ListResult) []string {
		out := []string{}
		for _, object := range res.Objects {
			out = append(out, object.Key)
		}
		return out
	}

	res, err := control.ListS3Objects(t.Context(), "2026-12-10", "gpt-6-astra", 10)
	require.NoError(t, err)
	require.Equal(t, rawdata.ObjectPrefix("2026-12-10", "gpt-6-astra"), store.listedUnder)
	require.Equal(t, []string{"2026-12-10/gpt-6-astra/a.jsonl"}, keys(res))
	require.True(t, res.Truncated)

	res, err = control.ListS3Objects(t.Context(), "", "gpt-6-astra", 10)
	require.NoError(t, err)
	require.Empty(t, store.listedUnder)
	require.Equal(t, []string{"2026-12-10/gpt-6-astra/a.jsonl", "2026-12-11/gpt-6-astra/c.jsonl"}, keys(res))

	res, err = control.ListS3Objects(t.Context(), "2026-12-11", "", 10)
	require.NoError(t, err)
	require.Equal(t, "2026-12-11/", store.listedUnder)
	require.Equal(t, []string{"2026-12-11/gpt-6-astra/c.jsonl"}, keys(res))

	_, err = control.ListS3Objects(t.Context(), "12/10/2026", "", 10)
	require.Equal(t, "RAWDATA_S3_FILTER_INVALID", infraerrors.Reason(err))
}

// 验证调整上传并发数不改变 S3 目标指纹、无需重测存储桶，且提交后立即按新并发度重建存储客户端。
func TestRawdataUploadConcurrencyPassesToStoreWithoutReTest(t *testing.T) {
	store := &fakeRawdataStore{caps: RawdataS3Capabilities{CanWrite: true}}
	var seenConcurrency int
	var factoryCalls int
	control, mock := newRawdataTestControl(t, store)
	baseFactory := control.factory
	control.factory = func(ctx context.Context, cfg RawdataS3Config) (RawdataObjectStore, error) {
		factoryCalls++
		seenConcurrency = cfg.UploadConcurrency
		return baseFactory(ctx, cfg)
	}

	stored := `{"version":3,"enabled":true,"group_ids":[1],"model_allowlist":["gpt-6-astra"],"secret_ciphertext":"encrypted:sec","s3":{"endpoint":"https://s3.example","region":"auto","bucket":"bkt","access_key_id":"ak"}}`
	expectRawdataRead(mock, stored)
	expectRawdataLockedRead(mock, stored)
	expectRawdataGroups(mock, "{1}", 1)
	expectRawdataWrite(mock, func(next rawdataStoredConfig) bool {
		return next.Version == 4 && next.UploadConcurrency == 5 && next.SecretCiphertext == "encrypted:sec"
	})

	concurrency := 5
	saved, err := control.Save(t.Context(), RawdataUpdateRequest{
		ExpectedVersion:   3,
		Enabled:           true,
		GroupIDs:          []int64{1},
		ModelAllowlist:    []string{"gpt-6-astra"},
		UploadConcurrency: &concurrency,
	})
	require.NoError(t, err)
	require.Equal(t, 5, saved.UploadConcurrency)
	require.Equal(t, 0, store.tests, "仅调整上传并发数不应触发重新测试 S3")
	require.Equal(t, 1, factoryCalls, "保存后应仅通过 apply 重建一次对象存储客户端")
	require.Equal(t, 5, seenConcurrency)
}

// Uses the same saved target for the data tab and the test-connection form,
// but a separate client per test, like the production store factory.
func savedRawdataS3(t *testing.T, active, test *fakeRawdataStore) (*RawdataControl, sqlmock.Sqlmock, RawdataTestS3Request, string) {
	t.Helper()
	control, mock := newRawdataTestControl(t, active)
	c := rawdataStoredConfig{Version: 32, Enabled: true, GroupIDs: []int64{1}, ModelAllowlist: []string{"example"}, SecretCiphertext: "encrypted:stored",
		S3: RawdataS3Config{Endpoint: "https://bucket.example", Region: "auto", Bucket: "bucket", AccessKeyID: "test"}}
	c.applyLimitDefaults()
	control.apply(t.Context(), c)
	require.Same(t, active, control.store)
	control.factory = func(context.Context, RawdataS3Config) (RawdataObjectStore, error) { return test, nil }
	body, err := encodeRawdataConfig(c)
	require.NoError(t, err)
	return control, mock, RawdataTestS3Request{ExpectedVersion: c.Version, S3: c.S3}, string(body)
}

func TestRawdataS3InterruptedOverviewDoesNotPoisonListing(t *testing.T) {
	for _, tc := range []string{"cancelled", "timeout", "cancelled during probe"} {
		t.Run(tc, func(t *testing.T) {
			active := &fakeRawdataStore{objects: []RawdataS3Object{{Key: "archive.zip"}}}
			control, _ := newRawdataTestControl(t, active)
			control.store = active
			control.appliedVersion = 32
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc == "cancelled" {
				cancel()
			}
			if tc == "cancelled during probe" {
				active.probe = func(context.Context) RawdataS3Capabilities { cancel(); return RawdataS3Capabilities{Checked: true} }
			}
			first := control.Overview(ctx)
			require.NotNil(t, first.S3Capabilities)
			require.False(t, first.S3Capabilities.Checked)
			require.Zero(t, control.s3CapsVersion)
			active.probe = nil
			active.caps = RawdataS3Capabilities{Checked: true, CanList: true}
			page, err := control.ListS3Objects(t.Context(), "", "", 20)
			require.NoError(t, err)
			require.Len(t, page.Objects, 1)
			require.True(t, page.S3Capabilities.CanList)
			require.Equal(t, 1, active.lists)
			require.True(t, control.Overview(t.Context()).S3Capabilities.CanList)
		})
	}
}

func TestRawdataTestS3UpdatesOnlyCurrentSavedTarget(t *testing.T) {
	for _, mode := range []string{"saved", "draft bucket", "draft secret", "invalid version", "new active version", "test failed", "inconclusive"} {
		t.Run(mode, func(t *testing.T) {
			active := &fakeRawdataStore{caps: RawdataS3Capabilities{Checked: true}}
			tested := &fakeRawdataStore{caps: RawdataS3Capabilities{Checked: true, CanList: true}}
			control, mock, req, body := savedRawdataS3(t, active, tested)
			require.False(t, control.Overview(t.Context()).S3Capabilities.CanList)
			switch mode {
			case "draft bucket":
				req.S3.Bucket = "draft-bucket"
				req.S3.SecretAccessKey = "temporary"
			case "draft secret":
				req.S3.SecretAccessKey = "temporary"
			case "invalid version":
				req.ExpectedVersion--
			case "new active version":
				control.appliedVersion++
			case "test failed":
				tested.testErr = errors.New("put denied")
			case "inconclusive":
				tested.caps = RawdataS3Capabilities{}
			}
			expectRawdataRead(mock, body)
			result, err := control.TestS3(t.Context(), req)
			require.NoError(t, mock.ExpectationsWereMet())
			switch mode {
			case "invalid version":
				require.ErrorIs(t, err, errRawdataConflict)
			case "test failed":
				require.ErrorIs(t, err, errRawdataS3Test)
			default:
				require.NoError(t, err)
				require.True(t, result.CanWrite)
				require.Equal(t, mode != "inconclusive", result.Checked)
			}
			require.Equal(t, mode == "saved", control.s3Caps.CanList)
			require.Equal(t, mode == "saved", control.Overview(t.Context()).S3Capabilities.CanList)
			require.False(t, control.s3Caps.CanDelete)
		})
	}
}

func TestRawdataS3PermissionChangeAndPrefixIsolation(t *testing.T) {
	active := &fakeRawdataStore{caps: RawdataS3Capabilities{Checked: true}, objects: []RawdataS3Object{{Key: "2026-12-17/model/archive.jsonl"}}}
	control, _, _, _ := savedRawdataS3(t, active, nil)
	page, err := control.ListS3Objects(t.Context(), "", "", 20)
	require.NoError(t, err)
	require.False(t, page.S3Capabilities.CanList)
	active.caps.CanList = true
	page, err = control.ListS3Objects(t.Context(), "2026-12-17", "", 20)
	require.NoError(t, err)
	require.True(t, page.S3Capabilities.CanList)
	require.Len(t, page.Objects, 1)
	require.False(t, control.Overview(t.Context()).S3Capabilities.CanList, "scoped access does not grant root access")
	page, err = control.ListS3Objects(t.Context(), "", "", 20)
	require.NoError(t, err)
	require.Len(t, page.Objects, 1)
	require.True(t, control.Overview(t.Context()).S3Capabilities.CanList)
	active.caps.CanList = false
	page, err = control.ListS3Objects(t.Context(), "2026-12-17", "", 20)
	require.NoError(t, err)
	require.False(t, page.S3Capabilities.CanList)
	require.True(t, control.Overview(t.Context()).S3Capabilities.CanList, "a denied prefix must not disable all prefixes")
	active.listErr = context.DeadlineExceeded
	_, err = control.ListS3Objects(t.Context(), "", "", 20)
	require.Equal(t, "RAWDATA_S3_LIST_UNAVAILABLE", infraerrors.Reason(err))
	require.True(t, control.Overview(t.Context()).S3Capabilities.CanList)
	active.listErr = nil
	page, err = control.ListS3Objects(t.Context(), "", "", 20)
	require.NoError(t, err)
	require.False(t, page.S3Capabilities.CanList)
	require.False(t, control.Overview(t.Context()).S3Capabilities.CanList)
	require.Equal(t, 6, active.lists)
	require.Zero(t, active.tests, "listing must not run a test upload")
	require.Empty(t, active.deleted)
}

func TestRawdataS3TestWinsOverOlderProbe(t *testing.T) {
	active := &fakeRawdataStore{}
	tested := &fakeRawdataStore{caps: RawdataS3Capabilities{Checked: true, CanList: true}}
	control, mock, req, body := savedRawdataS3(t, active, tested)
	started, finish := make(chan struct{}), make(chan struct{})
	active.probe = func(context.Context) RawdataS3Capabilities {
		close(started)
		<-finish
		return RawdataS3Capabilities{Checked: true}
	}
	result := make(chan *RawdataS3Capabilities, 1)
	go func() { result <- control.ensureS3Capabilities(t.Context()) }()
	<-started
	expectRawdataRead(mock, body)
	_, err := control.TestS3(t.Context(), req)
	close(finish)
	require.NoError(t, err)
	require.True(t, (<-result).CanList)
	require.True(t, control.Overview(t.Context()).S3Capabilities.CanList)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataS3ListDiscardsPreviousTargetAndCancelledReplies(t *testing.T) {
	for _, change := range []string{"configuration", "pending config", "client cancelled", "delete downgraded"} {
		t.Run(change, func(t *testing.T) {
			active := &fakeRawdataStore{caps: RawdataS3Capabilities{Checked: true, CanList: true, CanDelete: true}, objects: []RawdataS3Object{{Key: "previous-bucket.zip"}}}
			control, _, _, _ := savedRawdataS3(t, active, nil)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			active.onList = func() {
				switch change {
				case "configuration":
					control.mu.Lock()
					control.appliedVersion++
					control.store = &fakeRawdataStore{}
					control.mu.Unlock()
				case "pending config":
					control.observeVersion(33)
				case "client cancelled":
					cancel()
				case "delete downgraded":
					control.markS3DeleteForbidden(control.appliedVersion, active)
				}
			}
			page, err := control.ListS3Objects(ctx, "", "", 20)
			if change == "delete downgraded" {
				require.NoError(t, err)
				require.False(t, page.S3Capabilities.CanDelete)
				require.Len(t, page.Objects, 1)
				return
			}
			if change == "client cancelled" {
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.ErrorIs(t, err, errRawdataConflict)
			}
			require.Empty(t, page.Objects)
		})
	}
}
