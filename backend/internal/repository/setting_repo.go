package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// SetContentModerationConfig holds live group rows until the setting is written.
// Deletion takes FOR UPDATE on the group before cleaning this setting, so both
// operations follow the same lock order: groups, then settings.
func (r *settingRepository) SetContentModerationConfig(ctx context.Context, value string, groupIDs []int64) error {
	tx, err := r.client.Tx(ctx)
	if err != nil && !errors.Is(err, ent.ErrTxStarted) {
		return err
	}
	client := r.client
	if err == nil {
		defer func() { _ = tx.Rollback() }()
		client = tx.Client()
	}
	if err := lockLiveGroups(ctx, client, groupIDs); err != nil {
		return err
	}
	now := time.Now()
	if err := client.Setting.Create().SetKey(service.SettingKeyContentModerationConfig).
		SetValue(value).SetUpdatedAt(now).OnConflictColumns(setting.FieldKey).
		UpdateNewValues().Exec(ctx); err != nil {
		return err
	}
	if tx != nil {
		return tx.Commit()
	}
	return nil
}

type settingRepository struct {
	client *ent.Client
}

func NewSettingRepository(client *ent.Client) service.SettingRepository {
	return &settingRepository{client: client}
}

func (r *settingRepository) Get(ctx context.Context, key string) (*service.Setting, error) {
	m, err := r.client.Setting.Query().Where(setting.KeyEQ(key)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, service.ErrSettingNotFound
		}
		return nil, err
	}
	return &service.Setting{
		ID:        m.ID,
		Key:       m.Key,
		Value:     m.Value,
		UpdatedAt: m.UpdatedAt,
	}, nil
}

func (r *settingRepository) GetValue(ctx context.Context, key string) (string, error) {
	setting, err := r.Get(ctx, key)
	if err != nil {
		return "", err
	}
	return setting.Value, nil
}

func (r *settingRepository) Set(ctx context.Context, key, value string) error {
	now := time.Now()
	return r.client.Setting.
		Create().
		SetKey(key).
		SetValue(value).
		SetUpdatedAt(now).
		OnConflictColumns(setting.FieldKey).
		UpdateNewValues().
		Exec(ctx)
}

// Workbench policy writes and new run admission use the same advisory lock.
// The lock covers the first write too, when neither settings row may exist.
const workbenchPolicyLockID = int64(296988277446743117)

