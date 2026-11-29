package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/google/uuid"
)

const (
	haHaSearchSettingKey    = "hahacode_workbench_search"
	haHaSearchTimeout       = 18 * time.Second
	haHaSearchExpiry        = 60 * time.Second
	haHaSearchRetention     = 30 * 24 * time.Hour
	haHaSearchMaxQueryBytes = 2000
	HaHaSearchRunning       = "running"
	HaHaSearchSucceeded     = "succeeded"
	HaHaSearchFailed        = "failed"
	HaHaSearchExpired       = "expired"
)

var (
	ErrHaHaSearchInvalid         = infraerrors.BadRequest("SEARCH_INVALID", "Invalid search request")
	ErrHaHaSearchNotFound        = infraerrors.NotFound("SEARCH_NOT_FOUND", "Search operation not found")
	ErrHaHaSearchPayloadExpired  = infraerrors.New(http.StatusGone, "SEARCH_PAYLOAD_EXPIRED", "Search results are no longer retained. This operation will not be charged again")
	ErrHaHaSearchConflict        = infraerrors.Conflict("SEARCH_OPERATION_CONFLICT", "This operation ID already belongs to another search request")
	ErrHaHaSearchUnavailable     = infraerrors.ServiceUnavailable("SEARCH_UNAVAILABLE", "Web search is not configured or is disabled")
	ErrHaHaSearchProviderChanged = infraerrors.Conflict("SEARCH_PROVIDER_CHANGED", "The configured search provider changed")
	ErrHaHaSearchPriceChanged    = infraerrors.Conflict("SEARCH_PRICE_CHANGED", "The configured search price changed")
	ErrHaHaSearchInsufficient    = infraerrors.Forbidden("SEARCH_INSUFFICIENT_BALANCE", "Insufficient available balance for web search")
	ErrHaHaSearchKey             = infraerrors.Forbidden("SEARCH_INVALID_API_KEY", "An active API key owned by this user is required")
	ErrHaHaSearchKeyLimit        = infraerrors.TooManyRequests("SEARCH_API_KEY_LIMIT", "The search price would exceed this API key's usage limit")
	ErrHaHaSearchUpstream        = infraerrors.ServiceUnavailable("SEARCH_UPSTREAM_ERROR", "The web search provider could not complete the request")
	ErrHaHaSearchEncryption      = infraerrors.BadRequest("SECRET_ENCRYPTION_KEY_NOT_CONFIGURED", "Configure a persistent TOTP_ENCRYPTION_KEY before saving search provider credentials")
	errHaHaSearchKeyUnusable     = infraerrors.BadRequest("SEARCH_API_KEY_UNUSABLE", "The saved search provider API key cannot be read. Enter a new API key")
	errHaHaSearchTimeout         = infraerrors.New(http.StatusGatewayTimeout, "SEARCH_TIMEOUT", "The web search provider timed out")
	errHaHaSearchProviderAuth    = infraerrors.New(http.StatusBadGateway, "SEARCH_PROVIDER_AUTH_FAILED", "The web search provider rejected its credentials")
	errHaHaSearchProviderQuota   = infraerrors.ServiceUnavailable("SEARCH_PROVIDER_QUOTA_EXCEEDED", "The web search provider's quota or billing limit was reached")
	errHaHaSearchProviderLimited = infraerrors.TooManyRequests("SEARCH_PROVIDER_RATE_LIMITED", "The web search provider is rate limiting requests")
	errHaHaSearchProviderOutage  = infraerrors.ServiceUnavailable("SEARCH_PROVIDER_UNAVAILABLE", "The web search provider is temporarily unavailable")
)

type haHaSearchAuditError struct{ err error }

func (e *haHaSearchAuditError) Error() string { return e.err.Error() }
func (e *haHaSearchAuditError) Unwrap() error { return e.err }

type HaHaSearchConfig struct {
	Enabled          bool    `json:"enabled"`
	Provider         string  `json:"provider"`
	PriceUSD         float64 `json:"price_usd"`
	APIKeyConfigured bool    `json:"api_key_configured"`
	Ready            bool    `json:"ready"`
}

