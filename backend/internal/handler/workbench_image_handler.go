package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	workbenchImageMaxBodyBytes     = 48 << 20 // 最多允许 48 MiB（兼容最多 5 张参考图改图）
	workbenchImageMaxRefBytes      = 24 << 20 // 单张参考图 Data URL 长度上限
	workbenchImageMaxErrorBytes    = 256 << 10
	workbenchImageMinPromptLength  = 1
	workbenchImageMaxPromptLength  = 16000
	workbenchImageUserAgent        = "HaHaCode-Browser-ImageGen/1.0"
	workbenchImageDefaultMimeImage = "png"
	workbenchImageKeepaliveDefault = 15 * time.Second
)

var (
	workbenchImageOperationIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,128}$`)

	errWorkbenchImageDisabled = infraerrors.NotFound("WORKBENCH_IMAGE_DISABLED", "工作台图像生成功能尚未开启")
	errWorkbenchImageInvalid  = infraerrors.BadRequest("WORKBENCH_IMAGE_INVALID", "生图请求参数不合法")
	errWorkbenchImageInflight = infraerrors.Conflict("WORKBENCH_IMAGE_INFLIGHT", "相同的生图请求正在处理中，请勿重复提交")

	workbenchImageInflight sync.Map
)

type workbenchImageSettingsReader interface {
	GetWorkbenchConfig(ctx context.Context) (*service.WorkbenchConfig, error)
}

type workbenchImageRequestBody struct {
	OperationID           string   `json:"operation_id"`
	Prompt                string   `json:"prompt"`
	Model                 string   `json:"model,omitempty"`
	Size                  string   `json:"size,omitempty"`
	Quality               string   `json:"quality,omitempty"`
	Complexity            string   `json:"complexity,omitempty"`
	FrameCount            int      `json:"frame_count,omitempty"`
	FrameDurationMs       int      `json:"frame_duration_ms,omitempty"`
	TransparentBackground bool     `json:"transparent_background,omitempty"`
	OutputFormat          string   `json:"output_format,omitempty"`
	InputFidelity         string   `json:"input_fidelity,omitempty"`
	N                     int      `json:"n,omitempty"`
	Stream                bool     `json:"stream,omitempty"`
	ReferenceImages       []string `json:"reference_images,omitempty"`
}

type workbenchImageOutputItem struct {
	B64JSON       string `json:"b64_json"`
	OutputFormat  string `json:"output_format,omitempty"`
	Size          string `json:"size,omitempty"`
	RevisedPrompt string `json:"revised_prompt,omitempty"`
}

// SubmitImage 处理工作台浏览器端的图像生成与改图请求，通过内部网桥复用托管 API Key 与网关计费。
// POST /api/v1/workbench/images
func (h *BrowserModelOperationHandler) SubmitImage(c *gin.Context) {
	if h == nil || h.settings == nil || h.keys == nil {
		response.ErrorFrom(c, errWorkbenchImageDisabled)
		return
	}
	h.submitImageWithDeps(c, h.settings, h.keys)
}

func (h *BrowserModelOperationHandler) submitImageWithDeps(
	c *gin.Context,
	settings workbenchImageSettingsReader,
	keys workbenchWebToolKeyProvider,
) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")

	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return
	}
	if h.router == nil {
		response.ErrorFrom(c, errWorkbenchImageDisabled)
		return
	}
	if !h.acquireEvents(c) {
		return
	}
	defer func() { <-h.streams }()

	ctx := c.Request.Context()
	if h.ingress != nil {
		var release func()
		ctx, release = httputil.WithRequestBodyMemoryBudget(ctx, h.ingress)
		defer release()
		c.Request = c.Request.WithContext(ctx)
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, workbenchImageMaxBodyBytes)
	rawBody, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if !middleware.RejectRequestBodyReadError(c, "handler.workbench_image", err) {
			response.ErrorFrom(c, errWorkbenchImageInvalid)
		}
		return
	}

	var reqBody workbenchImageRequestBody
	if err := json.Unmarshal(rawBody, &reqBody); err != nil {
		response.ErrorFrom(c, errWorkbenchImageInvalid)
		return
	}

	reqBody.OperationID = strings.TrimSpace(reqBody.OperationID)
	reqBody.Prompt = strings.TrimSpace(reqBody.Prompt)
	reqBody.Model = strings.TrimSpace(reqBody.Model)
	if !workbenchImageOperationIDPattern.MatchString(reqBody.OperationID) ||
		len(reqBody.Prompt) < workbenchImageMinPromptLength || len(reqBody.Prompt) > workbenchImageMaxPromptLength ||
		len(reqBody.ReferenceImages) > 5 {
		response.ErrorFrom(c, errWorkbenchImageInvalid)
		return
	}
	for _, img := range reqBody.ReferenceImages {
		if !validWorkbenchReferenceImageDataURL(img) {
			response.ErrorFrom(c, errWorkbenchImageInvalid)
			return
		}
	}

	cfg, err := settings.GetWorkbenchConfig(ctx)
	if response.ErrorFrom(c, err) {
		return
	}
	if cfg == nil || !cfg.ChatEnabled || !cfg.BrowserNativeEnabled || !cfg.ImageEnabled || cfg.AgentGroupID <= 0 || len(cfg.ImageModels) == 0 {
		response.ErrorFrom(c, errWorkbenchImageDisabled)
		return
	}

	targetModelCfg, found := findWorkbenchConfiguredImageModel(cfg, reqBody.Model)
	if !found {
		response.ErrorFrom(c, service.ErrWorkbenchImageModelUnavailable)
		return
	}

	resolvedModel := cfg.ResolveImageModel(targetModelCfg)
	wantSSE := reqBody.Stream || strings.Contains(strings.ToLower(c.GetHeader("Accept")), "text/event-stream")
	// 仅在请求体明确要求 stream 且模型档案允许渐进显影时才向上游开启 stream，
	// 避免普通 Accept: text/event-stream 心跳保活干扰内部 sub2api 网关行为。
	endpoint, upstreamBody, _, err := service.BuildOpenAIImageUpstreamPayload(service.WorkbenchImageGenerateInput{
		Prompt:                reqBody.Prompt,
		Model:                 resolvedModel.ID,
		Size:                  reqBody.Size,
		Quality:               reqBody.Quality,
		Complexity:            reqBody.Complexity,
		FrameCount:            reqBody.FrameCount,
		FrameDurationMs:       reqBody.FrameDurationMs,
		TransparentBackground: reqBody.TransparentBackground,
		OutputFormat:          reqBody.OutputFormat,
		InputFidelity:         reqBody.InputFidelity,
		N:                     reqBody.N,
		Stream:                reqBody.Stream,
		ReferenceImages:       reqBody.ReferenceImages,
	}, resolvedModel)
	if response.ErrorFrom(c, err) {
		return
	}

	// 按 (userID, operation_id) 做轻量防并发重入，避免重试/抖动导致的双倍扣费。
	inflightKey := fmt.Sprintf("%d:%s", subject.UserID, reqBody.OperationID)
	if _, loaded := workbenchImageInflight.LoadOrStore(inflightKey, struct{}{}); loaded {
		response.ErrorFrom(c, errWorkbenchImageInflight)
		return
	}
	defer workbenchImageInflight.Delete(inflightKey)

	key, err := keys.GetWorkbenchKey(ctx, subject.UserID, cfg.AgentGroupID)
	if errors.Is(err, service.ErrOfficeRouteChanged) {
		err = errBrowserModelRoute
	}
	if response.ErrorFrom(c, err) {
		return
	}
	if key == nil || key.ID <= 0 || key.UserID != subject.UserID || key.Purpose != service.APIKeyPurposeWorkbench ||
		key.GroupID == nil || *key.GroupID != cfg.AgentGroupID {
		response.ErrorFrom(c, service.ErrOfficeRouteChanged)
		return
	}

	internalCtx := context.WithValue(ctx, ctxkey.WorkbenchGroupID, cfg.AgentGroupID)
	internalReq, err := h.buildInternalImageRequest(internalCtx, c.Request, endpoint, key.Key, upstreamBody)
	if err != nil {
		response.ErrorFrom(c, errWorkbenchImageInvalid)
		return
	}

	bridge := newWorkbenchImageBridgeWriter(c, wantSSE, resolvedModel.ID, resolvedModel.DefaultOutputFormat, h.imageKeepaliveInterval)
	if wantSSE {
		bridge.startKeepalive(internalCtx)
	}
	defer bridge.stopKeepalive()
	h.router.ServeHTTP(bridge, internalReq)
	bridge.finish()
}

func findWorkbenchConfiguredImageModel(cfg *service.WorkbenchConfig, requested string) (service.WorkbenchImageModelConfig, bool) {
	if cfg == nil || len(cfg.ImageModels) == 0 {
		return service.WorkbenchImageModelConfig{}, false
	}
	targetID := strings.TrimSpace(requested)
	if targetID == "" {
		targetID = strings.TrimSpace(cfg.DefaultImageModelID)
	}
	if targetID == "" {
		return cfg.ImageModels[0], true
	}
	for _, item := range cfg.ImageModels {
		if item.ID == targetID {
			return item, true
		}
	}
	return service.WorkbenchImageModelConfig{}, false
}

func validWorkbenchReferenceImageDataURL(value string) bool {
	if len(value) == 0 || len(value) > workbenchImageMaxRefBytes {
		return false
	}
	lower := strings.ToLower(value[:min(len(value), 64)])
	return strings.HasPrefix(lower, "data:image/png;base64,") ||
		strings.HasPrefix(lower, "data:image/jpeg;base64,") ||
		strings.HasPrefix(lower, "data:image/jpg;base64,") ||
		strings.HasPrefix(lower, "data:image/webp;base64,") ||
		strings.HasPrefix(lower, "data:image/gif;base64,")
}

func (h *BrowserModelOperationHandler) buildInternalImageRequest(
	ctx context.Context,
	original *http.Request,
	endpoint string,
	credential string,
	body []byte,
) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, err
	}
	forwardedHeaders := []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP", "True-Client-IP"}
	if h.cfg != nil {
		forwardedHeaders = append(forwardedHeaders, h.cfg.ForwardedClientIPSettings().Headers...)
	}
	headers := make(http.Header)
	for _, name := range forwardedHeaders {
		if !strings.EqualFold(name, "Authorization") && !strings.EqualFold(name, "Cookie") &&
			!strings.EqualFold(name, "X-API-Key") && !strings.EqualFold(name, "X-Goog-Api-Key") {
			for _, value := range original.Header.Values(name) {
				headers.Add(name, value)
			}
		}
	}
	headers.Set("Authorization", "Bearer "+credential)
	headers.Set("Content-Type", "application/json")
	headers.Set("User-Agent", workbenchImageUserAgent)
	req.Header = headers
	req.RemoteAddr = original.RemoteAddr
	requestmodel.ResetRequestBody(req, body)
	return req, nil
}

// workbenchImageBridgeWriter 负责把内部网关返回的生图响应（SSE 流式或 JSON）归一化转发给工作台前端。
type workbenchImageBridgeWriter struct {
	c             *gin.Context
	wantSSE       bool
	modelID       string
	defaultFormat string

	mu                sync.Mutex
	keepaliveInterval time.Duration
	keepaliveStop     chan struct{}
	keepaliveStopped  bool

	header      http.Header
	statusCode  int
	headerSent  bool
	isStream    bool
	sseStarted  bool
	completedEm bool

	errBuf   bytes.Buffer
	jsonBuf  bytes.Buffer
	sseBuf   bytes.Buffer
	lastPart *workbenchImageOutputItem
}

func newWorkbenchImageBridgeWriter(
	c *gin.Context,
	wantSSE bool,
	modelID, defaultFormat string,
	keepaliveInterval time.Duration,
) *workbenchImageBridgeWriter {
	if defaultFormat == "" {
		defaultFormat = workbenchImageDefaultMimeImage
	}
	if keepaliveInterval <= 0 {
		keepaliveInterval = workbenchImageKeepaliveDefault
	}
	return &workbenchImageBridgeWriter{
		c:                 c,
		wantSSE:           wantSSE,
		modelID:           modelID,
		defaultFormat:     defaultFormat,
		keepaliveInterval: keepaliveInterval,
		header:            make(http.Header),
		statusCode:        http.StatusOK,
	}
}

func (w *workbenchImageBridgeWriter) startKeepalive(ctx context.Context) {
	w.mu.Lock()
	if w.keepaliveStop != nil || w.keepaliveStopped || w.keepaliveInterval <= 0 {
		w.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	w.keepaliveStop = stopCh
	interval := w.keepaliveInterval
	w.mu.Unlock()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !w.sendKeepalive() {
					return
				}
			}
		}
	}()
}

func (w *workbenchImageBridgeWriter) stopKeepalive() {
	w.mu.Lock()
	w.stopKeepaliveLocked()
	w.mu.Unlock()
}

func (w *workbenchImageBridgeWriter) stopKeepaliveLocked() {
	if w.keepaliveStopped {
		return
	}
	w.keepaliveStopped = true
	if w.keepaliveStop != nil {
		close(w.keepaliveStop)
		w.keepaliveStop = nil
	}
}

func (w *workbenchImageBridgeWriter) sendKeepalive() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.keepaliveStopped || (w.headerSent && !w.sseStarted) {
		return false
	}
	w.ensureClientSSELocked()
	_, _ = io.WriteString(w.c.Writer, ": keepalive\n\n")
	w.c.Writer.Flush()
	return true
}

func (w *workbenchImageBridgeWriter) Header() http.Header {
	return w.header
}

func (w *workbenchImageBridgeWriter) WriteHeader(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.headerSent {
		return
	}
	w.statusCode = code
	w.headerSent = true
	ct := strings.ToLower(w.header.Get("Content-Type"))
	w.isStream = code >= 200 && code < 300 && strings.Contains(ct, "text/event-stream")
	if w.isStream && w.wantSSE {
		w.ensureClientSSELocked()
	}
}

func (w *workbenchImageBridgeWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.headerSent {
		w.statusCode = http.StatusOK
		w.headerSent = true
		ct := strings.ToLower(w.header.Get("Content-Type"))
		w.isStream = strings.Contains(ct, "text/event-stream")
		if w.isStream && w.wantSSE {
			w.ensureClientSSELocked()
		}
	}
	if w.statusCode >= 400 {
		if w.errBuf.Len() < workbenchImageMaxErrorBytes {
			remain := workbenchImageMaxErrorBytes - w.errBuf.Len()
			if len(p) > remain {
				_, _ = w.errBuf.Write(p[:remain])
			} else {
				_, _ = w.errBuf.Write(p)
			}
		}
		return len(p), nil
	}
	if w.isStream {
		_, _ = w.sseBuf.Write(p)
		w.consumeSSEFramesLocked()
		return len(p), nil
	}
	_, _ = w.jsonBuf.Write(p)
	return len(p), nil
}

func (w *workbenchImageBridgeWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sseStarted {
		w.c.Writer.Flush()
	}
}

func (w *workbenchImageBridgeWriter) ensureClientSSELocked() {
	if w.sseStarted {
		return
	}
	w.c.Status(http.StatusOK)
	w.c.Header("Content-Type", "text/event-stream; charset=utf-8")
	w.c.Header("Cache-Control", "no-store")
	w.c.Header("X-Accel-Buffering", "no")
	w.sseStarted = true
}

func (w *workbenchImageBridgeWriter) emitSSELocked(event string, payload any) {
	w.ensureClientSSELocked()
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = io.WriteString(w.c.Writer, "event: "+event+"\ndata: "+string(data)+"\n\n")
	w.c.Writer.Flush()
}

func (w *workbenchImageBridgeWriter) consumeSSEFramesLocked() {
	raw := w.sseBuf.String()
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	for {
		idx := strings.Index(raw, "\n\n")
		if idx < 0 {
			break
		}
		frame := raw[:idx]
		raw = raw[idx+2:]
		w.handleUpstreamSSEFrameLocked(frame)
	}
	w.sseBuf.Reset()
	_, _ = w.sseBuf.WriteString(raw)
}

func (w *workbenchImageBridgeWriter) handleUpstreamSSEFrameLocked(frame string) {
	var eventName string
	var dataLines []string
	for _, line := range strings.Split(frame, "\n") {
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if len(dataLines) == 0 {
		return
	}
	payloadStr := strings.Join(dataLines, "\n")
	if payloadStr == "[DONE]" {
		return
	}
	parsed := gjson.Parse(payloadStr)
	if !parsed.Exists() {
		return
	}
	kind := parsed.Get("type").String()
	if kind == "" {
		kind = eventName
	}

	switch kind {
	case "image_generation.partial_image", "image_edit.partial_image", "response.image_generation_call.partial_image":
		b64 := parsed.Get("b64_json").String()
		if b64 == "" {
			b64 = parsed.Get("partial_image_b64").String()
		}
		if b64 == "" {
			return
		}
		format := parsed.Get("output_format").String()
		if format == "" {
			format = w.defaultFormat
		}
		idx := int(parsed.Get("partial_image_index").Int())
		item := workbenchImageOutputItem{
			B64JSON:      b64,
			OutputFormat: format,
			Size:         parsed.Get("size").String(),
		}
		w.lastPart = &item
		if w.wantSSE {
			w.emitSSELocked("partial", map[string]any{
				"index":         idx,
				"b64_json":      b64,
				"output_format": format,
				"size":          item.Size,
				"model":         w.modelID,
			})
		}
	case "image_generation.completed", "image_edit.completed":
		b64 := parsed.Get("b64_json").String()
		if b64 == "" && parsed.Get("data.0.b64_json").Exists() {
			b64 = parsed.Get("data.0.b64_json").String()
		}
		if b64 == "" {
			return
		}
		format := parsed.Get("output_format").String()
		if format == "" {
			format = w.defaultFormat
		}
		item := workbenchImageOutputItem{
			B64JSON:       b64,
			OutputFormat:  format,
			Size:          parsed.Get("size").String(),
			RevisedPrompt: parsed.Get("revised_prompt").String(),
		}
		w.lastPart = &item
		w.completedEm = true
		if w.wantSSE {
			w.emitSSELocked("completed", map[string]any{
				"model":  w.modelID,
				"images": []workbenchImageOutputItem{item},
			})
		}
	case "error":
		rawBytes := []byte(payloadStr)
		msg := extractUpstreamErrorMessage(rawBytes, "图像生成失败")
		code := extractUpstreamErrorCode(rawBytes, "")
		errType := extractUpstreamErrorType(rawBytes)
		retryable := isRetryableWorkbenchImageError(http.StatusBadGateway, errType, code, msg)
		if w.wantSSE {
			w.emitSSELocked("error", map[string]any{
				"message":   msg,
				"code":      code,
				"type":      errType,
				"retryable": retryable,
			})
		}
	}
}

func (w *workbenchImageBridgeWriter) finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopKeepaliveLocked()

	if w.statusCode >= 400 {
		msg := extractUpstreamErrorMessage(w.errBuf.Bytes(), "图像生成请求失败")
		code := extractUpstreamErrorCode(w.errBuf.Bytes(), "IMAGE_GENERATION_FAILED")
		errType := extractUpstreamErrorType(w.errBuf.Bytes())
		retryable := isRetryableWorkbenchImageError(w.statusCode, errType, code, msg)
		if w.sseStarted {
			w.emitSSELocked("error", map[string]any{
				"message":   msg,
				"code":      code,
				"type":      errType,
				"retryable": retryable,
			})
			return
		}
		w.c.JSON(w.statusCode, gin.H{
			"error": gin.H{
				"message":   msg,
				"code":      code,
				"type":      errType,
				"retryable": retryable,
			},
		})
		return
	}

	if w.isStream {
		if w.sseBuf.Len() > 0 {
			w.handleUpstreamSSEFrameLocked(w.sseBuf.String())
			w.sseBuf.Reset()
		}
		if !w.completedEm {
			if w.lastPart != nil && w.wantSSE {
				w.emitSSELocked("completed", map[string]any{
					"model":  w.modelID,
					"images": []workbenchImageOutputItem{*w.lastPart},
				})
			} else if w.wantSSE {
				w.emitSSELocked("error", map[string]any{
					"message":   "上游流式图像响应未返回完成帧",
					"code":      "IMAGE_STREAM_INCOMPLETE",
					"retryable": true,
				})
			}
		}
		return
	}

	// 普通 JSON 响应解析并统一返回格式
	items := parseOpenAIImagesJSONResponse(w.jsonBuf.Bytes(), w.defaultFormat)
	if len(items) == 0 {
		msg := extractUpstreamErrorMessage(w.jsonBuf.Bytes(), "上游未返回有效的图像数据")
		if w.wantSSE {
			w.emitSSELocked("error", map[string]any{
				"message":   msg,
				"code":      "IMAGE_EMPTY_RESPONSE",
				"retryable": true,
			})
			return
		}
		w.c.JSON(http.StatusBadGateway, gin.H{
			"error": gin.H{
				"message":   msg,
				"code":      "IMAGE_EMPTY_RESPONSE",
				"retryable": true,
			},
		})
		return
	}

	result := map[string]any{
		"model":  w.modelID,
		"images": items,
	}
	if w.wantSSE {
		w.emitSSELocked("completed", result)
		return
	}
	response.Success(w.c, result)
}

func parseOpenAIImagesJSONResponse(raw []byte, defaultFormat string) []workbenchImageOutputItem {
	parsed := gjson.ParseBytes(raw)
	if !parsed.Exists() {
		return nil
	}
	topFormat := parsed.Get("output_format").String()
	if topFormat == "" {
		topFormat = defaultFormat
	}
	topSize := parsed.Get("size").String()

	data := parsed.Get("data")
	if data.IsArray() {
		var items []workbenchImageOutputItem
		data.ForEach(func(_, entry gjson.Result) bool {
			b64 := entry.Get("b64_json").String()
			if b64 == "" {
				return true
			}
			format := entry.Get("output_format").String()
			if format == "" {
				format = topFormat
			}
			size := entry.Get("size").String()
			if size == "" {
				size = topSize
			}
			items = append(items, workbenchImageOutputItem{
				B64JSON:       b64,
				OutputFormat:  format,
				Size:          size,
				RevisedPrompt: entry.Get("revised_prompt").String(),
			})
			return true
		})
		return items
	}
	if b64 := parsed.Get("b64_json").String(); b64 != "" {
		return []workbenchImageOutputItem{{
			B64JSON:       b64,
			OutputFormat:  topFormat,
			Size:          topSize,
			RevisedPrompt: parsed.Get("revised_prompt").String(),
		}}
	}
	return nil
}

func extractUpstreamErrorMessage(raw []byte, fallback string) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return fallback
	}
	parsed := gjson.Parse(trimmed)
	for _, path := range []string{"error.message", "message", "detail"} {
		if v := strings.TrimSpace(parsed.Get(path).String()); v != "" {
			return v
		}
	}
	return fallback
}

func extractUpstreamErrorCode(raw []byte, fallback string) string {
	parsed := gjson.ParseBytes(raw)
	for _, path := range []string{"error.code", "code"} {
		if v := strings.TrimSpace(parsed.Get(path).String()); v != "" {
			return v
		}
	}
	return fallback
}

func extractUpstreamErrorType(raw []byte) string {
	parsed := gjson.ParseBytes(raw)
	for _, path := range []string{"error.type", "type"} {
		if v := strings.TrimSpace(parsed.Get(path).String()); v != "" {
			return v
		}
	}
	return ""
}

// isRetryableWorkbenchImageError 区分瞬时上游通道故障与内容合规/余额/参数错误，避免对确定性拒绝原地无效重试。
func isRetryableWorkbenchImageError(statusCode int, errType, errCode, message string) bool {
	lowerCode := strings.ToLower(strings.TrimSpace(errCode))
	lowerType := strings.ToLower(strings.TrimSpace(errType))
	lowerMsg := strings.ToLower(strings.TrimSpace(message))

	// 内容合规审核、余额不足与明确鉴权/参数错误绝不重试
	if lowerCode == "content_policy_violation" ||
		lowerCode == "moderation_blocked" ||
		lowerCode == "insufficient_balance" ||
		lowerCode == "workbench_image_invalid" ||
		strings.Contains(lowerMsg, "content_policy") ||
		strings.Contains(lowerMsg, "防护限制") ||
		strings.Contains(lowerMsg, "防护机制") ||
		strings.Contains(lowerMsg, "余额不足") {
		return false
	}
	switch statusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound, http.StatusConflict:
		return false
	}

	if statusCode >= http.StatusInternalServerError ||
		statusCode == http.StatusTooManyRequests ||
		statusCode == http.StatusRequestTimeout ||
		lowerCode == "image_empty_response" ||
		lowerCode == "image_stream_incomplete" ||
		lowerType == "upstream_error" ||
		strings.Contains(lowerMsg, "模型请求失败") ||
		strings.Contains(lowerMsg, "请稍后重试") ||
		strings.Contains(lowerMsg, "temporarily unavailable") {
		return true
	}
	return false
}
