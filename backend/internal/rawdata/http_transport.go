package rawdata

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
)

type httpRequestKey struct{}

type modelRequest struct {
	provider string
	model    string
	body     []byte
}

// NewModelRequest annotates an outgoing model invocation with its final
// serialized body. That body must remain immutable for the lifetime of req.
func NewModelRequest(ctx context.Context, method, target string, body []byte, provider, model string) (*http.Request, error) {
	if Active(ctx) {
		if model == "" {
			model = requestmodel.FromJSON(body)
		}
		ctx = context.WithValue(ctx, httpRequestKey{}, modelRequest{provider: provider, model: model, body: body})
	}
	return http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
}

// StartHTTP observes one gateway-level upstream attempt. net/http can
// transparently replay the same body and the capture does not modify GetBody.
func StartHTTP(req *http.Request, boundary string) *Attempt {
	if req == nil || !Active(req.Context()) {
		return nil
	}
	meta, ok := req.Context().Value(httpRequestKey{}).(modelRequest)
	if !ok {
		return nil
	}
	attempt := Start(req.Context(), meta.provider, meta.model, "http", boundary)
	if attempt != nil {
		attempt.AddCredentials(Credentials(req)...)
		attempt.Request(meta.body)
	}
	return attempt
}

// TraceHTTPWrite keeps the original request body and replay callback intact.
// A write notification confirms the local transport wrote the request, not
// whether the upstream application received it.
func TraceHTTPWrite(ctx context.Context, attempt *Attempt) context.Context {
	if attempt == nil {
		return ctx
	}
	var waiting, accepted atomic.Bool
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		Wait100Continue: func() {
			accepted.Store(false)
			waiting.Store(true)
		},
		Got100Continue: func() { accepted.Store(true) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			// In HTTP/1, a final response can stop Expect: 100-continue with a
			// successful write notification even when no body was sent.
			if info.Err == nil && (!waiting.Load() || accepted.Load()) {
				attempt.RequestEnd()
			}
		},
	})
}

// ObserveHTTP wraps only an admitted response. It never consumes additional
// bytes and preserves both the read result and the underlying Close behavior.
func ObserveHTTP(req *http.Request, resp *http.Response, attempt *Attempt, explicitPluginEnd *atomic.Bool) {
	if attempt == nil {
		return
	}
	if resp == nil {
		attempt.Fail("transport_error")
		return
	}
	attempt.AddCredentials(Credentials(&http.Request{Header: resp.Header})...)
	attempt.SetStatus(resp.StatusCode)
	if resp.Request != nil && (resp.Request.Method != req.Method || resp.Request.URL.String() != req.URL.String()) {
		attempt.Incomplete("http_redirect")
		return
	}
	protocol := "http"
	if strings.EqualFold(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]), "text/event-stream") {
		protocol = "sse"
	}
	attempt.SetProtocol(protocol)
	if resp.Body == nil || resp.Body == http.NoBody {
		attempt.End(resp.StatusCode, "eof")
		return
	}
	resp.Body = &observedHTTPBody{body: resp.Body, attempt: attempt, status: resp.StatusCode, explicitPluginEnd: explicitPluginEnd}
}

type observedHTTPBody struct {
	body              io.ReadCloser
	attempt           *Attempt
	status            int
	explicitPluginEnd *atomic.Bool
	finish            sync.Once
}

func (b *observedHTTPBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	if n > 0 {
		b.attempt.Response(p[:n])
	}
	if err == io.EOF {
		b.finish.Do(func() {
			if b.explicitPluginEnd == nil {
				b.attempt.End(b.status, "eof")
			} else if b.explicitPluginEnd.Load() {
				b.attempt.End(b.status, "plugin_end")
			} else {
				b.attempt.Incomplete("plugin_missing_end")
			}
		})
	} else if err != nil {
		b.finish.Do(func() { b.attempt.Incomplete("read_error") })
	}
	return n, err
}

func (b *observedHTTPBody) Close() error {
	err := b.body.Close()
	b.finish.Do(func() { b.attempt.End(b.status, "closed") })
	return err
}
