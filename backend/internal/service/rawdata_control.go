package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/lib/pq"
)

const (
	rawdataSettingKey           = "gateway_rawdata_v1"
	rawdataConfigLock     int64 = 0x5241574441544131
	rawdataLockSQL              = "SELECT pg_advisory_xact_lock($1)"
	rawdataReloadInterval       = 5 * time.Second
	rawdataStaleAfter           = 15 * time.Second
	rawdataS3TestTimeout        = 12 * time.Second
	rawdataMaxModelBytes        = 192
)

var (
	errRawdataUnavailable      = infraerrors.ServiceUnavailable("RAWDATA_UNAVAILABLE", "Rawdata 配置暂不可用")
	errRawdataConflict         = infraerrors.Conflict("RAWDATA_CONFIG_CONFLICT", "Rawdata 配置已经更新，请重新加载")
	errRawdataS3Invalid        = infraerrors.BadRequest("RAWDATA_S3_INVALID", "S3 配置无效，请检查目标及凭据")
	errRawdataS3Required       = infraerrors.BadRequest("RAWDATA_S3_REQUIRED", "开启采集前请先配置 S3 存储桶")
	errRawdataS3ListFailed     = infraerrors.ServiceUnavailable("RAWDATA_S3_LIST_UNAVAILABLE", "暂时无法列出存储桶文件，请重试")
	errRawdataS3Test           = infraerrors.BadRequest("RAWDATA_S3_TEST_FAILED", "S3 测试失败，请检查网络和目标前缀的写入权限")
	ErrRawdataS3Forbidden      = errors.New("rawdata s3 permission denied")
	ErrRawdataS3ObjectNotFound = errors.New("rawdata s3 object not found")
	errRawdataS3NotEnabled     = infraerrors.BadRequest("RAWDATA_S3_NOT_ENABLED", "尚未配置 S3 存储桶")
	errRawdataS3DeleteDenied   = infraerrors.Forbidden("RAWDATA_S3_DELETE_FORBIDDEN", "当前 S3 凭据缺少删除权限")
	errRawdataFileNotFound     = infraerrors.NotFound("RAWDATA_FILE_NOT_FOUND", "当前节点没有该采集文件")
	errRawdataUploadPaused     = infraerrors.Conflict("RAWDATA_UPLOAD_PAUSED", "上传已暂停，恢复上传后再试")
	errRawdataUploadNoBucket   = infraerrors.ServiceUnavailable("RAWDATA_UPLOAD_UNAVAILABLE", "当前节点没有可用的存储桶，或最新配置尚未生效")
	errRawdataUploadFailed     = infraerrors.ServiceUnavailable("RAWDATA_UPLOAD_FAILED", "暂时无法上传该采集文件")
)

