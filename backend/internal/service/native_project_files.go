package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	NativeProjectFileMaxBytes      = OfficeResourceMaxBytes
	NativeProjectFileBatchMaxBytes = 64 << 20
	NativeProjectFileBatchMaxCount = 256
	NativeProjectFileManifestBytes = 512 << 10
	NativeProjectFilesMaxBytes     = 256 << 20
	NativeProjectFilesMaxCount     = 2048
	NativeProjectAccountMaxBytes   = 512 << 20
	NativeProjectAccountMaxCount   = 4096
	NativeProjectReservedMaxBytes  = 768 << 20
	NativeProjectReservedMaxCount  = 8192
)

var (
	ErrNativeProjectFileInvalid  = infraerrors.BadRequest("NATIVE_PROJECT_FILE_INVALID", "项目文件的路径、格式或内容无效。")
	ErrNativeProjectFileNotFound = infraerrors.NotFound("NATIVE_PROJECT_FILE_NOT_FOUND", "项目文件版本不存在。")
	ErrNativeProjectFileDisabled = infraerrors.Forbidden("NATIVE_PROJECT_FILE_SYNC_DISABLED", "项目文件同步未开启。")
	ErrNativeProjectFileConflict = infraerrors.Conflict("NATIVE_PROJECT_FILE_CONFLICT", "项目文件已更新，请刷新后重试。")
	ErrNativeProjectFileSize     = infraerrors.New(http.StatusRequestEntityTooLarge, "NATIVE_PROJECT_FILE_TOO_LARGE", "项目文件超出单文件或单次同步大小限制。")
	ErrNativeProjectFileQuota    = infraerrors.New(http.StatusRequestEntityTooLarge, "NATIVE_PROJECT_FILE_QUOTA", "项目或账号的同步文件空间已满。")
	ErrNativeProjectFileCapacity = infraerrors.New(http.StatusServiceUnavailable, "NATIVE_PROJECT_FILE_BUSY", "项目文件服务繁忙，请稍后重试。")
	ErrNativeProjectStorage      = infraerrors.New(http.StatusServiceUnavailable, "NATIVE_PROJECT_STORAGE_UNAVAILABLE", "私有文件存储暂不可用，请保留本浏览器中的文件后重试。")
	nativeProjectSHA256          = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type NativeProjectFile struct {
	Path      string `json:"path"`
	VersionID string `json:"version_id"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	MIME      string `json:"mime"`
}

type NativeProjectFileManifest struct {
	Revision int64               `json:"revision"`
	Files    []NativeProjectFile `json:"files"`
}

type NativeProjectFileChange struct {
	NativeProjectFile
	Kind string
	Open func() (io.ReadCloser, error)
}

type NativeProjectFileStorage struct {
	Endpoint string
	Region   string
	Bucket   string
}

type NativeProjectFileObject struct {
	UserID    int64
	ProjectID string
	ID        string
	Storage   NativeProjectFileStorage
}

type NativeProjectFilePreparation struct {
	Manifest NativeProjectFileManifest
	Applied  bool
	Objects  map[string]NativeProjectFileObject
}

type NativeProjectFilesRepository interface {
	ListNativeProjectFiles(ctx context.Context, userID int64, projectID string) (NativeProjectFileManifest, error)
	GetNativeProjectFile(ctx context.Context, userID int64, projectID, versionID string) (NativeProjectFile, NativeProjectFileObject, error)
	PrepareNativeProjectFiles(ctx context.Context, userID int64, projectID string, revision int64, changes []NativeProjectFileChange, target NativeProjectFileStorage) (NativeProjectFilePreparation, error)
	CommitNativeProjectFiles(ctx context.Context, userID int64, projectID string, revision int64, changes []NativeProjectFileChange, objects map[string]NativeProjectFileObject) (NativeProjectFileManifest, error)
	HasNativeProjectStorage(ctx context.Context) (bool, error)
	ReleaseDeletedNativeProjectFiles(ctx context.Context, maximumUsers, maximumFiles int) error
	ListNativeProjectFileOrphans(ctx context.Context, maximum int) ([]NativeProjectFileObject, error)
	DeleteNativeProjectFileOrphan(ctx context.Context, object NativeProjectFileObject) error
	DeferNativeProjectFileOrphan(ctx context.Context, object NativeProjectFileObject) error
}

type NativeProjectFilesService struct {
	repo     NativeProjectFilesRepository
	settings *PrivateFileStorageService
	office   *OfficeResourcesService
	objects  PrivateObjectStoreFactory
}

func NewNativeProjectFilesService(repo NativeProjectFilesRepository, settings *PrivateFileStorageService, office *OfficeResourcesService, objects PrivateObjectStoreFactory) *NativeProjectFilesService {
	s := &NativeProjectFilesService{repo: repo, settings: settings, office: office, objects: objects}
	settings.projectUsage = repo.HasNativeProjectStorage
	office.bindProjectFileCleanup(s.cleanup)
	return s
}

func (s *NativeProjectFilesService) AcquireIO() (func(), error) {
	release, err := s.office.AcquireIO()
	if err != nil {
		return nil, ErrNativeProjectFileCapacity
	}
	return release, nil
}

func ValidateNativeProjectFileIdentity(userID int64, projectID string) error {
	if userID <= 0 || !validNativeConversationUUID(projectID) {
		return ErrNativeProjectFileInvalid
	}
	return nil
}

func NativeProjectFileObjectKey(object NativeProjectFileObject) string {
	return "workspace/v1/projects/" + strconv.FormatInt(object.UserID, 10) + "/" + object.ProjectID + "/" + object.ID
}

func (s *NativeProjectFilesService) List(ctx context.Context, userID int64, projectID string) (NativeProjectFileManifest, error) {
	if err := ValidateNativeProjectFileIdentity(userID, projectID); err != nil {
		return NativeProjectFileManifest{}, err
	}
	return s.repo.ListNativeProjectFiles(ctx, userID, projectID)
}

func (s *NativeProjectFilesService) Get(ctx context.Context, userID int64, projectID, versionID string) (NativeProjectFile, []byte, error) {
	if ValidateNativeProjectFileIdentity(userID, projectID) != nil || !validNativeConversationUUID(versionID) {
		return NativeProjectFile{}, nil, ErrNativeProjectFileInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	file, object, err := s.repo.GetNativeProjectFile(ctx, userID, projectID, versionID)
	if err != nil {
		return NativeProjectFile{}, nil, err
	}
	store, err := s.store(ctx, object.Storage)
	if err != nil {
		return NativeProjectFile{}, nil, err
	}
	reader, ok := store.(PrivateObjectReader)
	if !ok {
		return NativeProjectFile{}, nil, ErrNativeProjectStorage
	}
	// The object reader requires a positive limit even for a zero-length file.
	limit := file.Bytes
	if limit == 0 {
		limit = 1
	}
	data, err := reader.Get(ctx, NativeProjectFileObjectKey(object), limit)
	if err != nil || int64(len(data)) != file.Bytes || officeResourceHash(data) != file.SHA256 {
		return NativeProjectFile{}, nil, ErrNativeProjectStorage
	}
	return file, data, nil
}

func (s *NativeProjectFilesService) Put(ctx context.Context, userID int64, projectID string, revision int64, changes []NativeProjectFileChange) (NativeProjectFileManifest, error) {
	if ValidateNativeProjectFileIdentity(userID, projectID) != nil || !validNativeProjectRevision(revision) {
		return NativeProjectFileManifest{}, ErrNativeProjectFileInvalid
	}
	if err := validateNativeProjectFileChanges(changes); err != nil {
		return NativeProjectFileManifest{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	target := NativeProjectFileStorage{}
	var cfg *config.ImageStorageConfig
	var releaseStorage func()
	for _, change := range changes {
		if change.Kind == "write" {
			settings, release, err := s.settings.AcquireOfficeStorage(ctx)
			if err != nil {
				return NativeProjectFileManifest{}, ErrNativeProjectStorage
			}
			cfg = settings
			target = nativeProjectFileStorage(cfg)
			releaseStorage = release
			break
		}
	}
	prepared, err := s.repo.PrepareNativeProjectFiles(ctx, userID, projectID, revision, changes, target)
	if releaseStorage != nil {
		releaseStorage()
	}
	if err != nil || prepared.Applied {
		return prepared.Manifest, err
	}
	if len(prepared.Objects) > 0 {
		store, err := s.objects(ctx, cfg)
		if err != nil {
			return NativeProjectFileManifest{}, ErrNativeProjectStorage
		}
		for _, change := range changes {
			if object, upload := prepared.Objects[change.Path]; upload {
				if err := putNativeProjectObject(ctx, store, object, change); err != nil {
					return NativeProjectFileManifest{}, err
				}
			}
		}
	}
	return s.repo.CommitNativeProjectFiles(ctx, userID, projectID, revision, changes, prepared.Objects)
}

func putNativeProjectObject(ctx context.Context, store PrivateObjectStore, object NativeProjectFileObject, change NativeProjectFileChange) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	reader, err := change.Open()
	if err != nil {
		return ErrNativeProjectFileInvalid
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(io.LimitReader(reader, change.Bytes+1))
	if err != nil || int64(len(data)) != change.Bytes || officeResourceHash(data) != change.SHA256 {
		return ErrNativeProjectFileInvalid
	}
	if err := store.Put(ctx, NativeProjectFileObjectKey(object), "application/octet-stream", data); err != nil {
		return ErrNativeProjectStorage
	}
	return nil
}

func nativeProjectFileStorage(cfg *config.ImageStorageConfig) NativeProjectFileStorage {
	return NativeProjectFileStorage{Endpoint: cfg.Endpoint, Region: cfg.Region, Bucket: cfg.Bucket}
}

func (s *NativeProjectFilesService) store(ctx context.Context, target NativeProjectFileStorage) (PrivateObjectStore, error) {
	cfg, err := s.settings.PrivateOfficeStorageConfig(ctx)
	if err != nil || nativeProjectFileStorage(cfg) != target {
		return nil, ErrNativeProjectStorage
	}
	store, err := s.objects(ctx, cfg)
	if err != nil {
		return nil, ErrNativeProjectStorage
	}
	return store, nil
}

func (s *NativeProjectFilesService) cleanup(ctx context.Context) {
	if err := s.repo.ReleaseDeletedNativeProjectFiles(ctx, 8, 128); err != nil {
		slog.Warn("deleted account project file cleanup deferred", "error", err)
	}
	items, err := s.repo.ListNativeProjectFileOrphans(ctx, 32)
	if err != nil {
		slog.Warn("project file cleanup metadata unavailable", "error", err)
		return
	}
	failed := 0
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		job, cancel := context.WithTimeout(ctx, 5*time.Second)
		store, err := s.store(job, item.Storage)
		if err == nil {
			err = store.Delete(job, NativeProjectFileObjectKey(item))
		}
		if err == nil || errors.Is(err, ErrPrivateObjectNotFound) {
			err = s.repo.DeleteNativeProjectFileOrphan(job, item)
		}
		cancel()
		if err != nil {
			failed++
			retry, cancel := context.WithTimeout(ctx, 3*time.Second)
			if err := s.repo.DeferNativeProjectFileOrphan(retry, item); err != nil && ctx.Err() == nil {
				slog.Warn("project file cleanup retry could not be recorded", "error", err)
			}
			cancel()
		}
	}
	if failed > 0 {
		slog.Warn("project file cleanup deferred", "objects", failed)
	}
}

func validateNativeProjectFileChanges(changes []NativeProjectFileChange) error {
	if len(changes) > NativeProjectFileBatchMaxCount {
		return ErrNativeProjectFileQuota
	}
	paths := make(map[string]struct{}, len(changes))
	versions := make(map[string]struct{}, len(changes))
	var total int64
	for _, change := range changes {
		if _, exists := paths[change.Path]; exists || !validNativeProjectFilePath(change.Path) {
			return ErrNativeProjectFileInvalid
		}
		paths[change.Path] = struct{}{}
		switch change.Kind {
		case "delete":
			if change.VersionID != "" || change.SHA256 != "" || change.MIME != "" || change.Bytes != 0 || change.Open != nil {
				return ErrNativeProjectFileInvalid
			}
		case "write":
			if _, exists := versions[change.VersionID]; exists || !validNativeConversationUUID(change.VersionID) ||
				!nativeProjectSHA256.MatchString(change.SHA256) || !validNativeProjectFileMIME(change.MIME) || change.Open == nil || change.Bytes < 0 {
				return ErrNativeProjectFileInvalid
			}
			versions[change.VersionID] = struct{}{}
			total += change.Bytes
			if change.Bytes > NativeProjectFileMaxBytes || total > NativeProjectFileBatchMaxBytes {
				return ErrNativeProjectFileSize
			}
		default:
			return ErrNativeProjectFileInvalid
		}
	}
	return nil
}

func validNativeProjectFilePath(path string) bool {
	if len(path) == 0 || len(path) > 768 || !utf8.ValidString(path) || strings.ContainsAny(path, "\\:%?#") {
		return false
	}
	for _, r := range path {
		if r < 32 || r == 127 || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
	}
	segments := strings.Split(path, "/")
	if len(segments) > 32 {
		return false
	}
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || len(segment) > 240 || strings.TrimSpace(segment) != segment {
			return false
		}
	}
	return true
}

func validNativeProjectFileMIME(value string) bool {
	if value == "" {
		return true
	}
	if len(value) > 128 || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && strings.Contains(mediaType, "/")
}
