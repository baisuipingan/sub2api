package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWorkbenchImageProfilesResolveAndFamilyFallback(t *testing.T) {
	profiles := workbenchBuiltinImageProfiles()

	m26, pid26, match26 := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: "gpt-image-2.6-sunburst"}, profiles)
	require.Equal(t, "exact", match26)
	require.Equal(t, "gpt-image-2.6-sunburst", pid26)
	require.True(t, m26.SupportsEdit)
	require.True(t, m26.SupportsTransparent)
	require.False(t, m26.SupportsStreamingPartial)
	require.Equal(t, 0, m26.MaxPartialImages)
	require.True(t, m26.SupportsComplexity)
	require.True(t, m26.SupportsGIF)
	require.Contains(t, m26.Qualities, "xhigh")

	m25, pid25, match25 := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: "gpt-image-2.5-flare"}, profiles)
	require.Equal(t, "exact", match25)
	require.Equal(t, "gpt-image-2.5-flare", pid25)
	require.False(t, m25.SupportsComplexity)
	require.False(t, m25.SupportsGIF)

	m2, pid2, match2 := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: "gpt-image-2"}, profiles)
	require.Equal(t, "exact", match2)
	require.Equal(t, "gpt-image-2", pid2)
	require.False(t, m2.SupportsGIF)
	require.NotContains(t, m2.OutputFormats, "gif")

	// 未知未来代际 gpt-image-3 自动回退到 gpt-image-2 家族档案
	m3, pid3, match3 := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: "gpt-image-3"}, profiles)
	require.Equal(t, "family", match3)
	require.Equal(t, "gpt-image-2", pid3)
	require.True(t, m3.SupportsEdit)
	require.Equal(t, "gpt-image-3", m3.DisplayName)

	// Overrides 可限制或按需开启能力（如流式渐进显影）
	falseVal := false
	trueVal := true
	customSizes := []string{"auto", "1024x1024"}
	overridden, _, _ := resolveWorkbenchImageModel(WorkbenchImageModelConfig{
		ID:          "gpt-image-2.6-flare",
		DisplayName: "主视觉生图",
		ProfileOverrides: &WorkbenchImageProfileOverrides{
			SupportsTransparent:      &falseVal,
			SupportsStreamingPartial: &trueVal,
			Sizes:                    &customSizes,
		},
	}, profiles)
	require.Equal(t, "主视觉生图", overridden.DisplayName)
	require.False(t, overridden.SupportsTransparent)
	require.True(t, overridden.SupportsStreamingPartial)
	require.Equal(t, 3, overridden.MaxPartialImages)
	require.Equal(t, customSizes, overridden.Sizes)
}

