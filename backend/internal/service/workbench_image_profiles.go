package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const workbenchImageDefaultMaxReferenceImages = 5

// WorkbenchImageModelProfile 描述某一生图模型的官方能力档案，用于自动适配不同代际型号的参数差异。
type WorkbenchImageModelProfile struct {
	ID                       string   `json:"id"`
	DisplayName              string   `json:"display_name"`
	Aliases                  []string `json:"aliases,omitempty"`
	Protocol                 string   `json:"protocol"`
	SupportsEdit             bool     `json:"supports_edit"`
	MaxReferenceImages       int      `json:"max_reference_images"`
	SupportsTransparent      bool     `json:"supports_transparent"`
	SupportsStreamingPartial bool     `json:"supports_streaming_partial"`
	MaxPartialImages         int      `json:"max_partial_images"`
	SupportsInputFidelity    bool     `json:"supports_input_fidelity"`
	SupportsComplexity       bool     `json:"supports_complexity"`
	SupportsGIF              bool     `json:"supports_gif"`
	Sizes                    []string `json:"sizes"`
	Qualities                []string `json:"qualities"`
	Complexities             []string `json:"complexities,omitempty"`
	OutputFormats            []string `json:"output_formats"`
	DefaultSize              string   `json:"default_size"`
	DefaultQuality           string   `json:"default_quality"`
	DefaultOutputFormat      string   `json:"default_output_format"`
}

// WorkbenchImageProfileOverrides 允许管理员针对单个生图模型微调或限制其对外暴露的能力参数。
type WorkbenchImageProfileOverrides struct {
	SupportsEdit             *bool     `json:"supports_edit,omitempty"`
	MaxReferenceImages       *int      `json:"max_reference_images,omitempty"`
	SupportsTransparent      *bool     `json:"supports_transparent,omitempty"`
	SupportsStreamingPartial *bool     `json:"supports_streaming_partial,omitempty"`
	SupportsComplexity       *bool     `json:"supports_complexity,omitempty"`
	SupportsGIF              *bool     `json:"supports_gif,omitempty"`
	Sizes                    *[]string `json:"sizes,omitempty"`
	Qualities                *[]string `json:"qualities,omitempty"`
	Complexities             *[]string `json:"complexities,omitempty"`
	OutputFormats            *[]string `json:"output_formats,omitempty"`
}

// WorkbenchImageModelConfig 为管理员在工作台配置中勾选并持久化的单个生图模型配置项。
type WorkbenchImageModelConfig struct {
	ID               string                          `json:"id"`
	DisplayName      string                          `json:"display_name,omitempty"`
	ProfileID        string                          `json:"profile_id,omitempty"`
	DefaultQuality   string                          `json:"default_quality,omitempty"`
	DefaultSize      string                          `json:"default_size,omitempty"`
	ProfileOverrides *WorkbenchImageProfileOverrides `json:"profile_overrides,omitempty"`
}

// WorkbenchImageModel 为下发给前端用户态的生效生图模型能力视图。
type WorkbenchImageModel struct {
	ID                       string   `json:"id"`
	DisplayName              string   `json:"display_name"`
	Protocol                 string   `json:"protocol"`
	SupportsEdit             bool     `json:"supports_edit"`
	MaxReferenceImages       int      `json:"max_reference_images"`
	SupportsTransparent      bool     `json:"supports_transparent"`
	SupportsStreamingPartial bool     `json:"supports_streaming_partial"`
	MaxPartialImages         int      `json:"max_partial_images"`
	SupportsInputFidelity    bool     `json:"supports_input_fidelity"`
	SupportsComplexity       bool     `json:"supports_complexity"`
	SupportsGIF              bool     `json:"supports_gif"`
	Sizes                    []string `json:"sizes"`
	Qualities                []string `json:"qualities"`
	Complexities             []string `json:"complexities,omitempty"`
	OutputFormats            []string `json:"output_formats"`
	DefaultSize              string   `json:"default_size"`
	DefaultQuality           string   `json:"default_quality"`
	DefaultOutputFormat      string   `json:"default_output_format"`
}

// WorkbenchAdminImageModel 为管理端模型列表返回的生图模型条目，附带档案匹配来源。
type WorkbenchAdminImageModel struct {
	WorkbenchImageModel
	ProfileID    string `json:"profile_id,omitempty"`
	ProfileMatch string `json:"profile_match,omitempty"`
}