type RawdataS3Config struct {
	Endpoint                  string `json:"endpoint"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	Prefix                    string `json:"prefix"`
	ForcePathStyle            bool   `json:"force_path_style"`
	AccessKeyID               string `json:"access_key_id"`
	SecretAccessKey           string `json:"secret_access_key,omitempty"`
	SecretAccessKeyConfigured bool   `json:"secret_access_key_configured"`
	// UploadConcurrency 仅在构造对象存储客户端时透传生效并发度，不参与 S3 凭据序列化与目标指纹计算。
	UploadConcurrency int `json:"-"`
}

func (cfg RawdataS3Config) empty() bool {
	return strings.TrimSpace(cfg.Endpoint+cfg.Region+cfg.Bucket+cfg.Prefix+cfg.AccessKeyID+cfg.SecretAccessKey) == ""
}

// RawdataConfigView is the configuration as the settings API shows it. S3 is
// nil when no S3 target has been configured.
type RawdataConfigView struct {
	Version           int64            `json:"version"`
	Enabled           bool             `json:"enabled"`
	PauseUpload       bool             `json:"pause_upload"`
	GroupIDs          []int64          `json:"group_ids"`
	ExcludedUserIDs   []int64          `json:"excluded_user_ids"`
	ModelAllowlist    []string         `json:"model_allowlist"`
	MemoryLimitGB     int              `json:"memory_limit_gb"`
	DiskLimitGB       int              `json:"disk_limit_gb"`
	SealSizeGB        int              `json:"seal_size_gb"`
	UploadConcurrency int              `json:"upload_concurrency"`
	S3                *RawdataS3Config `json:"s3"`
}

// RawdataUpdateRequest replaces the configuration except pause_upload, which
// only PUT /upload-pause changes. A missing limit keeps the stored value.
type RawdataUpdateRequest struct {
	ExpectedVersion      int64            `json:"expected_version"`
	Enabled              bool             `json:"enabled"`
	GroupIDs             []int64          `json:"group_ids"`
	ExcludedUserIDs      []int64          `json:"excluded_user_ids"`
	ModelAllowlist       []string         `json:"model_allowlist"`
	MemoryLimitGB        *int             `json:"memory_limit_gb"`
	DiskLimitGB          *int             `json:"disk_limit_gb"`
	SealSizeGB           *int             `json:"seal_size_gb"`
	UploadConcurrency    *int             `json:"upload_concurrency"`
	S3                   *RawdataS3Config `json:"s3"`
	ClearSecretAccessKey bool             `json:"clear_secret_access_key"`
}

type RawdataPauseRequest struct {
	ExpectedVersion int64 `json:"expected_version"`
	Paused          bool  `json:"paused"`
}

type RawdataTestS3Request struct {
	ExpectedVersion int64           `json:"expected_version"`
	S3              RawdataS3Config `json:"s3"`
}

// RawdataS3Capabilities 描述当前 S3 凭据的写入、列举与删除能力，用于控制前端远端列表与删除按钮可用态。
type RawdataS3Capabilities struct {
	// Checked is false when the list probe was inconclusive. CanWrite remains independent.
	Checked   bool `json:"checked"`
	CanWrite  bool `json:"can_write"`
	CanList   bool `json:"can_list"`
	CanDelete bool `json:"can_delete"`
}

// RawdataS3Object 描述当前 S3 前缀下可管理的一个 Rawdata 文件。Date 与 Model 从对象键解析，旧版单文件对象为空。
type RawdataS3Object struct {
	Key          string    `json:"key"`
	Filename     string    `json:"filename"`
	Date         string    `json:"date"`
	Model        string    `json:"model"`
	Bytes        int64     `json:"bytes"`
	LastModified time.Time `json:"last_modified"`
}

type RawdataS3ListResult struct {
	Objects        []RawdataS3Object     `json:"objects"`
	Truncated      bool                  `json:"truncated"`
	S3Capabilities RawdataS3Capabilities `json:"s3_capabilities"`
}

// RawdataS3DeleteResult 汇总 S3 远端批量删除结果。
type RawdataS3DeleteResult struct {
	Deleted        []string              `json:"deleted"`
	Failed         map[string]string     `json:"failed,omitempty"`
	S3Capabilities RawdataS3Capabilities `json:"s3_capabilities"`
}

// RawdataOverview is this node's capture state and local files.
type RawdataOverview struct {
	Node string `json:"node"`
	rawdata.Overview
	Bucket         string                 `json:"bucket"`
	Prefix         string                 `json:"prefix"`
	S3Capabilities *RawdataS3Capabilities `json:"s3_capabilities"`
}

type RawdataObjectStore interface {
	Upload(context.Context, string, string, string) error
	Test(context.Context) (RawdataS3Capabilities, error)
	ProbeCapabilities(context.Context) RawdataS3Capabilities
	// List returns the newest objects under the store prefix plus under,
	// filtered by keep when set, and whether more matching objects exist.
	List(ctx context.Context, under string, limit int, keep func(rel string) bool) ([]RawdataS3Object, bool, error)
	DownloadURL(context.Context, string) (string, error)
	Delete(context.Context, string) error
	Close()
}

type RawdataStoreFactory func(context.Context, RawdataS3Config) (RawdataObjectStore, error)

type RawdataConfigNotifications interface {
	Publish(context.Context, int64) error
	Subscribe(context.Context) <-chan int64
}

// rawdataStoredConfig is the JSON stored in settings.gateway_rawdata_v1.
type rawdataStoredConfig struct {
	Version           int64           `json:"version"`
	Enabled           bool            `json:"enabled"`
	PauseUpload       bool            `json:"pause_upload"`
	GroupIDs          []int64         `json:"group_ids"`
	ExcludedUserIDs   []int64         `json:"excluded_user_ids"`
	ModelAllowlist    []string        `json:"model_allowlist"`
	MemoryLimitGB     int             `json:"memory_limit_gb"`
	DiskLimitGB       int             `json:"disk_limit_gb"`
	SealSizeGB        int             `json:"seal_size_gb"`
	UploadConcurrency int             `json:"upload_concurrency"`
	S3                RawdataS3Config `json:"s3"`
	SecretCiphertext  string          `json:"secret_ciphertext,omitempty"`
	// The user scope of earlier versions ("all", "selected" or "excluded" with
	// user_ids). Only read: migrateUserScope rewrites it into ExcludedUserIDs
	// once, and it is never written again. Other keys of earlier versions
	// (storage_mode, archive_format, ...) are ignored when read.
	LegacyUserScope string  `json:"user_scope,omitempty"`
	LegacyUserIDs   []int64 `json:"user_ids,omitempty"`
}

func (cfg rawdataStoredConfig) needsMigration() bool {
	return cfg.LegacyUserScope != ""
}

// encodeRawdataConfig is the stored form of cfg. It holds only the current
// keys; the user scope of earlier versions is never written.
func encodeRawdataConfig(cfg rawdataStoredConfig) ([]byte, error) {
	if cfg.ExcludedUserIDs == nil {
		cfg.ExcludedUserIDs = []int64{}
	}
	cfg.LegacyUserScope, cfg.LegacyUserIDs = "", nil
	return json.Marshal(cfg)
}

type RawdataControl struct {
	db               *sql.DB
	notifications    RawdataConfigNotifications
	encryptor        SecretEncryptor
	durableSecretKey bool
	factory          RawdataStoreFactory
	manager          atomic.Pointer[rawdata.Manager]
	dir              func() string
	node             string
	disabled         bool

	mu              sync.RWMutex
	s3ProbeMu       sync.Mutex
	expectedVersion int64
	appliedVersion  int64
	destination     string
	s3              RawdataS3Config
	store           RawdataObjectStore
	s3Caps          RawdataS3Capabilities
	s3CapsVersion   int64
	// s3CanWrite is whether the applied target passed a write test: enabling
	// capture on it required one.
	s3CanWrite bool
	cancel     context.CancelFunc
	done       chan struct{}
}

func NewRawdataControl(db *sql.DB, notifications RawdataConfigNotifications, encryptor SecretEncryptor, durableSecretKey bool, dir func() string, node string, factory RawdataStoreFactory) *RawdataControl {
	disabled, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("GATEWAY_RAWDATA_DISABLED")))
	return &RawdataControl{
		db: db, notifications: notifications, encryptor: encryptor, durableSecretKey: durableSecretKey,
		factory: factory, dir: dir, node: node, disabled: disabled, done: make(chan struct{}),
	}
}

// Start opens the spool and loads the configuration. The first load migrates
// a stored user scope of an earlier version into the exclusion list.
func (s *RawdataControl) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	go s.run(ctx)
}

func (s *RawdataControl) Close() {
	if s.cancel == nil {
		return
	}
	s.cancel()
	<-s.done
}

func (s *RawdataControl) run(ctx context.Context) {
	defer close(s.done)
	manager := rawdata.New(s.dir(), s.upload)
	defer manager.Close()
	s.mu.Lock()
	if ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	s.manager.Store(manager)
	if !s.disabled {
		rawdata.SetDefault(manager)
	}
	s.mu.Unlock()
	defer func() {
		rawdata.SetDefault(nil)
		s.manager.Store(nil)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.store != nil {
			s.store.Close()
		}
	}()
	s.reload(ctx)
	s.watch(ctx)
}

func (s *RawdataControl) Manager() *rawdata.Manager {
	return s.manager.Load()
}

// Overview reports this node's capture state, counters and local files.
func (s *RawdataControl) Overview(ctx context.Context) RawdataOverview {
	out := RawdataOverview{Node: s.node, Overview: s.Manager().Overview()}
	if s.disabled {
		out.Ready, out.Capturing = false, false
	}
	s.mu.RLock()
	if s.store != nil {
		out.Bucket, out.Prefix = s.s3.Bucket, s.s3.Prefix
	}
	s.mu.RUnlock()
	out.S3Capabilities = s.ensureS3Capabilities(ctx)
	return out
}

// UploadFile uploads one local file next; an open file is sealed first.
func (s *RawdataControl) UploadFile(id string) error {
	err := s.Manager().RequestUpload(id)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrNotExist):
		return errRawdataFileNotFound
	case errors.Is(err, rawdata.ErrUploadPaused):
		return errRawdataUploadPaused
	case errors.Is(err, rawdata.ErrUploadUnavailable):
		return errRawdataUploadNoBucket
	default:
		return errRawdataUploadFailed
	}
}

// Cache conclusive probes for the active target only. An interrupted request must not affect later readers.
func (s *RawdataControl) ensureS3Capabilities(ctx context.Context) *RawdataS3Capabilities {
	s.mu.RLock()
	store := s.store
	version := s.appliedVersion
	caps := s.s3Caps
	capsVersion := s.s3CapsVersion
	s.mu.RUnlock()
	if store == nil {
		return nil
	}
	if caps.Checked && capsVersion == version {
		return &caps
	}
	s.s3ProbeMu.Lock()
	defer s.s3ProbeMu.Unlock()
	s.mu.RLock()
	store = s.store
	version = s.appliedVersion
	caps = s.s3Caps
	capsVersion = s.s3CapsVersion
	s.mu.RUnlock()
	if store == nil {
		return nil
	}
	if caps.Checked && capsVersion == version {
		return &caps
	}
	if ctx.Err() != nil {
		return &RawdataS3Capabilities{}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	probed := store.ProbeCapabilities(probeCtx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appliedVersion != version || s.store != store || version < s.expectedVersion {
		return nil
	}
	// A successful connection test may have completed while this probe was running.
	if s.s3Caps.Checked && s.s3CapsVersion == version {
		fresh := s.s3Caps
		return &fresh
	}
	probed.CanWrite = s.s3CanWrite
	if probeCtx.Err() != nil {
		probed.Checked = false
	}
	if probed.Checked {
		s.s3Caps, s.s3CapsVersion = probed, version
	}
	return &probed
}

// A test of an unsaved target or replacement secret must never confer
// permissions on the active store, even when the bucket name is unchanged.
func (s *RawdataControl) rememberS3Capabilities(cfg rawdataStoredConfig, caps RawdataS3Capabilities) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appliedVersion == cfg.Version && cfg.Version >= s.expectedVersion && s.store != nil && s.destination == cfg.uploadTarget() {
		s.s3Caps, s.s3CapsVersion, s.s3CanWrite = caps, cfg.Version, caps.CanWrite
	}
}

// ListS3Objects lists the current bucket, optionally only one day or one
// model, and returns the probed permissions with it.
func (s *RawdataControl) ListS3Objects(ctx context.Context, date, model string, limit int) (RawdataS3ListResult, error) {
	if date != "" {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return RawdataS3ListResult{}, infraerrors.BadRequest("RAWDATA_S3_FILTER_INVALID", "日期格式应为 YYYY-MM-DD")
		}
	}
	if len(model) > rawdataMaxModelBytes {
		return RawdataS3ListResult{}, infraerrors.BadRequest("RAWDATA_S3_FILTER_INVALID", "模型名称过长")
	}
	s.mu.RLock()
	store := s.store
	version := s.appliedVersion
	s.mu.RUnlock()
	if store == nil {
		return RawdataS3ListResult{}, errRawdataS3NotEnabled
	}
	caps := s.ensureS3Capabilities(ctx)
	if caps == nil {
		return RawdataS3ListResult{}, errRawdataS3NotEnabled
	}
	// A probe is only a hint. A real request can succeed after IAM changes or
	// for a date prefix even when the bucket root is not listable.
	under := ""
	var keep func(string) bool
	switch {
	case date != "":
		under = rawdata.ObjectPrefix(date, model)
	case model != "":
		// Without a date the model folder sits under every day folder.
		keep = func(rel string) bool {
			day, _ := rawdata.ParseObjectKey(rel)
			return day != "" && strings.HasPrefix(rel, rawdata.ObjectPrefix(day, model))
		}
	}
	if err := ctx.Err(); err != nil {
		return RawdataS3ListResult{}, err
	}
	listCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	items, truncated, err := store.List(listCtx, under, limit, keep)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store != store || s.appliedVersion != version || version < s.expectedVersion {
		return RawdataS3ListResult{}, errRawdataConflict
	}
	if err := ctx.Err(); err != nil {
		return RawdataS3ListResult{}, err
	}
	if listCtx.Err() != nil || (err != nil && !errors.Is(err, ErrRawdataS3Forbidden)) {
		return RawdataS3ListResult{}, errRawdataS3ListFailed
	}
	// Update the root probe only for the same prefix and only when the
	// snapshot still matches. Keep the latest independent delete decision.
	current := *caps
	if s.s3CapsVersion == version {
		current = s.s3Caps
	}
	if under == "" && s.s3CapsVersion == version && s.s3Caps == *caps && caps.Checked {
		s.s3Caps.CanList = err == nil
	}
	current.Checked, current.CanList = true, err == nil
	res := RawdataS3ListResult{Objects: []RawdataS3Object{}, S3Capabilities: current}
	if err != nil {
		return res, nil
	}
	if items != nil {
		res.Objects = items
	}
	res.Truncated = truncated
	return res, nil
}

func (s *RawdataControl) S3DownloadURL(ctx context.Context, filename string) (string, error) {
	s.mu.RLock()
	store := s.store
	version := s.appliedVersion
	s.mu.RUnlock()
	if store == nil {
		return "", errRawdataS3NotEnabled
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	url, err := store.DownloadURL(ctx, filename)
	switch {
	case errors.Is(err, ErrRawdataS3Forbidden):
		return "", infraerrors.Forbidden("RAWDATA_S3_READ_FORBIDDEN", "当前 S3 凭据缺少读取该文件的权限")
	case errors.Is(err, ErrRawdataS3ObjectNotFound):
		return "", infraerrors.NotFound("RAWDATA_S3_FILE_NOT_FOUND", "当前 S3 前缀下没有此采集文件")
	case err != nil:
		return "", infraerrors.ServiceUnavailable("RAWDATA_S3_DOWNLOAD_FAILED", "暂时无法生成 S3 下载链接")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store != store || s.appliedVersion != version || version < s.expectedVersion {
		return "", errRawdataConflict
	}
	return url, nil
}

// DeleteS3Objects 批量删除当前 S3 前缀下的 Rawdata 文件；遇到 403 自动降级删除权限标记。
func (s *RawdataControl) DeleteS3Objects(ctx context.Context, filenames []string) (RawdataS3DeleteResult, error) {
	s.mu.RLock()
	store := s.store
	version := s.appliedVersion
	s.mu.RUnlock()
	if store == nil {
		return RawdataS3DeleteResult{}, errRawdataS3NotEnabled
	}
	caps := s.ensureS3Capabilities(ctx)
	if caps == nil {
		return RawdataS3DeleteResult{}, errRawdataS3NotEnabled
	}
	if !caps.CanDelete {
		if !caps.Checked {
			return RawdataS3DeleteResult{}, errRawdataUnavailable
		}
		return RawdataS3DeleteResult{Deleted: []string{}, S3Capabilities: *caps}, errRawdataS3DeleteDenied
	}
	res := RawdataS3DeleteResult{
		Deleted:        make([]string, 0, len(filenames)),
		S3Capabilities: *caps,
	}
	seen := make(map[string]struct{}, len(filenames))
	for _, rawName := range filenames {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		delCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := store.Delete(delCtx, name)
		cancel()
		if err != nil {
			if res.Failed == nil {
				res.Failed = make(map[string]string)
			}
			if errors.Is(err, ErrRawdataS3Forbidden) {
				s.markS3DeleteForbidden(version, store)
				res.S3Capabilities.CanDelete = false
				res.Failed[name] = "当前 S3 凭据缺少删除权限"
				break
			}
			res.Failed[name] = "S3 删除失败"
			continue
		}
		res.Deleted = append(res.Deleted, name)
	}
	return res, nil
}

func (s *RawdataControl) markS3DeleteForbidden(version int64, store RawdataObjectStore) {
	s.mu.Lock()
	if s.appliedVersion == version && s.store == store {
		s.s3Caps.CanDelete = false
		s.s3CapsVersion = version
	}
	s.mu.Unlock()
}

func (s *RawdataControl) Config(ctx context.Context) (RawdataConfigView, error) {
	stored, err := loadRawdataConfig(ctx, s.db)
	if err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	return stored.public(), nil
}

// Save replaces the configuration. When capture ends up enabled and it is
// being switched on or its S3 target or credentials change, the target must
// pass the write test first.
func (s *RawdataControl) Save(ctx context.Context, req RawdataUpdateRequest) (RawdataConfigView, error) {
	if req.ExpectedVersion < 1 {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_VERSION_REQUIRED", "请提供配置版本")
	}
	for _, limit := range []struct {
		value *int
		max   int
		name  string
		unit  string
	}{
		{req.MemoryLimitGB, rawdata.MaxMemoryLimitGB, "采集内存上限", " GB"},
		{req.DiskLimitGB, rawdata.MaxDiskLimitGB, "采集磁盘上限", " GB"},
		{req.SealSizeGB, rawdata.MaxSealSizeGB, "自动封存大小", " GB"},
		{req.UploadConcurrency, rawdata.MaxUploadConcurrency, "上传并发数", ""},
	} {
		if limit.value != nil && (*limit.value < 1 || *limit.value > limit.max) {
			return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", limit.name+"须为 1 至 "+strconv.Itoa(limit.max)+limit.unit)
		}
	}
	if req.ClearSecretAccessKey && (req.Enabled || (req.S3 != nil && req.S3.SecretAccessKey != "")) {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_S3_CLEAR_REQUIRES_DISABLED", "关闭采集后才能清除 S3 密钥")
	}
	if req.Enabled {
		if s.disabled {
			return RawdataConfigView{}, infraerrors.ServiceUnavailable("RAWDATA_DISABLED_BY_OPERATOR", "此节点已由部署配置停用采集")
		}
		if manager := s.Manager(); manager == nil || !manager.Ready() {
			return RawdataConfigView{}, infraerrors.ServiceUnavailable("RAWDATA_CAPTURE_NOT_READY", "本地采集存储暂不可用")
		}
	}
	// Build and test outside the lock, so a slow S3 test does not block other
	// writers. The version check under the lock proves nothing changed since.
	current, err := loadRawdataConfig(ctx, s.db)
	if err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	if current.Version != req.ExpectedVersion {
		return RawdataConfigView{}, errRawdataConflict
	}
	next, err := s.buildConfig(current, req)
	if err != nil {
		return RawdataConfigView{}, err
	}
	var tested *RawdataS3Capabilities
	if next.Enabled && (!current.Enabled || next.uploadTarget() != current.uploadTarget()) {
		caps, err := s.testS3(ctx, next.S3, next.SecretCiphertext)
		if err != nil {
			return RawdataConfigView{}, err
		}
		tested = &caps
	}
	saved, err := s.commitConfig(ctx, req.ExpectedVersion, func(tx *sql.Tx, _ rawdataStoredConfig) (rawdataStoredConfig, error) {
		if next.Enabled {
			if err := validateRawdataGroups(ctx, tx, next.GroupIDs); err != nil {
				return rawdataStoredConfig{}, err
			}
		}
		return next, nil
	})
	if err != nil {
		return RawdataConfigView{}, err
	}
	if tested != nil {
		s.rememberS3Capabilities(saved, *tested)
	}
	return saved.public(), nil
}

func (s *RawdataControl) buildConfig(current rawdataStoredConfig, req RawdataUpdateRequest) (rawdataStoredConfig, error) {
	next := current
	next.LegacyUserScope, next.LegacyUserIDs = "", nil
	next.Enabled, next.GroupIDs, next.ExcludedUserIDs, next.ModelAllowlist = req.Enabled, req.GroupIDs, req.ExcludedUserIDs, req.ModelAllowlist
	if req.MemoryLimitGB != nil {
		next.MemoryLimitGB = *req.MemoryLimitGB
	}
	if req.DiskLimitGB != nil {
		next.DiskLimitGB = *req.DiskLimitGB
	}
	if req.SealSizeGB != nil {
		next.SealSizeGB = *req.SealSizeGB
	}
	if req.UploadConcurrency != nil {
		next.UploadConcurrency = *req.UploadConcurrency
	}
	if next.DiskLimitGB < next.SealSizeGB {
		return rawdataStoredConfig{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", "采集磁盘上限不能小于自动封存大小")
	}
	switch {
	case req.ClearSecretAccessKey:
		next.SecretCiphertext = ""
		if req.S3 != nil {
			cfg := normalizeRawdataS3(*req.S3)
			if !cfg.empty() && !validRawdataS3(cfg) {
				return rawdataStoredConfig{}, errRawdataS3Invalid
			}
			cfg.SecretAccessKey, cfg.SecretAccessKeyConfigured = "", false
			next.S3 = cfg
		}
	case req.S3 == nil:
		// Keep the stored target.
	case req.S3.empty():
		if current.SecretCiphertext != "" {
			return rawdataStoredConfig{}, errRawdataS3Invalid
		}
		next.S3 = RawdataS3Config{}
	default:
		var err error
		if next.S3, next.SecretCiphertext, err = s.prepareS3(current, *req.S3); err != nil {
			return rawdataStoredConfig{}, err
		}
	}
	if next.Enabled && next.SecretCiphertext == "" {
		return rawdataStoredConfig{}, errRawdataS3Required
	}
	runtime, err := rawdata.NormalizeConfig(next.runtime())
	if err != nil {
		return rawdataStoredConfig{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", err.Error())
	}
	next.GroupIDs = uniqueRawdataIDs(runtime.GroupIDs)
	next.ExcludedUserIDs = uniqueRawdataIDs(runtime.ExcludedUserIDs)
	next.ModelAllowlist = runtime.ModelAllowlist
	return next, nil
}

// UpdatePause pauses or resumes uploads on every node. Writing continues.
func (s *RawdataControl) UpdatePause(ctx context.Context, req RawdataPauseRequest) (RawdataConfigView, error) {
	if req.ExpectedVersion < 1 {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_VERSION_REQUIRED", "请提供配置版本")
	}
	saved, err := s.commitConfig(ctx, req.ExpectedVersion, func(_ *sql.Tx, current rawdataStoredConfig) (rawdataStoredConfig, error) {
		current.PauseUpload = req.Paused
		return current, nil
	})
	if err != nil {
		return RawdataConfigView{}, err
	}
	return saved.public(), nil
}

// commitConfig stores the configuration build makes from the current one,
// under the advisory lock and the version check, then applies and publishes
// it. A configuration still carrying an earlier user scope is migrated first
// and the caller gets a conflict, so that it reloads the migrated form.
func (s *RawdataControl) commitConfig(ctx context.Context, expected int64, build func(*sql.Tx, rawdataStoredConfig) (rawdataStoredConfig, error)) (rawdataStoredConfig, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return rawdataStoredConfig{}, errRawdataUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, rawdataLockSQL, rawdataConfigLock); err != nil {
		return rawdataStoredConfig{}, errRawdataUnavailable
	}
	current, err := loadRawdataConfig(ctx, tx)
	if err != nil {
		return rawdataStoredConfig{}, errRawdataUnavailable
	}
	if current.needsMigration() {
		if err := s.migrateLocked(ctx, tx, current); err != nil {
			return rawdataStoredConfig{}, errRawdataUnavailable
		}
		return rawdataStoredConfig{}, errRawdataConflict
	}
	if current.Version != expected {
		return rawdataStoredConfig{}, errRawdataConflict
	}
	next, err := build(tx, current)
	if err != nil {
		return rawdataStoredConfig{}, err
	}
	next.Version = current.Version + 1
	if err := writeRawdataConfig(ctx, tx, next); err != nil {
		return rawdataStoredConfig{}, errRawdataUnavailable
	}
	s.published(ctx, next)
	return next, nil
}

func writeRawdataConfig(ctx context.Context, tx *sql.Tx, cfg rawdataStoredConfig) error {
	body, err := encodeRawdataConfig(cfg)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at
	`, rawdataSettingKey, string(body)); err != nil {
		return err
	}
	return tx.Commit()
}

