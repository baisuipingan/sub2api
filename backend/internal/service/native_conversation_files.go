package service

import "context"

type NativeConversationFileReady struct {
	OperationID    string `json:"operation_id"`
	TurnID         string `json:"turn_id"`
	VersionID      string `json:"version_id"`
	ResourceID     string `json:"resource_id"`
	CloudVersionID string `json:"cloud_version_id"`
	SHA256         string `json:"sha256"`
	Bytes          int64  `json:"bytes"`
}

func (s *NativeConversationSyncService) FileReady(ctx context.Context, userID int64, id string, in NativeConversationFileReady) (NativeConversationMutation, error) {
	if !validNativeConversationUUID(in.OperationID) || !validNativeConversationUUID(in.TurnID) ||
		!validNativeConversationUUID(in.VersionID) || !validNativeConversationUUID(in.ResourceID) ||
		!validNativeConversationUUID(in.CloudVersionID) || !validNativeConversationHash(in.SHA256) || in.Bytes < 1 || in.Bytes > OfficeResourceMaxBytes {
		return NativeConversationMutation{}, ErrNativeConversationInvalid
	}
	repo, ok := s.repo.(interface {
		NativeConversationFileReady(context.Context, int64, string, NativeConversationFileReady) (NativeConversationMutation, error)
	})
	if !ok {
		return NativeConversationMutation{}, ErrNativeConversationInvalid
	}
	return repo.NativeConversationFileReady(ctx, userID, id, in)
}
