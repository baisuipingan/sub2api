package service

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const NativeConversationSnapshotMaxBytes = 2 << 20

var (
	ErrNativeConversationNotFound          = infraerrors.NotFound("NATIVE_CONVERSATION_NOT_FOUND", "Native conversation not found")
	ErrNativeConversationInvalid           = infraerrors.BadRequest("NATIVE_CONVERSATION_INVALID", "Invalid native conversation snapshot")
	ErrNativeConversationConflict          = infraerrors.Conflict("NATIVE_CONVERSATION_CONFLICT", "Native conversation changed on another device")
	ErrNativeConversationOperationConflict = infraerrors.Conflict("NATIVE_CONVERSATION_OPERATION_CONFLICT", "This operation ID belongs to another conversation mutation")
	ErrNativeConversationCapacity          = infraerrors.New(413, "NATIVE_CONVERSATION_CAPACITY", "Native conversation history limit reached")
	ErrNativeConversationFileRevoked       = infraerrors.New(410, "FILE_REVOKED", "This file has been permanently removed")
	ErrNativeConversationForkFilesPending  = infraerrors.Conflict("NATIVE_CONVERSATION_FORK_FILES_PENDING", "Files at the selected turn are still syncing")
)

type NativeConversationMessage struct {
	ID        string    `json:"id"`
	TurnID    string    `json:"turn_id"`
	Role      string    `json:"role"`
	Text      string    `json:"text"`
	Model     string    `json:"model,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type NativeConversationCitation struct {
	Title   string `json:"title"`
	URL     string `json:"url,omitempty"`
	Snippet string `json:"snippet,omitempty"`
}

type NativeConversationFile struct {
	VersionID            string `json:"version_id"`
	State                string `json:"state"`
	ResourceID           string `json:"resource_id,omitempty"`
	CloudVersionID       string `json:"cloud_version_id,omitempty"`
	ParentVersionID      string `json:"parent_version_id,omitempty"`
	ParentLocalVersionID string `json:"parent_local_version_id,omitempty"`
	Name                 string `json:"name"`
	MIME                 string `json:"mime"`
	Bytes                int64  `json:"bytes,omitempty"`
	SHA256               string `json:"sha256,omitempty"`
	Source               string `json:"source,omitempty"`
}

type NativeConversationSnapshot struct {
	Version   int                          `json:"version"`
	Title     string                       `json:"title"`
	Messages  []NativeConversationMessage  `json:"messages"`
	Files     []NativeConversationFile     `json:"files"`
	Citations []NativeConversationCitation `json:"citations,omitempty"`
}

type NativeConversationRecord struct {
	ID              string                      `json:"id"`
	Title           string                      `json:"title"`
	Revision        int64                       `json:"revision"`
	HeadTurnID      string                      `json:"head_turn_id,omitempty"`
	ContextVersion  string                      `json:"context_version,omitempty"`
	SyncVersion     int                         `json:"sync_version,omitempty"`
	BranchFrom      string                      `json:"branch_from,omitempty"`
	Archived        bool                        `json:"archived,omitempty"`
	ArchiveRevision int64                       `json:"archive_revision,omitempty"`
	Pinned          bool                        `json:"pinned,omitempty"`
	PinRevision     int64                       `json:"pin_revision,omitempty"`
	PinnedAt        *time.Time                  `json:"pinned_at,omitempty"`
	Snapshot        *NativeConversationSnapshot `json:"snapshot,omitempty"`
	Deleted         bool                        `json:"deleted"`
	CreatedAt       time.Time                   `json:"created_at"`
	UpdatedAt       time.Time                   `json:"updated_at"`
}

type NativeConversationSyncRepository interface {
	Get(context.Context, int64, string) (NativeConversationRecord, error)
	List(context.Context, int64, string, int) ([]NativeConversationRecord, string, error)
	Put(context.Context, int64, string, int64, string, NativeConversationSnapshot) (NativeConversationRecord, bool, error)
	Delete(context.Context, int64, string, int64, ...bool) (NativeConversationRecord, bool, error)
}

type NativeConversationSyncService struct {
	repo NativeConversationSyncRepository
}

type NativeConversationArchive struct {
	Archived                *bool `json:"archived"`
	ExpectedArchiveRevision int64 `json:"expected_archive_revision"`
}

// NativeConversationPin 描述会话多端置顶与取消置顶请求载荷。
type NativeConversationPin struct {
	Pinned              *bool `json:"pinned"`
	ExpectedPinRevision int64 `json:"expected_pin_revision"`
}

type NativeConversationFork struct {
	OperationID string `json:"operation_id"`
	TurnID      string `json:"turn_id"`
}

type nativeConversationOrganizationRepository interface {
	ArchiveNativeConversation(context.Context, int64, string, NativeConversationArchive) (NativeConversationMutation, bool, error)
	ForkNativeConversation(context.Context, int64, string, NativeConversationFork) (NativeConversationMutation, bool, error)
}

type nativeConversationPinRepository interface {
	PinNativeConversation(context.Context, int64, string, NativeConversationPin) (NativeConversationMutation, bool, error)
}

func (s *NativeConversationSyncService) Archive(ctx context.Context, userID int64, id string, input NativeConversationArchive) (NativeConversationMutation, bool, error) {
	repo, ok := s.repo.(nativeConversationOrganizationRepository)
	if !ok || userID <= 0 || !validNativeConversationUUID(id) || input.Archived == nil || input.ExpectedArchiveRevision < 0 {
		return NativeConversationMutation{}, false, ErrNativeConversationInvalid
	}
	return repo.ArchiveNativeConversation(ctx, userID, id, input)
}

// Pin 校验置顶请求参数并将置顶或取消置顶操作提交给同步仓储。
func (s *NativeConversationSyncService) Pin(ctx context.Context, userID int64, id string, input NativeConversationPin) (NativeConversationMutation, bool, error) {
	repo, ok := s.repo.(nativeConversationPinRepository)
	if !ok || userID <= 0 || !validNativeConversationUUID(id) || input.Pinned == nil || input.ExpectedPinRevision < 0 {
		return NativeConversationMutation{}, false, ErrNativeConversationInvalid
	}
	return repo.PinNativeConversation(ctx, userID, id, input)
}

func (s *NativeConversationSyncService) Fork(ctx context.Context, userID int64, id string, input NativeConversationFork) (NativeConversationMutation, bool, error) {
	repo, ok := s.repo.(nativeConversationOrganizationRepository)
	if !ok || userID <= 0 || !validNativeConversationUUID(id) || !validNativeConversationUUID(input.OperationID) || !validNativeConversationUUID(input.TurnID) {
		return NativeConversationMutation{}, false, ErrNativeConversationInvalid
	}
	return repo.ForkNativeConversation(ctx, userID, id, input)
}

func NewNativeConversationSyncService(repo NativeConversationSyncRepository) *NativeConversationSyncService {
	return &NativeConversationSyncService{repo: repo}
}

func (s *NativeConversationSyncService) Get(ctx context.Context, userID int64, id string) (NativeConversationRecord, error) {
	return s.repo.Get(ctx, userID, id)
}

func (s *NativeConversationSyncService) List(ctx context.Context, userID int64, cursor string, limit int) ([]NativeConversationRecord, string, error) {
	return s.repo.List(ctx, userID, cursor, limit)
}

func (s *NativeConversationSyncService) Put(ctx context.Context, userID int64, id string, expectedRevision int64, branchFrom string, snapshot NativeConversationSnapshot) (NativeConversationRecord, bool, error) {
	if !validNativeConversationSnapshot(snapshot) {
		return NativeConversationRecord{}, false, ErrNativeConversationInvalid
	}
	return s.repo.Put(ctx, userID, id, expectedRevision, branchFrom, snapshot)
}

func (s *NativeConversationSyncService) Delete(ctx context.Context, userID int64, id string, expectedRevision int64, keepFiles ...bool) (NativeConversationRecord, bool, error) {
	return s.repo.Delete(ctx, userID, id, expectedRevision, keepFiles...)
}

func (s *NativeConversationSyncService) DeletePreview(ctx context.Context, userID int64, id string) (int, error) {
	if !validNativeConversationUUID(id) || userID <= 0 {
		return 0, ErrNativeConversationInvalid
	}
	repo, ok := s.repo.(interface {
		DeletePreview(context.Context, int64, string) (int, error)
	})
	if !ok {
		return 0, ErrNativeConversationInvalid
	}
	return repo.DeletePreview(ctx, userID, id)
}

func validNativeConversationSnapshot(snapshot NativeConversationSnapshot) bool {
	if snapshot.Version != 1 || len(snapshot.Messages) > 20_000 || len(snapshot.Files) > 64 || len(snapshot.Citations) > 200 ||
		len(snapshot.Title) == 0 || !utf8.ValidString(snapshot.Title) || utf8.RuneCountInString(snapshot.Title) > 200 || !json.Valid(mustNativeConversationJSON(snapshot)) {
		return false
	}
	for _, message := range snapshot.Messages {
		if (message.Role != "user" && message.Role != "assistant") || len(message.Text) > 128<<10 ||
			message.ID == "" || len(message.ID) > 64 || message.TurnID == "" || len(message.TurnID) > 64 || message.CreatedAt.IsZero() {
			return false
		}
	}
	for _, file := range snapshot.Files {
		if !validNativeConversationUUID(file.VersionID) || file.Name == "" || len(file.Name) > 255 || len(file.MIME) > 128 ||
			(file.State != "synced" && file.State != "local_unavailable" && file.State != "revoked") {
			return false
		}
		if file.State == "synced" && (!validNativeConversationUUID(file.ResourceID) || !validNativeConversationUUID(file.CloudVersionID) || !validNativeConversationHash(file.SHA256) || file.Bytes <= 0) {
			return false
		}
		if file.State == "local_unavailable" && (file.ResourceID != "" || file.CloudVersionID != "" || file.SHA256 != "") {
			return false
		}
		if file.State == "revoked" && (!optionalNativeUUID(file.ResourceID) || file.CloudVersionID != "" || file.SHA256 != "" || file.Bytes != 0) {
			return false
		}
	}
	for _, citation := range snapshot.Citations {
		if len(citation.Title) > 500 || !utf8.ValidString(citation.Title) || len(citation.URL) > 2048 || !utf8.ValidString(citation.URL) ||
			!validNativeText(citation.Snippet, 1440) {
			return false
		}
		if citation.URL != "" {
			parsed, err := url.Parse(citation.URL)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
				return false
			}
		}
	}
	return true
}

func validNativeConversationUUID(value string) bool {
	if len(value) != 36 || value != stringLower(value) {
		return false
	}
	id, err := uuid.Parse(value)
	return err == nil && id.Version() == 4 && id.String() == value
}

func validNativeConversationHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func stringLower(value string) string {
	return strings.ToLower(value)
}

func mustNativeConversationJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) > NativeConversationSnapshotMaxBytes {
		return nil
	}
	return encoded
}