type HaHaSearchConfigUpdate struct {
	Enabled  bool    `json:"enabled"`
	Provider string  `json:"provider"`
	PriceUSD float64 `json:"price_usd"`
	APIKey   string  `json:"api_key"`
}

type haHaSearchStoredConfig struct {
	Enabled      bool    `json:"enabled"`
	Provider     string  `json:"provider"`
	PriceUSD     float64 `json:"price_usd"`
	EncryptedKey string  `json:"encrypted_key,omitempty"`
}

type HaHaSearchInput struct {
	UserID               int64
	APIKeyID             int64
	OperationID          string
	Query                string
	Limit                int
	Provider             string
	ExpectedPriceUSD     *float64
	WorkbenchGroupID     int64
	WorkbenchRunID       string
	WorkbenchOperationID string
}

type HaHaSearchOperation struct {
	PayloadPurged        bool                     `json:"-"`
	WorkbenchRunID       string                   `json:"-"`
	WorkbenchOperationID string                   `json:"-"`
	UserID               int64                    `json:"-"`
	APIKeyID             int64                    `json:"-"`
	OperationID          string                   `json:"operation_id"`
	Status               string                   `json:"status"`
	Provider             string                   `json:"provider"`
	Query                string                   `json:"query"`
	Limit                int                      `json:"-"`
	Results              []websearch.SearchResult `json:"results"`
	PriceUSD             float64                  `json:"price_usd"`
	ErrorCode            string                   `json:"error_code,omitempty"`
}

type HaHaSearchRepository interface {
	Get(ctx context.Context, userID int64, operationID string) (*HaHaSearchOperation, error)
	PurgeOperation(ctx context.Context, userID int64, operationID string) error
	Reserve(ctx context.Context, input HaHaSearchInput, price float64, expiresAt time.Time) (*HaHaSearchOperation, bool, error)
	Finish(ctx context.Context, userID int64, operationID string, results []websearch.SearchResult, failure string) (*HaHaSearchOperation, error)
	Expire(ctx context.Context, limit int) ([]int64, error)
	PurgePayloads(ctx context.Context, olderThan time.Time, limit int) error
}

type HaHaSearchService struct {
	repo                    HaHaSearchRepository
	settings                SettingRepository
	encryptor               SecretEncryptor
	billing                 *BillingCacheService
	keys                    *APIKeyService
	encryptionKeyConfigured bool
	provider                func(string, string, *http.Client) websearch.Provider
	client                  *http.Client
	cancelCleanup           context.CancelFunc
	cleanupDone             chan struct{}
	auditQuery              func(context.Context, *APIKey, string) error
}

// BindQueryAudit connects both production search callers to the official prompt audit before serving traffic.
func (s *HaHaSearchService) BindQueryAudit(audit func(context.Context, *APIKey, string) error) {
	s.auditQuery = audit
}

