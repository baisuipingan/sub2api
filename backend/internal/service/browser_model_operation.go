package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/tidwall/gjson"
)

const (
	BrowserModelMaxRequestBytes = 2 << 20
	// 推理模型（如 DeepSeek 等）单轮写入长 HTML 文件时，逐 token SSE JSON 包装帧易超 4MiB；
	// 放宽至 16MiB 避免正常生成被误判为 MODEL_RESPONSE_TOO_LARGE。
	browserModelMaxReplayBytes = 16 << 20
	browserModelCallTimeout    = 5 * time.Minute
	browserModelMaxActive      = 12
	browserModelHotReplayLimit = 6
	browserModelHotReplayTTL   = 90 * time.Second
)

var (
	ErrBrowserModelNotFound = infraerrors.NotFound("MODEL_OPERATION_NOT_FOUND", "Model operation not found")
	ErrBrowserModelConflict = infraerrors.Conflict("MODEL_OPERATION_CONFLICT", "This operation ID is bound to another request")
	ErrBrowserModelCapacity = infraerrors.TooManyRequests("MODEL_OPERATION_CAPACITY", "Model operations are busy. Retry with the same operation ID.")
	ErrBrowserModelKey      = infraerrors.Forbidden("MODEL_OPERATION_KEY_UNAVAILABLE", "The managed workbench API key is unavailable")
)

type BrowserModelStatus string

const (
	BrowserModelRunning   BrowserModelStatus = "running"
	BrowserModelSucceeded BrowserModelStatus = "succeeded"
	BrowserModelFailed    BrowserModelStatus = "failed"
	BrowserModelCancelled BrowserModelStatus = "cancelled"
	BrowserModelUnknown   BrowserModelStatus = "unknown"
)

type BrowserModelReceipt struct {
	OperationID      string             `json:"operation_id"`
	RequestID        string             `json:"request_id"`
	Status           BrowserModelStatus `json:"status"`
	HTTPStatus       int                `json:"http_status,omitempty"`
	ErrorCode        string             `json:"error_code,omitempty"`
	Retryable        bool               `json:"retryable"`
	RetryAfterMillis int64              `json:"retry_after_ms,omitempty"`
	LastEventID      int                `json:"last_event_id"`
	ReplayExpired    bool               `json:"replay_expired"`
	CancelRequested  bool               `json:"cancel_requested"`
	APIKeyID         int64              `json:"-"`
	Digest           []byte             `json:"-"`
	Events           string             `json:"-"`
}

type BrowserModelOperationRepository interface {
	Get(ctx context.Context, userID int64, operationID string, includeEvents bool) (BrowserModelReceipt, error)
	Admit(ctx context.Context, userID, groupID int64, receipt BrowserModelReceipt) (BrowserModelReceipt, bool, error)
	Dispatch(ctx context.Context, userID int64, receipt BrowserModelReceipt) (bool, error)
	Cancel(ctx context.Context, userID int64, receipt BrowserModelReceipt, purge bool) (BrowserModelReceipt, error)
	Finish(ctx context.Context, userID int64, receipt BrowserModelReceipt) (BrowserModelReceipt, error)
	Cleanup(ctx context.Context) (int64, error)
}

type browserModelKey struct {
	userID int64
	id     string
}

type browserModelHotReplay struct {
	stream    *browserModelStream
	expiresAt time.Time
}

type BrowserModelOperations struct {
	repo  BrowserModelOperationRepository
	ctx   context.Context
	stop  context.CancelFunc
	slots chan struct{}
	mu    sync.Mutex
	live  map[browserModelKey]*browserModelStream
	hot   map[browserModelKey]browserModelHotReplay
	wg    sync.WaitGroup
}

func ProvideBrowserModelOperations(repo BrowserModelOperationRepository) *BrowserModelOperations {
	ctx, stop := context.WithCancel(context.Background())
	s := &BrowserModelOperations{repo: repo, ctx: ctx, stop: stop, slots: make(chan struct{}, browserModelMaxActive), live: make(map[browserModelKey]*browserModelStream), hot: make(map[browserModelKey]browserModelHotReplay)}
	s.wg.Go(s.cleanup)
	return s
}

