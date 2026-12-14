package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var contentI18nLocalePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

// CanonicalLocale 按 BCP 47 的惯用大小写书写语言代码：主语言小写，4 位文字代码首字母大写，
// 2 位地区代码大写，其余小写（zh-hant-tw -> zh-Hant-TW）；单字母扩展标记之后的部分全部小写。
// 只调整大小写，不校验代码是否合法。
func CanonicalLocale(locale string) string {
	subtags := strings.Split(locale, "-")
	extension := false
	for i, subtag := range subtags {
		subtag = strings.ToLower(subtag)
		switch {
		case i == 0 || extension:
		case len(subtag) == 1:
			extension = true
		case len(subtag) == 2:
			subtag = strings.ToUpper(subtag)
		case len(subtag) == 4:
			subtag = strings.ToUpper(subtag[:1]) + subtag[1:]
		}
		subtags[i] = subtag
	}
	return strings.Join(subtags, "-")
}

// ValidateAndCanonicalizeLocale 校验并规范化语言代码，不合法则返回错误描述。
func ValidateAndCanonicalizeLocale(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, "_", "-"))
	if !contentI18nLocalePattern.MatchString(trimmed) {
		return "", fmt.Errorf("invalid locale %q", raw)
	}
	return CanonicalLocale(trimmed), nil
}

// PreferredLanguage 取 Accept-Language 中权重最高的语言代码，权重相同取靠前者；
// 通配符 * 与 q=0 的条目不参与。
func PreferredLanguage(acceptLanguage string) string {
	best, bestQ := "", 0.0
	for _, part := range strings.Split(acceptLanguage, ",") {
		tag, params, _ := strings.Cut(part, ";")
		tag = strings.ReplaceAll(strings.TrimSpace(tag), "_", "-")
		if tag == "" || tag == "*" {
			continue
		}
		q := 1.0
		if value, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				continue
			}
			q = parsed
		}
		if q > bestQ {
			best, bestQ = tag, q
		}
	}
	return best
}

// LookupLocaleMap 先按完整语言代码匹配（zh-TW），再按主语言匹配（zh-CN -> zh），不区分大小写。
// 若历史数据中存在仅大小写不同的多个键，规范写法的键优先，其余按字典序取最小者，保证结果固定。
func LookupLocaleMap[T any](m map[string]T, tag string) (T, bool) {
	var zero T
	if tag == "" || len(m) == 0 {
		return zero, false
	}
	primary, _, _ := strings.Cut(tag, "-")
	for _, candidate := range []string{tag, primary} {
		candidate = CanonicalLocale(candidate)
		if value, ok := m[candidate]; ok {
			return value, true
		}
		matched := ""
		for locale := range m {
			if strings.EqualFold(locale, candidate) && (matched == "" || locale < matched) {
				matched = locale
			}
		}
		if matched != "" {
			return m[matched], true
		}
	}
	return zero, false
}

// LocalizedString 用于单字段（如站点副标题、联系方式、菜单名、媒体项标签）的多语言映射。
// 键为规范化后的语言代码（如 "en"、"zh"）；字段缺失或为空串时沿用默认原文。
type LocalizedString map[string]string

// Localize 根据 Accept-Language 返回对应语言译文；未命中或译文为空时返回 fallback。
func (m LocalizedString) Localize(acceptLanguage, fallback string) string {
	if val, ok := LookupLocaleMap(m, PreferredLanguage(acceptLanguage)); ok && val != "" {
		return val
	}
	return fallback
}