func NewHaHaSearchService(repo HaHaSearchRepository, settings SettingRepository, encryptor SecretEncryptor, billing *BillingCacheService, keys *APIKeyService) *HaHaSearchService {
	return &HaHaSearchService{
		repo: repo, settings: settings, encryptor: encryptor, billing: billing, keys: keys, provider: newHaHaSearchProvider,
		encryptionKeyConfigured: encryptor != nil,
		client:                  &http.Client{Timeout: haHaSearchTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func ProvideHaHaSearchService(repo HaHaSearchRepository, settings SettingRepository, encryptor SecretEncryptor, billing *BillingCacheService, keys *APIKeyService, cfg *config.Config) *HaHaSearchService {
	svc := NewHaHaSearchService(repo, settings, encryptor, billing, keys)
	svc.encryptionKeyConfigured = svc.encryptionKeyConfigured && cfg != nil && cfg.Totp.EncryptionKeyConfigured
	svc.Start()
	return svc
}

func (s *HaHaSearchService) Start() {
	if s.cancelCleanup != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelCleanup = cancel
	s.cleanupDone = make(chan struct{})
	go func() {
		defer close(s.cleanupDone)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		retention := time.NewTicker(time.Hour)
		defer retention.Stop()
		for {
			s.expireOperations(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-retention.C:
				s.purgePayloads(ctx)
			}
		}
	}()
}

func (s *HaHaSearchService) purgePayloads(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := s.repo.PurgePayloads(ctx, time.Now().Add(-haHaSearchRetention), 500); err != nil && ctx.Err() == nil {
		slog.Error("search payload cleanup failed", "error", err)
	}
}

func (s *HaHaSearchService) Stop() {
	if s.cancelCleanup != nil {
		s.cancelCleanup()
		<-s.cleanupDone
	}
}

func (s *HaHaSearchService) expireOperations(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	users, err := s.repo.Expire(ctx, 100)
	if err != nil && ctx.Err() == nil {
		slog.Error("workbench search reservation expiry failed", "error", err)
	}
	for _, userID := range users {
		s.invalidateBalance(userID)
	}
}

func (s *HaHaSearchService) loadConfig(ctx context.Context) (haHaSearchStoredConfig, error) {
	var cfg haHaSearchStoredConfig
	value, err := s.settings.GetValue(ctx, haHaSearchSettingKey)
	if errors.Is(err, ErrSettingNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal([]byte(value), &cfg)
	return cfg, err
}

func (s *HaHaSearchService) publicConfig(cfg haHaSearchStoredConfig) *HaHaSearchConfig {
	result := &HaHaSearchConfig{Enabled: cfg.Enabled, Provider: cfg.Provider, PriceUSD: cfg.PriceUSD, APIKeyConfigured: cfg.EncryptedKey != ""}
	if cfg.Enabled {
		_, err := s.configuredAPIKey(cfg)
		result.Ready = err == nil
	}
	return result
}

func (s *HaHaSearchService) Status(ctx context.Context) (*HaHaSearchConfig, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.publicConfig(cfg), nil
}

func (s *HaHaSearchService) UpdateConfig(ctx context.Context, input HaHaSearchConfigUpdate) (*HaHaSearchConfig, error) {
	input.Provider = strings.TrimSpace(strings.ToLower(input.Provider))
	input.APIKey = strings.TrimSpace(input.APIKey)
	if (input.Enabled || input.Provider != "") && !haHaSearchProviderSupported(input.Provider) {
		return nil, infraerrors.BadRequest("SEARCH_INVALID_PROVIDER", "Unsupported search provider")
	}
	price := QuantizeUsageBillingAmount(input.PriceUSD)
	if math.IsNaN(price) || math.IsInf(price, 0) || input.PriceUSD < 0 || (input.PriceUSD > 0 && price == 0) || price >= 1e10 ||
		(input.APIKey != "" && !haHaSearchValidAPIKey(input.APIKey)) {
		return nil, infraerrors.BadRequest("SEARCH_INVALID_SETTINGS", "Invalid search provider settings")
	}
	previous, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	cfg := haHaSearchStoredConfig{Enabled: input.Enabled, Provider: input.Provider, PriceUSD: price}
	if input.Provider == previous.Provider {
		cfg.EncryptedKey = previous.EncryptedKey
	}
	if input.APIKey != "" {
		if !s.encryptionKeyConfigured {
			return nil, ErrHaHaSearchEncryption
		}
		cfg.EncryptedKey, err = s.encryptor.Encrypt(haHaSearchSecretPrefix(input.Provider) + input.APIKey)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Enabled && cfg.EncryptedKey == "" {
		return nil, infraerrors.BadRequest("SEARCH_API_KEY_REQUIRED", "A search provider API key is required")
	}
	if cfg.Enabled && !s.encryptionKeyConfigured {
		return nil, ErrHaHaSearchEncryption
	}
	publicConfig := s.publicConfig(cfg)
	if cfg.Enabled && !publicConfig.Ready {
		return nil, errHaHaSearchKeyUnusable
	}
	value, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	if err := s.settings.Set(ctx, haHaSearchSettingKey, string(value)); err != nil {
		return nil, err
	}
	return publicConfig, nil
}

func (s *HaHaSearchService) Get(ctx context.Context, userID int64, operationID string) (*HaHaSearchOperation, error) {
	id, err := uuid.Parse(operationID)
	if err != nil || id == uuid.Nil || userID <= 0 {
		return nil, ErrHaHaSearchInvalid
	}
	return s.repo.Get(ctx, userID, id.String())
}

// PurgeOperation removes retained query and result content without changing search settlement records.
func (s *HaHaSearchService) PurgeOperation(ctx context.Context, userID, apiKeyID int64, operationID string) error {
	if userID <= 0 || apiKeyID <= 0 {
		return ErrHaHaSearchKey
	}
	id, err := uuid.Parse(operationID)
	if err != nil || id == uuid.Nil {
		return ErrHaHaSearchInvalid
	}
	operation, err := s.repo.Get(ctx, userID, id.String())
	if err != nil {
		if errors.Is(err, ErrHaHaSearchNotFound) {
			return nil
		}
		return err
	}
	if operation.APIKeyID != apiKeyID {
		return ErrHaHaSearchNotFound
	}
	return s.repo.PurgeOperation(ctx, userID, id.String())
}

func (s *HaHaSearchService) PurgeOperationForUser(ctx context.Context, userID int64, operationID string) error {
	if userID <= 0 {
		return ErrHaHaSearchKey
	}
	id, err := uuid.Parse(operationID)
	if err != nil || id == uuid.Nil {
		return ErrHaHaSearchInvalid
	}
	return s.repo.PurgeOperation(ctx, userID, id.String())
}

func (s *HaHaSearchService) Search(ctx context.Context, input HaHaSearchInput) (*HaHaSearchOperation, error) {
	id, err := uuid.Parse(input.OperationID)
	if err != nil || id == uuid.Nil || input.UserID <= 0 || input.APIKeyID <= 0 {
		return nil, ErrHaHaSearchInvalid
	}
	input.OperationID = id.String()
	if input.WorkbenchGroupID < 0 {
		return nil, ErrHaHaSearchInvalid
	}
	if input.WorkbenchRunID != "" || input.WorkbenchOperationID != "" {
		runID, err := uuid.Parse(input.WorkbenchRunID)
		if err != nil || runID == uuid.Nil || input.WorkbenchGroupID <= 0 || !officeIdentifier(input.WorkbenchOperationID, 128) ||
			input.OperationID != workbenchSearchOperationID(runID.String(), input.WorkbenchOperationID) {
			return nil, ErrHaHaSearchInvalid
		}
		input.WorkbenchRunID = runID.String()
	}
	if input.ExpectedPriceUSD != nil {
		price := QuantizeUsageBillingAmount(*input.ExpectedPriceUSD)
		if math.IsNaN(price) || math.IsInf(price, 0) || *input.ExpectedPriceUSD < 0 {
			return nil, ErrHaHaSearchInvalid
		}
		input.ExpectedPriceUSD = &price
	}
	input.Query, input.Limit, err = normalizeHaHaSearch(input.Query, input.Limit, input.Provider)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.Get(ctx, input.UserID, input.OperationID)
	if err == nil {
		return checkHaHaSearchReplay(input, existing)
	}
	if !errors.Is(err, ErrHaHaSearchNotFound) {
		return nil, err
	}
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrHaHaSearchUnavailable
	}
	if input.Provider != "" && input.Provider != cfg.Provider {
		return nil, ErrHaHaSearchProviderChanged
	}
	if input.ExpectedPriceUSD != nil && *input.ExpectedPriceUSD != cfg.PriceUSD {
		return nil, ErrHaHaSearchPriceChanged
	}
	input.Provider = cfg.Provider
	if _, _, err := normalizeHaHaSearch(input.Query, input.Limit, input.Provider); err != nil {
		return nil, err
	}
	provider, err := s.configuredProvider(cfg)
	if err != nil {
		return nil, err
	}
	if s.keys != nil {
		key, err := s.keys.GetByID(ctx, input.APIKeyID)
		if errors.Is(err, ErrAPIKeyNotFound) || (err == nil && (key == nil || key.UserID != input.UserID)) {
			return nil, ErrHaHaSearchKey
		}
		if err != nil {
			return nil, err
		}
		if input.WorkbenchGroupID > 0 {
			if key.Purpose != APIKeyPurposeWorkbench || key.GroupID == nil || *key.GroupID != input.WorkbenchGroupID {
				return nil, ErrOfficeRouteChanged
			}
		} else if key.Purpose == APIKeyPurposeWorkbench {
			return nil, ErrHaHaSearchKey
		}
		if s.billing != nil {
			if err := s.billing.checkRPM(ctx, key.User, key.Group); err != nil {
				return nil, err
			}
		}
		if s.auditQuery != nil {
			if err := s.auditQuery(ctx, key, input.Query); err != nil {
				return nil, &haHaSearchAuditError{err: err}
			}
		}
	}
	operation, reserved, err := s.repo.Reserve(ctx, input, cfg.PriceUSD, time.Now().Add(haHaSearchExpiry))
	if err != nil {
		return nil, err
	}
	if !reserved {
		return checkHaHaSearchReplay(input, operation)
	}
	if cfg.PriceUSD > 0 {
		s.invalidateBalance(input.UserID)
	}
	// Keep the reserved operation alive when the browser disconnects.
	searchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), haHaSearchTimeout)
	results, searchErr := executeHaHaSearch(searchCtx, provider, input.Query, input.Limit)
	cancel()
	failure := ""
	if searchErr != nil {
		failure = haHaSearchProviderError(cfg.Provider, searchErr).Reason
	} else if len(results) == 0 {
		failure = "SEARCH_NO_RESULTS"
	}
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer finishCancel()
	operation, err = s.repo.Finish(finishCtx, input.UserID, input.OperationID, results, failure)
	if cfg.PriceUSD > 0 && (err != nil || operation.Status != HaHaSearchSucceeded) {
		s.invalidateBalance(input.UserID)
	}
	if err == nil && operation.Status == HaHaSearchSucceeded && cfg.PriceUSD > 0 {
		s.invalidateAPIKey(input.APIKeyID)
	}
	return operation, err
}

func (s *HaHaSearchService) Test(ctx context.Context, query string, limit int) ([]websearch.SearchResult, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	query, limit, err = normalizeHaHaSearch(query, limit, cfg.Provider)
	if err != nil {
		return nil, err
	}
	provider, err := s.configuredProvider(cfg)
	if err != nil {
		if cfg.EncryptedKey != "" && haHaSearchProviderSupported(cfg.Provider) {
			return nil, errHaHaSearchKeyUnusable
		}
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, haHaSearchTimeout)
	defer cancel()
	results, err := executeHaHaSearch(ctx, provider, query, limit)
	if err != nil {
		return nil, haHaSearchProviderError(cfg.Provider, err)
	}
	return results, nil
}

func (s *HaHaSearchService) configuredProvider(cfg haHaSearchStoredConfig) (websearch.Provider, error) {
	key, err := s.configuredAPIKey(cfg)
	if err != nil {
		return nil, err
	}
	return s.provider(cfg.Provider, key, s.client), nil
}

func (s *HaHaSearchService) configuredAPIKey(cfg haHaSearchStoredConfig) (string, error) {
	if !s.encryptionKeyConfigured || cfg.EncryptedKey == "" || !haHaSearchProviderSupported(cfg.Provider) {
		return "", ErrHaHaSearchUnavailable
	}
	plaintext, err := s.encryptor.Decrypt(cfg.EncryptedKey)
	key, matched := strings.CutPrefix(plaintext, haHaSearchSecretPrefix(cfg.Provider))
	if err != nil || !matched || !haHaSearchValidAPIKey(key) {
		return "", ErrHaHaSearchUnavailable
	}
	return key, nil
}

func haHaSearchValidAPIKey(key string) bool {
	return len(key) > 0 && len(key) <= 4096 && strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) < 0
}

func haHaSearchSecretPrefix(provider string) string {
	return haHaSearchSettingKey + ":" + provider + ":"
}

func (s *HaHaSearchService) invalidateBalance(userID int64) {
	if s.billing != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.billing.InvalidateUserBalance(ctx, userID)
	}
}

