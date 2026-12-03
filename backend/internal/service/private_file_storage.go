package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const (
	settingKeyPrivateFileStorage = "private_file_storage_v1"
	privateStorageBackup         = "backup"
	privateStorageCustom         = "custom"
)

var (
	ErrPrivateObjectNotFound      = errors.New("private object missing")
	ErrPrivateObjectInvalid       = errors.New("invalid private object")
	ErrTicketAttachmentsDisabled  = infraerrors.BadRequest("TICKET_ATTACHMENTS_DISABLED", "ticket screenshot uploads are disabled")
	ErrTicketStorageUnavailable   = infraerrors.New(http.StatusServiceUnavailable, "TICKET_STORAGE_UNAVAILABLE", "ticket screenshot storage is unavailable")
	ErrOfficeStorageConfigInvalid = infraerrors.BadRequest("OFFICE_STORAGE_CONFIG_INVALID", "configure a private bucket and a valid S3 connection")
	ErrOfficeStorageTargetInUse   = infraerrors.Conflict("OFFICE_STORAGE_TARGET_IN_USE", "files already use this storage location")
	ErrOfficeStorageProbeFailed   = infraerrors.BadRequest("OFFICE_STORAGE_PROBE_FAILED", "verify private bucket access and permissions")
)

type PrivateObjectStore interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
	Delete(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key string, expiry time.Duration) (string, error)
}

type PrivateObjectReader interface {
	Get(ctx context.Context, key string, maxBytes int64) ([]byte, error)
}

type PrivateObjectAttachmentWriter interface {
	PutAttachment(ctx context.Context, key, name string, data []byte) error
}

type privateObjectAccessVerifier interface {
	VerifyPrivateRead(ctx context.Context, key, signedURL string, expected []byte) error
}

type PrivateObjectStoreFactory func(context.Context, *config.ImageStorageConfig) (PrivateObjectStore, error)
type PrivateStorageTargetLocker func(context.Context) (func(), error)

type OfficeStorageSettings struct {
	Source                   string `json:"source"`
	Bucket                   string `json:"bucket"`
	Endpoint                 string `json:"endpoint"`
	Region                   string `json:"region"`
	AccessKeyID              string `json:"access_key_id"`
	SecretAccessKey          string `json:"secret_access_key,omitempty"`
	ForcePathStyle           bool   `json:"force_path_style"`
	TicketAttachmentsEnabled bool   `json:"ticket_attachments_enabled"`
}

type OfficeStorageSettingsView struct {
	Config           OfficeStorageSettings `json:"config"`
	SecretConfigured bool                  `json:"secret_configured"`
	Configured       bool                  `json:"configured"`
	TargetInUse      bool                  `json:"target_in_use"`
	EffectiveBucket  string                `json:"effective_bucket,omitempty"`
}

type PrivateFileStorageService struct {
	settings     SettingRepository
	encryptor    SecretEncryptor
	backup       *BackupService
	factory      PrivateObjectStoreFactory
	lockTarget   PrivateStorageTargetLocker
	ticketUsage  func(context.Context) (bool, error)
	officeUsage  func(context.Context) (bool, error)
	projectUsage func(context.Context) (bool, error)
}

func NewPrivateFileStorageService(settings SettingRepository, encryptor SecretEncryptor, backup *BackupService, factory PrivateObjectStoreFactory, lockTarget PrivateStorageTargetLocker) *PrivateFileStorageService {
	storage := &PrivateFileStorageService{settings: settings, encryptor: encryptor, backup: backup, factory: factory, lockTarget: lockTarget}
	backup.privateFileStorage = storage
	return storage
}

func (s *PrivateFileStorageService) SetTicketStorageUsage(check func(context.Context) (bool, error)) {
	s.ticketUsage = check
}

func (s *PrivateFileStorageService) SetOfficeStorageUsage(check func(context.Context) (bool, error)) {
	s.officeUsage = check
}

func (s *PrivateFileStorageService) load(ctx context.Context) (OfficeStorageSettings, error) {
	raw, err := s.settings.GetValue(ctx, settingKeyPrivateFileStorage)
	if errors.Is(err, ErrSettingNotFound) {
		return OfficeStorageSettings{Source: privateStorageCustom, ForcePathStyle: true}, nil
	}
	if err != nil {
		return OfficeStorageSettings{}, err
	}
	var stored OfficeStorageSettings
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return OfficeStorageSettings{}, err
	}
	return stored, nil
}

