package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	rawdataReloadInterval       = 5 * time.Second
	rawdataStaleAfter           = 15 * time.Second
)

var (
	errRawdataUnavailable      = infraerrors.ServiceUnavailable("RAWDATA_UNAVAILABLE", "Rawdata 配置暂不可用")
	errRawdataConflict         = infraerrors.Conflict("RAWDATA_CONFIG_CONFLICT", "Rawdata 配置已经更新，请重新加载")
	errRawdataS3Invalid        = infraerrors.BadRequest("RAWDATA_S3_INVALID", "S3 配置无效，请检查目标及凭据")
	errRawdataS3Test           = infraerrors.BadRequest("RAWDATA_S3_TEST_FAILED", "S3 测试失败，请检查网络和目标前缀的写入权限")
	ErrRawdataS3Forbidden      = errors.New("rawdata s3 permission denied")
	ErrRawdataS3ObjectNotFound = errors.New("rawdata s3 object not found")
	errRawdataS3NotEnabled     = infraerrors.BadRequest("RAWDATA_S3_NOT_ENABLED", "当前未启用 S3 存储模式")
	errRawdataS3DeleteDenied   = infraerrors.Forbidden("RAWDATA_S3_DELETE_FORBIDDEN", "当前 S3 凭据缺少删除权限")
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
}

type RawdataConfigView struct {
	Version        int64           `json:"version"`
	Enabled        bool            `json:"enabled"`
	GroupIDs       []int64         `json:"group_ids"`
	UserScope      string          `json:"user_scope"`
	UserIDs        []int64         `json:"user_ids"`
	ModelAllowlist []string        `json:"model_allowlist"`
	RecordsPerFile int             `json:"records_per_file"`
	ArchiveFormat  string          `json:"archive_format"`
	RetentionHours int             `json:"retention_hours"`
	LocalQuotaGiB  int             `json:"local_quota_gib"`
	MemoryLimitGB  int             `json:"memory_limit_gb"`
	DiskLimitGB    int             `json:"disk_limit_gb"`
	SealSizeGB     int             `json:"seal_size_gb"`
	PauseUpload    bool            `json:"pause_upload"`
	StorageMode    string          `json:"storage_mode"`
	S3             RawdataS3Config `json:"s3"`
}

type RawdataUpdateRequest struct {
	ExpectedVersion      int64            `json:"expected_version"`
	Enabled              bool             `json:"enabled"`
	GroupIDs             []int64          `json:"group_ids"`
	UserScope            string           `json:"user_scope"`
	UserIDs              []int64          `json:"user_ids"`
	ModelAllowlist       []string         `json:"model_allowlist"`
	RecordsPerFile       int              `json:"records_per_file"`
	ArchiveFormat        string           `json:"archive_format"`
	RetentionHours       int              `json:"retention_hours"`
	LocalQuotaGiB        *int             `json:"local_quota_gib"`
	MemoryLimitGB        *int             `json:"memory_limit_gb"`
	DiskLimitGB          *int             `json:"disk_limit_gb"`
	SealSizeGB           *int             `json:"seal_size_gb"`
	PauseUpload          bool             `json:"pause_upload"`
	StorageMode          string           `json:"storage_mode"`
	S3                   *RawdataS3Config `json:"s3"`
	ClearSecretAccessKey bool             `json:"clear_secret_access_key"`
}

type RawdataTestS3Request struct {
	ExpectedVersion int64           `json:"expected_version"`
	S3              RawdataS3Config `json:"s3"`
}

// RawdataS3Capabilities 描述当前 S3 凭据探测到的列举与删除能力，用于控制前端远端列表与删除按钮可用态。
type RawdataS3Capabilities struct {
	Checked   bool `json:"checked"`
	CanList   bool `json:"can_list"`
	CanDelete bool `json:"can_delete"`
}

// RawdataS3Object 描述当前 S3 前缀下可管理的一个 Rawdata 批次对象。
type RawdataS3Object struct {
	Key          string    `json:"key"`
	Filename     string    `json:"filename"`
	Bytes        int64     `json:"bytes"`
	LastModified time.Time `json:"last_modified"`
}

// RawdataBatchDeleteResult 汇总本地及可选 S3 联动批量删除结果。
type RawdataBatchDeleteResult struct {
	DeletedIDs     []string               `json:"deleted_ids"`
	S3Deleted      []string               `json:"s3_deleted"`
	Failed         map[string]string      `json:"failed,omitempty"`
	S3Failed       map[string]string      `json:"s3_failed,omitempty"`
	S3Capabilities *RawdataS3Capabilities `json:"s3_capabilities,omitempty"`
}

