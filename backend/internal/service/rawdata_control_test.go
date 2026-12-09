package service

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"path/filepath"
	"regexp"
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

func TestRawdataConfigVersionAndWriteOnlySecret(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	control := NewRawdataControl(db, nil, rawdataTestEncryptor{}, true, t.TempDir, "test", nil)
	manager := rawdata.New(filepath.Join(t.TempDir(), "rawdata"), nil)
	t.Cleanup(manager.Close)
	require.True(t, manager.Ready())
	control.manager.Store(manager)
	selectConfig := regexp.QuoteMeta("SELECT value FROM settings WHERE key = $1")
	lock := regexp.QuoteMeta("SELECT pg_advisory_xact_lock($1)")
	mock.ExpectQuery(selectConfig).WithArgs(rawdataSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}))
	defaults, err := control.Config(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(1), defaults.Version)
	require.False(t, defaults.Enabled)
	require.Equal(t, "all", defaults.UserScope)
	require.Equal(t, 100, defaults.RecordsPerFile)
	require.Equal(t, "jsonl", defaults.ArchiveFormat)
	require.Equal(t, rawdata.DefaultLocalQuotaGiB, defaults.LocalQuotaGiB)
	require.Equal(t, 5, defaults.MemoryLimitGB)
	require.Equal(t, 30, defaults.DiskLimitGB)
	require.Equal(t, 10, defaults.SealSizeGB)

	s3 := RawdataS3Config{Endpoint: "https://archive.example", AccessKeyID: "writer", Bucket: "rawdata-archive", SecretAccessKey: "canary"}
	quotaGiB := 12
	req := RawdataUpdateRequest{
		ExpectedVersion: defaults.Version, Enabled: true, UserScope: rawdata.UserScopeExcluded, UserIDs: []int64{8, 8}, GroupIDs: []int64{9, 9},
		ModelAllowlist: []string{"gpt-6-astra", " gpt-6-astra "}, StorageMode: "s3", S3: &s3, LocalQuotaGiB: &quotaGiB,
	}
	mock.ExpectBegin()
	mock.ExpectExec(lock).WithArgs(rawdataConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(selectConfig).WithArgs(rawdataSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}))
	mock.ExpectQuery("SELECT.*COUNT.*FROM groups").WithArgs("{9}", "{8}").WillReturnRows(sqlmock.NewRows([]string{"groups", "users"}).AddRow(1, 1))
	mock.ExpectExec("INSERT INTO settings").WithArgs(rawdataSettingKey, rawdataPayloadArgument(func(stored rawdataStoredConfig) bool {
		return stored.Version == 2 && stored.Enabled && stored.SecretCiphertext == "encrypted:canary" &&
			stored.S3.Bucket == "rawdata-archive" && len(stored.GroupIDs) == 1 &&
			len(stored.ModelAllowlist) == 1 && stored.ModelAllowlist[0] == "gpt-6-astra" &&
			stored.LocalQuotaGiB == quotaGiB
	})).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	saved, err := control.Save(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, int64(2), saved.Version)
	require.Equal(t, rawdata.UserScopeExcluded, saved.UserScope)
	require.Equal(t, []int64{8}, saved.UserIDs)
	require.Equal(t, quotaGiB, saved.LocalQuotaGiB)
	require.True(t, saved.S3.SecretAccessKeyConfigured)
	require.Empty(t, saved.S3.SecretAccessKey)
	view, err := json.Marshal(saved)
	require.NoError(t, err)
	require.NotContains(t, string(view), "canary")

	mock.ExpectBegin()
	mock.ExpectExec(lock).WithArgs(rawdataConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(selectConfig).WithArgs(rawdataSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"version":2}`))
	mock.ExpectRollback()
	_, err = control.Save(context.Background(), req)
	require.ErrorIs(t, err, errRawdataConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataEnableRequiresReadyLocalSpool(t *testing.T) {
	req := RawdataUpdateRequest{ExpectedVersion: 1, Enabled: true, StorageMode: "local"}
	control := &RawdataControl{}
	_, err := control.Save(t.Context(), req)
	require.Equal(t, "RAWDATA_CAPTURE_NOT_READY", infraerrors.Reason(err))
	control.disabled = true
	_, err = control.Save(t.Context(), req)
	require.Equal(t, "RAWDATA_DISABLED_BY_OPERATOR", infraerrors.Reason(err))
}

func TestRawdataSavePreservesLegacyUserScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	control := NewRawdataControl(db, nil, nil, false, t.TempDir, "test", nil)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("SELECT pg_advisory_xact_lock($1)")).WithArgs(rawdataConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(rawdataSettingKey).
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"version":2,"user_scope":"selected","user_ids":[8]}`))
	mock.ExpectExec("INSERT INTO settings").WithArgs(rawdataSettingKey, rawdataPayloadArgument(func(stored rawdataStoredConfig) bool {
		return stored.UserScope == rawdata.UserScopeSelected && len(stored.UserIDs) == 1 && stored.UserIDs[0] == 8
	})).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, err = control.Save(t.Context(), RawdataUpdateRequest{ExpectedVersion: 2, StorageMode: "local"})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataRejectsInvalidLocalQuota(t *testing.T) {
	control := &RawdataControl{}
	for _, quota := range []int{-1, 0, rawdata.MaxLocalQuotaGiB + 1} {
		_, err := control.Save(t.Context(), RawdataUpdateRequest{
			ExpectedVersion: 1, StorageMode: "local", LocalQuotaGiB: &quota,
		})
		require.Equal(t, "RAWDATA_CONFIG_INVALID", infraerrors.Reason(err))
	}
}

