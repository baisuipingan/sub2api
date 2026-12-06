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
	"github.com/redis/go-redis/v9"
)

const (
	rawdataSettingKey           = "gateway_rawdata_v1"
	rawdataReloadKey            = "sub2api:gateway_rawdata:config"
	rawdataConfigLock     int64 = 0x5241574441544131
	rawdataReloadInterval       = 5 * time.Second
	rawdataStaleAfter           = 15 * time.Second
)

var (
	errRawdataUnavailable = infraerrors.ServiceUnavailable("RAWDATA_UNAVAILABLE", "Rawdata 配置暂不可用")
	errRawdataConflict    = infraerrors.Conflict("RAWDATA_CONFIG_CONFLICT", "Rawdata 配置已经更新，请重新加载")
	errRawdataS3Invalid   = infraerrors.BadRequest("RAWDATA_S3_INVALID", "S3 配置无效，请检查目标及凭据")
	errRawdataS3Test      = infraerrors.BadRequest("RAWDATA_S3_TEST_FAILED", "S3 测试失败，请检查网络和目标前缀的写入权限")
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
	RetentionHours int             `json:"retention_hours"`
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
	RetentionHours       int              `json:"retention_hours"`
	PauseUpload          bool             `json:"pause_upload"`
	StorageMode          string           `json:"storage_mode"`
	S3                   *RawdataS3Config `json:"s3"`
	ClearSecretAccessKey bool             `json:"clear_secret_access_key"`
}

type RawdataTestS3Request struct {
	ExpectedVersion int64           `json:"expected_version"`
	S3              RawdataS3Config `json:"s3"`
}

type RawdataStatus struct {
	Node          string        `json:"node"`
	Ready         bool          `json:"ready"`
	ActiveVersion int64         `json:"active_version"`
	Stats         rawdata.Stats `json:"stats"`
}

type RawdataObjectStore interface {
	Upload(context.Context, string, string, string) error
	Test(context.Context) error
	Close()
}

type RawdataStoreFactory func(context.Context, RawdataS3Config) (RawdataObjectStore, error)

type rawdataStoredConfig struct {
	RawdataConfigView
	SecretCiphertext string `json:"secret_ciphertext,omitempty"`
}

type RawdataControl struct {
	db               *sql.DB
	redis            *redis.Client
	encryptor        SecretEncryptor
	durableSecretKey bool
	factory          RawdataStoreFactory
	manager          atomic.Pointer[rawdata.Manager]
	dir              func() string
	node             string
	disabled         bool

	mu              sync.RWMutex
	expectedVersion int64
	appliedVersion  int64
	destination     string
	store           RawdataObjectStore
	cancel          context.CancelFunc
	done            chan struct{}
}

func NewRawdataControl(db *sql.DB, redisClient *redis.Client, encryptor SecretEncryptor, durableSecretKey bool, dir func() string, node string, factory RawdataStoreFactory) *RawdataControl {
	disabled, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("GATEWAY_RAWDATA_DISABLED")))
	return &RawdataControl{
		db: db, redis: redisClient, encryptor: encryptor, durableSecretKey: durableSecretKey,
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
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
	}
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

func (s *RawdataControl) Status() RawdataStatus {
	s.mu.RLock()
	version := s.appliedVersion
	s.mu.RUnlock()
	status := RawdataStatus{Node: s.node, ActiveVersion: version}
	if manager := s.Manager(); manager != nil {
		status.Stats = manager.Stats()
		status.Ready = status.Stats.Ready && !s.disabled
	}
	return status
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
	next.GroupIDs, next.UserScope, next.UserIDs = req.GroupIDs, req.UserScope, req.UserIDs
	next.ModelAllowlist = req.ModelAllowlist
	next.RecordsPerFile, next.RetentionHours = req.RecordsPerFile, req.RetentionHours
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
	next.RecordsPerFile, next.RetentionHours = runtime.RecordsPerFile, runtime.RetentionHours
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
	if s.redis != nil {
		_ = s.redis.Publish(reloadCtx, rawdataReloadKey, strconv.FormatInt(next.Version, 10)).Err()
	}
	return next.public(), nil
}

func (s *RawdataControl) TestS3(ctx context.Context, req RawdataTestS3Request) error {
	stored, err := loadRawdataConfig(ctx, s.db)
	if err != nil {
		return errRawdataUnavailable
	}
	if stored.Version != req.ExpectedVersion {
		return errRawdataConflict
	}
	cfg, ciphertext, err := s.prepareS3(stored, req.S3)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	store, err := s.openStore(ctx, cfg, ciphertext)
	if err != nil {
		return errRawdataS3Test
	}
	defer store.Close()
	if err := store.Test(ctx); err != nil {
		return errRawdataS3Test
	}
	return nil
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
		Version: 1, UserScope: "all", RecordsPerFile: 1, RetentionHours: 24, StorageMode: "local",
	}}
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
	cfg.S3.SecretAccessKey = ""
	cfg.S3.SecretAccessKeyConfigured = false
	return cfg, nil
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
	if cfg.UserScope == "selected" {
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
		RetentionHours: cfg.RetentionHours, PauseUpload: cfg.PauseUpload, StaleAfter: rawdataStaleAfter,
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
	if cfg.SecretCiphertext != "" && !s.disabled {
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
	var updates <-chan *redis.Message
	if s.redis != nil {
		subscription := s.redis.Subscribe(ctx, rawdataReloadKey)
		defer func() { _ = subscription.Close() }()
		updates = subscription.Channel()
	}
	ticker := time.NewTicker(rawdataReloadInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reload(ctx)
		case message, ok := <-updates:
			if !ok {
				updates = nil
				continue
			}
			if version, err := strconv.ParseInt(message.Payload, 10, 64); err == nil {
				s.observeVersion(version)
				s.reload(ctx)
			}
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
