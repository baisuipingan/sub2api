//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestParseSiteLogoDataURI(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02}
	pngURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	asset, ok := ParseSiteLogoDataURI(pngURI)
	require.True(t, ok)
	require.Equal(t, ".png", asset.Ext)
	require.Equal(t, "image/png", asset.ContentType)
	require.Len(t, asset.Hash, 12)
	require.Equal(t, pngBytes, asset.Data)
	require.Equal(t, "/api/v1/settings/public/logo/"+asset.Hash+".png", asset.URL)

	// 支持 JPEG 与 SVG，并拒绝非法 MIME 或非 base64 数据
	svgPayload := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	svgAsset, ok := ParseSiteLogoDataURI("DATA:image/svg+xml;charset=utf-8;base64," + svgPayload)
	require.True(t, ok)
	require.Equal(t, ".svg", svgAsset.Ext)
	require.Equal(t, "image/svg+xml", svgAsset.ContentType)

	_, badMime := ParseSiteLogoDataURI("data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>")))
	require.False(t, badMime)

	_, badBase64 := ParseSiteLogoDataURI("data:image/png;base64,!!!invalid!!!")
	require.False(t, badBase64)
}

func TestSettingService_GetPublicSettings_RewritesBase64SiteLogo(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x09}
	pngURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	svc := NewSettingService(&settingPublicRepoStub{
		values: map[string]string{
			SettingKeySiteLogo: pngURI,
		},
	}, &config.Config{})

	public, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(public.SiteLogo, "/api/v1/settings/public/logo/"))
	require.True(t, strings.HasSuffix(public.SiteLogo, ".png"))
	require.NotContains(t, public.SiteLogo, "data:image/")

	rawInjection, err := svc.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	injected, ok := rawInjection.(*PublicSettingsInjectionPayload)
	require.True(t, ok)
	require.Equal(t, public.SiteLogo, injected.SiteLogo)

	// 外链与相对路径保持原样透传
	require.Equal(t, "/logo.svg", ResolvePublicSiteLogoURL("/logo.svg"))
	require.Equal(t, "https://cdn.example.com/logo.png", ResolvePublicSiteLogoURL("https://cdn.example.com/logo.png"))
}
