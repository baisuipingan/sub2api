package rawdata

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

const (
	// These values are retained for the legacy settings API and rollback.
	DefaultLocalQuotaGiB = 20
	MaxLocalQuotaGiB     = 1024

	// Capture limits use decimal gigabytes, the same unit as the JSONL file cap.
	BytesPerGB           int64 = 1_000_000_000
	DefaultMemoryLimitGB       = 5
	DefaultDiskLimitGB         = 30
	DefaultSealSizeGB          = 10
	MaxMemoryLimitGB           = 1024
	MaxDiskLimitGB             = 100_000
	MaxSealSizeGB              = 10

	UserScopeAll      = "all"
	UserScopeSelected = "selected" // Existing include-only configurations.
	UserScopeExcluded = "excluded"
)

type Config struct {
	Version        int64
	Enabled        bool
	GroupIDs       []int64
	UserIDs        []int64
	UserScope      string
	ModelAllowlist []string
	RecordsPerFile int
	ArchiveFormat  string
	RetentionHours int
	Destination    string
	PauseUpload    bool
	StaleAfter     time.Duration
	// MemoryLimitBytes caps payload bytes held by captures and the write queue.
	// DiskLimitBytes caps sealed, pending and open spool files. A record that
	// would cross either limit is dropped; the gateway request is unaffected.
	MemoryLimitBytes int64
	DiskLimitBytes   int64
	// SealBytes is the JSONL size at which an open file is sealed.
	SealBytes int64
}

var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,191}$`)

func NormalizeConfig(cfg Config) (Config, error) {
	if cfg.RecordsPerFile == 0 {
		cfg.RecordsPerFile = 100
	}
	if cfg.RetentionHours == 0 {
		cfg.RetentionHours = 24
	}
	if cfg.RecordsPerFile < 1 || cfg.RecordsPerFile > 1000 || cfg.RetentionHours < 1 || cfg.RetentionHours > 720 {
		return Config{}, errors.New("invalid Rawdata batch size or retention")
	}
	if cfg.MemoryLimitBytes == 0 {
		cfg.MemoryLimitBytes = DefaultMemoryLimitGB * BytesPerGB
	}
	if cfg.DiskLimitBytes == 0 {
		cfg.DiskLimitBytes = DefaultDiskLimitGB * BytesPerGB
	}
	if cfg.SealBytes == 0 {
		cfg.SealBytes = DefaultSealSizeGB * BytesPerGB
	}
	// The settings API enforces whole-GB ranges; tests may use smaller byte values.
	if cfg.MemoryLimitBytes < 0 || cfg.DiskLimitBytes < 0 || cfg.SealBytes < 0 ||
		cfg.SealBytes > maxJSONLBytes || cfg.DiskLimitBytes < cfg.SealBytes {
		return Config{}, errors.New("invalid Rawdata memory, disk or seal size limit")
	}
	if cfg.ArchiveFormat == "" {
		cfg.ArchiveFormat = "jsonl"
	}
	if cfg.ArchiveFormat != "json" && cfg.ArchiveFormat != "zip" && cfg.ArchiveFormat != "jsonl" {
		return Config{}, errors.New("invalid Rawdata archive format")
	}
	if cfg.UserScope == "" {
		cfg.UserScope = UserScopeAll
	}
	if cfg.UserScope != UserScopeAll && cfg.UserScope != UserScopeSelected && cfg.UserScope != UserScopeExcluded {
		return Config{}, errors.New("invalid Rawdata user scope")
	}
	if len(cfg.GroupIDs) > 1000 || len(cfg.UserIDs) > 5000 || len(cfg.ModelAllowlist) > 500 {
		return Config{}, errors.New("rawdata capture scope exceeds the limit")
	}
	for _, set := range [][]int64{cfg.GroupIDs, cfg.UserIDs} {
		for _, id := range set {
			if id < 1 {
				return Config{}, errors.New("invalid Rawdata group or user ID")
			}
		}
	}
	models := make([]string, 0, len(cfg.ModelAllowlist))
	seen := make(map[string]struct{}, len(cfg.ModelAllowlist))
	for _, value := range cfg.ModelAllowlist {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !modelID.MatchString(value) {
			return Config{}, errors.New("invalid Rawdata model allowlist entry")
		}
		if _, exists := seen[value]; !exists {
			models = append(models, value)
			seen[value] = struct{}{}
		}
	}
	cfg.ModelAllowlist = models
	if cfg.Enabled && (len(cfg.GroupIDs) == 0 || len(models) == 0 || cfg.UserScope == UserScopeSelected && len(cfg.UserIDs) == 0) {
		return Config{}, errors.New("enabled Rawdata requires groups, models and users when restricted")
	}
	return cfg, nil
}

type snapshot struct {
	Config
	groups map[int64]struct{}
	users  map[int64]struct{}
	models map[string]struct{}
	until  time.Time
}

func (s *snapshot) valid() bool {
	return s != nil && s.Enabled && (s.until.IsZero() || time.Now().Before(s.until))
}

func (s *snapshot) matchModel(provider, model string) string {
	qualified := provider + ":" + model
	if _, ok := s.models[qualified]; ok {
		return qualified
	}
	if _, ok := s.models[model]; ok {
		return model
	}
	return ""
}