// RawdataS3DeleteResult 汇总 S3 远端批量删除结果。
type RawdataS3DeleteResult struct {
	Deleted        []string              `json:"deleted"`
	Failed         map[string]string     `json:"failed,omitempty"`
	S3Capabilities RawdataS3Capabilities `json:"s3_capabilities"`
}

type RawdataStatus struct {
	Node           string                 `json:"node"`
	Ready          bool                   `json:"ready"`
	ActiveVersion  int64                  `json:"active_version"`
	Stats          rawdata.Stats          `json:"stats"`
	S3Capabilities *RawdataS3Capabilities `json:"s3_capabilities,omitempty"`
}

type RawdataObjectStore interface {
	Upload(context.Context, string, string, string) error
	Test(context.Context) (RawdataS3Capabilities, error)
	ProbeCapabilities(context.Context) RawdataS3Capabilities
	List(context.Context, int) ([]RawdataS3Object, error)
	DownloadURL(context.Context, string) (string, error)
	Delete(context.Context, string) error
	Close()
}

type RawdataStoreFactory func(context.Context, RawdataS3Config) (RawdataObjectStore, error)

type RawdataConfigNotifications interface {
	Publish(context.Context, int64) error
	Subscribe(context.Context) <-chan int64
}

type rawdataStoredConfig struct {
	RawdataConfigView
	SecretCiphertext string `json:"secret_ciphertext,omitempty"`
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
	store           RawdataObjectStore
	s3Caps          RawdataS3Capabilities
	s3CapsVersion   int64
	cancel          context.CancelFunc
	done            chan struct{}
}

func NewRawdataControl(db *sql.DB, notifications RawdataConfigNotifications, encryptor SecretEncryptor, durableSecretKey bool, dir func() string, node string, factory RawdataStoreFactory) *RawdataControl {
	disabled, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("GATEWAY_RAWDATA_DISABLED")))
	return &RawdataControl{
		db: db, notifications: notifications, encryptor: encryptor, durableSecretKey: durableSecretKey,
		factory: factory, dir: dir, node: node, disabled: disabled, done: make(chan struct{}),
	}
}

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

func (s *RawdataControl) Status(ctx context.Context) RawdataStatus {
	s.mu.RLock()
	version := s.appliedVersion
	s.mu.RUnlock()
	status := RawdataStatus{Node: s.node, ActiveVersion: version}
	if manager := s.Manager(); manager != nil {
		status.Stats = manager.Stats()
		status.Ready = status.Stats.Ready && !s.disabled
	}
	status.S3Capabilities = s.ensureS3Capabilities(ctx)
	return status
}

// ensureS3Capabilities 按当前生效配置版本缓存探测 S3 的列举与删除权限（不写入任何对象）。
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
		cp := caps
		return &cp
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
		cp := caps
		return &cp
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	probed := store.ProbeCapabilities(probeCtx)
	s.mu.Lock()
	if s.appliedVersion == version && s.store == store {
		s.s3Caps = probed
		s.s3CapsVersion = version
	}
	s.mu.Unlock()
	cp := probed
	return &cp
}

