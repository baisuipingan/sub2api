package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"golang.org/x/net/html"
)

var (
	ErrOfficeSearchUnavailable      = errors.New("workbench search is unavailable")
	ErrOfficeSearchModelUnsupported = errors.New("workbench model does not support search tools")
	errWorkbenchWebReadURLInvalid   = errors.New("the web read URL is invalid")
	errWorkbenchWebReadContentType  = errors.New("the web page content type is unsupported")
	errWorkbenchWebReadTooLarge     = errors.New("the web page exceeds its read limit")
)

type workbenchWebPageStatus int

func (status workbenchWebPageStatus) Error() string { return fmt.Sprintf("page status %d", status) }

func officeReadURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(raw) > 4096 || (u.Scheme != "https" && u.Scheme != "http") || (u.Port() != "" && u.Port() != "80" && u.Port() != "443") {
		return ErrOfficeInvalid
	}
	return nil
}
func (s *OfficeAgentService) Search(ctx context.Context, lease OfficeRunLease, id, query string, maximum int) (json.RawMessage, error) {
	if !lease.Run.SearchEnabled || len(query) > 2000 || strings.TrimSpace(query) == "" {
		return nil, ErrOfficeInvalid
	}
	if s.search == nil {
		return nil, ErrOfficeSearchUnavailable
	}
	maximum = max(1, min(maximum, 8))
	input, _ := json.Marshal(map[string]any{"tool": "web_search", "query": query, "max_results": maximum})
	return s.officeNetworkTool(ctx, lease, id, "web_search", input, func(call context.Context) (any, error) {
		var turn struct {
			SearchPrice float64 `json:"search_price_per_1000_usd"`
		}
		if err := json.Unmarshal(lease.Run.Parameters, &turn); err != nil {
			return nil, err
		}
		price := turn.SearchPrice / 1000
		operation, err := s.search.Search(call, HaHaSearchInput{
			UserID: lease.Run.UserID, APIKeyID: lease.Run.APIKeyID,
			OperationID: workbenchSearchOperationID(lease.Run.ID, id), Query: query,
			Limit: maximum, ExpectedPriceUSD: &price,
			WorkbenchGroupID: lease.Run.GroupID, WorkbenchRunID: lease.Run.ID, WorkbenchOperationID: id,
		})
		if err != nil {
			return nil, err
		}
		if operation.Status != HaHaSearchSucceeded && operation.ErrorCode != "SEARCH_NO_RESULTS" {
			return operation, &workbenchSearchFailure{code: operation.ErrorCode}
		}
		return operation, nil
	})
}

func workbenchSearchOperationID(runID, operationID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("workbench-search:"+runID+":"+operationID)).String()
}

type workbenchSearchFailure struct{ code string }

func (e *workbenchSearchFailure) Error() string { return "search could not be completed" }

