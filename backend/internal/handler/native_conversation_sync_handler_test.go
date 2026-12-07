package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type nativeConversationMemoryRepo struct {
	mu      sync.Mutex
	records map[int64]map[string]service.NativeConversationRecord
}

func newNativeConversationMemoryRepo() *nativeConversationMemoryRepo {
	return &nativeConversationMemoryRepo{records: make(map[int64]map[string]service.NativeConversationRecord)}
}

func (r *nativeConversationMemoryRepo) Get(_ context.Context, userID int64, id string) (service.NativeConversationRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.records[userID][id]
	if !ok {
		return service.NativeConversationRecord{}, service.ErrNativeConversationNotFound
	}
	return record, nil
}

func (r *nativeConversationMemoryRepo) GetNativeConversationSummary(ctx context.Context, userID int64, id string) (service.NativeConversationRecord, error) {
	record, err := r.Get(ctx, userID, id)
	record.Snapshot = nil
	return record, err
}

func (r *nativeConversationMemoryRepo) NativeConversationChanges(context.Context, int64, string, service.NativeConversationChangeQuery) (service.NativeConversationChanges, error) {
	return service.NativeConversationChanges{}, nil
}

func (r *nativeConversationMemoryRepo) AppendNativeConversationTurn(context.Context, int64, string, service.NativeConversationAppend) (service.NativeConversationMutation, bool, error) {
	return service.NativeConversationMutation{}, false, nil
}

func (r *nativeConversationMemoryRepo) RenameNativeConversation(context.Context, int64, string, service.NativeConversationRename) (service.NativeConversationMutation, bool, error) {
	return service.NativeConversationMutation{}, false, nil
}

func (r *nativeConversationMemoryRepo) PinNativeConversation(_ context.Context, userID int64, id string, input service.NativeConversationPin) (service.NativeConversationMutation, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.records[userID][id]
	if !ok {
		return service.NativeConversationMutation{}, false, service.ErrNativeConversationNotFound
	}
	result := service.NativeConversationMutation{Conversation: current, Revision: current.Revision}
	if current.Deleted {
		return result, true, nil
	}
	if current.Archived && *input.Pinned {
		return result, false, service.ErrNativeConversationInvalid
	}
	if current.Pinned == *input.Pinned {
		return result, false, nil
	}
	if current.PinRevision != input.ExpectedPinRevision {
		return result, true, nil
	}
	current.Pinned = *input.Pinned
	current.PinRevision++
	if current.Pinned {
		now := time.Now().UTC()
		current.PinnedAt = &now
	} else {
		current.PinnedAt = nil
	}
	r.records[userID][id] = current
	result.Conversation = current
	return result, false, nil
}

func (r *nativeConversationMemoryRepo) List(context.Context, int64, string, int) ([]service.NativeConversationRecord, string, error) {
	return nil, "", nil
}

func (r *nativeConversationMemoryRepo) Put(_ context.Context, userID int64, id string, expected int64, parent string, snapshot service.NativeConversationSnapshot) (service.NativeConversationRecord, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.records[userID] == nil {
		r.records[userID] = make(map[string]service.NativeConversationRecord)
	}
	current, exists := r.records[userID][id]
	if exists && (current.Deleted || current.Revision != expected) {
		return current, true, nil
	}
	if !exists && expected != 0 {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationNotFound
	}
	now := time.Now().UTC()
	revision := int64(1)
	if exists {
		revision = current.Revision + 1
		now = current.CreatedAt
	}
	record := service.NativeConversationRecord{ID: id, Title: snapshot.Title, Revision: revision, BranchFrom: parent,
		Snapshot: &snapshot, CreatedAt: now, UpdatedAt: time.Now().UTC()}
	r.records[userID][id] = record
	return record, false, nil
}

func (r *nativeConversationMemoryRepo) Delete(_ context.Context, userID int64, id string, expected int64, _ ...bool) (service.NativeConversationRecord, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.records[userID][id]
	if !ok {
		return service.NativeConversationRecord{}, false, service.ErrNativeConversationNotFound
	}
	if current.Deleted {
		return current, false, nil
	}
	if current.Revision != expected {
		return current, true, nil
	}
	current.Revision++
	current.Title = "Deleted"
	current.Snapshot = nil
	current.Deleted = true
	current.UpdatedAt = time.Now().UTC()
	r.records[userID][id] = current
	return current, false, nil
}

func nativeConversationSyncRouter(repo service.NativeConversationSyncRepository, userID int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	h := NewNativeConversationSyncHandler(service.NewNativeConversationSyncService(repo))
	router.Use(func(c *gin.Context) {
		if userID > 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
		}
		c.Next()
	})
	router.GET("/workbench/native-conversations/:id", h.Get)
	router.GET("/workbench/native-conversations/:id/changes", h.Changes)
	router.POST("/workbench/native-conversations/:id/turns", h.AppendTurn)
	router.PUT("/workbench/native-conversations/:id/pin", h.Pin)
	router.PATCH("/workbench/native-conversations/:id", h.Rename)
	router.PUT("/workbench/native-conversations/:id", h.Put)
	router.DELETE("/workbench/native-conversations/:id", h.Delete)
	return router
}

