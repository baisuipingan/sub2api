package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"log/slog"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type OfficeResourcesService struct {
	repo               OfficeResourcesRepository
	settings           *PrivateFileStorageService
	factory            PrivateObjectStoreFactory
	ioSlots            chan struct{}
	lifecycle          sync.Mutex
	cancel             context.CancelFunc
	done               chan struct{}
	projectFileCleanup func(context.Context)
}

func NewOfficeResourcesService(repo OfficeResourcesRepository, settings *PrivateFileStorageService, factory PrivateObjectStoreFactory) *OfficeResourcesService {
	s := &OfficeResourcesService{repo: repo, settings: settings, factory: factory, ioSlots: make(chan struct{}, 2)}
	if settings != nil && repo != nil {
		settings.SetOfficeStorageUsage(repo.HasStorage)
	}
	return s
}
func ProvideOfficeResourcesService(repo OfficeResourcesRepository, settings *PrivateFileStorageService, factory PrivateObjectStoreFactory) *OfficeResourcesService {
	s := NewOfficeResourcesService(repo, settings, factory)
	s.Start()
	return s
}
func (s *OfficeResourcesService) Start() {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.Cleanup(ctx)
			}
		}
	}()
}
func (s *OfficeResourcesService) Stop() {
	if s == nil {
		return
	}
	s.lifecycle.Lock()
	cancel, done := s.cancel, s.done
	if cancel == nil {
		s.lifecycle.Unlock()
		return
	}
	cancel()
	s.lifecycle.Unlock()
	<-done
}
func (s *OfficeResourcesService) AcquireIO() (func(), error) {
	select {
	case s.ioSlots <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-s.ioSlots }) }, nil
	default:
		return nil, ErrOfficeCapacity
	}
}

func officeResourceHash(data []byte) string {
	v := sha256.Sum256(data)
	return hex.EncodeToString(v[:])
}

func (s *OfficeResourcesService) ResolveVersions(ctx context.Context, userID int64, ids []string) ([]OfficeResourceVersion, error) {
	return s.repo.ResolveVersions(ctx, userID, ids)
}
func (s *OfficeResourcesService) PinRunInputs(ctx context.Context, run OfficeRun) error {
	return s.repo.PinRunInputs(ctx, run)
}

func (s *OfficeResourcesService) List(ctx context.Context, userID int64, cursor string, limit int) ([]OfficeResource, string, error) {
	return s.repo.ListResources(ctx, userID, cursor, limit)
}

func (s *OfficeResourcesService) ListLibrary(ctx context.Context, userID int64, filter OfficeLibraryFilter) (OfficeLibraryPage, error) {
	filter.Query = strings.TrimSpace(filter.Query)
	if !validNativeText(filter.Query, 200) || (filter.Source != "" && filter.Source != "upload" && filter.Source != "generated") {
		return OfficeLibraryPage{}, ErrOfficeInvalid
	}
	switch filter.FileKind {
	case "", "document", "spreadsheet", "presentation", "image", "pdf", "text", "archive", "other":
		return s.repo.ListLibrary(ctx, userID, filter)
	default:
		return OfficeLibraryPage{}, ErrOfficeInvalid
	}
}

func (s *OfficeResourcesService) SetLibraryMembership(ctx context.Context, userID int64, versionID string, keep bool) (*OfficeResource, error) {
	return s.repo.SetLibraryMembership(ctx, userID, versionID, keep)
}

func (s *OfficeResourcesService) ListFileVersions(ctx context.Context, userID int64, id, cursor string, limit int) ([]OfficeResource, string, error) {
	return s.repo.ListFileVersions(ctx, userID, id, cursor, limit)
}

func (s *OfficeResourcesService) Delete(ctx context.Context, userID int64, id string) error {
	return s.repo.DeleteResource(ctx, userID, id)
}

func (s *OfficeResourcesService) PermanentlyDelete(ctx context.Context, userID int64, id, expectedVersionID string) error {
	return s.repo.PermanentlyDeleteResource(ctx, userID, id, expectedVersionID)
}