// WorkbenchAdminImageModelOptions 为管理端拉取分组内可用生图模型及官方能力档案的响应体。
type WorkbenchAdminImageModelOptions struct {
	GroupAllowsImageGeneration bool                         `json:"group_allows_image_generation"`
	Models                     []WorkbenchAdminImageModel   `json:"models"`
	Profiles                   []WorkbenchImageModelProfile `json:"profiles"`
}

// WorkbenchImageGenerateInput 描述前端生图工具传入的统一语义参数。
type WorkbenchImageGenerateInput struct {
	Prompt                string
	Model                 string
	Size                  string
	Quality               string
	Complexity            string
	FrameCount            int
	FrameDurationMs       int
	TransparentBackground bool
	OutputFormat          string
	InputFidelity         string
	N                     int
	Stream                bool
	ReferenceImages       []string
}

var (
	ErrWorkbenchImageGroupNotAllowed = infraerrors.BadRequest(
		"WORKBENCH_IMAGE_GROUP_NOT_ALLOWED",
		"当前工作台分组尚未开启图像生成（AllowImageGeneration）权限",
	)
	ErrWorkbenchImageModelUnavailable = infraerrors.BadRequest(
		"WORKBENCH_IMAGE_MODEL_UNAVAILABLE",
		"所选生图模型在当前工作台分组中不可用",
	)
	ErrWorkbenchImageInvalid = infraerrors.BadRequest(
		"WORKBENCH_IMAGE_INVALID",
		"生图请求参数或模型能力配置不合法",
	)
)

