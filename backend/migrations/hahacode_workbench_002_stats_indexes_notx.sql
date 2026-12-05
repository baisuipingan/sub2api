-- 仅为工作台自有的模型调用与联网搜索记录表补充按时间倒序的覆盖索引，
-- 加速管理端 /admin/workbench/stats 聚合统计，不涉及任何 sub2api 网关核心表。
CREATE INDEX CONCURRENTLY IF NOT EXISTS hahacode_browser_model_stats_created_at_idx
    ON hahacode_browser_model_operations (created_at DESC)
    INCLUDE (user_id, status);

CREATE INDEX CONCURRENTLY IF NOT EXISTS hahacode_search_stats_created_at_idx
    ON hahacode_search_operations (created_at DESC)
    INCLUDE (user_id, status);
