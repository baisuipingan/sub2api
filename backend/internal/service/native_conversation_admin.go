package service

import "context"

type NativeConversationAdminEntry struct {
	NativeConversationRecord
	UserID    int64  `json:"user_id"`
	UserEmail string `json:"user_email"`
	UserName  string `json:"user_name"`
}

type NativeConversationAdminList struct {
	Items      []NativeConversationAdminEntry `json:"items"`
	NextCursor string                         `json:"next_cursor,omitempty"`
}

type NativeConversationAdminUsage struct {
	OperationID      string   `json:"operation_id"`
	RequestID        string   `json:"request_id"`
	Kind             string   `json:"kind"`
	Status           string   `json:"status"`
	InputTokens      int      `json:"input_tokens"`
	OutputTokens     int      `json:"output_tokens"`
	CacheReadTokens  int      `json:"cache_read_tokens"`
	CacheWriteTokens int      `json:"cache_write_tokens"`
	CostUSD          *float64 `json:"cost_usd,omitempty"`
	DurationMS       *int     `json:"duration_ms,omitempty"`
}

type NativeConversationAdminDetail struct {
	Entry          NativeConversationAdminEntry              `json:"entry"`
	Turns          []NativeConversationTurn                  `json:"turns"`
	LegacySnapshot *NativeConversationSnapshot               `json:"legacy_snapshot,omitempty"`
	PreviousBefore int64                                     `json:"previous_before_revision,omitempty"`
	Usage          map[string][]NativeConversationAdminUsage `json:"usage"`
}

type nativeConversationAdminRepository interface {
	ListNativeConversationAdmin(context.Context, int64, string, int) (NativeConversationAdminList, error)
	NativeConversationAdminDetail(context.Context, int64, string, int64) (NativeConversationAdminDetail, error)
}

func (s *NativeConversationSyncService) AdminList(ctx context.Context, userID int64, cursor string, limit int) (NativeConversationAdminList, error) {
	repo, ok := s.repo.(nativeConversationAdminRepository)
	if !ok {
		return NativeConversationAdminList{}, ErrNativeConversationInvalid
	}
	return repo.ListNativeConversationAdmin(ctx, userID, cursor, limit)
}

func (s *NativeConversationSyncService) AdminDetail(ctx context.Context, userID int64, id string, before int64) (NativeConversationAdminDetail, error) {
	repo, ok := s.repo.(nativeConversationAdminRepository)
	if !ok {
		return NativeConversationAdminDetail{}, ErrNativeConversationInvalid
	}
	return repo.NativeConversationAdminDetail(ctx, userID, id, before)
}