// published applies a committed configuration on this node and tells the others.
func (s *RawdataControl) published(ctx context.Context, cfg rawdataStoredConfig) {
	s.observeVersion(cfg.Version)
	reloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	s.apply(reloadCtx, cfg)
	if s.notifications != nil {
		_ = s.notifications.Publish(reloadCtx, cfg.Version)
	}
}

// migrateUserScope rewrites a stored user scope of an earlier version into the
// exclusion list, once, under the configuration lock.
func (s *RawdataControl) migrateUserScope(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, rawdataLockSQL, rawdataConfigLock); err != nil {
		return err
	}
	current, err := loadRawdataConfig(ctx, tx)
	if err != nil {
		return err
	}
	if !current.needsMigration() {
		return nil
	}
	return s.migrateLocked(ctx, tx, current)
}

func (s *RawdataControl) migrateLocked(ctx context.Context, tx *sql.Tx, current rawdataStoredConfig) error {
	next, err := migratedUserScope(ctx, tx, current)
	if err != nil {
		return err
	}
	if err := writeRawdataConfig(ctx, tx, next); err != nil {
		return err
	}
	slog.Info("rawdata user scope migrated to an exclusion list", "user_scope", current.LegacyUserScope,
		"excluded_users", len(next.ExcludedUserIDs), "enabled", next.Enabled, "config_version", next.Version)
	s.published(ctx, next)
	return nil
}

