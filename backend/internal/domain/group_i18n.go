package domain

// GroupLocaleText 是分组名称与描述在某个界面语言下的译文。
// 字段为空表示该语言沿用分组自身的 name/description。
type GroupLocaleText struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// GroupI18n 以界面语言代码（如 "en"、"zh"）为键保存分组展示文案的译文。
// 仅用于页面展示；分组的唯一性、搜索与各类日志仍以 name 为准。
type GroupI18n map[string]GroupLocaleText

// Localize 返回 name、description 在请求首选语言下的版本；该语言没有译文的字段保持原值。
// acceptLanguage 是 Accept-Language 请求头。只采用其中优先级最高的语言：原字段的语言
// 未知，退到次选语言的译文不一定比原字段更合适。
func (m GroupI18n) Localize(acceptLanguage, name, description string) (string, string) {
	text, ok := LookupLocaleMap(m, PreferredLanguage(acceptLanguage))
	if !ok {
		return name, description
	}
	if text.Name != "" {
		name = text.Name
	}
	if text.Description != "" {
		description = text.Description
	}
	return name, description
}

// LocalizeName 是只需要名称时的 Localize。
func (m GroupI18n) LocalizeName(acceptLanguage, name string) string {
	name, _ = m.Localize(acceptLanguage, name, "")
	return name
}
