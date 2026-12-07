package service

import (
	"context"
	"errors"
)

type workbenchKeyRepository interface {
	EnsureWorkbenchKey(ctx context.Context, userID, groupID int64, value string) (key *APIKey, changed bool, err error)
}

func managedAgentGroupEligible(group *Group, groupID int64) bool {
	if group == nil || group.ID != groupID || !group.IsActive() || group.SubscriptionType != SubscriptionTypeStandard {
		return false
	}
	switch group.Platform {
	case PlatformOpenAI, PlatformComposite:
		return true
	default:
		return false
	}
}

func (s *APIKeyService) GetWorkbenchKey(ctx context.Context, userID, groupID int64) (*APIKey, error) {
	repo, ok := s.apiKeyRepo.(workbenchKeyRepository)
	if !ok {
		return nil, errors.New("workbench API key repository is not configured")
	}
	value, err := s.GenerateKey()
	if err != nil {
		return nil, err
	}
	key, changed, err := repo.EnsureWorkbenchKey(ctx, userID, groupID, value)
	if err != nil {
		return nil, err
	}
	if changed {
		s.InvalidateAuthCacheByKey(context.WithoutCancel(ctx), key.Key)
	}
	return key, nil
}
