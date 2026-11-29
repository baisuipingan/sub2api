package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

var (
	errBrowserModelInvalid       = infraerrors.BadRequest("MODEL_OPERATION_INVALID", "Invalid workbench Responses request")
	errBrowserModelReplayExpired = infraerrors.New(http.StatusGone, "MODEL_OPERATION_REPLAY_EXPIRED", "The model operation's replay has expired or been removed")
	errBrowserModelCursor        = infraerrors.BadRequest("MODEL_OPERATION_CURSOR_INVALID", "The event cursor is outside this operation's replay")
	errBrowserModelDisabled      = infraerrors.NotFound("BROWSER_AGENT_DISABLED", "The browser agent is unavailable")
	errBrowserModelRoute         = infraerrors.BadRequest("MODEL_ROUTE_CHANGED", "The selected model is unavailable in the workbench")
)

type BrowserModelOperationHandler struct {
	ops      *service.BrowserModelOperations
	keys     *service.APIKeyService
	settings *service.SettingService
	cfg      *config.Config
	router   http.Handler
	ingress  *httputil.BodyMemoryBudget
	streams  chan struct{}
}

func NewBrowserModelOperationHandler(ops *service.BrowserModelOperations, keys *service.APIKeyService, settings *service.SettingService, cfg *config.Config) *BrowserModelOperationHandler {
	return &BrowserModelOperationHandler{ops: ops, keys: keys, settings: settings, cfg: cfg,
		ingress: httputil.NewBodyMemoryBudget(48 << 20), streams: make(chan struct{}, 48)}
}

func (h *BrowserModelOperationHandler) BindGatewayRouter(router http.Handler) { h.router = router }

func browserModelIdentity(c *gin.Context) (int64, string, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return 0, "", false
	}
	id, err := uuid.Parse(c.Param("operation_id"))
	if err != nil || id.Version() != 4 || id.String() != strings.ToLower(c.Param("operation_id")) {
		response.ErrorFrom(c, errBrowserModelInvalid)
		return 0, "", false
	}
	return subject.UserID, id.String(), true
}

func (h *BrowserModelOperationHandler) Submit(c *gin.Context) {
	userID, id, ok := browserModelIdentity(c)
	if !ok {
		return
	}
	ctx, release := httputil.WithRequestBodyMemoryBudget(c.Request.Context(), h.ingress)
	defer release()
	c.Request = c.Request.WithContext(ctx)
	if h.router == nil {
		response.ErrorFrom(c, errBrowserModelDisabled)
		return
	}
	if !h.acquireEvents(c) {
		return
	}
	defer func() { <-h.streams }()
	cfg, err := h.settings.GetWorkbenchConfig(ctx)
	if response.ErrorFrom(c, err) {
		return
	}
	if !cfg.ChatEnabled || !cfg.BrowserNativeEnabled || cfg.AgentGroupID <= 0 {
		response.ErrorFrom(c, errBrowserModelDisabled)
		return
	}
	keyCredential := c.GetHeader("X-API-Key")
	if keyCredential == "" || len(keyCredential) > service.MaxAPIKeyCredentialBytes {
		response.ErrorFrom(c, service.ErrBrowserModelKey)
		return
	}
	key, err := h.keys.GetByKey(ctx, keyCredential)
	if errors.Is(err, service.ErrAPIKeyNotFound) ||
		(err == nil && !browserModelKeyAllowed(key, userID, cfg.AgentGroupID)) {
		response.ErrorFrom(c, service.ErrBrowserModelKey)
		return
	}
	if response.ErrorFrom(c, err) {
		return
	}
	// The worker sends plain JSON. Bound its length before checking the model
	// or storing an admission fence. The nested route applies the ordinary
	// gateway ingress budget as well.
	if encoding := c.GetHeader("Content-Encoding"); encoding != "" && encoding != "identity" {
		response.ErrorFrom(c, errBrowserModelInvalid)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.BrowserModelMaxRequestBytes)
	body, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if !middleware.RejectRequestBodyReadError(c, "handler.browser_model_operation", err) {
			response.ErrorFrom(c, errBrowserModelInvalid)
		}
		return
	}
	model, err := browserModelRequestModel(body)
	if response.ErrorFrom(c, err) {
		return
	}
	if !slices.ContainsFunc(cfg.Models, func(option service.WorkbenchAgentModel) bool { return option.ID == model }) {
		response.ErrorFrom(c, errBrowserModelRoute)
		return
	}
	dispatch := h.browserModelDispatch(c.Request, keyCredential, body)
	if _, err := h.ops.Start(ctx, userID, key.ID, *key.GroupID, id, body, dispatch); response.ErrorFrom(c, err) {
		return
	}
	h.writeEvents(c, userID, id, 0)
}

