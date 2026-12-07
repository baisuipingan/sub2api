package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// NativeOperationPayloadService removes retained search and public-page content
// owned by a user. Billing and usage rows are stored separately and are untouched.
type NativeOperationPayloadService struct {
	search  *HaHaSearchService
	webRead *NativeWebReadService
}

func NewNativeOperationPayloadService(search *HaHaSearchService, webRead *NativeWebReadService) *NativeOperationPayloadService {
	return &NativeOperationPayloadService{search: search, webRead: webRead}
}

func (s *NativeOperationPayloadService) Purge(ctx context.Context, userID int64, operationID string) error {
	id, err := uuid.Parse(operationID)
	if userID <= 0 || err != nil || id == uuid.Nil || id.Version() != 4 || id.String() != operationID {
		return ErrWorkbenchInvalid
	}
	var failures []error
	if s.search != nil {
		if err := s.search.PurgeOperationForUser(ctx, userID, operationID); err != nil {
			failures = append(failures, err)
		}
	}
	if s.webRead != nil {
		if err := s.webRead.PurgeForUser(ctx, userID, operationID); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