// migratedUserScope turns "selected" (an include list) into the exclusion of
// every other non-deleted user, "excluded" into its own list and "all" into an
// empty exclusion list.
func migratedUserScope(ctx context.Context, tx *sql.Tx, cfg rawdataStoredConfig) (rawdataStoredConfig, error) {
	next := cfg
	next.Version++
	next.LegacyUserScope, next.LegacyUserIDs = "", nil
	switch cfg.LegacyUserScope {
	case "selected":
		included := append([]int64{}, cfg.LegacyUserIDs...)
		rows, err := tx.QueryContext(ctx, `SELECT id FROM users WHERE deleted_at IS NULL AND NOT (id = ANY($1)) ORDER BY id`, pq.Array(included))
		if err != nil {
			return cfg, err
		}
		defer func() { _ = rows.Close() }()
		excluded := []int64{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return cfg, err
			}
			excluded = append(excluded, id)
		}
		if err := rows.Err(); err != nil {
			return cfg, err
		}
		next.ExcludedUserIDs = excluded
		if len(excluded) > rawdata.MaxExcludedUsers {
			// Too many users to exclude one by one. Stop capturing rather than
			// capture users the old include list left out.
			next.Enabled, next.ExcludedUserIDs = false, nil
		}
	case "excluded":
		next.ExcludedUserIDs = uniqueRawdataIDs(append([]int64{}, cfg.LegacyUserIDs...))
		if len(next.ExcludedUserIDs) > rawdata.MaxExcludedUsers {
			next.Enabled, next.ExcludedUserIDs = false, nil
		}
	default:
		next.ExcludedUserIDs = nil
	}
	return next, nil
}