// workbenchBuiltinImageProfiles 返回系统内置的官方生图模型能力档案。
func workbenchBuiltinImageProfiles() []WorkbenchImageModelProfile {
	baseSizes := []string{"auto", "1024x1024", "1536x1024", "1024x1536"}
	hdSizes := []string{"auto", "1024x1024", "1536x1024", "1024x1536", "2048x1152", "1152x2048"}
	baseQualities := []string{"auto", "low", "medium", "high"}
	proQualities := []string{"auto", "low", "medium", "high", "xhigh"}
	baseFormats := []string{"png", "webp", "jpeg"}
	v2Formats := []string{"png", "webp", "jpeg", "gif"}
	complexities := []string{"low", "medium", "high"}

	return []WorkbenchImageModelProfile{
		{
			ID:                       "gpt-image-1",
			DisplayName:              "GPT Image 1",
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       false,
			SupportsGIF:              false,
			Sizes:                    slices.Clone(baseSizes),
			Qualities:                slices.Clone(baseQualities),
			OutputFormats:            slices.Clone(baseFormats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
		{
			ID:                       "gpt-image-1.5",
			DisplayName:              "GPT Image 1.5",
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       false,
			SupportsGIF:              false,
			Sizes:                    slices.Clone(baseSizes),
			Qualities:                slices.Clone(baseQualities),
			OutputFormats:            slices.Clone(baseFormats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
		{
			ID:                       "gpt-image-2",
			DisplayName:              "GPT Image 2",
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       false,
			SupportsGIF:              false,
			Sizes:                    slices.Clone(hdSizes),
			Qualities:                slices.Clone(baseQualities),
			OutputFormats:            slices.Clone(baseFormats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
		{
			ID:                       "gpt-image-2.5-flare",
			DisplayName:              "GPT Image 2.5 Flare",
			Aliases:                  []string{"gpt-image-2.5"},
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       false,
			SupportsGIF:              false,
			Sizes:                    slices.Clone(hdSizes),
			Qualities:                slices.Clone(proQualities),
			OutputFormats:            slices.Clone(baseFormats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
		{
			ID:                       "gpt-image-2.5-sunburst",
			DisplayName:              "GPT Image 2.5 Sunburst",
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       false,
			SupportsGIF:              false,
			Sizes:                    slices.Clone(hdSizes),
			Qualities:                slices.Clone(proQualities),
			OutputFormats:            slices.Clone(baseFormats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
		{
			ID:                       "gpt-image-2.6-flare",
			DisplayName:              "GPT Image 2.6 Flare",
			Aliases:                  []string{"gpt-image-2.6"},
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       true,
			SupportsGIF:              true,
			Sizes:                    slices.Clone(hdSizes),
			Qualities:                slices.Clone(proQualities),
			Complexities:             slices.Clone(complexities),
			OutputFormats:            slices.Clone(v2Formats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
		{
			ID:                       "gpt-image-2.6-sunburst",
			DisplayName:              "GPT Image 2.6 Sunburst",
			Protocol:                 "openai_images",
			SupportsEdit:             true,
			MaxReferenceImages:       workbenchImageDefaultMaxReferenceImages,
			SupportsTransparent:      true,
			SupportsStreamingPartial: false,
			MaxPartialImages:         3,
			SupportsInputFidelity:    true,
			SupportsComplexity:       true,
			SupportsGIF:              true,
			Sizes:                    slices.Clone(hdSizes),
			Qualities:                slices.Clone(proQualities),
			Complexities:             slices.Clone(complexities),
			OutputFormats:            slices.Clone(v2Formats),
			DefaultSize:              "auto",
			DefaultQuality:           "medium",
			DefaultOutputFormat:      "png",
		},
	}
}

// isWorkbenchImageModelID 判断模型 ID 是否属于工作台支持的原生图像生成模型。
func isWorkbenchImageModelID(id string) bool {
	return isOpenAIImageGenerationModel(id)
}

func findWorkbenchImageProfile(id string, profiles []WorkbenchImageModelProfile) *WorkbenchImageModelProfile {
	normalized := strings.ToLower(strings.TrimSpace(id))
	if normalized == "" {
		return nil
	}
	for i := range profiles {
		p := &profiles[i]
		if strings.EqualFold(p.ID, normalized) || slices.ContainsFunc(p.Aliases, func(a string) bool {
			return strings.EqualFold(a, normalized)
		}) {
			return p
		}
	}
	return nil
}

func resolveWorkbenchImageProfile(cfg WorkbenchImageModelConfig, profiles []WorkbenchImageModelProfile) (*WorkbenchImageModelProfile, string) {
	if p := findWorkbenchImageProfile(cfg.ID, profiles); p != nil {
		return p, "exact"
	}
	if cfg.ProfileID != "" {
		if p := findWorkbenchImageProfile(cfg.ProfileID, profiles); p != nil {
			return p, "manual"
		}
	}
	// 对未来新增的 gpt-image-* 家族模型自动回退到最通用的 gpt-image-2 档案，保证开箱可用。
	if IsGPTImageGenerationModel(cfg.ID) {
		if p := findWorkbenchImageProfile("gpt-image-2", profiles); p != nil {
			return p, "family"
		}
	}
	return nil, "fallback"
}

func defaultFallbackImageModel(cfg WorkbenchImageModelConfig) WorkbenchImageModel {
	displayName := cfg.ID
	if cfg.DisplayName != "" && validWorkbenchLabel(cfg.DisplayName, 128) {
		displayName = cfg.DisplayName
	}
	return WorkbenchImageModel{
		ID:                       cfg.ID,
		DisplayName:              displayName,
		Protocol:                 "openai_images",
		SupportsEdit:             false,
		MaxReferenceImages:       0,
		SupportsTransparent:      false,
		SupportsStreamingPartial: false,
		MaxPartialImages:         0,
		SupportsInputFidelity:    false,
		SupportsComplexity:       false,
		SupportsGIF:              false,
		Sizes:                    []string{"auto", "1024x1024", "1536x1024", "1024x1536"},
		Qualities:                []string{"auto", "medium", "high"},
		OutputFormats:            []string{"png", "webp", "jpeg"},
		DefaultSize:              "auto",
		DefaultQuality:           "medium",
		DefaultOutputFormat:      "png",
	}
}

// ResolveImageModel 供 handler 等外部包根据当前工作台配置解析出目标生图模型的生效能力。
func (c *WorkbenchConfig) ResolveImageModel(item WorkbenchImageModelConfig) WorkbenchImageModel {
	resolved, _, _ := resolveWorkbenchImageModel(item, workbenchBuiltinImageProfiles())
	return resolved
}

// resolveWorkbenchImageModel 将管理员配置项与官方档案及覆盖规则合并，产出最终生效的生图模型描述。
func resolveWorkbenchImageModel(cfg WorkbenchImageModelConfig, profiles []WorkbenchImageModelProfile) (WorkbenchImageModel, string, string) {
	profile, match := resolveWorkbenchImageProfile(cfg, profiles)
	var out WorkbenchImageModel
	var profileID string
	if profile == nil {
		out = defaultFallbackImageModel(cfg)
	} else {
		profileID = profile.ID
		displayName := cfg.ID
		if match == "exact" && profile.DisplayName != "" {
			displayName = profile.DisplayName
		}
		if cfg.DisplayName != "" && validWorkbenchLabel(cfg.DisplayName, 128) {
			displayName = cfg.DisplayName
		}
		out = WorkbenchImageModel{
			ID:                       cfg.ID,
			DisplayName:              displayName,
			Protocol:                 profile.Protocol,
			SupportsEdit:             profile.SupportsEdit,
			MaxReferenceImages:       profile.MaxReferenceImages,
			SupportsTransparent:      profile.SupportsTransparent,
			SupportsStreamingPartial: profile.SupportsStreamingPartial,
			MaxPartialImages:         profile.MaxPartialImages,
			SupportsInputFidelity:    profile.SupportsInputFidelity,
			SupportsComplexity:       profile.SupportsComplexity,
			SupportsGIF:              profile.SupportsGIF,
			Sizes:                    slices.Clone(profile.Sizes),
			Qualities:                slices.Clone(profile.Qualities),
			Complexities:             slices.Clone(profile.Complexities),
			OutputFormats:            slices.Clone(profile.OutputFormats),
			DefaultSize:              profile.DefaultSize,
			DefaultQuality:           profile.DefaultQuality,
			DefaultOutputFormat:      profile.DefaultOutputFormat,
		}
	}
	if ov := cfg.ProfileOverrides; ov != nil {
		if ov.SupportsEdit != nil {
			out.SupportsEdit = *ov.SupportsEdit
		}
		if ov.MaxReferenceImages != nil {
			out.MaxReferenceImages = *ov.MaxReferenceImages
		}
		if !out.SupportsEdit {
			out.MaxReferenceImages = 0
		}
		if ov.SupportsTransparent != nil {
			out.SupportsTransparent = *ov.SupportsTransparent
		}
		if ov.SupportsStreamingPartial != nil {
			out.SupportsStreamingPartial = *ov.SupportsStreamingPartial
		}
		if ov.SupportsComplexity != nil {
			out.SupportsComplexity = *ov.SupportsComplexity
		}
		if ov.SupportsGIF != nil {
			out.SupportsGIF = *ov.SupportsGIF
		}
		if ov.Sizes != nil && len(*ov.Sizes) > 0 {
			out.Sizes = slices.Clone(*ov.Sizes)
		}
		if ov.Qualities != nil && len(*ov.Qualities) > 0 {
			out.Qualities = slices.Clone(*ov.Qualities)
		}
		if ov.Complexities != nil {
			out.Complexities = slices.Clone(*ov.Complexities)
		}
		if !out.SupportsComplexity {
			out.Complexities = nil
		} else if len(out.Complexities) == 0 {
			out.Complexities = []string{"low", "medium", "high"}
		}
		if ov.OutputFormats != nil && len(*ov.OutputFormats) > 0 {
			out.OutputFormats = slices.Clone(*ov.OutputFormats)
		}
	}
	if !out.SupportsStreamingPartial {
		out.MaxPartialImages = 0
	} else if out.MaxPartialImages <= 0 {
		out.MaxPartialImages = 3
	}
	if cfg.DefaultSize != "" && slices.Contains(out.Sizes, cfg.DefaultSize) {
		out.DefaultSize = cfg.DefaultSize
	} else if !slices.Contains(out.Sizes, out.DefaultSize) && len(out.Sizes) > 0 {
		out.DefaultSize = out.Sizes[0]
	}
	if cfg.DefaultQuality != "" && slices.Contains(out.Qualities, cfg.DefaultQuality) {
		out.DefaultQuality = cfg.DefaultQuality
	} else if !slices.Contains(out.Qualities, out.DefaultQuality) && len(out.Qualities) > 0 {
		out.DefaultQuality = out.Qualities[0]
	}
	if !slices.Contains(out.OutputFormats, out.DefaultOutputFormat) && len(out.OutputFormats) > 0 {
		out.DefaultOutputFormat = out.OutputFormats[0]
	}
	return out, profileID, match
}

func validImageCapabilityStringList(items []string, allowed []string) bool {
	if len(items) == 0 || len(items) > 16 {
		return false
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] || !slices.Contains(allowed, trimmed) {
			return false
		}
		seen[trimmed] = true
	}
	return true
}

func validateWorkbenchImageModelConfig(cfg WorkbenchImageModelConfig, profiles []WorkbenchImageModelProfile) error {
	invalid := func(field string) error {
		return ErrWorkbenchProfileInvalid.WithMetadata(map[string]string{"model_id": cfg.ID, "field": field})
	}
	if cfg.ProfileID != "" && findWorkbenchImageProfile(cfg.ProfileID, profiles) == nil {
		return invalid("profile_id")
	}
	if ov := cfg.ProfileOverrides; ov != nil {
		if ov.MaxReferenceImages != nil && (*ov.MaxReferenceImages < 0 || *ov.MaxReferenceImages > 10) {
			return invalid("profile_overrides.max_reference_images")
		}
		if ov.Sizes != nil {
			allowedSizes := []string{"auto", "1024x1024", "1536x1024", "1024x1536", "2048x1152", "1152x2048", "512x512", "1024x1792", "1792x1024"}
			if !validImageCapabilityStringList(*ov.Sizes, allowedSizes) {
				return invalid("profile_overrides.sizes")
			}
		}
		if ov.Qualities != nil {
			if !validImageCapabilityStringList(*ov.Qualities, []string{"auto", "low", "medium", "high", "xhigh", "standard", "hd"}) {
				return invalid("profile_overrides.qualities")
			}
		}
		if ov.Complexities != nil && len(*ov.Complexities) > 0 {
			if !validImageCapabilityStringList(*ov.Complexities, []string{"low", "medium", "high"}) {
				return invalid("profile_overrides.complexities")
			}
		}
		if ov.OutputFormats != nil {
			if !validImageCapabilityStringList(*ov.OutputFormats, []string{"png", "webp", "jpeg", "gif"}) {
				return invalid("profile_overrides.output_formats")
			}
		}
	}
	resolved, _, _ := resolveWorkbenchImageModel(cfg, profiles)
	if cfg.DefaultSize != "" && !slices.Contains(resolved.Sizes, cfg.DefaultSize) {
		return invalid("default_size")
	}
	if cfg.DefaultQuality != "" && !slices.Contains(resolved.Qualities, cfg.DefaultQuality) {
		return invalid("default_quality")
	}
	return nil
}

// normalizeWorkbenchImageSize 将前端稳定的比例语义（square/landscape/portrait）或精确像素映射到模型支持尺寸。
func normalizeWorkbenchImageSize(requested string, model WorkbenchImageModel) string {
	trimmed := strings.ToLower(strings.TrimSpace(requested))
	switch trimmed {
	case "", "auto":
		if slices.Contains(model.Sizes, "auto") {
			return "auto"
		}
		return model.DefaultSize
	case "square", "1:1":
		trimmed = "1024x1024"
	case "landscape", "3:2", "16:9":
		if trimmed == "16:9" && slices.Contains(model.Sizes, "2048x1152") {
			return "2048x1152"
		}
		trimmed = "1536x1024"
	case "portrait", "2:3", "9:16":
		if trimmed == "9:16" && slices.Contains(model.Sizes, "1152x2048") {
			return "1152x2048"
		}
		trimmed = "1024x1536"
	}
	if slices.Contains(model.Sizes, trimmed) {
		return trimmed
	}
	if model.DefaultSize != "" {
		return model.DefaultSize
	}
	return "auto"
}

// BuildOpenAIImageUpstreamPayload 按目标生图模型的生效能力档案，把统一语义请求翻译为内部网关可执行的请求体与路由。
func BuildOpenAIImageUpstreamPayload(in WorkbenchImageGenerateInput, model WorkbenchImageModel) (endpoint string, body []byte, streaming bool, err error) {
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return "", nil, false, ErrWorkbenchImageInvalid
	}
	n := in.N
	if n <= 0 {
		n = 1
	}
	if n > 4 {
		return "", nil, false, infraerrors.BadRequest("WORKBENCH_IMAGE_COUNT_EXCEEDED", "单次最多生成 4 张图片")
	}

	endpoint = openAIImagesGenerationsEndpoint
	payload := map[string]any{
		"model":  model.ID,
		"prompt": prompt,
		"n":      n,
	}

	if len(in.ReferenceImages) > 0 {
		if !model.SupportsEdit || model.MaxReferenceImages <= 0 {
			return "", nil, false, infraerrors.BadRequest("WORKBENCH_IMAGE_EDIT_UNSUPPORTED", fmt.Sprintf("模型 %s 不支持参考图编辑", model.DisplayName))
		}
		if len(in.ReferenceImages) > model.MaxReferenceImages {
			return "", nil, false, infraerrors.BadRequest("WORKBENCH_IMAGE_TOO_MANY_REFERENCES", fmt.Sprintf("模型 %s 最多支持 %d 张参考图", model.DisplayName, model.MaxReferenceImages))
		}
		images := make([]map[string]string, 0, len(in.ReferenceImages))
		for _, img := range in.ReferenceImages {
			trimmed := strings.TrimSpace(img)
			if trimmed == "" {
				continue
			}
			images = append(images, map[string]string{"image_url": trimmed})
		}
		if len(images) == 0 {
			return "", nil, false, ErrWorkbenchImageInvalid
		}
		endpoint = openAIImagesEditsEndpoint
		payload["images"] = images
		if model.SupportsInputFidelity && (in.InputFidelity == "low" || in.InputFidelity == "high") {
			payload["input_fidelity"] = in.InputFidelity
		}
	}

	if size := normalizeWorkbenchImageSize(in.Size, model); size != "" {
		payload["size"] = size
	}

	quality := strings.ToLower(strings.TrimSpace(in.Quality))
	if quality == "" || !slices.Contains(model.Qualities, quality) {
		quality = model.DefaultQuality
	}
	if quality != "" {
		payload["quality"] = quality
	}

	if model.SupportsComplexity && len(model.Complexities) > 0 {
		complexity := strings.ToLower(strings.TrimSpace(in.Complexity))
		if complexity != "" && slices.Contains(model.Complexities, complexity) {
			payload["complexity"] = complexity
		}
	}

	outputFormat := strings.ToLower(strings.TrimSpace(in.OutputFormat))
	if outputFormat == "" || !slices.Contains(model.OutputFormats, outputFormat) {
		outputFormat = model.DefaultOutputFormat
	}
	// 原生 GIF 动图仅支持文生图端点 /v1/images/generations 且需模型具备 SupportsGIF 能力。
	if outputFormat == "gif" && (!model.SupportsGIF || len(in.ReferenceImages) > 0) {
		if slices.Contains(model.OutputFormats, "png") {
			outputFormat = "png"
		} else {
			outputFormat = model.DefaultOutputFormat
			if outputFormat == "gif" {
				outputFormat = "png"
			}
		}
	}
	if in.TransparentBackground && model.SupportsTransparent {
		payload["background"] = "transparent"
		// JPEG 不支持 Alpha 透明通道，透明背景时自动切回支持透明通道的 PNG/WebP。
		if outputFormat != "png" && outputFormat != "webp" {
			if slices.Contains(model.OutputFormats, "png") {
				outputFormat = "png"
			} else if slices.Contains(model.OutputFormats, "webp") {
				outputFormat = "webp"
			}
		}
	}
	if outputFormat != "" {
		payload["output_format"] = outputFormat
	}
	if outputFormat == "gif" && model.SupportsGIF && len(in.ReferenceImages) == 0 {
		if in.FrameCount >= 2 && in.FrameCount <= 16 {
			payload["frame_count"] = in.FrameCount
		}
		if in.FrameDurationMs >= 20 && in.FrameDurationMs <= 2000 {
			payload["frame_duration_ms"] = in.FrameDurationMs
		}
	}

	// 单张静态图且模型支持流式显影时自动启用 partial_images，为前端带来渐进清晰效果。
	if in.Stream && model.SupportsStreamingPartial && model.MaxPartialImages > 0 && n == 1 && outputFormat != "gif" {
		partials := min(2, model.MaxPartialImages)
		payload["stream"] = true
		payload["partial_images"] = partials
		streaming = true
	}

	encoded, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		return "", nil, false, marshalErr
	}
	return endpoint, encoded, streaming, nil
}
