package service

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	NativeProjectLimit           = 100
	NativeProjectMembershipLimit = 4096
	maxNativeProjectRevision     = 1<<53 - 1
)

var (
	ErrNativeProjectInvalid  = infraerrors.BadRequest("NATIVE_PROJECT_INVALID", "Invalid workbench project or membership")
	ErrNativeProjectNotFound = infraerrors.NotFound("NATIVE_PROJECT_NOT_FOUND", "Workbench project not found")
	ErrNativeProjectCapacity = infraerrors.New(413, "NATIVE_PROJECT_CAPACITY", "Workbench project or membership limit reached")
)

type NativeProject struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Revision     int64     `json:"revision"`
	FilesEnabled bool      `json:"files_enabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type NativeProjectMembership struct {
	ConversationID string  `json:"conversation_id"`
	ProjectID      *string `json:"project_id"`
	Revision       int64   `json:"revision"`
}

type NativeProjects struct {
	Projects    []NativeProject           `json:"projects"`
	Memberships []NativeProjectMembership `json:"memberships"`
}

type NativeProjectPut struct {
	Name             string
	ExpectedRevision int64
	FilesEnabled     bool
}

type NativeProjectMembershipPut struct {
	ProjectID        *string
	ExpectedRevision int64
}

type NativeProjectDelete struct {
	ExpectedRevision int64
	KeepFiles        bool
}

type NativeProjectDeletion struct {
	Deleted         bool     `json:"deleted"`
	ConversationIDs []string `json:"conversation_ids"`
	KeptFiles       bool     `json:"kept_files"`
}

type NativeProjectDeletePreview struct {
	Conversations  int `json:"conversations"`
	ProjectFiles   int `json:"project_files"`
	ExclusiveFiles int `json:"exclusive_files"`
}

type NativeProjectsRepository interface {
	ListNativeProjects(ctx context.Context, userID int64) (NativeProjects, error)
	PutNativeProject(ctx context.Context, userID int64, id string, input NativeProjectPut) (NativeProject, bool, error)
	DeleteNativeProject(ctx context.Context, userID int64, id string, input NativeProjectDelete) (NativeProjectDeletion, *NativeProject, error)
	GetNativeProjectDeletion(ctx context.Context, userID int64, id string) (NativeProjectDeletion, error)
	PreviewNativeProjectDeletion(ctx context.Context, userID int64, id string) (NativeProjectDeletePreview, error)
	PutNativeProjectMembership(ctx context.Context, userID int64, conversationID string, input NativeProjectMembershipPut) (NativeProjectMembership, bool, error)
}

type NativeProjectsService struct {
	repo NativeProjectsRepository
}

func NewNativeProjectsService(repo NativeProjectsRepository) *NativeProjectsService {
	return &NativeProjectsService{repo: repo}
}

func (s *NativeProjectsService) List(ctx context.Context, userID int64) (NativeProjects, error) {
	if userID <= 0 {
		return NativeProjects{}, ErrNativeProjectInvalid
	}
	return s.repo.ListNativeProjects(ctx, userID)
}

func (s *NativeProjectsService) Put(ctx context.Context, userID int64, id string, input NativeProjectPut) (NativeProject, bool, error) {
	if !utf8.ValidString(input.Name) || len(input.Name) > 512 {
		return NativeProject{}, false, ErrNativeProjectInvalid
	}
	input.Name = strings.Join(strings.Fields(input.Name), " ")
	if userID <= 0 || !validNativeConversationUUID(id) || !validNativeProjectRevision(input.ExpectedRevision) ||
		input.Name == "" || utf8.RuneCountInString(input.Name) > 80 || strings.ContainsFunc(input.Name, unicode.IsControl) {
		return NativeProject{}, false, ErrNativeProjectInvalid
	}
	return s.repo.PutNativeProject(ctx, userID, id, input)
}

func (s *NativeProjectsService) PutMembership(ctx context.Context, userID int64, conversationID string, input NativeProjectMembershipPut) (NativeProjectMembership, bool, error) {
	if userID <= 0 || !validNativeConversationUUID(conversationID) || !validNativeProjectRevision(input.ExpectedRevision) ||
		(input.ProjectID != nil && !validNativeConversationUUID(*input.ProjectID)) {
		return NativeProjectMembership{}, false, ErrNativeProjectInvalid
	}
	return s.repo.PutNativeProjectMembership(ctx, userID, conversationID, input)
}

func (s *NativeProjectsService) Delete(ctx context.Context, userID int64, id string, input NativeProjectDelete) (NativeProjectDeletion, *NativeProject, error) {
	if userID <= 0 || !validNativeConversationUUID(id) || !validNativeProjectRevision(input.ExpectedRevision) {
		return NativeProjectDeletion{}, nil, ErrNativeProjectInvalid
	}
	return s.repo.DeleteNativeProject(ctx, userID, id, input)
}

func (s *NativeProjectsService) GetDeletion(ctx context.Context, userID int64, id string) (NativeProjectDeletion, error) {
	if userID <= 0 || !validNativeConversationUUID(id) {
		return NativeProjectDeletion{}, ErrNativeProjectInvalid
	}
	return s.repo.GetNativeProjectDeletion(ctx, userID, id)
}

func (s *NativeProjectsService) DeletePreview(ctx context.Context, userID int64, id string) (NativeProjectDeletePreview, error) {
	if userID <= 0 || !validNativeConversationUUID(id) {
		return NativeProjectDeletePreview{}, ErrNativeProjectInvalid
	}
	return s.repo.PreviewNativeProjectDeletion(ctx, userID, id)
}

func validNativeProjectRevision(revision int64) bool {
	return revision >= 0 && revision < maxNativeProjectRevision
}
