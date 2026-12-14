package domain

import "testing"

func TestLocalizedStringAndNormalize(t *testing.T) {
	norm, err := NormalizeLocalizedString(LocalizedString{
		" en ": " AI Gateway ",
		"zh":   "   ",
	}, 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(norm) != 1 || norm["en"] != "AI Gateway" {
		t.Fatalf("normalized = %#v, want map[en:AI Gateway]", norm)
	}

	if got := norm.Localize("en-US", "模型网关"); got != "AI Gateway" {
		t.Fatalf("Localize(en-US) = %q, want AI Gateway", got)
	}
	if got := norm.Localize("zh-CN", "模型网关"); got != "模型网关" {
		t.Fatalf("Localize(zh-CN) = %q, want fallback 模型网关", got)
	}

	if _, err := NormalizeLocalizedString(LocalizedString{"invalid locale": "x"}, 50); err == nil {
		t.Fatal("expected error for invalid locale")
	}
	if _, err := NormalizeLocalizedString(LocalizedString{"en": "A", "EN": "B"}, 50); err == nil {
		t.Fatal("expected error for duplicate canonical locale")
	}
}

func TestAnnouncementI18n(t *testing.T) {
	norm, err := NormalizeAnnouncementI18n(AnnouncementI18n{
		"EN": {Title: " Maintenance Notice ", Content: " Scheduled tonight "},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	title, content := norm.Localize("en-GB", "维护公告", "今晚例行维护")
	if title != "Maintenance Notice" || content != "Scheduled tonight" {
		t.Fatalf("got (%q, %q)", title, content)
	}

	// 缺省语言严格回退原文，不误取英文
	titleZh, contentZh := norm.Localize("zh-CN,zh;q=0.9,en;q=0.8", "维护公告", "今晚例行维护")
	if titleZh != "维护公告" || contentZh != "今晚例行维护" {
		t.Fatalf("zh fallback got (%q, %q)", titleZh, contentZh)
	}
}

func TestSubscriptionPlanAndAgreementI18n(t *testing.T) {
	planI18n, err := NormalizeSubscriptionPlanI18n(SubscriptionPlanI18n{
		"en": {Name: "Pro Plan", Description: "High concurrency", Features: "Priority\nSLA"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n, d, f, p := planI18n.Localize("en", "专业版", "高并发", "优先", "原商品名")
	if n != "Pro Plan" || d != "High concurrency" || f != "Priority\nSLA" || p != "原商品名" {
		t.Fatalf("plan localize got (%q, %q, %q, %q)", n, d, f, p)
	}

	agr := NormalizeLoginAgreementI18n(LoginAgreementI18n{
		"en":  {Title: "Terms of Service", ContentMD: "# Terms"},
		"bad": {Title: ""},
	})
	at, ac := agr.Localize("en-US", "服务条款", "# 服务条款")
	if at != "Terms of Service" || ac != "# Terms" {
		t.Fatalf("agreement localize got (%q, %q)", at, ac)
	}
}
