package rawdata

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultLocalQuotaGiB = 20
	MaxLocalQuotaGiB     = (legacyBatchBytes * maxSpoolFiles) >> 30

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
	LocalQuotaGiB  int
	Destination    string
	PauseUpload    bool
	StaleAfter     time.Duration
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
	if cfg.LocalQuotaGiB == 0 {
		cfg.LocalQuotaGiB = DefaultLocalQuotaGiB
	}
	if cfg.LocalQuotaGiB < 1 || cfg.LocalQuotaGiB > MaxLocalQuotaGiB {
		return Config{}, fmt.Errorf("rawdata local quota must be between 1 and %d GiB", MaxLocalQuotaGiB)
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