func (s *PrivateFileStorageService) resolve(ctx context.Context, stored OfficeStorageSettings, backup *BackupS3Config) (*config.ImageStorageConfig, error) {
	cfg := &config.ImageStorageConfig{Enabled: true, Bucket: stored.Bucket}
	switch stored.Source {
	case privateStorageBackup:
		if backup == nil {
			var err error
			backup, err = s.backup.loadS3Config(ctx)
			if err != nil {
				return nil, err
			}
		}
		if backup == nil {
			return nil, ErrOfficeStorageConfigInvalid
		}
		cfg.Endpoint, cfg.Region = backup.Endpoint, backup.Region
		cfg.AccessKeyID, cfg.SecretAccessKey = backup.AccessKeyID, backup.SecretAccessKey
		cfg.ForcePathStyle = backup.ForcePathStyle
	case privateStorageCustom:
		cfg.Endpoint, cfg.Region = stored.Endpoint, stored.Region
		cfg.AccessKeyID = stored.AccessKeyID
		cfg.ForcePathStyle = stored.ForcePathStyle
		if stored.SecretAccessKey != "" {
			secret, err := s.encryptor.Decrypt(stored.SecretAccessKey)
			if err != nil {
				return nil, err
			}
			cfg.SecretAccessKey = secret
		}
	default:
		return nil, ErrOfficeStorageConfigInvalid
	}
	if !cfg.IsConfigured() {
		return nil, ErrOfficeStorageConfigInvalid
	}
	return cfg, nil
}

func (s *PrivateFileStorageService) PrivateOfficeStorageConfig(ctx context.Context) (*config.ImageStorageConfig, error) {
	stored, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := s.resolve(ctx, stored, nil)
	if err != nil {
		return nil, err
	}
	cfg.Prefix = "workspace/v1/"
	return cfg, nil
}

func (s *PrivateFileStorageService) AcquireOfficeStorage(ctx context.Context) (*config.ImageStorageConfig, func(), error) {
	unlock, err := s.lockTarget(ctx)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := s.PrivateOfficeStorageConfig(ctx)
	if err != nil {
		unlock()
		return nil, nil, err
	}
	return cfg, unlock, nil
}

func (s *PrivateFileStorageService) AcquireTicketStorage(ctx context.Context, requireEnabled bool) (*config.ImageStorageConfig, func(), error) {
	unlock, err := s.lockTarget(ctx)
	if err != nil {
		return nil, nil, ErrTicketStorageUnavailable.WithCause(err)
	}
	stored, err := s.load(ctx)
	if err != nil {
		unlock()
		return nil, nil, ErrTicketStorageUnavailable.WithCause(err)
	}
	if requireEnabled && !stored.TicketAttachmentsEnabled {
		unlock()
		return nil, nil, ErrTicketAttachmentsDisabled
	}
	cfg, err := s.resolve(ctx, stored, nil)
	if err != nil {
		unlock()
		return nil, nil, ErrTicketStorageUnavailable.WithCause(err)
	}
	cfg.Prefix = "tickets/v1/"
	cfg.Enabled = stored.TicketAttachmentsEnabled
	return cfg, unlock, nil
}

func (s *PrivateFileStorageService) inUse(ctx context.Context) (bool, error) {
	for _, check := range []func(context.Context) (bool, error){s.ticketUsage, s.officeUsage, s.projectUsage} {
		if check != nil {
			inUse, err := check(ctx)
			if inUse || err != nil {
				return inUse, err
			}
		}
	}
	return false, nil
}

func (s *PrivateFileStorageService) view(ctx context.Context, stored OfficeStorageSettings, inUse bool) *OfficeStorageSettingsView {
	view := &OfficeStorageSettingsView{Config: stored, TargetInUse: inUse}
	view.Config.SecretAccessKey = ""
	view.SecretConfigured = stored.SecretAccessKey != ""
	if cfg, err := s.resolve(ctx, stored, nil); err == nil {
		view.Configured = true
		view.EffectiveBucket = cfg.Bucket
		if stored.Source == privateStorageBackup {
			view.SecretConfigured = true
		}
	}
	return view
}

func (s *PrivateFileStorageService) GetOfficeStorageSettings(ctx context.Context) (*OfficeStorageSettingsView, error) {
	stored, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	inUse, err := s.inUse(ctx)
	if err != nil {
		return nil, err
	}
	return s.view(ctx, stored, inUse), nil
}

func (s *PrivateFileStorageService) prepare(stored OfficeStorageSettings, in OfficeStorageSettings) (OfficeStorageSettings, error) {
	in.Bucket = strings.TrimSpace(in.Bucket)
	if in.Bucket == "" || strings.ContainsAny(in.Bucket, "/\\?# \t\r\n") {
		return OfficeStorageSettings{}, ErrOfficeStorageConfigInvalid
	}
	switch in.Source {
	case privateStorageBackup:
		return OfficeStorageSettings{Source: in.Source, Bucket: in.Bucket, TicketAttachmentsEnabled: in.TicketAttachmentsEnabled}, nil
	case privateStorageCustom:
		in.Endpoint = strings.TrimRight(strings.TrimSpace(in.Endpoint), "/")
		in.Region = strings.TrimSpace(in.Region)
		in.AccessKeyID = strings.TrimSpace(in.AccessKeyID)
		if in.Endpoint != "" {
			endpoint, err := url.Parse(in.Endpoint)
			if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.User != nil || endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" {
				return OfficeStorageSettings{}, ErrOfficeStorageConfigInvalid
			}
		}
		if in.SecretAccessKey == "" && stored.Source == privateStorageCustom {
			in.SecretAccessKey = stored.SecretAccessKey
		} else if in.SecretAccessKey != "" {
			if !s.backup.EncryptionKeyConfigured() {
				return OfficeStorageSettings{}, ErrSecretEncryptionKeyNotConfigured
			}
			encrypted, err := s.encryptor.Encrypt(in.SecretAccessKey)
			if err != nil {
				return OfficeStorageSettings{}, err
			}
			in.SecretAccessKey = encrypted
		}
		return in, nil
	}
	return OfficeStorageSettings{}, ErrOfficeStorageConfigInvalid
}