func (s *RawdataControl) TestS3(ctx context.Context, req RawdataTestS3Request) (RawdataS3Capabilities, error) {
	stored, err := loadRawdataConfig(ctx, s.db)
	if err != nil {
		return RawdataS3Capabilities{}, errRawdataUnavailable
	}
	if stored.Version != req.ExpectedVersion {
		return RawdataS3Capabilities{}, errRawdataConflict
	}
	cfg, ciphertext, err := s.prepareS3(stored, req.S3)
	if err != nil {
		return RawdataS3Capabilities{}, err
	}
	caps, err := s.testS3(ctx, cfg, ciphertext)
	// prepareS3 only reuses a saved secret for an exact target and key match.
	if err == nil && ctx.Err() == nil && req.S3.SecretAccessKey == "" {
		s.rememberS3Capabilities(stored, caps)
	}
	return caps, err
}

// testS3 writes and removes a probe object. Passing it proves write access.
func (s *RawdataControl) testS3(ctx context.Context, cfg RawdataS3Config, ciphertext string) (RawdataS3Capabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, rawdataS3TestTimeout)
	defer cancel()
	store, err := s.openStore(ctx, cfg, ciphertext)
	if err != nil {
		return RawdataS3Capabilities{}, errRawdataS3Test
	}
	defer store.Close()
	caps, err := store.Test(ctx)
	if err != nil {
		return RawdataS3Capabilities{}, errRawdataS3Test
	}
	caps.CanWrite = true
	return caps, nil
}