func (r *settingRepository) SaveWorkbenchConfig(ctx context.Context, value string, groupID int64, expectedCatalog string) (string, []string, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, workbenchPolicyLockID); err != nil {
		return "", nil, err
	}
	var catalog string
	if err := scanSingleRow(ctx, tx, `SELECT COALESCE((SELECT value FROM settings WHERE key=$1),'')`, []any{service.SettingKeyWorkbenchProfileCatalog}, &catalog); err != nil {
		return "", nil, err
	}
	if catalog != expectedCatalog {
		return "", nil, service.ErrWorkbenchProfileCatalogChanged
	}

	// Key issuance locks the same setting before reading the group or key.
	// Keep an explicitly selected policy during writes from older clients.
	var saved string
	err = scanSingleRow(ctx, tx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW())
		ON CONFLICT(key) DO UPDATE SET updated_at=EXCLUDED.updated_at,value=CASE
			WHEN EXCLUDED.value::jsonb ? 'output_limit_mode' THEN EXCLUDED.value
			WHEN NULLIF(settings.value,'')::jsonb ? 'output_limit_mode' THEN
				((EXCLUDED.value::jsonb - 'max_output_tokens') || jsonb_strip_nulls(jsonb_build_object(
					'output_limit_mode',settings.value::jsonb->'output_limit_mode',
					'max_output_tokens',settings.value::jsonb->'max_output_tokens')))::text
			WHEN EXCLUDED.value::jsonb ? 'max_output_tokens' THEN EXCLUDED.value
			WHEN NULLIF(settings.value,'')::jsonb ? 'max_output_tokens' THEN
				jsonb_set(EXCLUDED.value::jsonb,'{max_output_tokens}',settings.value::jsonb->'max_output_tokens')::text
			ELSE EXCLUDED.value
		END RETURNING value`, []any{service.SettingKeyWorkbenchConfig, value}, &saved)
	if err != nil {
		return "", nil, err
	}
	var cacheKeys []string
	if groupID > 0 {
		cacheKeys, err = rebindWorkbenchKeys(ctx, tx, groupID)
		if err != nil {
			return "", nil, err
		}
	}
	return saved, cacheKeys, tx.Commit()
}

func (r *settingRepository) SaveWorkbenchProfileCatalog(ctx context.Context, previous, next, configRevision string) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, workbenchPolicyLockID); err != nil {
		return err
	}
	var catalog, revision string
	if err := scanSingleRow(ctx, tx, `SELECT COALESCE((SELECT value FROM settings WHERE key=$1),''),
		COALESCE((SELECT encode(sha256(convert_to(NULLIF(value,''),'UTF8')),'hex') FROM settings WHERE key=$2),'')`,
		[]any{service.SettingKeyWorkbenchProfileCatalog, service.SettingKeyWorkbenchConfig}, &catalog, &revision); err != nil {
		return err
	}
	if catalog != previous || revision != configRevision {
		return service.ErrWorkbenchProfileCatalogChanged
	}
	if next == "" {
		if _, err := tx.Setting.Delete().Where(setting.KeyEQ(service.SettingKeyWorkbenchProfileCatalog)).Exec(ctx); err != nil {
			return err
		}
	} else if err := tx.Setting.Create().SetKey(service.SettingKeyWorkbenchProfileCatalog).SetValue(next).SetUpdatedAt(time.Now()).
		OnConflictColumns(setting.FieldKey).UpdateNewValues().Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func rebindWorkbenchKeys(ctx context.Context, tx *ent.Tx, groupID int64) ([]string, error) {
	var targetID int64
	err := scanSingleRow(ctx, tx, `SELECT id FROM groups
		WHERE id=$1 AND deleted_at IS NULL AND status='active'
		AND subscription_type='standard' AND platform IN ('openai','composite') FOR SHARE`, []any{groupID}, &targetID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrWorkbenchInvalid
	}
	if err != nil {
		return nil, err
	}
	// Binding records the configured group. Individual group permission is
	// checked when issuing a key or authorizing its use.
	rows, err := tx.QueryContext(ctx, `WITH moved_keys AS (
		SELECT id FROM api_keys
		WHERE purpose=$2 AND deleted_at IS NULL AND group_id IS DISTINCT FROM $1
		ORDER BY id FOR UPDATE
	)
	UPDATE api_keys k SET group_id=$1,updated_at=NOW()
	FROM moved_keys WHERE moved_keys.id=k.id
	RETURNING encode(sha256(convert_to(k.key,'UTF8')),'hex')`, targetID, service.APIKeyPurposeWorkbench)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var cacheKeys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		cacheKeys = append(cacheKeys, key)
	}
	return cacheKeys, rows.Err()
}

// ReplaceExistingAdminAPIKey 原子轮换仍存在的旧版管理员密钥。
// 受影响行数为零表示密钥已被删除或不存在，绝不能通过 upsert 重新创建。
func (r *settingRepository) ReplaceExistingAdminAPIKey(ctx context.Context, value string) (bool, error) {
	n, err := r.client.Setting.Update().
		Where(setting.KeyEQ(service.SettingKeyAdminAPIKey), setting.ValueNEQ("")).
		SetValue(value).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (r *settingRepository) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	if len(keys) == 0 {
		return map[string]string{}, nil
	}
	settings, err := r.client.Setting.Query().Where(setting.KeyIn(keys...)).All(ctx)
	if err != nil {
		return nil, err
	}

	result := make(map[string]string)
	for _, s := range settings {
		result[s.Key] = s.Value
	}
	return result, nil
}

func (r *settingRepository) SetMultiple(ctx context.Context, settings map[string]string) error {
	if len(settings) == 0 {
		return nil
	}

	now := time.Now()
	builders := make([]*ent.SettingCreate, 0, len(settings))
	for key, value := range settings {
		builders = append(builders, r.client.Setting.Create().SetKey(key).SetValue(value).SetUpdatedAt(now))
	}
	return r.client.Setting.
		CreateBulk(builders...).
		OnConflictColumns(setting.FieldKey).
		UpdateNewValues().
		Exec(ctx)
}

func (r *settingRepository) GetAll(ctx context.Context) (map[string]string, error) {
	settings, err := r.client.Setting.Query().All(ctx)
	if err != nil {
		return nil, err
	}

	result := make(map[string]string)
	for _, s := range settings {
		result[s.Key] = s.Value
	}
	return result, nil
}

func (r *settingRepository) Delete(ctx context.Context, key string) error {
	_, err := r.client.Setting.Delete().Where(setting.KeyEQ(key)).Exec(ctx)
	return err
}