func (s *BrowserModelOperations) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stop()
	clear(s.hot)
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *BrowserModelOperations) cleanup() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
		for ctx.Err() == nil {
			n, err := s.repo.Cleanup(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("browser model replay cleanup failed", "error", err)
			}
			if n < 100 || err != nil {
				break
			}
		}
		cancel()
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func browserModelRequestID(userID int64, id string) string {
	digest := sha256.Sum256(fmt.Appendf(nil, "browser-model:%d:%s", userID, id))
	return "hahacode-model-" + hex.EncodeToString(digest[:20])
}

func legacyBrowserModelDigest(body []byte) []byte {
	digest := sha256.New()
	_, _ = digest.Write([]byte("deepseek\x00"))
	_, _ = digest.Write(body)
	return digest.Sum(nil)
}

func checkBrowserModelDigest(prior, requested BrowserModelReceipt, body []byte) error {
	// A cancellation tombstone can be created before a delayed POST arrives.
	if prior.APIKeyID == 0 {
		return nil
	}
	if prior.APIKeyID != requested.APIKeyID {
		return ErrBrowserModelConflict
	}
	if bytes.Equal(prior.Digest, requested.Digest) {
		return nil
	}
	// Accept both fingerprint versions for an existing operation with the
	// same body and key. Header changes must never cause redispatch.
	digest := sha256.Sum256(body)
	counterpart := digest[:]
	if bytes.Equal(requested.Digest, counterpart) {
		counterpart = legacyBrowserModelDigest(body)
	}
	if bytes.Equal(prior.Digest, counterpart) {
		return nil
	}
	return ErrBrowserModelConflict
}

// Start commits ownership of one model call before invoking the gateway. The
// supplied function must only capture request values independent of Gin.
func (s *BrowserModelOperations) Start(ctx context.Context, userID, keyID, groupID int64, id string, body []byte,
	dispatch func(context.Context, http.ResponseWriter)) (BrowserModelReceipt, error) {
	receivedAt := time.Now()
	legacyProvider, _ := ctx.Value(ctxkey.WorkbenchLegacyResponsesProvider).(string)
	digest := sha256.Sum256(body)
	requested := BrowserModelReceipt{OperationID: id, APIKeyID: keyID, RequestID: browserModelRequestID(userID, id), Digest: digest[:]}
	if legacyProvider == PlatformDeepseek {
		requested.Digest = legacyBrowserModelDigest(body)
	}
	prior, err := s.repo.Get(ctx, userID, id, false)
	if err == nil {
		return prior, checkBrowserModelDigest(prior, requested, body)
	}
	if !errors.Is(err, ErrBrowserModelNotFound) {
		return prior, err
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return prior, ErrBrowserModelCapacity
	}
	// User cancellation and redeploys can race admission. Never make a
	// second upstream attempt for a row whose outcome is uncertain.
	prior, created, err := s.repo.Admit(ctx, userID, groupID, requested)
	if err != nil || !created {
		<-s.slots
		if err == nil {
			err = checkBrowserModelDigest(prior, requested, body)
		}
		return prior, err
	}
	key := browserModelKey{userID: userID, id: id}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		<-s.slots
		return prior, ErrBrowserModelCapacity
	}
	callCtx, cancel := context.WithTimeout(s.ctx, browserModelCallTimeout)
	callCtx = context.WithValue(callCtx, ctxkey.WorkbenchLegacyResponsesProvider, legacyProvider)
	stream := newBrowserModelStream(prior, cancel)
	s.live[key] = stream
	s.wg.Go(func() {
		defer cancel()
		defer func() { <-s.slots }()
		defer s.releaseLiveStream(key, stream)
		s.run(callCtx, key, groupID, stream, gjson.GetBytes(body, "model").String(), receivedAt, dispatch)
	})
	return prior, nil
}