func (s *RawdataControl) prepareS3(current rawdataStoredConfig, cfg RawdataS3Config) (RawdataS3Config, string, error) {
	cfg = normalizeRawdataS3(cfg)
	if !validRawdataS3(cfg) {
		return RawdataS3Config{}, "", errRawdataS3Invalid
	}
	secret := cfg.SecretAccessKey
	cfg.SecretAccessKey = ""
	cfg.SecretAccessKeyConfigured = false
	if secret == "" {
		if current.SecretCiphertext == "" || current.S3.AccessKeyID != cfg.AccessKeyID || current.S3.destination() != cfg.destination() {
			return RawdataS3Config{}, "", errRawdataS3Invalid
		}
		return cfg, current.SecretCiphertext, nil
	}
	if !s.durableSecretKey || s.encryptor == nil {
		return RawdataS3Config{}, "", infraerrors.BadRequest("RAWDATA_ENCRYPTION_KEY_REQUIRED", "请先配置持久化的系统加密密钥")
	}
	ciphertext, err := s.encryptor.Encrypt(secret)
	if err != nil {
		return RawdataS3Config{}, "", errRawdataUnavailable
	}
	return cfg, ciphertext, nil
}

func (s *RawdataControl) openStore(ctx context.Context, cfg RawdataS3Config, ciphertext string) (RawdataObjectStore, error) {
	if s.factory == nil || s.encryptor == nil || !s.durableSecretKey || ciphertext == "" || !validRawdataS3(cfg) {
		return nil, errRawdataS3Invalid
	}
	secret, err := s.encryptor.Decrypt(ciphertext)
	if err != nil {
		return nil, errRawdataS3Invalid
	}
	cfg.SecretAccessKey = secret
	return s.factory(ctx, cfg)
}

type rawdataConfigQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// loadRawdataConfig reads the stored configuration. Capture needs S3, so a
// configuration without an S3 secret loads as not enabled.
func loadRawdataConfig(ctx context.Context, db rawdataConfigQuerier) (rawdataStoredConfig, error) {
	cfg := rawdataStoredConfig{Version: 1}
	var body string
	err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = $1", rawdataSettingKey).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		cfg.applyLimitDefaults()
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(body), &cfg); err != nil {
		return cfg, err
	}
	cfg.applyLimitDefaults()
	cfg.S3.SecretAccessKey = ""
	cfg.S3.SecretAccessKeyConfigured = false
	if cfg.SecretCiphertext == "" {
		cfg.Enabled = false
	}
	return cfg, nil
}

// applyLimitDefaults fills limits missing from configurations saved before they existed.
func (cfg *rawdataStoredConfig) applyLimitDefaults() {
	if cfg.MemoryLimitGB == 0 {
		cfg.MemoryLimitGB = rawdata.DefaultMemoryLimitGB
	}
	if cfg.DiskLimitGB == 0 {
		cfg.DiskLimitGB = rawdata.DefaultDiskLimitGB
	}
	if cfg.SealSizeGB == 0 {
		cfg.SealSizeGB = rawdata.DefaultSealSizeGB
	}
	if cfg.UploadConcurrency == 0 {
		cfg.UploadConcurrency = rawdata.DefaultUploadConcurrency
	}
}

func uniqueRawdataIDs(ids []int64) []int64 {
	if len(ids) < 2 {
		return ids
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			unique = append(unique, id)
		}
	}
	return unique
}

