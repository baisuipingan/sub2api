package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"sync"
)

// PublicSiteLogoAsset 描述可公开缓存的站点 Logo 二进制资源。
type PublicSiteLogoAsset struct {
	Hash        string // 解码后图片内容 SHA-256 前 12 位十六进制摘要
	Ext         string // 规范化扩展名（如 .png / .svg）
	ContentType string // 白名单响应 MIME 类型
	Data        []byte // 解码后的原始图片字节
	URL         string // 对外公开的可缓存静态路径，如 /api/v1/settings/public/logo/<hash>.png
}

const publicSiteLogoURLPrefix = "/api/v1/settings/public/logo/"

var allowedSiteLogoMimeTypes = map[string]struct {
	ext         string
	contentType string
}{
	"image/png":                {ext: ".png", contentType: "image/png"},
	"image/jpeg":               {ext: ".jpg", contentType: "image/jpeg"},
	"image/jpg":                {ext: ".jpg", contentType: "image/jpeg"},
	"image/webp":               {ext: ".webp", contentType: "image/webp"},
	"image/gif":                {ext: ".gif", contentType: "image/gif"},
	"image/x-icon":             {ext: ".ico", contentType: "image/x-icon"},
	"image/vnd.microsoft.icon": {ext: ".ico", contentType: "image/x-icon"},
	"image/avif":               {ext: ".avif", contentType: "image/avif"},
	"image/svg+xml":            {ext: ".svg", contentType: "image/svg+xml"},
}

// 缓存最近一次解析的 data URI，避免每次 /api/v1/settings/public 请求重复解码大体积 Base64。
var siteLogoParseCache struct {
	mu    sync.RWMutex
	raw   string
	ok    bool
	asset *PublicSiteLogoAsset
}

// ParseSiteLogoDataURI 解析并校验站点 Logo 的 Base64 Data URI。
// 仅放行图片白名单 MIME；解析成功返回不可变资产对象与 true，否则返回 nil, false。
func ParseSiteLogoDataURI(raw string) (*PublicSiteLogoAsset, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) < 16 {
		return nil, false
	}

	siteLogoParseCache.mu.RLock()
	if siteLogoParseCache.raw == trimmed {
		cachedAsset, cachedOK := siteLogoParseCache.asset, siteLogoParseCache.ok
		siteLogoParseCache.mu.RUnlock()
		return cachedAsset, cachedOK
	}
	siteLogoParseCache.mu.RUnlock()

	asset, ok := parseSiteLogoDataURIUncached(trimmed)

	siteLogoParseCache.mu.Lock()
	siteLogoParseCache.raw = trimmed
	siteLogoParseCache.asset = asset
	siteLogoParseCache.ok = ok
	siteLogoParseCache.mu.Unlock()

	return asset, ok
}

func parseSiteLogoDataURIUncached(trimmed string) (*PublicSiteLogoAsset, bool) {
	if len(trimmed) < 5 || !strings.EqualFold(trimmed[:5], "data:") {
		return nil, false
	}
	rest := trimmed[5:]
	commaIdx := strings.IndexByte(rest, ',')
	if commaIdx <= 0 {
		return nil, false
	}

	meta := rest[:commaIdx]
	payload := rest[commaIdx+1:]
	parts := strings.Split(meta, ";")
	mimeType := strings.ToLower(strings.TrimSpace(parts[0]))
	spec, allowed := allowedSiteLogoMimeTypes[mimeType]
	if !allowed {
		return nil, false
	}

	isBase64 := false
	for _, param := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(param), "base64") {
			isBase64 = true
			break
		}
	}
	if !isBase64 {
		return nil, false
	}

	cleanedPayload := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, payload)
	if cleanedPayload == "" {
		return nil, false
	}

	decoded, err := base64.StdEncoding.DecodeString(cleanedPayload)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleanedPayload, "="))
		if err != nil {
			return nil, false
		}
	}
	if len(decoded) == 0 {
		return nil, false
	}

	sum := sha256.Sum256(decoded)
	hash := hex.EncodeToString(sum[:6]) // 取 12 位十六进制摘要已足够唯一标识站点 Logo
	return &PublicSiteLogoAsset{
		Hash:        hash,
		Ext:         spec.ext,
		ContentType: spec.contentType,
		Data:        decoded,
		URL:         publicSiteLogoURLPrefix + hash + spec.ext,
	}, true
}

// ResolvePublicSiteLogoURL 将公开配置中的 Base64 Data URI 替换为可缓存的带哈希路径；
// 外部 HTTPS URL、相对路径或非法/非 Base64 值保持原样透传，不影响既有行为。
func ResolvePublicSiteLogoURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if asset, ok := ParseSiteLogoDataURI(trimmed); ok {
		return asset.URL
	}
	return trimmed
}

// GetPublicSiteLogo 从系统设置中读取当前站点 Logo 的二进制资产（仅限 Base64 Data URI）。
func (s *SettingService) GetPublicSiteLogo(ctx context.Context) (*PublicSiteLogoAsset, error) {
	if s == nil || s.settingRepo == nil {
		return nil, nil
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeySiteLogo})
	if err != nil {
		return nil, err
	}
	asset, ok := ParseSiteLogoDataURI(values[SettingKeySiteLogo])
	if !ok {
		return nil, nil
	}
	return asset, nil
}