func (s *OfficeAgentService) ReadWeb(ctx context.Context, lease OfficeRunLease, id, raw string) (json.RawMessage, error) {
	if !lease.Run.SearchEnabled {
		return nil, ErrOfficeInvalid
	}
	if e := officeReadURL(raw); e != nil {
		return nil, e
	}
	input, _ := json.Marshal(map[string]string{"tool": "web_read", "url": raw})
	return s.officeNetworkTool(ctx, lease, id, "web_read", input, func(call context.Context) (any, error) {
		req, e := http.NewRequestWithContext(call, http.MethodGet, raw, nil)
		if e != nil {
			return nil, e
		}
		req.Header.Set("User-Agent", "HaHaCode-Workbench/1.0")
		req.Header.Set("Accept", "text/html,text/plain")
		resp, e := officeWebClient.Do(req)
		if e != nil {
			return nil, e
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != 200 {
			if !lease.Run.BrowserDriven {
				return nil, fmt.Errorf("page status %d", resp.StatusCode)
			}
			return nil, workbenchWebPageStatus(resp.StatusCode)
		}
		contentType := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(contentType, "text/html") && !strings.HasPrefix(contentType, "text/plain") {
			if !lease.Run.BrowserDriven {
				return nil, ErrOfficeInvalid
			}
			return nil, errWorkbenchWebReadContentType
		}
		body, e := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
		if !lease.Run.BrowserDriven && (e != nil || len(body) > 2<<20) {
			return nil, ErrOfficeBudgetExceeded
		}
		if e != nil {
			return nil, e
		}
		if len(body) > 2<<20 {
			return nil, errWorkbenchWebReadTooLarge
		}
		text := string(body)
		if strings.HasPrefix(contentType, "text/html") {
			var out strings.Builder
			tokenizer := html.NewTokenizer(strings.NewReader(text))
			skip := 0
			for {
				kind := tokenizer.Next()
				if kind == html.ErrorToken {
					break
				}
				token := tokenizer.Token()
				if kind == html.StartTagToken && (token.Data == "script" || token.Data == "style" || token.Data == "noscript") {
					skip++
				}
				if kind == html.EndTagToken && (token.Data == "script" || token.Data == "style" || token.Data == "noscript") {
					skip = max(0, skip-1)
				}
				if kind == html.TextToken && skip == 0 {
					t := strings.TrimSpace(token.Data)
					if t != "" {
						_, _ = out.WriteString(t)
						_ = out.WriteByte('\n')
					}
					if out.Len() > 64<<10 {
						break
					}
				}
			}
			text = out.String()
		}
		runes := []rune(text)
		if len(runes) > 16000 {
			text = string(runes[:16000])
		}
		return map[string]any{"url": resp.Request.URL.String(), "text": text}, nil
	})
}
func (s *OfficeAgentService) officeNetworkTool(ctx context.Context, lease OfficeRunLease, id, tool string, input json.RawMessage, call func(context.Context) (any, error)) (json.RawMessage, error) {
	op, execute, e := s.PrepareTool(ctx, lease, id, input)
	if e != nil {
		return nil, e
	}
	if !execute {
		if op.Result == nil {
			return nil, ErrOfficeResultUnknown
		}
		return op.Result.Output, nil
	}
	toolCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result, e := call(toolCtx)
	receipt, e := officeNetworkReceipt(tool, result, e, toolCtx.Err())
	if e != nil {
		return nil, e
	}
	store, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if _, e = s.CompleteTool(store, lease, id, receipt); e != nil {
		return nil, e
	}
	return receipt.Output, nil
}

func officeNetworkReceipt(tool string, result any, err, contextErr error) (OfficeOperationResult, error) {
	receipt := OfficeOperationResult{}
	if err != nil {
		receipt.ErrorCode, receipt.ToolStatus = workbenchNetworkOutcome(tool, err, contextErr)
		var audit *haHaSearchAuditError
		if errors.As(err, &audit) {
			receipt.ErrorMessage = infraerrors.Message(audit)
		}
		receipt.ErrorMessage = workbenchToolErrorMessage(tool, receipt, receipt.ToolStatus)
		failure := map[string]string{"error": receipt.ErrorCode, "message": receipt.ErrorMessage}
		if search, ok := result.(*HaHaSearchOperation); ok && search != nil && haHaSearchProviderSupported(search.Provider) {
			failure["provider"] = search.Provider
		}
		result = failure
	}
	receipt.Output, err = json.Marshal(result)
	return receipt, err
}

func workbenchNetworkOutcome(tool string, err, contextErr error) (code, status string) {
	if errors.Is(contextErr, context.Canceled) || errors.Is(err, context.Canceled) {
		return "TOOL_CANCELLED", "cancelled"
	}
	var timeout net.Error
	timedOut := errors.Is(contextErr, context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout()
	if tool == "web_read" {
		switch {
		case timedOut:
			return "WEB_READ_TIMEOUT", "failed"
		case errors.Is(err, ErrOfficeSearchUnavailable):
			return "WEB_READ_UNAVAILABLE", "failed"
		case errors.Is(err, errWorkbenchWebReadURLInvalid):
			return "WEB_READ_URL_INVALID", "failed"
		case errors.Is(err, errWorkbenchWebReadContentType):
			return "WEB_READ_UNSUPPORTED_CONTENT", "failed"
		case errors.Is(err, errWorkbenchWebReadTooLarge):
			return "WEB_READ_TOO_LARGE", "failed"
		}
		var status workbenchWebPageStatus
		if errors.As(err, &status) {
			switch int(status) {
			case http.StatusUnauthorized, http.StatusForbidden:
				return "WEB_READ_ACCESS_DENIED", "failed"
			case http.StatusNotFound, http.StatusGone:
				return "WEB_READ_NOT_FOUND", "failed"
			case http.StatusTooManyRequests:
				return "WEB_READ_RATE_LIMITED", "failed"
			}
		}
		return "WEB_READ_FAILED", "failed"
	}
	switch {
	case timedOut:
		return "SEARCH_TIMEOUT", "failed"
	case errors.Is(err, ErrHaHaSearchUnavailable), errors.Is(err, ErrOfficeSearchUnavailable):
		return "SEARCH_UNAVAILABLE", "failed"
	case errors.Is(err, ErrHaHaSearchInvalid):
		return "SEARCH_QUERY_INVALID", "failed"
	case errors.Is(err, ErrHaHaSearchInsufficient):
		return "SEARCH_INSUFFICIENT_BALANCE", "failed"
	case errors.Is(err, ErrHaHaSearchPriceChanged):
		return "SEARCH_PRICE_CHANGED", "failed"
	case errors.Is(err, ErrOfficeRouteChanged):
		return "MODEL_ROUTE_CHANGED", "failed"
	case errors.Is(err, ErrGroupNotAllowed), errors.Is(err, ErrHaHaSearchKey):
		return "GROUP_NOT_ALLOWED", "failed"
	}
	var audit *haHaSearchAuditError
	if errors.As(err, &audit) {
		return infraerrors.Reason(audit), "failed"
	}
	var failure *workbenchSearchFailure
	if errors.As(err, &failure) && officeIdentifier(failure.code, 64) {
		return failure.code, "failed"
	}
	return "SEARCH_FAILED", "failed"
}
