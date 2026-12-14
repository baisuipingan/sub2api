-- 为站内公告与订阅套餐增加通用多语言译文 JSONB 列，
-- 缺失语言或字段时沿用主表原文（announcements.title/content、subscription_plans.name/description/features/product_name）。

ALTER TABLE announcements
    ADD COLUMN IF NOT EXISTS i18n JSONB NOT NULL DEFAULT '{}'::jsonb;

COMMENT ON COLUMN announcements.i18n IS
    '公告标题与正文的多语言译文：{"<locale>":{"title":string,"content":string}}；缺省语言回退 announcements.title / announcements.content';

ALTER TABLE subscription_plans
    ADD COLUMN IF NOT EXISTS i18n JSONB NOT NULL DEFAULT '{}'::jsonb;

COMMENT ON COLUMN subscription_plans.i18n IS
    '订阅套餐展示文案的多语言译文：{"<locale>":{"name":string,"description":string,"features":string,"product_name":string}}；缺省回退原字段';