// validateRawdataGroups requires every selected group to exist. Excluded users
// are not checked: excluding a user that was deleted since is harmless.
func validateRawdataGroups(ctx context.Context, tx *sql.Tx, groupIDs []int64) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM groups WHERE id = ANY($1) AND deleted_at IS NULL`,
		pq.Array(append([]int64{}, groupIDs...))).Scan(&count)
	if err != nil {
		return errRawdataUnavailable
	}
	if count != len(groupIDs) {
		return infraerrors.BadRequest("RAWDATA_SCOPE_NOT_FOUND", "部分分组已不存在，请重新选择")
	}
	return nil
}

func (cfg rawdataStoredConfig) public() RawdataConfigView {
	view := RawdataConfigView{
		Version: cfg.Version, Enabled: cfg.Enabled, PauseUpload: cfg.PauseUpload,
		GroupIDs:          append([]int64{}, cfg.GroupIDs...),
		ExcludedUserIDs:   append([]int64{}, cfg.ExcludedUserIDs...),
		ModelAllowlist:    append([]string{}, cfg.ModelAllowlist...),
		MemoryLimitGB:     cfg.MemoryLimitGB,
		DiskLimitGB:       cfg.DiskLimitGB,
		SealSizeGB:        cfg.SealSizeGB,
		UploadConcurrency: cfg.UploadConcurrency,
	}
	if cfg.SecretCiphertext != "" || !cfg.S3.empty() {
		s3 := cfg.S3
		s3.SecretAccessKey = ""
		s3.SecretAccessKeyConfigured = cfg.SecretCiphertext != ""
		view.S3 = &s3
	}
	return view
}

func (cfg rawdataStoredConfig) runtime() rawdata.Config {
	return rawdata.Config{
		Version: cfg.Version,
		// A user scope of an earlier version that is not migrated yet must not
		// capture anyone: its users are not in ExcludedUserIDs yet.
		Enabled:  cfg.Enabled && cfg.SecretCiphertext != "" && !cfg.needsMigration(),
		GroupIDs: cfg.GroupIDs, ExcludedUserIDs: cfg.ExcludedUserIDs, ModelAllowlist: cfg.ModelAllowlist,
		Destination: cfg.uploadTarget(), PauseUpload: cfg.PauseUpload, StaleAfter: rawdataStaleAfter,
		MemoryLimitBytes: int64(cfg.MemoryLimitGB) * rawdata.BytesPerGB,
		DiskLimitBytes:   int64(cfg.DiskLimitGB) * rawdata.BytesPerGB,
		SealBytes:        int64(cfg.SealSizeGB) * rawdata.BytesPerGB,
	}
}

// uploadTarget identifies where sealed files go: the S3 target and its
// credentials, "" without S3. A change of either cancels the in-flight upload
// and restarts every pending file from zero.
func (cfg rawdataStoredConfig) uploadTarget() string {
	if cfg.SecretCiphertext == "" {
		return ""
	}
	content, _ := json.Marshal([]string{cfg.S3.destination(), cfg.S3.AccessKeyID, cfg.SecretCiphertext})
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// destination identifies the S3 location, independent of the credentials.
func (cfg RawdataS3Config) destination() string {
	fields := []string{cfg.Endpoint, cfg.Region, cfg.Bucket, cfg.Prefix, strconv.FormatBool(cfg.ForcePathStyle)}
	content, _ := json.Marshal(fields)
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func (s *RawdataControl) observeVersion(version int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if version <= s.expectedVersion {
		return
	}
	s.expectedVersion = version
	if version > s.appliedVersion {
		if manager := s.Manager(); manager != nil {
			manager.Suspend()
		}
	}
}

func (s *RawdataControl) apply(ctx context.Context, cfg rawdataStoredConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	manager := s.Manager()
	if manager == nil || cfg.Version < s.appliedVersion || cfg.Version < s.expectedVersion {
		return
	}
	runtime, err := rawdata.NormalizeConfig(cfg.runtime())
	if err != nil {
		manager.Suspend()
		return
	}
	if s.disabled {
		runtime.Enabled, runtime.PauseUpload, runtime.Destination = false, true, ""
	}
	// An unchanged revision only refreshes the local policy's lease.
	if cfg.Version == s.appliedVersion {
		manager.Configure(runtime)
		return
	}
	var next RawdataObjectStore
	if runtime.Destination != "" {
		s3Cfg := cfg.S3
		s3Cfg.UploadConcurrency = cfg.UploadConcurrency
		next, err = s.openStore(ctx, s3Cfg, cfg.SecretCiphertext)
		if err != nil {
			// Retried at the next reload; nothing is captured meanwhile.
			manager.Suspend()
			return
		}
	}
	if s.store != nil {
		s.store.Close()
	}
	s.store, s.destination, s.s3 = next, runtime.Destination, cfg.S3
	s.s3Caps, s.s3CapsVersion, s.s3CanWrite = RawdataS3Capabilities{}, 0, cfg.Enabled
	s.appliedVersion = cfg.Version
	manager.Configure(runtime)
}

func (s *RawdataControl) reload(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cfg, err := loadRawdataConfig(ctx, s.db)
	if err != nil {
		// The active policy's lease expires if the database remains unavailable.
		return
	}
	if cfg.needsMigration() {
		if err := s.migrateUserScope(ctx); err != nil {
			slog.Warn("rawdata user scope migration failed; retrying at the next reload", "error", err)
		} else if cfg, err = loadRawdataConfig(ctx, s.db); err != nil {
			return
		}
	}
	s.apply(ctx, cfg)
}

func (s *RawdataControl) watch(ctx context.Context) {
	var updates <-chan int64
	if s.notifications != nil {
		updates = s.notifications.Subscribe(ctx)
	}
	ticker := time.NewTicker(rawdataReloadInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reload(ctx)
		case version, ok := <-updates:
			if !ok {
				updates = nil
				continue
			}
			s.observeVersion(version)
			s.reload(ctx)
		}
	}
}

func (s *RawdataControl) upload(ctx context.Context, destination, filename, filePath, checksum string) error {
	s.mu.RLock()
	store := s.store
	matches := destination != "" && destination == s.destination && s.appliedVersion >= s.expectedVersion
	s.mu.RUnlock()
	if !matches || store == nil {
		return errors.New("destination_unavailable")
	}
	return store.Upload(ctx, filename, filePath, checksum)
}