func TestNativeConversationRoundSyncConditionalRead(t *testing.T) {
	id := uuid.NewString()
	repo := newNativeConversationMemoryRepo()
	path := "/workbench/native-conversations/" + id
	owner := nativeConversationSyncRouter(repo, 7)
	created := nativeConversationSyncRequest(owner, http.MethodPut, path, `{"expected_revision":0,"snapshot":{"version":1,"title":"标题","messages":[],"files":[]}}`)
	require.Equal(t, http.StatusOK, created.Code)
	summary := nativeConversationSyncRequest(owner, http.MethodGet, path+"?view=sync", "")
	require.Equal(t, http.StatusOK, summary.Code)
	require.Contains(t, summary.Body.String(), "标题")
	require.NotContains(t, summary.Body.String(), "snapshot")
	require.Equal(t, `"1"`, summary.Header().Get("ETag"))

	request := httptest.NewRequest(http.MethodGet, path+"?view=sync", nil)
	request.Header.Set("If-None-Match", `W/"1"`)
	recorder := httptest.NewRecorder()
	owner.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusNotModified, recorder.Code)
	require.Empty(t, recorder.Body.String())

	recorder = httptest.NewRecorder()
	nativeConversationSyncRouter(repo, 8).ServeHTTP(recorder, request.Clone(t.Context()))
	require.Equal(t, http.StatusNotFound, recorder.Code)
	require.Empty(t, recorder.Header().Get("ETag"))
}