func (s *OfficeResourcesService) storage(ctx context.Context, endpoint, region, bucket string) (PrivateObjectStore, error) {
	if s.settings == nil || s.factory == nil {
		return nil, ErrOfficeStorageUnavailable
	}
	cfg, err := s.settings.PrivateOfficeStorageConfig(ctx)
	if err == nil && cfg.Endpoint == endpoint && cfg.Region == region && cfg.Bucket == bucket {
		return s.factory(ctx, cfg)
	}
	return nil, ErrOfficeStorageUnavailable
}

func (s *OfficeResourcesService) Access(ctx context.Context, userID int64, id string) (*OfficeResourceAccess, error) {
	return s.access(ctx, userID, id, "", true)
}

// AccessWithoutPrintPreview keeps the user's original file URL and safe previews
// such as local image thumbnails, but does not issue a new URL for a saved DOCX
// print-render PDF.
func (s *OfficeResourcesService) AccessWithoutPrintPreview(ctx context.Context, userID int64, id string) (*OfficeResourceAccess, error) {
	return s.access(ctx, userID, id, "", false)
}

func (s *OfficeResourcesService) access(ctx context.Context, userID int64, id, variant string, allowPrintPreview bool) (*OfficeResourceAccess, error) {
	v, err := s.repo.GetResourceVersion(ctx, userID, id, true)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	store, err := s.storage(ctx, v.Endpoint, v.Region, v.Bucket)
	if err != nil {
		return nil, err
	}
	printPreview := v.PreviewKey != "" && v.PreviewKey == workbenchPrintKey(v.ObjectKey)
	hasPreview := v.PreviewKey != "" && (!printPreview || allowPrintPreview)
	result := &OfficeResourceAccess{ExpiresAt: time.Now().Add(10 * time.Minute), PreviewKind: v.PreviewKind}
	if variant != "preview" || !hasPreview {
		result.URL, err = store.PresignGet(ctx, v.ObjectKey, 10*time.Minute)
		if err != nil {
			return nil, err
		}
	}
	if printPreview && !allowPrintPreview {
		result.PreviewKind = "unsupported"
	}
	result.CanRenderPrintPreview = strings.EqualFold(path.Ext(v.Name), ".docx") &&
		(v.PreviewKey == "" || printPreview) && allowPrintPreview
	if variant != "original" && hasPreview {
		result.PreviewURL, err = store.PresignGet(ctx, v.PreviewKey, 10*time.Minute)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func officeImagePreview(data []byte) ([]byte, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", ErrOfficeResourceType
	}
	release, err := acquirePrivateImageMemory(cfg.Width, cfg.Height)
	if err != nil {
		return nil, "", err
	}
	defer release()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", ErrOfficeResourceType
	}
	preview, _, _, mime, err := privateImageVariant(img, 1280)
	return preview, mime, err
}

func (s *OfficeResourcesService) Upload(ctx context.Context, userID int64, name string, data []byte, operationID string) (*OfficeResource, error) {
	return s.upload(ctx, userID, name, data, operationID, nil)
}

func (s *OfficeResourcesService) UploadNativeDelivery(ctx context.Context, userID int64, name string, data []byte, delivery NativeOfficeDelivery) (*OfficeResource, error) {
	if !validNativeConversationUUID(delivery.ConversationID) || !validNativeConversationUUID(delivery.TurnID) || !validNativeConversationUUID(delivery.LocalVersionID) {
		return nil, ErrOfficeInvalid
	}
	return s.upload(ctx, userID, name, data, delivery.ConversationID+"/"+delivery.TurnID+"/"+delivery.LocalVersionID, &delivery)
}

