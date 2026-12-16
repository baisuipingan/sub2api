package rawdata

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Capture limits and the JSONL upload threshold use decimal gigabytes.
const BytesPerGB int64 = 1_000_000_000

const (
	DefaultMemoryLimitGB     = 5
	DefaultDiskLimitGB       = 30
	DefaultSealSizeGB        = 10
	DefaultUploadConcurrency = 2
	MaxMemoryLimitGB         = 1024
	MaxDiskLimitGB           = 100_000
	MaxSealSizeGB            = 10
	MaxUploadConcurrency     = 8

	MaxGroups        = 1000
	MaxExcludedUsers = 100_000
	MaxModels        = 500
)

type Config struct {
	Version  int64
	Enabled  bool
	GroupIDs []int64
	// ExcludedUserIDs are never captured; every other user of GroupIDs is.
	ExcludedUserIDs []int64
	ModelAllowlist  []string
	// Destination identifies the current object store target, "" when there is
	// none. Every sealed file uploads to it.
	Destination string
	// PauseUpload stops all uploads, manual ones included. Writing continues.
	PauseUpload bool
	StaleAfter  time.Duration
	// MemoryLimitBytes caps payload bytes held by captures and the write queue.
	// DiskLimitBytes caps sealed and open spool files. A record that would cross
	// either limit is dropped; the gateway request is unaffected.
	MemoryLimitBytes int64
	DiskLimitBytes   int64
	// SealBytes triggers sealing after the full JSONL line that reaches it.
	SealBytes int64
}

var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,191}$`)

func NormalizeConfig(cfg Config) (Config, error) {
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
	if len(cfg.GroupIDs) > MaxGroups || len(cfg.ExcludedUserIDs) > MaxExcludedUsers || len(cfg.ModelAllowlist) > MaxModels {
		return Config{}, errors.New("rawdata capture scope exceeds the limit")
	}
	for _, set := range [][]int64{cfg.GroupIDs, cfg.ExcludedUserIDs} {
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
	if cfg.Enabled && (len(cfg.GroupIDs) == 0 || len(models) == 0) {
		return Config{}, errors.New("enabled Rawdata requires groups and models")
	}
	return cfg, nil
}

type snapshot struct {
	Config
	groups   map[int64]struct{}
	excluded map[int64]struct{}
	models   map[string]struct{}
	until    time.Time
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