// BatchDeleteLocal 批量删除本机已封存批次；当 deleteS3 为 true 且已上传至当前 S3 目标时联动删除远端对象。
func (s *RawdataControl) BatchDeleteLocal(ctx context.Context, ids []string, deleteS3 bool) RawdataBatchDeleteResult {
	res := RawdataBatchDeleteResult{
		DeletedIDs: make([]string, 0, len(ids)),
		S3Deleted:  make([]string, 0),
	}
	manager := s.Manager()
	if manager == nil {
		res.Failed = map[string]string{"*": "本地采集存储暂不可用"}
		return res
	}
	s.mu.RLock()
	store := s.store
	destination := s.destination
	version := s.appliedVersion
	s.mu.RUnlock()

	var caps *RawdataS3Capabilities
	if deleteS3 && store != nil {
		caps = s.ensureS3Capabilities(ctx)
	}

	seen := make(map[string]struct{}, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		batch, exists := manager.Batch(id)
		if err := manager.DeleteBatch(id); err != nil {
			if res.Failed == nil {
				res.Failed = make(map[string]string)
			}
			if errors.Is(err, rawdata.ErrBatchInUse) {
				res.Failed[id] = "批次正在下载或上传中，请稍后重试"
			} else {
				res.Failed[id] = "批次不存在或删除失败"
			}
			continue
		}
		res.DeletedIDs = append(res.DeletedIDs, id)

		// 若勾选同时删除 S3 且该批次已上传至当前 S3 目标，联动清理远端对象
		if deleteS3 && exists && store != nil && batch.Status == "uploaded" && batch.Destination == destination && batch.Filename != "" {
			if caps != nil && !caps.CanDelete {
				if res.S3Failed == nil {
					res.S3Failed = make(map[string]string)
				}
				res.S3Failed[batch.Filename] = "当前 S3 凭据缺少删除权限"
				continue
			}
			delCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			err := store.Delete(delCtx, batch.RemoteName())
			cancel()
			if err != nil {
				if res.S3Failed == nil {
					res.S3Failed = make(map[string]string)
				}
				if errors.Is(err, ErrRawdataS3Forbidden) {
					s.markS3DeleteForbidden(version, store)
					if caps != nil {
						caps.CanDelete = false
					}
					res.S3Failed[batch.Filename] = "当前 S3 凭据缺少删除权限"
				} else {
					res.S3Failed[batch.Filename] = "S3 删除失败"
				}
				continue
			}
			res.S3Deleted = append(res.S3Deleted, batch.Filename)
		}
	}
	if store != nil {
		res.S3Capabilities = s.ensureS3Capabilities(ctx)
	}
	return res
}

// ListS3Objects 列举当前 S3 前缀下的 Rawdata 文件，并同步返回探测权限。
func (s *RawdataControl) ListS3Objects(ctx context.Context, limit int) ([]RawdataS3Object, RawdataS3Capabilities, error) {
	s.mu.RLock()
	store := s.store
	version := s.appliedVersion
	s.mu.RUnlock()
	if store == nil {
		return nil, RawdataS3Capabilities{}, errRawdataS3NotEnabled
	}
	caps := s.ensureS3Capabilities(ctx)
	if caps == nil {
		return nil, RawdataS3Capabilities{}, errRawdataS3NotEnabled
	}
	if !caps.CanList {
		return []RawdataS3Object{}, *caps, nil
	}
	listCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	items, err := store.List(listCtx, limit)
	if err != nil {
		if errors.Is(err, ErrRawdataS3Forbidden) {
			s.markS3ListForbidden(version, store)
			caps.CanList = false
			return []RawdataS3Object{}, *caps, nil
		}
		return nil, *caps, errRawdataUnavailable
	}
	return items, *caps, nil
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
		s.s3Caps.Checked = true
		s.s3Caps.CanDelete = false
		s.s3CapsVersion = version
	}
	s.mu.Unlock()
}

func (s *RawdataControl) markS3ListForbidden(version int64, store RawdataObjectStore) {
	s.mu.Lock()
	if s.appliedVersion == version && s.store == store {
		s.s3Caps.Checked = true
		s.s3Caps.CanList = false
		s.s3CapsVersion = version
	}
	s.mu.Unlock()
}

func (s *RawdataControl) Manager() *rawdata.Manager {
	return s.manager.Load()
}

func (s *RawdataControl) Node() string {
	return s.node
}

func (s *RawdataControl) Config(ctx context.Context) (RawdataConfigView, error) {
	stored, err := loadRawdataConfig(ctx, s.db)
	if err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	return stored.public(), nil
}