func (s *OfficeResourcesService) upload(ctx context.Context, userID int64, name string, data []byte, operationID string, delivery *NativeOfficeDelivery) (*OfficeResource, error) {
	mime, kind, err := validateOfficeFile(name, data)
	if err != nil {
		return nil, err
	}
	var preview []byte
	previewMIME := ""
	if kind == "image" {
		preview, previewMIME, err = officeImagePreview(data)
		if err != nil {
			return nil, err
		}
	}
	if operationID == "" {
		operationID = uuid.NewString()
	}
	if len(operationID) > 128 || strings.ContainsAny(operationID, "\n\r") {
		return nil, ErrOfficeInvalid
	}
	resource := OfficeResource{ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: userID, Name: name, MIME: mime, Bytes: int64(len(data)), SHA256: officeResourceHash(data), PreviewKind: kind, Source: "upload", PublicationID: "upload:" + officeResourceHash([]byte(operationID)), PreviewBytes: int64(len(preview)), PreviewMIME: previewMIME, PreviewSHA256: officeResourceHash(preview), Delivery: delivery}
	if delivery != nil {
		resource.PublicationID = "native-delivery:" + officeResourceHash([]byte(operationID))
	}
	return s.persistVersion(ctx, resource, nil, data, preview)
}

func (s *OfficeResourcesService) reserveVersion(ctx context.Context, in OfficeResource, lease *OfficeRunLease, preview bool) (*OfficeResource, error) {
	if s.settings == nil {
		return nil, ErrOfficeStorageUnavailable
	}
	cfg, release, err := s.settings.AcquireOfficeStorage(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	in.Endpoint, in.Region, in.Bucket = cfg.Endpoint, cfg.Region, cfg.Bucket
	in.ObjectKey = "workspace/v1/resources/" + in.VersionID + "/original"
	if preview {
		in.PreviewKey = "workspace/v1/resources/" + in.VersionID + "/preview"
	}
	return s.repo.ReserveVersion(ctx, in, lease)
}

func (s *OfficeResourcesService) persistVersion(ctx context.Context, in OfficeResource, lease *OfficeRunLease, data, preview []byte) (*OfficeResource, error) {
	// Bound the write starting before reservation so deletion can safely defer
	// cleanup of pending objects past any in-flight storage request.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	reserved, err := s.reserveVersion(ctx, in, lease, len(preview) > 0)
	if err != nil {
		return nil, err
	}
	if reserved.State == "ready" {
		return reserved, nil
	}
	store, err := s.storage(ctx, reserved.Endpoint, reserved.Region, reserved.Bucket)
	if err != nil {
		return nil, err
	}
	// Publish active documents as non-executable object responses. The
	// workbench renders its own isolated preview and downloads the original bytes.
	if reserved.MIME == "text/html" {
		writer, ok := store.(PrivateObjectAttachmentWriter)
		if !ok {
			return nil, ErrOfficeStorageUnavailable
		}
		err = writer.PutAttachment(ctx, reserved.ObjectKey, reserved.Name, data)
	} else {
		err = store.Put(ctx, reserved.ObjectKey, reserved.MIME, data)
	}
	if err != nil {
		return nil, err
	}
	if len(preview) > 0 {
		if err = store.Put(ctx, reserved.PreviewKey, reserved.PreviewMIME, preview); err != nil {
			return nil, err
		}
	}
	return s.repo.FinishVersion(ctx, in.UserID, reserved.VersionID, lease)
}

func (s *OfficeResourcesService) initialWorkspace(ctx context.Context, lease OfficeRunLease) (*OfficeWorkspace, error) {
	workspace := &OfficeWorkspace{Files: []OfficeWorkspaceFile{}}
	for _, ref := range lease.Run.InputResources {
		v, err := s.repo.GetResourceVersion(ctx, lease.Run.UserID, ref.VersionID, true)
		if err != nil {
			return nil, err
		}
		if v.ID != ref.ResourceID {
			return nil, ErrOfficeNotFound
		}
		store, err := s.storage(ctx, v.Endpoint, v.Region, v.Bucket)
		if err != nil {
			return nil, err
		}
		reader, ok := store.(PrivateObjectReader)
		if !ok {
			return nil, ErrOfficeStorageUnavailable
		}
		data, err := reader.Get(ctx, v.ObjectKey, OfficeResourceMaxBytes)
		if err != nil {
			return nil, err
		}
		if officeResourceHash(data) != v.SHA256 || int64(len(data)) != v.Bytes {
			return nil, ErrOfficeConflict
		}
		workspace.Files = append(workspace.Files, OfficeWorkspaceFile{Path: "uploads/" + v.VersionID + "/" + v.Name, Size: v.Bytes, SHA256: v.SHA256, MIME: v.MIME, ContentBase64: base64.StdEncoding.EncodeToString(data)})
	}
	if _, err := validateOfficeWorkspace(workspace.Files); err != nil {
		return nil, err
	}
	return workspace, nil
}

func (s *OfficeResourcesService) GetWorkspace(ctx context.Context, lease OfficeRunLease, version *int64) (*OfficeWorkspace, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	head, err := s.repo.LatestSnapshot(ctx, lease, 0)
	if err != nil && !errors.Is(err, ErrOfficeNotFound) {
		return nil, err
	}
	if version != nil && *version < 0 {
		return nil, ErrOfficeInvalid
	}
	if (version != nil && *version == 0) || head == nil {
		if version != nil && *version > 0 {
			return nil, ErrOfficeNotFound
		}
		initial, e := s.initialWorkspace(ctx, lease)
		if initial != nil && head != nil {
			initial.HeadVersion = head.Version
		}
		return initial, e
	}
	selected := head
	if version != nil && *version != head.Version {
		selected, err = s.repo.LatestSnapshot(ctx, lease, *version)
		if err != nil {
			return nil, err
		}
	}
	store, err := s.storage(ctx, selected.Endpoint, selected.Region, selected.Bucket)
	if err != nil {
		return nil, err
	}
	reader, ok := store.(PrivateObjectReader)
	if !ok {
		return nil, ErrOfficeStorageUnavailable
	}
	data, err := reader.Get(ctx, selected.ObjectKey, 40<<20)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != selected.Bytes || officeResourceHash(data) != selected.Hash {
		return nil, ErrOfficeConflict
	}
	var files []OfficeWorkspaceFile
	if json.Unmarshal(data, &files) != nil {
		return nil, ErrOfficeInvalid
	}
	if _, err = validateOfficeWorkspace(files); err != nil {
		return nil, err
	}
	return &OfficeWorkspace{Version: selected.Version, HeadVersion: head.Version, SnapshotID: selected.ID, Files: files}, nil
}

func (s *OfficeResourcesService) SaveWorkspace(ctx context.Context, lease OfficeRunLease, in OfficeWorkspaceSave) (*OfficeWorkspace, error) {
	if _, err := validateOfficeWorkspace(in.Files); err != nil {
		return nil, err
	}
	sort.Slice(in.Files, func(i, j int) bool { return in.Files[i].Path < in.Files[j].Path })
	data, err := json.Marshal(in.Files)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cfg, release, err := s.settings.AcquireOfficeStorage(ctx)
	if err != nil {
		return nil, err
	}
	candidate := OfficeSnapshot{ID: uuid.NewString(), UserID: lease.Run.UserID, RunID: lease.Run.ID, OperationID: in.OperationID, Hash: officeResourceHash(data), Bytes: int64(len(data)), Endpoint: cfg.Endpoint, Region: cfg.Region, Bucket: cfg.Bucket}
	candidate.ObjectKey = "workspace/v1/staging/" + lease.Run.ID + "/" + candidate.ID + ".json"
	reserved, err := s.repo.ReserveSnapshot(ctx, lease, candidate, in.ExpectedVersion)
	release()
	if err != nil {
		return nil, err
	}
	if reserved.State != "ready" {
		store, e := s.storage(ctx, reserved.Endpoint, reserved.Region, reserved.Bucket)
		if e != nil {
			return nil, e
		}
		if e = store.Put(ctx, reserved.ObjectKey, "application/json", data); e != nil {
			return nil, e
		}
		reserved, err = s.repo.FinishSnapshot(ctx, lease, reserved.ID)
		if err != nil {
			return nil, err
		}
	}
	head, err := s.repo.LatestSnapshot(ctx, lease, 0)
	if err != nil {
		return nil, err
	}
	return &OfficeWorkspace{Version: reserved.Version, HeadVersion: head.Version, SnapshotID: reserved.ID}, nil
}

func (s *OfficeResourcesService) PublishArtifact(ctx context.Context, lease OfficeRunLease, in OfficeArtifactPublish) (*OfficeResource, error) {
	if !strings.HasPrefix(in.Path, "output/") || !officeWorkspacePath(in.Path) || in.WorkspaceVersion < 1 {
		return nil, ErrOfficeInvalid
	}
	if in.PublicationID == "" || len(in.PublicationID) > 128 {
		return nil, ErrOfficeInvalid
	}
	workspace, err := s.GetWorkspace(ctx, lease, &in.WorkspaceVersion)
	if err != nil {
		return nil, err
	}
	files, err := validateOfficeWorkspace(workspace.Files)
	if err != nil {
		return nil, err
	}
	data, ok := files[in.Path]
	if !ok || int64(len(data)) != in.Size || officeResourceHash(data) != in.SHA256 {
		return nil, ErrOfficeInvalid
	}
	mime, kind, err := validateOfficeFile(path.Base(in.Path), data)
	if err != nil {
		return nil, err
	}
	if mime != in.MIME {
		return nil, ErrOfficeResourceType
	}
	var preview []byte
	previewMIME := ""
	if in.PreviewPath != "" {
		if !officeWorkspacePath(in.PreviewPath) {
			return nil, ErrOfficeInvalid
		}
		var exists bool
		preview, exists = files[in.PreviewPath]
		if !exists || len(preview) > 8<<20 {
			return nil, ErrOfficeInvalid
		}
		pm, pk, e := validateOfficeFile(path.Base(in.PreviewPath), preview)
		if e != nil || (pk != "image" && pk != "pdf") {
			return nil, ErrOfficeResourceType
		}
		previewMIME = pm
		kind = pk
	} else if kind == "image" {
		preview, previewMIME, err = officeImagePreview(data)
		if err != nil {
			return nil, err
		}
	}
	id := in.ResourceID
	if id == "" {
		id = uuid.NewString()
	}
	resource := OfficeResource{ID: id, VersionID: uuid.NewString(), UserID: lease.Run.UserID, RunID: lease.Run.ID, ParentVersionID: in.ParentVersionID, Name: path.Base(in.Path), MIME: mime, Bytes: in.Size, SHA256: in.SHA256, PreviewKind: kind, Source: "generated", PublicationID: "artifact:" + officeResourceHash([]byte(lease.Run.ID+":"+in.PublicationID)), PreviewBytes: int64(len(preview)), PreviewMIME: previewMIME, PreviewSHA256: officeResourceHash(preview)}
	return s.persistVersion(ctx, resource, &lease, data, preview)
}

func (s *OfficeResourcesService) bindProjectFileCleanup(cleanup func(context.Context)) {
	s.lifecycle.Lock()
	s.projectFileCleanup = cleanup
	s.lifecycle.Unlock()
}

func (s *OfficeResourcesService) Cleanup(ctx context.Context) {
	s.lifecycle.Lock()
	cleanProjectFiles := s.projectFileCleanup
	s.lifecycle.Unlock()
	if cleanProjectFiles != nil {
		cleanProjectFiles(ctx)
	}
	items, err := s.repo.ListCleanup(ctx, 50)
	if err != nil {
		slog.Warn("office resources cleanup metadata failed", "error", err)
		return
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		task, cancel := context.WithTimeout(ctx, 45*time.Second)
		store, e := s.storage(task, item.Endpoint, item.Region, item.Bucket)
		if e == nil {
			for _, key := range item.Keys {
				if !strings.HasPrefix(key, "workspace/v1/") {
					e = ErrOfficeInvalid
					break
				}
				if e = store.Delete(task, key); e != nil {
					break
				}
			}
		}
		if e == nil {
			e = s.repo.FinalizeCleanup(task, item)
		}
		cancel()
		if e != nil {
			slog.Warn("office resource cleanup deferred", "kind", item.Kind, "id", item.ID, "error", e)
		}
	}
}