func browserModelKeyAllowed(key *service.APIKey, userID, workbenchGroupID int64) bool {
	return key != nil && key.UserID == userID && key.Purpose != service.APIKeyPurposeWorkbench && key.GroupID != nil && *key.GroupID > 0 &&
		*key.GroupID == workbenchGroupID && key.Group != nil &&
		(key.Group.Platform == service.PlatformOpenAI || key.Group.Platform == service.PlatformComposite)
}

func browserModelRequestModel(body []byte) (string, error) {
	if !utf8.Valid(body) || !json.Valid(body) {
		return "", errBrowserModelInvalid
	}
	if _, conflict := requestmodel.ConflictingField("application/json", body); conflict {
		return "", errBrowserModelInvalid
	}
	root := gjson.ParseBytes(body)
	model := root.Get("model")
	if !root.IsObject() || model.Type != gjson.String || model.String() == "" || root.Get("stream").Type != gjson.True || root.Get("store").Type != gjson.False {
		return "", errBrowserModelInvalid
	}
	valid := true
	root.ForEach(func(field, _ gjson.Result) bool {
		switch field.String() {
		case "model", "input", "stream", "store", "instructions", "reasoning", "include", "tools", "tool_choice",
			"prompt_cache_key", "prompt_cache_retention", "prompt_cache_options", "max_output_tokens", "temperature",
			"top_p", "service_tier", "parallel_tool_calls", "text", "truncation":
			return true
		default:
			valid = false
			return false
		}
	})
	if !valid {
		return "", errBrowserModelInvalid
	}
	tools := root.Get("tools")
	if tools.Exists() && (!tools.IsArray() || slices.ContainsFunc(tools.Array(), func(tool gjson.Result) bool { return tool.Get("type").String() != "function" })) {
		return "", errBrowserModelInvalid
	}
	choice := root.Get("tool_choice")
	if choice.Exists() {
		switch choice.String() {
		case "auto", "none", "required":
		default:
			if !choice.IsObject() || choice.Get("type").String() != "function" {
				return "", errBrowserModelInvalid
			}
		}
	}
	input := root.Get("input")
	if input.Type != gjson.String && (!input.IsArray() || slices.ContainsFunc(input.Array(), func(item gjson.Result) bool {
		switch item.Get("type").String() {
		case "", "message", "reasoning", "function_call", "function_call_output":
			return !item.IsObject()
		default:
			return true
		}
	})) {
		return "", errBrowserModelInvalid
	}
	return model.String(), nil
}

func (h *BrowserModelOperationHandler) browserModelDispatch(original *http.Request, credential string, body []byte) func(context.Context, http.ResponseWriter) {
	forwardedHeaders := []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP", "True-Client-IP"}
	forwardedHeaders = append(forwardedHeaders, h.cfg.ForwardedClientIPSettings().Headers...)
	headers := make(http.Header)
	for _, name := range forwardedHeaders {
		if !strings.EqualFold(name, "Authorization") && !strings.EqualFold(name, "Cookie") &&
			!strings.EqualFold(name, "X-API-Key") && !strings.EqualFold(name, "X-Goog-Api-Key") {
			for _, value := range original.Header.Values(name) {
				headers.Add(name, value)
			}
		}
	}
	if id, err := uuid.Parse(original.Header.Get("X-Workbench-Session-ID")); err == nil {
		headers.Set("Session_ID", id.String())
	}
	headers.Set("Authorization", "Bearer "+credential)
	headers.Set("Content-Type", "application/json")
	headers.Set("User-Agent", "HaHaCode-Browser-Agent/1.0")
	remoteAddr := original.RemoteAddr
	return func(ctx context.Context, writer http.ResponseWriter) {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", nil)
		if err != nil {
			return
		}
		request.Header, request.RemoteAddr = headers, remoteAddr
		requestmodel.ResetRequestBody(request, body)
		h.router.ServeHTTP(writer, request)
	}
}