func TestRawdataRejectsOutOfRangeCaptureLimits(t *testing.T) {
	control := &RawdataControl{}
	zero, hugeDisk, bigSeal, hugeMemory := 0, rawdata.MaxDiskLimitGB+1, rawdata.MaxSealSizeGB+1, rawdata.MaxMemoryLimitGB+1
	for _, req := range []RawdataUpdateRequest{
		{MemoryLimitGB: &zero}, {MemoryLimitGB: &hugeMemory},
		{DiskLimitGB: &zero}, {DiskLimitGB: &hugeDisk},
		{SealSizeGB: &zero}, {SealSizeGB: &bigSeal},
	} {
		req.ExpectedVersion, req.StorageMode = 1, "local"
		_, err := control.Save(t.Context(), req)
		require.Equal(t, "RAWDATA_CONFIG_INVALID", infraerrors.Reason(err))
	}
}

func TestRawdataDiskLimitMustHoldOneSealedFile(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	control := NewRawdataControl(db, nil, nil, false, t.TempDir, "test", nil)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("SELECT pg_advisory_xact_lock($1)")).WithArgs(rawdataConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
	// A configuration saved before the limits existed gets the 10 GB seal default.
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(rawdataSettingKey).
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"version":3}`))
	mock.ExpectRollback()
	disk := 5
	_, err = control.Save(t.Context(), RawdataUpdateRequest{ExpectedVersion: 3, StorageMode: "local", DiskLimitGB: &disk})
	require.Equal(t, "RAWDATA_CONFIG_INVALID", infraerrors.Reason(err))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataRuntimeCarriesCaptureLimits(t *testing.T) {
	cfg := rawdataStoredConfig{RawdataConfigView: RawdataConfigView{MemoryLimitGB: 5, DiskLimitGB: 30, SealSizeGB: 2}}
	runtime := cfg.runtime()
	require.Equal(t, int64(5_000_000_000), runtime.MemoryLimitBytes)
	require.Equal(t, int64(30_000_000_000), runtime.DiskLimitBytes)
	require.Equal(t, int64(2_000_000_000), runtime.SealBytes)
}

func TestRawdataClearS3SecretOnlyInLocalMode(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	control := NewRawdataControl(db, nil, rawdataTestEncryptor{}, true, t.TempDir, "test", nil)
	req := RawdataUpdateRequest{ExpectedVersion: 10, StorageMode: "s3", ClearSecretAccessKey: true}
	_, err = control.Save(context.Background(), req)
	require.Error(t, err)

	req.StorageMode = "local"
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("SELECT pg_advisory_xact_lock($1)")).WithArgs(rawdataConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT value FROM settings WHERE key = $1")).WithArgs(rawdataSettingKey).
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"version":10,"local_quota_gib":12,"secret_ciphertext":"encrypted:old","s3":{"bucket":"rawdata-archive"}}`))
	mock.ExpectExec("INSERT INTO settings").WithArgs(rawdataSettingKey, rawdataPayloadArgument(func(stored rawdataStoredConfig) bool {
		return stored.Version == 11 && stored.StorageMode == "local" && stored.SecretCiphertext == "" &&
			stored.S3.Bucket == "rawdata-archive" && stored.LocalQuotaGiB == 12
	})).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	saved, err := control.Save(context.Background(), req)
	require.NoError(t, err)
	require.False(t, saved.S3.SecretAccessKeyConfigured)
	require.Equal(t, "rawdata-archive", saved.S3.Bucket)
	require.Equal(t, 12, saved.LocalQuotaGiB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRawdataS3CredentialsBelongToConfiguredTarget(t *testing.T) {
	service := &RawdataControl{encryptor: rawdataTestEncryptor{}, durableSecretKey: true}
	original := normalizeRawdataS3(RawdataS3Config{
		Endpoint: "https://archive.example", AccessKeyID: "writer", Bucket: "rawdata-archive", Prefix: "gateway/rawdata",
	})
	current := rawdataStoredConfig{RawdataConfigView: RawdataConfigView{S3: original}, SecretCiphertext: "encrypted:old"}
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
	caps      RawdataS3Capabilities
	objects   []RawdataS3Object
	deleted   []string
	deleteErr error
}

func (f *fakeRawdataStore) Upload(context.Context, string, string, string) error { return nil }
func (f *fakeRawdataStore) Test(context.Context) (RawdataS3Capabilities, error)  { return f.caps, nil }
func (f *fakeRawdataStore) ProbeCapabilities(context.Context) RawdataS3Capabilities {
	return f.caps
}
func (f *fakeRawdataStore) List(context.Context, int) ([]RawdataS3Object, error) {
	if !f.caps.CanList {
		return nil, ErrRawdataS3Forbidden
	}
	return f.objects, nil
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
	// 探测阶段认为有权限，但真实删除返回 403 时应立即降级 CanDelete=false
	store := &fakeRawdataStore{
		caps:      RawdataS3Capabilities{Checked: true, CanList: true, CanDelete: true},
		objects:   []RawdataS3Object{{Key: "raw/a.zip", Filename: "a.zip", Bytes: 1024}},
		deleteErr: ErrRawdataS3Forbidden,
	}
	control := &RawdataControl{
		node:           "test-node",
		appliedVersion: 5,
		destination:    "dest-1",
		store:          store,
	}
	status := control.Status(context.Background())
	require.NotNil(t, status.S3Capabilities)
	require.True(t, status.S3Capabilities.CanList)
	require.True(t, status.S3Capabilities.CanDelete)

	objects, caps, err := control.ListS3Objects(context.Background(), 50)
	require.NoError(t, err)
	require.Len(t, objects, 1)
	require.True(t, caps.CanDelete)

	res, err := control.DeleteS3Objects(context.Background(), []string{"a.zip", "b.zip"})
	require.NoError(t, err)
	require.Empty(t, res.Deleted)
	require.False(t, res.S3Capabilities.CanDelete)
	require.Contains(t, res.Failed, "a.zip")

	// 降级后再次查询状态与尝试删除应直接返回禁止删除
	afterStatus := control.Status(context.Background())
	require.NotNil(t, afterStatus.S3Capabilities)
	require.False(t, afterStatus.S3Capabilities.CanDelete)

	_, err = control.DeleteS3Objects(context.Background(), []string{"a.zip"})
	require.ErrorIs(t, err, errRawdataS3DeleteDenied)
}