func TestNativeConversationRoundSyncRejectsUnknownMutationFields(t *testing.T) {
	path := "/workbench/native-conversations/" + uuid.NewString()
	router := nativeConversationSyncRouter(newNativeConversationMemoryRepo(), 7)
	response := nativeConversationSyncRequest(router, http.MethodPost, path+"/turns",
		`{"operation_id":"80f09a92-c4a7-4652-8aeb-163fe7c0eb19","base_revision":0,"turn":{"token":"private"}}`)
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = nativeConversationSyncRequest(router, http.MethodGet, path+"/changes?after_revision=2&tail=true", "")
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func nativeConversationSyncRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestNativeConversationSyncEnforcesOwnerRevisionAndTombstone(t *testing.T) {
	id := uuid.NewString()
	repo := newNativeConversationMemoryRepo()
	owner := nativeConversationSyncRouter(repo, 7)
	other := nativeConversationSyncRouter(repo, 8)
	snapshot := service.NativeConversationSnapshot{Version: 1, Title: "私人历史", Messages: []service.NativeConversationMessage{{
		ID: "message-1", TurnID: "turn-1", Role: "user", Text: "hello", CreatedAt: time.Now().UTC(),
	}}}
	encoded, err := json.Marshal(map[string]any{"expected_revision": 0, "snapshot": snapshot})
	require.NoError(t, err)
	created := nativeConversationSyncRequest(owner, http.MethodPut, "/workbench/native-conversations/"+id, string(encoded))
	require.Equal(t, http.StatusOK, created.Code, created.Body.String())
	require.Equal(t, "no-store", created.Header().Get("Cache-Control"))
	require.Contains(t, created.Body.String(), `"revision":1`)

	hidden := nativeConversationSyncRequest(other, http.MethodGet, "/workbench/native-conversations/"+id, "")
	require.Equal(t, http.StatusNotFound, hidden.Code, hidden.Body.String())
	require.NotContains(t, hidden.Body.String(), "私人历史")

	stale := nativeConversationSyncRequest(owner, http.MethodPut, "/workbench/native-conversations/"+id, string(encoded))
	require.Equal(t, http.StatusConflict, stale.Code, stale.Body.String())
	require.Contains(t, stale.Body.String(), `"revision":1`)

	staleDelete := nativeConversationSyncRequest(owner, http.MethodDelete, "/workbench/native-conversations/"+id, `{"expected_revision":0}`)
	require.Equal(t, http.StatusConflict, staleDelete.Code, staleDelete.Body.String())
	require.Contains(t, staleDelete.Body.String(), `"revision":1`)

	updated := snapshot
	updated.Title = "更新后的标题"
	body, err := json.Marshal(map[string]any{"expected_revision": 1, "snapshot": updated})
	require.NoError(t, err)
	changed := nativeConversationSyncRequest(owner, http.MethodPut, "/workbench/native-conversations/"+id, string(body))
	require.Equal(t, http.StatusOK, changed.Code, changed.Body.String())
	require.Contains(t, changed.Body.String(), `"revision":2`)

	deleted := nativeConversationSyncRequest(owner, http.MethodDelete, "/workbench/native-conversations/"+id, `{"expected_revision":2}`)
	require.Equal(t, http.StatusOK, deleted.Code, deleted.Body.String())
	require.Contains(t, deleted.Body.String(), `"deleted":true`)
	require.NotContains(t, deleted.Body.String(), "更新后的标题")

	resurrection := nativeConversationSyncRequest(owner, http.MethodPut, "/workbench/native-conversations/"+id, string(body))
	require.Equal(t, http.StatusConflict, resurrection.Code, resurrection.Body.String())
}

func TestNativeConversationSyncRejectsUnknownSensitiveFieldsAndAnonymousRequests(t *testing.T) {
	id := uuid.NewString()
	router := nativeConversationSyncRouter(newNativeConversationMemoryRepo(), 7)
	unknown := nativeConversationSyncRequest(router, http.MethodPut, "/workbench/native-conversations/"+id,
		`{"expected_revision":0,"snapshot":{"version":1,"title":"x","messages":[],"files":[],"api_key":"secret"}}`)
	require.Equal(t, http.StatusBadRequest, unknown.Code, unknown.Body.String())

	anonymous := nativeConversationSyncRouter(newNativeConversationMemoryRepo(), 0)
	unauthorized := nativeConversationSyncRequest(anonymous, http.MethodGet, "/workbench/native-conversations/"+id, "")
	require.Equal(t, http.StatusUnauthorized, unauthorized.Code, unauthorized.Body.String())
}

func TestNativeConversationSyncPreservesBrowserAssistantModel(t *testing.T) {
	router := nativeConversationSyncRouter(newNativeConversationMemoryRepo(), 7)
	path := "/workbench/native-conversations/" + uuid.NewString()
	body := `{"expected_revision":0,"snapshot":{"version":1,"title":"你好","messages":[
		{"id":"message-0-1","turn_id":"turn-0-1","role":"user","text":"你好","created_at":"1970-01-01T00:00:00.001Z"},
		{"id":"message-1-2","turn_id":"turn-0-1","role":"assistant","text":"你好，有什么可以帮你？","model":"gpt-6.2-sol","created_at":"1970-01-01T00:00:00.002Z"}
	],"files":[]}}`
	created := nativeConversationSyncRequest(router, http.MethodPut, path, body)
	require.Equal(t, http.StatusOK, created.Code, created.Body.String())
	require.Contains(t, created.Body.String(), `"model":"gpt-6.2-sol"`)

	reloaded := nativeConversationSyncRequest(router, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, reloaded.Code, reloaded.Body.String())
	require.Contains(t, reloaded.Body.String(), `"model":"gpt-6.2-sol"`)
}

func TestNativeConversationSyncPinOptimisticConcurrencyAndETag(t *testing.T) {
	repo := newNativeConversationMemoryRepo()
	router := nativeConversationSyncRouter(repo, 7)
	id := uuid.NewString()
	path := "/workbench/native-conversations/" + id
	created := nativeConversationSyncRequest(router, http.MethodPut, path,
		`{"expected_revision":0,"snapshot":{"version":1,"title":"置顶测试","messages":[],"files":[]}}`)
	require.Equal(t, http.StatusOK, created.Code, created.Body.String())

	// 置顶成功并推进 pin_revision 与 ETag
	pinned := nativeConversationSyncRequest(router, http.MethodPut, path+"/pin",
		`{"pinned":true,"expected_pin_revision":0}`)
	require.Equal(t, http.StatusOK, pinned.Code, pinned.Body.String())
	require.Contains(t, pinned.Body.String(), `"pinned":true`)
	require.Contains(t, pinned.Body.String(), `"pin_revision":1`)

	summary := nativeConversationSyncRequest(router, http.MethodGet, path+"?view=sync", "")
	require.Equal(t, http.StatusOK, summary.Code)
	require.Equal(t, `"1:0:1"`, summary.Header().Get("ETag"))

	// 使用过期的 expected_pin_revision 取消置顶应返回 409 冲突
	staleUnpin := nativeConversationSyncRequest(router, http.MethodPut, path+"/pin",
		`{"pinned":false,"expected_pin_revision":0}`)
	require.Equal(t, http.StatusConflict, staleUnpin.Code, staleUnpin.Body.String())

	// 正确 pin_revision 取消置顶成功
	unpinned := nativeConversationSyncRequest(router, http.MethodPut, path+"/pin",
		`{"pinned":false,"expected_pin_revision":1}`)
	require.Equal(t, http.StatusOK, unpinned.Code, unpinned.Body.String())
	require.Contains(t, unpinned.Body.String(), `"pin_revision":2`)

	// 已归档会话禁止置顶
	repo.mu.Lock()
	rec := repo.records[7][id]
	rec.Archived = true
	repo.records[7][id] = rec
	repo.mu.Unlock()
	archivedPin := nativeConversationSyncRequest(router, http.MethodPut, path+"/pin",
		`{"pinned":true,"expected_pin_revision":2}`)
	require.Equal(t, http.StatusBadRequest, archivedPin.Code, archivedPin.Body.String())
}
