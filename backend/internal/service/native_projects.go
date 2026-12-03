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

type NativeProjectsRepository interface {
	ListNativeProjects(ctx context.Context, userID int64) (NativeProjects, error)
	PutNativeProject(ctx context.Context, userID int64, id string, input NativeProjectPut) (NativeProject, bool, error)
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

func validNativeProjectRevision(revision int64) bool {
	return revision >= 0 && revision < maxNativeProjectRevision
}