func TestBuildOpenAIImageUpstreamPayload(t *testing.T) {
	profiles := workbenchBuiltinImageProfiles()
	trueVal := true
	m26Default, _, _ := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: "gpt-image-2.6-flare"}, profiles)
	m26Stream, _, _ := resolveWorkbenchImageModel(WorkbenchImageModelConfig{
		ID: "gpt-image-2.6-flare",
		ProfileOverrides: &WorkbenchImageProfileOverrides{
			SupportsStreamingPartial: &trueVal,
		},
	}, profiles)
	m1, _, _ := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: "gpt-image-1"}, profiles)

	// 默认不开启流式渐进显影时，即使传 Stream:true 也不下发 stream 字段
	_, defaultBody, defaultStreaming, err := BuildOpenAIImageUpstreamPayload(WorkbenchImageGenerateInput{
		Prompt: "默认非流式出图",
		N:      1,
		Stream: true,
	}, m26Default)
	require.NoError(t, err)
	require.False(t, defaultStreaming)
	require.False(t, gjson.GetBytes(defaultBody, "stream").Exists())

	// 显式开启流式显影后，文生图发送透明底 + 语义尺寸 landscape + 流式显影 + complexity
	ep, body, streaming, err := BuildOpenAIImageUpstreamPayload(WorkbenchImageGenerateInput{
		Prompt:                "一只可爱的赛博橘猫",
		Size:                  "landscape",
		Quality:               "high",
		Complexity:            "high",
		TransparentBackground: true,
		OutputFormat:          "jpeg", // 透明底会自动切回 png
		N:                     1,
		Stream:                true,
	}, m26Stream)
	require.NoError(t, err)
	require.Equal(t, "/v1/images/generations", ep)
	require.True(t, streaming)
	require.Equal(t, "gpt-image-2.6-flare", gjson.GetBytes(body, "model").String())
	require.Equal(t, "1536x1024", gjson.GetBytes(body, "size").String())
	require.Equal(t, "transparent", gjson.GetBytes(body, "background").String())
	require.Equal(t, "png", gjson.GetBytes(body, "output_format").String())
	require.Equal(t, "high", gjson.GetBytes(body, "complexity").String())
	require.True(t, gjson.GetBytes(body, "stream").Bool())
	require.EqualValues(t, 2, gjson.GetBytes(body, "partial_images").Int())

	// gpt-image-1 不支持 complexity，应安静裁剪不报 400
	_, body1, _, err := BuildOpenAIImageUpstreamPayload(WorkbenchImageGenerateInput{
		Prompt:     "test",
		Complexity: "high",
		N:          2,
		Stream:     true, // N > 1 时不走流式 partial
	}, m1)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(body1, "complexity").Exists())
	require.False(t, gjson.GetBytes(body1, "stream").Exists())

	// 改图路由：有参考图时自动走 /v1/images/edits 且附带 images，且 gif 自动回退为 png
	editEP, editBody, _, err := BuildOpenAIImageUpstreamPayload(WorkbenchImageGenerateInput{
		Prompt:          "把背景换成日落海边",
		InputFidelity:   "high",
		OutputFormat:    "gif",
		FrameCount:      9,
		ReferenceImages: []string{"data:image/png;base64,AA=="},
	}, m26Default)
	require.NoError(t, err)
	require.Equal(t, "/v1/images/edits", editEP)
	require.Equal(t, "high", gjson.GetBytes(editBody, "input_fidelity").String())
	require.Equal(t, "png", gjson.GetBytes(editBody, "output_format").String())
	require.False(t, gjson.GetBytes(editBody, "frame_count").Exists())
	require.Equal(t, "data:image/png;base64,AA==", gjson.GetBytes(editBody, "images.0.image_url").String())

	// gpt-image-2.6 原生 GIF 支持透传 frame_count 与 frame_duration_ms
	gifEP, gifBody, gifStreaming, err := BuildOpenAIImageUpstreamPayload(WorkbenchImageGenerateInput{
		Prompt:          "海星出拳循环动图",
		OutputFormat:    "gif",
		FrameCount:      9,
		FrameDurationMs: 200,
		Stream:          true,
	}, m26Stream)
	require.NoError(t, err)
	require.Equal(t, "/v1/images/generations", gifEP)
	require.False(t, gifStreaming)
	require.Equal(t, "gif", gjson.GetBytes(gifBody, "output_format").String())
	require.EqualValues(t, 9, gjson.GetBytes(gifBody, "frame_count").Int())
	require.EqualValues(t, 200, gjson.GetBytes(gifBody, "frame_duration_ms").Int())
	require.False(t, gjson.GetBytes(gifBody, "stream").Exists())
}

func TestWorkbenchAdminImageConfigValidationAndStatus(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{}}
	group := &Group{
		ID:                   7,
		Platform:             PlatformComposite,
		Status:               StatusActive,
		SubscriptionType:     SubscriptionTypeStandard,
		AllowImageGeneration: false,
	}
	groups := &workbenchGroupStub{group: group}
	agent := &OfficeAgentService{
		groups:  NewGroupService(groups, nil),
		catalog: &workbenchCatalogStub{models: []string{"gpt-6.2-sol", "gpt-image-2", "gpt-image-2.6-sunburst"}},
	}
	settings := NewSettingService(repo, nil)
	agent.settings = settings
	svc := NewWorkbenchAdminService(settings, agent, nil)

	cfg := WorkbenchConfig{
		ChatEnabled:          true,
		BrowserNativeEnabled: true,
		ImageEnabled:         true,
		AgentGroupID:         7,
		DefaultModelID:       "gpt-6.2-sol",
		Models:               []WorkbenchAgentModel{{ID: "gpt-6.2-sol"}},
		DefaultImageModelID:  "gpt-image-2.6-sunburst",
		ImageModels: []WorkbenchImageModelConfig{
			{ID: "gpt-image-2"},
			{ID: "gpt-image-2.6-sunburst"},
		},
	}

	// 分组未开启 AllowImageGeneration 时拒绝开启 image_enabled
	_, err := svc.UpdateConfig(ctx, cfg)
	require.ErrorIs(t, err, ErrWorkbenchImageGroupNotAllowed)

	// 开启分组允许生图后保存成功
	group.AllowImageGeneration = true
	saved, err := svc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	require.True(t, saved.ImageEnabled)
	require.Equal(t, "gpt-image-2.6-sunburst", saved.DefaultImageModelID)

	// ChatStatus 对用户侧下发生图模型与能力
	status, err := agent.ChatStatus(ctx)
	require.NoError(t, err)
	require.True(t, status.ImageEnabled)
	require.Equal(t, "gpt-image-2.6-sunburst", status.DefaultImageModel)
	require.Len(t, status.ImageModels, 2)
	require.True(t, status.ImageModels[1].SupportsComplexity)

	// AdminImageModelOptions 返回分组可用生图模型及权限标记
	adminOpts, err := agent.AdminImageModelOptions(ctx, 7)
	require.NoError(t, err)
	require.True(t, adminOpts.GroupAllowsImageGeneration)
	require.Len(t, adminOpts.Models, 2)
	require.NotEmpty(t, adminOpts.Profiles)
}