func (s *PrivateFileStorageService) UpdateOfficeStorageSettings(ctx context.Context, in OfficeStorageSettings) (*OfficeStorageSettingsView, error) {
	unlock, err := s.lockTarget(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	old, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := s.prepare(old, in)
	if err != nil {
		return nil, err
	}
	next, err := s.resolve(ctx, stored, nil)
	if err != nil {
		return nil, err
	}
	inUse, err := s.inUse(ctx)
	if err != nil {
		return nil, err
	}
	previous, _ := s.resolve(ctx, old, nil)
	if err := s.validateStorageChange(ctx, previous, next, inUse); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	if err := s.settings.Set(ctx, settingKeyPrivateFileStorage, string(encoded)); err != nil {
		return nil, err
	}
	return s.view(ctx, stored, inUse), nil
}

func (s *PrivateFileStorageService) TestOfficeStorageConnection(ctx context.Context, in OfficeStorageSettings) error {
	old, err := s.load(ctx)
	if err != nil {
		return err
	}
	stored, err := s.prepare(old, in)
	if err != nil {
		return err
	}
	cfg, err := s.resolve(ctx, stored, nil)
	if err != nil {
		return err
	}
	return s.probe(ctx, cfg)
}

func (s *PrivateFileStorageService) validateStorageChange(ctx context.Context, previous, next *config.ImageStorageConfig, inUse bool) error {
	sameTarget := previous != nil && previous.Endpoint == next.Endpoint && previous.Region == next.Region && previous.Bucket == next.Bucket && previous.ForcePathStyle == next.ForcePathStyle
	if inUse && !sameTarget {
		return ErrOfficeStorageTargetInUse
	}
	if !sameTarget || previous.AccessKeyID != next.AccessKeyID || previous.SecretAccessKey != next.SecretAccessKey {
		return s.probe(ctx, next)
	}
	return nil
}

func (s *PrivateFileStorageService) probe(ctx context.Context, cfg *config.ImageStorageConfig) error {
	store, err := s.factory(ctx, cfg)
	if err != nil {
		return ErrOfficeStorageProbeFailed.WithCause(err)
	}
	reader, ok := store.(PrivateObjectReader)
	if !ok {
		return ErrOfficeStorageProbeFailed
	}
	verifier, ok := store.(privateObjectAccessVerifier)
	if !ok {
		return ErrOfficeStorageProbeFailed
	}
	for _, prefix := range []string{"workspace/v1/", "tickets/v1/"} {
		if err := probePrivateObject(ctx, store, reader, verifier, prefix); err != nil {
			return ErrOfficeStorageProbeFailed.WithCause(err)
		}
	}
	return nil
}

func probePrivateObject(ctx context.Context, store PrivateObjectStore, reader PrivateObjectReader, verifier privateObjectAccessVerifier, prefix string) error {
	key := prefix + "probe/" + uuid.NewString()
	data := []byte("private storage check")
	if err := store.Put(ctx, key, "application/octet-stream", data); err != nil {
		return err
	}
	read, readErr := reader.Get(ctx, key, int64(len(data)))
	signedURL, signErr := store.PresignGet(ctx, key, time.Minute)
	var accessErr error
	if readErr == nil && signErr == nil {
		accessErr = verifier.VerifyPrivateRead(ctx, key, signedURL, data)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	deleteErr := store.Delete(cleanup, key)
	if !bytes.Equal(data, read) {
		readErr = errors.Join(readErr, ErrPrivateObjectInvalid)
	}
	return errors.Join(readErr, signErr, accessErr, deleteErr)
}

func (s *PrivateFileStorageService) lockBackupChange(ctx context.Context, backup *BackupS3Config) (func(), error) {
	unlock, err := s.lockTarget(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := s.load(ctx)
	if err == nil && stored.Source == privateStorageBackup {
		var previous, next *config.ImageStorageConfig
		previous, _ = s.resolve(ctx, stored, nil)
		next, err = s.resolve(ctx, stored, backup)
		if err == nil {
			var inUse bool
			inUse, err = s.inUse(ctx)
			if err == nil {
				err = s.validateStorageChange(ctx, previous, next, inUse)
			}
		}
	}
	if err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}