func (h *BrowserModelOperationHandler) Get(c *gin.Context) {
	userID, id, ok := browserModelIdentity(c)
	if !ok {
		return
	}
	receipt, err := h.ops.Get(c.Request.Context(), userID, id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, receipt)
	}
}

func (h *BrowserModelOperationHandler) Cancel(c *gin.Context) { h.cancel(c, false) }
func (h *BrowserModelOperationHandler) Forget(c *gin.Context) { h.cancel(c, true) }

func (h *BrowserModelOperationHandler) cancel(c *gin.Context, purge bool) {
	userID, id, ok := browserModelIdentity(c)
	if !ok {
		return
	}
	receipt, err := h.ops.Cancel(c.Request.Context(), userID, id, purge)
	if !response.ErrorFrom(c, err) {
		response.Success(c, receipt)
	}
}

func (h *BrowserModelOperationHandler) Events(c *gin.Context) {
	userID, id, ok := browserModelIdentity(c)
	if !ok {
		return
	}
	after := 0
	if cursor := c.Query("after"); cursor != "" {
		var err error
		after, err = strconv.Atoi(cursor)
		if err != nil || after < 0 || after > 4<<20 {
			response.ErrorFrom(c, errBrowserModelInvalid)
			return
		}
	}
	if h.acquireEvents(c) {
		defer func() { <-h.streams }()
		h.writeEvents(c, userID, id, after)
	}
}

func (h *BrowserModelOperationHandler) acquireEvents(c *gin.Context) bool {
	select {
	case h.streams <- struct{}{}:
		return true
	default:
		response.ErrorFrom(c, service.ErrBrowserModelCapacity)
		return false
	}
}

func (h *BrowserModelOperationHandler) writeEvents(c *gin.Context, userID int64, id string, after int) {
	ctx := c.Request.Context()
	c.Header("X-Accel-Buffering", "no")
	wroteSSE := false
	keepalive := time.NewTicker(8 * time.Second)
	defer keepalive.Stop()
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	for ctx.Err() == nil {
		receipt, events, changed, err := h.ops.Events(ctx, userID, id, after)
		if err != nil || receipt.ReplayExpired {
			if !wroteSSE {
				if err == nil {
					err = errBrowserModelReplayExpired
				}
				response.ErrorFrom(c, err)
			}
			return
		}
		c.Header("X-HaHaCode-Request-ID", receipt.RequestID)
		if events != "" {
			c.Header("Content-Type", "text/event-stream; charset=utf-8")
			if _, err := io.WriteString(c.Writer, events); err != nil {
				return
			}
			c.Writer.Flush()
			wroteSSE, after = true, receipt.LastEventID
		}
		if receipt.Status != service.BrowserModelRunning {
			if !wroteSSE {
				if after > receipt.LastEventID {
					response.ErrorFrom(c, errBrowserModelCursor)
					return
				}
				if receipt.Status != service.BrowserModelSucceeded && (after <= 0 || after != receipt.LastEventID) {
					writeBrowserModelFailure(c, receipt)
					return
				}
				c.Header("Content-Type", "text/event-stream; charset=utf-8")
				c.Status(http.StatusOK)
			}
			return
		}
		var pollTick <-chan time.Time
		if changed == nil {
			pollTick = poll.C
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-pollTick:
		case <-keepalive.C:
			c.Header("Content-Type", "text/event-stream; charset=utf-8")
			if _, err := io.WriteString(c.Writer, ": keepalive\n\n"); err != nil {
				return
			}
			wroteSSE = true
			c.Writer.Flush()
		}
	}
}

func writeBrowserModelFailure(c *gin.Context, receipt service.BrowserModelReceipt) {
	status := receipt.HTTPStatus
	if status < 400 || status > 599 {
		status = http.StatusConflict
	}
	message := "The workbench model operation failed"
	switch receipt.Status {
	case service.BrowserModelUnknown:
		message = "The model operation did not produce a confirmed complete response"
	case service.BrowserModelCancelled:
		message = "The model operation was cancelled"
	}
	if receipt.RetryAfterMillis > 0 {
		c.Header("Retry-After", strconv.FormatInt((receipt.RetryAfterMillis+999)/1000, 10))
	}
	c.JSON(status, gin.H{"error": gin.H{"type": "api_error", "code": receipt.ErrorCode, "message": message,
		"retryable": receipt.Retryable, "retry_after_ms": receipt.RetryAfterMillis}})
}