func (s *RawdataControl) Save(ctx context.Context, req RawdataUpdateRequest) (RawdataConfigView, error) {
	if req.ExpectedVersion < 1 {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_VERSION_REQUIRED", "请提供配置版本")
	}
	if req.StorageMode != "local" && req.StorageMode != "s3" {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", "请选择本地存储或 S3")
	}
	if req.LocalQuotaGiB != nil && (*req.LocalQuotaGiB < 1 || *req.LocalQuotaGiB > rawdata.MaxLocalQuotaGiB) {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", "本地暂存配额须为 1 至 "+strconv.Itoa(rawdata.MaxLocalQuotaGiB)+" GiB")
	}
	for _, limit := range []struct {
		value *int
		max   int
		name  string
	}{
		{req.MemoryLimitGB, rawdata.MaxMemoryLimitGB, "采集内存上限"},
		{req.DiskLimitGB, rawdata.MaxDiskLimitGB, "采集磁盘上限"},
		{req.SealSizeGB, rawdata.MaxSealSizeGB, "自动封存大小"},
	} {
		if limit.value != nil && (*limit.value < 1 || *limit.value > limit.max) {
			return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", limit.name+"须为 1 至 "+strconv.Itoa(limit.max)+" GB")
		}
	}
	if req.ClearSecretAccessKey && (req.StorageMode != "local" || (req.S3 != nil && req.S3.SecretAccessKey != "")) {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_S3_CLEAR_REQUIRES_LOCAL", "切换到本地存储后才能清除 S3 密钥")
	}
	if req.Enabled {
		if s.disabled {
			return RawdataConfigView{}, infraerrors.ServiceUnavailable("RAWDATA_DISABLED_BY_OPERATOR", "此节点已由部署配置停用采集")
		}
		if manager := s.Manager(); manager == nil || !manager.Ready() {
			return RawdataConfigView{}, infraerrors.ServiceUnavailable("RAWDATA_CAPTURE_NOT_READY", "本地采集存储暂不可用")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", rawdataConfigLock); err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	current, err := loadRawdataConfig(ctx, tx)
	if err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	if current.Version != req.ExpectedVersion {
		return RawdataConfigView{}, errRawdataConflict
	}
	next := current
	next.Version++
	next.Enabled = req.Enabled
	next.GroupIDs = req.GroupIDs
	if req.UserScope != "" && req.UserScope != current.UserScope {
		next.UserScope = req.UserScope
		next.UserIDs = nil
	}
	if req.UserIDs != nil {
		next.UserIDs = req.UserIDs
	}
	next.ModelAllowlist = req.ModelAllowlist
	next.RecordsPerFile, next.ArchiveFormat, next.RetentionHours = req.RecordsPerFile, "jsonl", req.RetentionHours
	if req.LocalQuotaGiB != nil {
		next.LocalQuotaGiB = *req.LocalQuotaGiB
	}
	if req.MemoryLimitGB != nil {
		next.MemoryLimitGB = *req.MemoryLimitGB
	}
	if req.DiskLimitGB != nil {
		next.DiskLimitGB = *req.DiskLimitGB
	}
	if req.SealSizeGB != nil {
		next.SealSizeGB = *req.SealSizeGB
	}
	if next.DiskLimitGB < next.SealSizeGB {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", "采集磁盘上限不能小于自动封存大小")
	}
	next.PauseUpload, next.StorageMode = req.PauseUpload, req.StorageMode
	if req.ClearSecretAccessKey {
		next.SecretCiphertext = ""
	} else if req.S3 != nil && (req.StorageMode == "s3" || req.S3.SecretAccessKey != "") {
		next.S3, next.SecretCiphertext, err = s.prepareS3(current, *req.S3)
		if err != nil {
			return RawdataConfigView{}, err
		}
	}
	if next.StorageMode == "s3" && next.SecretCiphertext == "" {
		return RawdataConfigView{}, errRawdataS3Invalid
	}
	runtime, err := rawdata.NormalizeConfig(next.runtime())
	if err != nil {
		return RawdataConfigView{}, infraerrors.BadRequest("RAWDATA_CONFIG_INVALID", err.Error())
	}
	runtime.GroupIDs, runtime.UserIDs = uniqueRawdataIDs(runtime.GroupIDs), uniqueRawdataIDs(runtime.UserIDs)
	if runtime.Enabled {
		if err := validateRawdataScope(ctx, tx, runtime); err != nil {
			return RawdataConfigView{}, err
		}
	}
	next.GroupIDs, next.UserIDs, next.UserScope = runtime.GroupIDs, runtime.UserIDs, runtime.UserScope
	next.ModelAllowlist = runtime.ModelAllowlist
	next.RecordsPerFile, next.ArchiveFormat, next.RetentionHours = runtime.RecordsPerFile, runtime.ArchiveFormat, runtime.RetentionHours
	body, err := json.Marshal(next)
	if err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at
	`, rawdataSettingKey, string(body)); err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	if err := tx.Commit(); err != nil {
		return RawdataConfigView{}, errRawdataUnavailable
	}
	s.observeVersion(next.Version)
	reloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	s.apply(reloadCtx, next)
	if s.notifications != nil {
		_ = s.notifications.Publish(reloadCtx, next.Version)
	}
	return next.public(), nil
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
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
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

func loadRawdataConfig(ctx context.Context, db rawdataConfigQuerier) (rawdataStoredConfig, error) {
	cfg := rawdataStoredConfig{RawdataConfigView: RawdataConfigView{
		Version: 1, UserScope: rawdata.UserScopeAll, RecordsPerFile: 100, ArchiveFormat: "jsonl", RetentionHours: 24, StorageMode: "local",
		LocalQuotaGiB: rawdata.DefaultLocalQuotaGiB,
	}}
	cfg.applyLimitDefaults()
	var body string
	err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = $1", rawdataSettingKey).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(body), &cfg); err != nil {
		return cfg, err
	}
	cfg.ArchiveFormat = "jsonl"
	if cfg.LocalQuotaGiB == 0 {
		cfg.LocalQuotaGiB = rawdata.DefaultLocalQuotaGiB
	}
	cfg.applyLimitDefaults()
	cfg.S3.SecretAccessKey = ""
	cfg.S3.SecretAccessKeyConfigured = false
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

func validateRawdataScope(ctx context.Context, tx *sql.Tx, cfg rawdata.Config) error {
	userIDs := []int64{}
	if cfg.UserScope == rawdata.UserScopeSelected || cfg.UserScope == rawdata.UserScopeExcluded {
		userIDs = cfg.UserIDs
	}
	var groupCount, userCount int
	err := tx.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM groups WHERE id = ANY($1) AND deleted_at IS NULL),
			(SELECT COUNT(*) FROM users WHERE id = ANY($2) AND deleted_at IS NULL)
	`, pq.Array(cfg.GroupIDs), pq.Array(userIDs)).Scan(&groupCount, &userCount)
	if err != nil {
		return errRawdataUnavailable
	}
	if groupCount != len(cfg.GroupIDs) || userCount != len(userIDs) {
		return infraerrors.BadRequest("RAWDATA_SCOPE_NOT_FOUND", "部分分组或用户已不存在，请重新选择")
	}
	return nil
}

func (cfg rawdataStoredConfig) public() RawdataConfigView {
	view := cfg.RawdataConfigView
	view.ArchiveFormat = "jsonl"
	view.GroupIDs = append([]int64{}, view.GroupIDs...)
	view.UserIDs = append([]int64{}, view.UserIDs...)
	view.ModelAllowlist = append([]string{}, view.ModelAllowlist...)
	view.S3.SecretAccessKey = ""
	view.S3.SecretAccessKeyConfigured = cfg.SecretCiphertext != ""
	return view
}

func (cfg rawdataStoredConfig) runtime() rawdata.Config {
	runtime := rawdata.Config{
		Version: cfg.Version, Enabled: cfg.Enabled, GroupIDs: cfg.GroupIDs, UserScope: cfg.UserScope,
		UserIDs: cfg.UserIDs, ModelAllowlist: cfg.ModelAllowlist, RecordsPerFile: cfg.RecordsPerFile,
		ArchiveFormat: "jsonl", RetentionHours: cfg.RetentionHours,
		PauseUpload: cfg.PauseUpload, StaleAfter: rawdataStaleAfter,
		MemoryLimitBytes: int64(cfg.MemoryLimitGB) * rawdata.BytesPerGB,
		DiskLimitBytes:   int64(cfg.DiskLimitGB) * rawdata.BytesPerGB,
		SealBytes:        int64(cfg.SealSizeGB) * rawdata.BytesPerGB,
	}
	if cfg.StorageMode == "s3" {
		runtime.Destination = cfg.S3.destination()
	}
	return runtime
}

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
		runtime.Enabled = false
		runtime.PauseUpload = true
	}
	// An unchanged revision only refreshes the local policy's lease.
	if cfg.Version == s.appliedVersion {
		manager.Configure(runtime)
		return
	}
	var next RawdataObjectStore
	destination := ""
	if cfg.StorageMode == "s3" && cfg.SecretCiphertext != "" && !s.disabled {
		next, err = s.openStore(ctx, cfg.S3, cfg.SecretCiphertext)
		if err != nil && runtime.Destination != "" {
			manager.Suspend()
			return
		}
		if next != nil {
			destination = cfg.S3.destination()
		}
	}
	if s.store != nil {
		s.store.Close()
	}
	s.store, s.destination = next, destination
	s.s3Caps = RawdataS3Capabilities{}
	s.s3CapsVersion = 0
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