func (s *BrowserModelOperations) run(ctx context.Context, key browserModelKey, groupID int64, stream *browserModelStream, modelID string, receivedAt time.Time,
	dispatch func(context.Context, http.ResponseWriter)) {
	writer := newBrowserModelWriter(stream)
	outcome := workbenchGatewayOutcome{browserModel: true}
	var admitted, forwarded time.Time
	var result BrowserModelReceipt
	defer func() {
		settled := time.Now()
		slog.Info("workbench model operation settled",
			"operation_id", key.id, "request_id", writer.requestID, "model", modelID, "status", result.Status,
			"error_code", result.ErrorCode, "gateway_admission_ms", browserModelElapsed(receivedAt, admitted),
			"upstream_wait_ms", browserModelElapsed(outcome.upstreamStarted, writer.firstSemanticOutput),
			"first_output_ms", browserModelElapsed(admitted, writer.firstSemanticOutput),
			"gateway_call_ms", browserModelElapsed(admitted, forwarded),
			"receipt_commit_ms", browserModelElapsed(forwarded, settled),
			"duration_ms", browserModelElapsed(receivedAt, settled), "cache_read_tokens", outcome.cacheReadTokens)
	}()
	ctx = context.WithValue(ctx, ctxkey.ClientRequestID, stream.receipt.RequestID)
	ctx = context.WithValue(ctx, ctxkey.WorkbenchGroupID, groupID)
	ctx = context.WithValue(ctx, ctxkey.WorkbenchNativeResponses, true)
	ctx = context.WithValue(ctx, ctxkey.WorkbenchGatewayOutcome, &outcome)
	// Check the durable cancellation fence before dispatch, then observe
	// cancellations submitted against any instance while the gateway runs.
	mayDispatch, checkErr := s.repo.Dispatch(ctx, key.userID, BrowserModelReceipt{OperationID: key.id, RequestID: writer.requestID})
	switch {
	case checkErr != nil:
		writer.receipt = BrowserModelReceipt{Status: BrowserModelUnknown, ErrorCode: "MODEL_OPERATION_STATUS_UNAVAILABLE"}
	case !mayDispatch:
		writer.receipt = BrowserModelReceipt{Status: BrowserModelUnknown, ErrorCode: "MODEL_OPERATION_INTERRUPTED"}
	default:
		admitted = time.Now()
		stopWatch := make(chan struct{})
		go s.watchCancellation(ctx, key, stream, stopWatch)
		func() {
			defer close(stopWatch)
			defer func() {
				if recovered := recover(); recovered != nil {
					slog.Error("browser model gateway panic", "request_id", writer.requestID)
					writer.receipt = BrowserModelReceipt{Status: BrowserModelUnknown, ErrorCode: "MODEL_OPERATION_INTERRUPTED"}
				}
			}()
			dispatch(ctx, writer)
		}()
	}
	forwarded = time.Now()
	result = writer.result(ctx, outcome)
	result.Events = redactBrowserModelReplay(result.Events, outcome.privateModelReasoning)
	storeCtx, stopStore := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopStore()
	stored, err := s.repo.Finish(storeCtx, key.userID, result)
	if err != nil {
		// A lost database acknowledgement can still have committed. Check the
		// receipt before retrying the idempotent status transition.
		stored, err = s.repo.Get(storeCtx, key.userID, key.id, true)
		if err == nil && stored.Status == BrowserModelRunning {
			stored, err = s.repo.Finish(storeCtx, key.userID, result)
		}
	}
	if err != nil {
		slog.Error("browser model receipt persistence failed", "request_id", result.RequestID, "error", err)
		result.Status, result.ErrorCode, result.Retryable = BrowserModelUnknown, "MODEL_OPERATION_RESULT_UNCONFIRMED", false
		stream.finish(result, "")
		return
	}
	if stored.ReplayExpired || stored.Status != result.Status || stored.LastEventID != result.LastEventID {
		result.Status, result.ErrorCode = stored.Status, stored.ErrorCode
		stream.finish(stored, "")
		return
	}
	stream.finish(stored, writer.committedTerminal)
}

func browserModelElapsed(start, finish time.Time) int64 {
	if start.IsZero() || finish.IsZero() {
		return -1
	}
	return finish.Sub(start).Milliseconds()
}

func (s *BrowserModelOperations) watchCancellation(ctx context.Context, key browserModelKey, stream *browserModelStream, done <-chan struct{}) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-tick.C:
			check, stop := context.WithTimeout(ctx, time.Second)
			prior, err := s.repo.Get(check, key.userID, key.id, false)
			stop()
			if err == nil && prior.CancelRequested {
				stream.markCancelled(prior.ReplayExpired)
				stream.cancel()
				return
			}
		}
	}
}

func (s *BrowserModelOperations) Get(ctx context.Context, userID int64, id string) (BrowserModelReceipt, error) {
	if stream := s.stream(userID, id); stream != nil {
		receipt, _, _ := stream.eventsAfter(math.MaxInt)
		return receipt, nil
	}
	return s.repo.Get(ctx, userID, id, false)
}