func (s *HaHaSearchService) invalidateAPIKey(keyID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if s.keys != nil {
		if key, err := s.keys.GetByID(ctx, keyID); err == nil && key.Quota > 0 {
			s.keys.InvalidateAuthCacheByKey(ctx, key.Key)
		}
	}
	if s.billing != nil {
		_ = s.billing.InvalidateAPIKeyRateLimit(ctx, keyID)
	}
}

func normalizeHaHaSearch(query string, limit int, provider string) (string, int, error) {
	query = strings.TrimSpace(query)
	if limit == 0 {
		limit = 5
	}
	if query == "" || len(query) > haHaSearchMaxQueryBytes || !utf8.ValidString(query) || limit < 1 || limit > 20 ||
		(provider == websearch.ProviderTypeDeepSeek && utf8.RuneCountInString(query) > websearch.DeepSeekMaxQueryLength) {
		return "", 0, ErrHaHaSearchInvalid
	}
	return query, limit, nil
}

func checkHaHaSearchReplay(input HaHaSearchInput, existing *HaHaSearchOperation) (*HaHaSearchOperation, error) {
	if existing.APIKeyID != input.APIKeyID || existing.Limit != input.Limit ||
		existing.WorkbenchRunID != input.WorkbenchRunID || existing.WorkbenchOperationID != input.WorkbenchOperationID ||
		(input.Provider != "" && existing.Provider != input.Provider) ||
		(input.ExpectedPriceUSD != nil && existing.PriceUSD != *input.ExpectedPriceUSD) {
		return nil, ErrHaHaSearchConflict
	}
	if existing.PayloadPurged {
		return nil, ErrHaHaSearchPayloadExpired
	}
	if existing.Query != input.Query {
		return nil, ErrHaHaSearchConflict
	}
	return existing, nil
}