// NormalizeLocalizedString 清洗并校验多语言字符串映射：去除空白、剔除空译文、禁止规范化后重键；
// 当 maxRunes > 0 时校验最大字符长度。空映射返回 nil。
func NormalizeLocalizedString(in LocalizedString, maxRunes int) (LocalizedString, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(LocalizedString, len(in))
	for rawLocale, rawVal := range in {
		locale, err := ValidateAndCanonicalizeLocale(rawLocale)
		if err != nil {
			return nil, fmt.Errorf("invalid locale %q in i18n", rawLocale)
		}
		if _, dup := out[locale]; dup {
			return nil, fmt.Errorf("duplicate locale %q in i18n", locale)
		}
		val := strings.TrimSpace(rawVal)
		if val == "" {
			continue
		}
		if maxRunes > 0 && utf8.RuneCountInString(val) > maxRunes {
			return nil, fmt.Errorf("i18n value for locale %q must be at most %d characters", locale, maxRunes)
		}
		out[locale] = val
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// AnnouncementLocaleText 表示公告在某语言下的标题与正文译文。
type AnnouncementLocaleText struct {
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
}

// AnnouncementI18n 保存公告各界面语言译文，缺失语言或字段沿用默认 title / content。
type AnnouncementI18n map[string]AnnouncementLocaleText

// Localize 按请求首选语言返回本地化后的标题和正文。
func (m AnnouncementI18n) Localize(acceptLanguage, title, content string) (string, string) {
	text, ok := LookupLocaleMap(m, PreferredLanguage(acceptLanguage))
	if !ok {
		return title, content
	}
	if text.Title != "" {
		title = text.Title
	}
	if text.Content != "" {
		content = text.Content
	}
	return title, content
}

// NormalizeAnnouncementI18n 规范化并校验公告译文（标题不超过 200 字符）。
func NormalizeAnnouncementI18n(in AnnouncementI18n) (AnnouncementI18n, error) {
	if len(in) == 0 {
		return nil, nil
	}
	const maxTitleRunes = 200
	out := make(AnnouncementI18n, len(in))
	for rawLocale, rawText := range in {
		locale, err := ValidateAndCanonicalizeLocale(rawLocale)
		if err != nil {
			return nil, fmt.Errorf("invalid locale %q in announcement i18n", rawLocale)
		}
		if _, dup := out[locale]; dup {
			return nil, fmt.Errorf("duplicate locale %q in announcement i18n", locale)
		}
		title := strings.TrimSpace(rawText.Title)
		content := strings.TrimSpace(rawText.Content)
		if title == "" && content == "" {
			continue
		}
		if utf8.RuneCountInString(title) > maxTitleRunes {
			return nil, fmt.Errorf("i18n title for locale %q must be at most %d characters", locale, maxTitleRunes)
		}
		out[locale] = AnnouncementLocaleText{
			Title:   title,
			Content: content,
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// SubscriptionPlanLocaleText 表示订阅套餐在某语言下的名称、描述、特性与商品展示名译文。
type SubscriptionPlanLocaleText struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Features    string `json:"features,omitempty"`
	ProductName string `json:"product_name,omitempty"`
}

// SubscriptionPlanI18n 保存订阅套餐的多语言译文，缺失字段自动回退原值。
type SubscriptionPlanI18n map[string]SubscriptionPlanLocaleText

// Localize 按请求首选语言返回本地化后的套餐展示文案。
func (m SubscriptionPlanI18n) Localize(
	acceptLanguage, name, description, features, productName string,
) (string, string, string, string) {
	text, ok := LookupLocaleMap(m, PreferredLanguage(acceptLanguage))
	if !ok {
		return name, description, features, productName
	}
	if text.Name != "" {
		name = text.Name
	}
	if text.Description != "" {
		description = text.Description
	}
	if text.Features != "" {
		features = text.Features
	}
	if text.ProductName != "" {
		productName = text.ProductName
	}
	return name, description, features, productName
}

// NormalizeSubscriptionPlanI18n 规范化并校验订阅套餐译文（名称/商品名不超过 100 字符）。
func NormalizeSubscriptionPlanI18n(in SubscriptionPlanI18n) (SubscriptionPlanI18n, error) {
	if len(in) == 0 {
		return nil, nil
	}
	const maxPlanNameRunes = 100
	out := make(SubscriptionPlanI18n, len(in))
	for rawLocale, rawText := range in {
		locale, err := ValidateAndCanonicalizeLocale(rawLocale)
		if err != nil {
			return nil, fmt.Errorf("invalid locale %q in subscription plan i18n", rawLocale)
		}
		if _, dup := out[locale]; dup {
			return nil, fmt.Errorf("duplicate locale %q in subscription plan i18n", locale)
		}
		item := SubscriptionPlanLocaleText{
			Name:        strings.TrimSpace(rawText.Name),
			Description: strings.TrimSpace(rawText.Description),
			Features:    strings.TrimSpace(rawText.Features),
			ProductName: strings.TrimSpace(rawText.ProductName),
		}
		if item.Name == "" && item.Description == "" && item.Features == "" && item.ProductName == "" {
			continue
		}
		if utf8.RuneCountInString(item.Name) > maxPlanNameRunes {
			return nil, fmt.Errorf("i18n name for locale %q must be at most %d characters", locale, maxPlanNameRunes)
		}
		if utf8.RuneCountInString(item.ProductName) > maxPlanNameRunes {
			return nil, fmt.Errorf("i18n product_name for locale %q must be at most %d characters", locale, maxPlanNameRunes)
		}
		out[locale] = item
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// LoginAgreementLocaleText 表示登录/注册协议文档在某语言下的标题与 Markdown 正文译文。
type LoginAgreementLocaleText struct {
	Title     string `json:"title,omitempty"`
	ContentMD string `json:"content_md,omitempty"`
}

// LoginAgreementI18n 保存登录协议文档的多语言译文，缺失字段回退原值。
type LoginAgreementI18n map[string]LoginAgreementLocaleText

// Localize 按请求首选语言返回本地化后的协议标题与内容。
func (m LoginAgreementI18n) Localize(acceptLanguage, title, contentMD string) (string, string) {
	text, ok := LookupLocaleMap(m, PreferredLanguage(acceptLanguage))
	if !ok {
		return title, contentMD
	}
	if text.Title != "" {
		title = text.Title
	}
	if text.ContentMD != "" {
		contentMD = text.ContentMD
	}
	return title, contentMD
}

// NormalizeLoginAgreementI18n 规范化并清洗登录协议文档译文（过滤非法语言与空条，标题不超过 120 字符）。
func NormalizeLoginAgreementI18n(in LoginAgreementI18n) LoginAgreementI18n {
	if len(in) == 0 {
		return nil
	}
	const maxAgreementTitleRunes = 120
	out := make(LoginAgreementI18n, len(in))
	for rawLocale, rawText := range in {
		locale, err := ValidateAndCanonicalizeLocale(rawLocale)
		if err != nil {
			continue
		}
		title := strings.TrimSpace(rawText.Title)
		if utf8.RuneCountInString(title) > maxAgreementTitleRunes {
			title = string([]rune(title)[:maxAgreementTitleRunes])
		}
		contentMD := strings.TrimSpace(rawText.ContentMD)
		if title == "" && contentMD == "" {
			continue
		}
		out[locale] = LoginAgreementLocaleText{
			Title:     title,
			ContentMD: contentMD,
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
