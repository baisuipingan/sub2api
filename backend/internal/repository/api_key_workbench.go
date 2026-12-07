package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *apiKeyRepository) EnsureWorkbenchKey(ctx context.Context, userID, groupID int64, value string) (*service.APIKey, bool, error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return nil, false, errors.New("workbench key requires a database")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	var restricted bool
	if err := scanSingleRow(ctx, tx, `SELECT status, restrict_public_groups FROM users
		WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, []any{userID}, &status, &restricted); err != nil {
		return nil, false, err
	}
	if status != service.StatusActive {
		return nil, false, service.ErrInsufficientPerms
	}
	var raw string
	if err := scanSingleRow(ctx, tx, `SELECT value FROM settings WHERE key = $1 FOR SHARE`,
		[]any{service.SettingKeyWorkbenchConfig}, &raw); err != nil {
		return nil, false, err
	}
	var cfg service.WorkbenchConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil || !cfg.ChatEnabled || cfg.AgentGroupID != groupID {
		return nil, false, service.ErrOfficeRouteChanged
	}
	var exclusive bool
	var subscriptionType, platform string
	if err := scanSingleRow(ctx, tx, `SELECT status, is_exclusive, subscription_type, platform FROM groups
		WHERE id = $1 AND deleted_at IS NULL FOR SHARE`, []any{groupID}, &status, &exclusive, &subscriptionType, &platform); err != nil {
		return nil, false, err
	}
	if status != service.StatusActive || subscriptionType != service.SubscriptionTypeStandard ||
		(platform != service.PlatformOpenAI && platform != service.PlatformComposite) {
		return nil, false, service.ErrGroupNotAllowed
	}
	if exclusive || restricted {
		var allowedID int64
		err := scanSingleRow(ctx, tx, `SELECT user_id FROM user_allowed_groups
			WHERE user_id = $1 AND group_id = $2 FOR SHARE`, []any{userID, groupID}, &allowedID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, service.ErrGroupNotAllowed
		}
		if err != nil {
			return nil, false, err
		}
	}

	key := &service.APIKey{UserID: userID, Purpose: service.APIKeyPurposeWorkbench}
	err = scanSingleRow(ctx, tx, `SELECT id, key, group_id FROM api_keys
		WHERE user_id = $1 AND purpose = $2 AND deleted_at IS NULL FOR UPDATE`,
		[]any{userID, service.APIKeyPurposeWorkbench}, &key.ID, &key.Key, &key.GroupID)
	changed := false
	switch {
	case errors.Is(err, sql.ErrNoRows):
		err = tx.QueryRowContext(ctx, `INSERT INTO api_keys
			(user_id, key, name, group_id, status, quota, purpose, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, 0, $6, NOW(), NOW()) RETURNING id`,
			userID, value, "Agent专用", groupID, service.StatusActive, service.APIKeyPurposeWorkbench).Scan(&key.ID)
		key.Key, key.GroupID = value, &groupID
		changed = true
	case err == nil && (key.GroupID == nil || *key.GroupID != groupID):
		_, err = tx.ExecContext(ctx, `UPDATE api_keys SET group_id = $1, updated_at = NOW() WHERE id = $2`, groupID, key.ID)
		key.GroupID = &groupID
		changed = true
	}
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return key, changed, nil
}