func haHaSearchProviderSupported(provider string) bool {
	switch provider {
	case websearch.ProviderTypeBrave, websearch.ProviderTypeTavily, websearch.ProviderTypeExa, websearch.ProviderTypeDeepSeek:
		return true
	default:
		return false
	}
}

func newHaHaSearchProvider(provider, key string, client *http.Client) websearch.Provider {
	switch provider {
	case websearch.ProviderTypeBrave:
		return websearch.NewBraveProvider(key, client)
	case websearch.ProviderTypeTavily:
		return websearch.NewTavilyBearerProvider(key, client)
	case websearch.ProviderTypeExa:
		return websearch.NewExaProvider(key, client)
	default:
		return websearch.NewDeepSeekProvider(key, client)
	}
}

// Do not attach provider error text because it may contain credentials or query contents.
func haHaSearchProviderError(provider string, err error) *infraerrors.Error {
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return errHaHaSearchTimeout
	}
	var status *websearch.HTTPStatusError
	if errors.As(err, &status) {
		code := status.StatusCode
		switch {
		case code == http.StatusUnauthorized || code == http.StatusForbidden:
			return errHaHaSearchProviderAuth
		case code == http.StatusPaymentRequired || provider == websearch.ProviderTypeTavily && (code == 432 || code == 433):
			return errHaHaSearchProviderQuota
		case code == http.StatusTooManyRequests:
			return errHaHaSearchProviderLimited
		case code >= 500 && code < 600 || provider == websearch.ProviderTypeTavily && code == 434:
			return errHaHaSearchProviderOutage
		}
	}
	var transport *url.Error
	if !errors.Is(err, context.Canceled) && errors.As(err, &transport) {
		return errHaHaSearchProviderOutage
	}
	return ErrHaHaSearchUpstream
}

func executeHaHaSearch(ctx context.Context, provider websearch.Provider, query string, limit int) ([]websearch.SearchResult, error) {
	result, err := provider.Search(ctx, websearch.SearchRequest{Query: query, MaxResults: limit})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, ErrHaHaSearchUpstream
	}
	results := make([]websearch.SearchResult, 0, min(limit, len(result.Results)))
	seen := make(map[string]bool, cap(results))
	for _, item := range result.Results {
		canonical, ok := officeCitationURL(item.URL)
		if !ok || seen[canonical] {
			continue
		}
		seen[canonical] = true
		item.URL = strings.TrimSpace(item.URL)
		item.Title = truncateHaHaSearchText(item.Title, 320)
		item.Snippet = truncateHaHaSearchText(item.Snippet, 2000)
		item.PageAge = truncateHaHaSearchText(item.PageAge, 120)
		results = append(results, item)
		if len(results) == limit {
			break
		}
	}
	return results, nil
}

func truncateHaHaSearchText(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	for i := range value {
		if maxRunes == 0 {
			return value[:i]
		}
		maxRunes--
	}
	return value
}
