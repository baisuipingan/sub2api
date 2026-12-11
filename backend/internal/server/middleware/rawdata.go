package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// CaptureGatewayRawdata establishes an authenticated capture scope. Bodies are
// copied only by upstream transport adapters after model mapping.
func CaptureGatewayRawdata() gin.HandlerFunc {
	return func(c *gin.Context) {
		manager := rawdata.Default()
		if !manager.Enabled() {
			c.Next()
			return
		}
		request := c.Request
		if request == nil || c.Param("subpath") != "" && service.IsOpenAIResponsesInputTokensRequestPath(c) {
			c.Next()
			return
		}
		apiKey, ok := GetAPIKeyFromContext(c)
		subject, authenticated := GetAuthSubjectFromContext(c)
		if !ok || !authenticated || apiKey == nil || apiKey.GroupID == nil {
			c.Next()
			return
		}
		if modelAction := c.Param("modelAction"); modelAction != "" {
			modelAction = strings.TrimPrefix(modelAction, "/")
			separator := strings.LastIndexByte(modelAction, ':')
			if separator < 0 {
				c.Next()
				return
			}
			action := modelAction[separator+1:]
			if action != "generateContent" && action != "streamGenerateContent" {
				c.Next()
				return
			}
		}
		ctx := request.Context()
		var requestBody []byte
		preread, bodyAvailable := request.Body.(*httputil.PrereadBody)
		if bodyAvailable {
			requestBody = preread.Bytes()
		}
		if request.Method == http.MethodGet {
			// WebSocket handshakes carry no body, so resolving the ID here is cheap.
			requestID := rawdataRequestID(request.Header, requestBody, ctx)
			ctx = rawdata.SocketScope(ctx, *apiKey.GroupID, subject.UserID, requestID)
			defer rawdata.FinishSocketTurn(ctx)
		} else {
			ctx = manager.Begin(ctx, *apiKey.GroupID, subject.UserID, "")
			if !rawdata.Active(ctx) {
				c.Next()
				return
			}
			// Resolved only after Begin accepted the request, so traffic outside the
			// capture scope never pays for scanning its body for a thread ID.
			rawdata.SetRequestID(ctx, rawdataRequestID(request.Header, requestBody, ctx))
			sessionID := request.Header.Get("session-id")
			if strings.TrimSpace(sessionID) == "" {
				sessionID = request.Header.Get("session_id")
			}
			if bodyAvailable {
				rawdata.ObserveClientSession(ctx, requestBody, sessionID)
			} else {
				rawdata.ObserveClientSession(ctx, nil, sessionID)
			}
			defer rawdata.Finish(ctx)
		}
		c.Request = request.WithContext(ctx)
		c.Next()
	}
}

// rawdataClientRequestID returns the request ID the client itself sent in its
// headers. It deliberately ignores the IDs the gateway generates (RequestLogger,
// ClientRequestID); rawdataRequestID falls back to those only after every
// client-supplied identity is exhausted.
func rawdataClientRequestID(header http.Header) string {
	for _, name := range []string{"X-Request-ID", "X-Client-Request-ID"} {
		if value := strings.TrimSpace(header.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

// rawdataRequestID picks the archived request_id, preferring what the client
// supplied: an explicit request ID header, then its Codex thread identity from
// headers or body. Requests sharing a thread therefore share a request_id.
// Without either it uses the gateway's client request ID, the same value echoed
// to the client as X-Client-Request-ID and logged by Ops, so the record stays
// correlatable. On gateway routes ClientRequestID always runs first, so the
// result is never blank there; "" only comes back when no ID exists at all.
func rawdataRequestID(header http.Header, body []byte, ctx context.Context) string {
	if requestID := rawdataClientRequestID(header); requestID != "" {
		return requestID
	}
	for _, name := range []string{"thread-id", "thread_id"} {
		if threadID := strings.TrimSpace(header.Get(name)); threadID != "" {
			return threadID
		}
	}
	if metadata := gjson.Parse(header.Get("x-codex-turn-metadata")); metadata.IsObject() {
		if threadID := strings.TrimSpace(metadata.Get("thread_id").String()); threadID != "" {
			return threadID
		}
	}
	if threadID := rawdataThreadID(body); threadID != "" {
		return threadID
	}
	if ctx != nil {
		if requestID, _ := ctx.Value(ctxkey.ClientRequestID).(string); strings.TrimSpace(requestID) != "" {
			return strings.TrimSpace(requestID)
		}
		if requestID, _ := ctx.Value(ctxkey.RequestID).(string); strings.TrimSpace(requestID) != "" {
			return strings.TrimSpace(requestID)
		}
	}
	return ""
}

func rawdataThreadID(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	request := gjson.ParseBytes(body)
	for _, object := range []gjson.Result{request, request.Get("request")} {
		for _, field := range []string{"thread_id", "client_metadata.thread_id", "metadata.thread_id"} {
			if threadID := strings.TrimSpace(object.Get(field).String()); threadID != "" {
				return threadID
			}
		}
		metadata := object.Get("client_metadata.x-codex-turn-metadata")
		if metadata.Type == gjson.String {
			metadata = gjson.Parse(metadata.String())
		}
		if threadID := strings.TrimSpace(metadata.Get("thread_id").String()); threadID != "" {
			return threadID
		}
	}
	return ""
}