func (s *BrowserModelOperations) Cancel(ctx context.Context, userID int64, id string, purge bool) (BrowserModelReceipt, error) {
	receipt, err := s.repo.Cancel(ctx, userID, BrowserModelReceipt{OperationID: id, RequestID: browserModelRequestID(userID, id)}, purge)
	if err == nil {
		key := browserModelKey{userID: userID, id: id}
		s.mu.Lock()
		delete(s.hot, key)
		stream := s.live[key]
		if stream != nil {
			stream.markCancelled(purge)
			stream.cancel()
		}
		s.mu.Unlock()
		// 取消信号下发后在服务端短等上游流收敛（最长 1 秒），直接返回终态减少前端轮询等待
		if stream != nil && receipt.Status == BrowserModelRunning {
			waitCtx, stopWait := context.WithTimeout(ctx, time.Second)
			defer stopWait()
			for {
				latest, _, changed := stream.eventsAfter(math.MaxInt)
				if latest.Status != BrowserModelRunning {
					receipt = latest
					break
				}
				select {
				case <-changed:
				case <-waitCtx.Done():
					return receipt, nil
				}
			}
		}
	}
	return receipt, err
}

func (s *BrowserModelOperations) stream(userID int64, id string) *browserModelStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live[browserModelKey{userID: userID, id: id}]
}

// Keep a small, time-limited in-memory replay after the gateway commits.
// A subscriber reconnecting at the end of a stream can then read the same raw
// cursor range it would have seen while the operation was running.
func (s *BrowserModelOperations) releaseLiveStream(key browserModelKey, stream *browserModelStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.live, key)
	receipt, _, _ := stream.eventsAfter(math.MaxInt)
	if s.ctx.Err() != nil || receipt.Status != BrowserModelSucceeded || receipt.ReplayExpired || receipt.CancelRequested {
		return
	}
	now := time.Now()
	var oldest browserModelKey
	var oldestExpiry time.Time
	for id, entry := range s.hot {
		if !entry.expiresAt.After(now) {
			delete(s.hot, id)
		} else if oldestExpiry.IsZero() || entry.expiresAt.Before(oldestExpiry) {
			oldest, oldestExpiry = id, entry.expiresAt
		}
	}
	if len(s.hot) >= browserModelHotReplayLimit {
		delete(s.hot, oldest)
	}
	s.hot[key] = browserModelHotReplay{stream: stream, expiresAt: now.Add(browserModelHotReplayTTL)}
	// Capture the key and deadline only. Eviction releases the stream even
	// when this timer has yet to run.
	expiry := s.hot[key].expiresAt
	time.AfterFunc(browserModelHotReplayTTL, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if entry, ok := s.hot[key]; ok && entry.expiresAt.Equal(expiry) {
			delete(s.hot, key)
		}
	})
}

func (s *BrowserModelOperations) replayStreams(key browserModelKey) (*browserModelStream, *browserModelStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hot := s.hot[key]
	if !hot.expiresAt.After(time.Now()) {
		delete(s.hot, key)
		hot = browserModelHotReplay{}
	}
	return s.live[key], hot.stream
}

// Events returns a snapshot and an optional local wakeup notification. A nil
// notification with a running receipt comes from a different instance.
func (s *BrowserModelOperations) Events(ctx context.Context, userID int64, id string, after int) (BrowserModelReceipt, string, <-chan struct{}, error) {
	key := browserModelKey{userID: userID, id: id}
	stream, hot := s.replayStreams(key)
	if stream != nil {
		receipt, events, changed := stream.eventsAfter(after)
		return receipt, events, changed, nil
	}
	if hot != nil {
		// The database remains the authority for cancellation and deletion,
		// including a request routed to a different application instance.
		receipt, err := s.repo.Get(ctx, userID, id, false)
		if err != nil || receipt.ReplayExpired {
			return receipt, "", nil, err
		}
		if receipt.Status == BrowserModelSucceeded && !receipt.CancelRequested {
			_, events, _ := hot.eventsAfter(after)
			return receipt, events, nil, nil
		}
	}
	receipt, err := s.repo.Get(ctx, userID, id, true)
	events := receipt.Events
	// Replay is newline-delimited SSE with our own consecutive id headers.
	for index := 0; index < after && events != ""; index++ {
		_, events, _ = strings.Cut(events, "\n\n")
	}
	receipt.Events = ""
	return receipt, events, nil, err
}
