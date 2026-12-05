package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWorkbenchStatsIndexesMigration 确认工作台统计索引迁移仅作用于工作台自有表，
// 且全程采用不锁写的 CREATE INDEX CONCURRENTLY IF NOT EXISTS。
func TestWorkbenchStatsIndexesMigration(t *testing.T) {
	content, err := FS.ReadFile("hahacode_workbench_002_stats_indexes_notx.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS hahacode_browser_model_stats_created_at_idx ON hahacode_browser_model_operations (created_at DESC) INCLUDE (user_id, status)")
	require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS hahacode_search_stats_created_at_idx ON hahacode_search_operations (created_at DESC) INCLUDE (user_id, status)")
	require.NotContains(t, sql, "ON usage_logs")
	require.NotContains(t, sql, "ON api_keys")
	require.NotContains(t, sql, "ON accounts")
}
