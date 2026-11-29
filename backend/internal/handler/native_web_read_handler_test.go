package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeNativeWebReadAPI struct {
	submitted service.NativeWebReadReceipt
	got       service.NativeWebReadReceipt
	userID    int64
	keyID     int64
	groupID   int64
	purpose   string
	operation string
	url       string
	getErr    error
	purged    bool
}

func (fake *fakeNativeWebReadAPI) Submit(_ context.Context, userID, keyID, groupID int64, purpose, operationID, pageURL string) (service.NativeWebReadReceipt, error) {
	fake.userID, fake.keyID, fake.groupID, fake.purpose, fake.operation, fake.url = userID, keyID, groupID, purpose, operationID, pageURL
	return fake.submitted, nil
}

func (fake *fakeNativeWebReadAPI) Get(_ context.Context, userID, keyID, groupID int64, purpose, operationID string) (service.NativeWebReadReceipt, error) {
	fake.userID, fake.keyID, fake.groupID, fake.purpose, fake.operation = userID, keyID, groupID, purpose, operationID
	return fake.got, fake.getErr
}

func (fake *fakeNativeWebReadAPI) Purge(_ context.Context, userID, keyID int64, purpose, operationID string) error {
	fake.userID, fake.keyID, fake.purpose, fake.operation = userID, keyID, purpose, operationID
	fake.purged = true
	return nil
}

func TestNativeWebReadHandlerUsesAuthenticatedOrdinaryKeyAndAsyncEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeNativeWebReadAPI{submitted: service.NativeWebReadReceipt{OperationID: "b2ca5ed7-14c5-478a-a4f7-7463cba8c711", Status: service.NativeWebReadRunning}}
	handler := &NativeWebReadHandler{reads: fake}
	request := httptest.NewRequest(http.MethodPost, "/v1/hahacode/read", strings.NewReader(`{"operation_id":"b2ca5ed7-14c5-478a-a4f7-7463cba8c711","url":"https://example.com"}`))
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = request
	context.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 9, UserID: 4, Purpose: ""})
	handler.Submit(context)

	require.Equal(t, http.StatusAccepted, response.Code)
	require.EqualValues(t, 4, fake.userID)
	require.EqualValues(t, 9, fake.keyID)
	require.Zero(t, fake.groupID)
	require.Equal(t, "", fake.purpose)
	require.Equal(t, "https://example.com", fake.url)
	var envelope serviceResponseEnvelope
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
	require.Equal(t, 0, envelope.Code)
	require.Equal(t, "running", envelope.Data["status"])
}

func TestNativeWebReadHandlerRejectsAmbiguousOrOversizedRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, body := range []string{
		`{"operation_id":"b2ca5ed7-14c5-478a-a4f7-7463cba8c711","url":"https://example.com","extra":true}`,
		`{"operation_id":"one","operation_id":"two","url":"https://example.com"}`,
		`{"operation_id":"b2ca5ed7-14c5-478a-a4f7-7463cba8c711","url":"https://example.com"}` + strings.Repeat(" ", nativeWebReadMaxRequestBytes),
	} {
		fake := &fakeNativeWebReadAPI{}
		handler := &NativeWebReadHandler{reads: fake}
		request := httptest.NewRequest(http.MethodPost, "/v1/hahacode/read", strings.NewReader(body))
		response := httptest.NewRecorder()
		context, _ := gin.CreateTestContext(response)
		context.Request = request
		context.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 9, UserID: 4})
		handler.Submit(context)
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Empty(t, fake.operation)
	}
}

func TestNativeWebReadHandlerPollsOnlyTheAuthenticatedKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeNativeWebReadAPI{got: service.NativeWebReadReceipt{OperationID: "b2ca5ed7-14c5-478a-a4f7-7463cba8c711", Status: service.NativeWebReadSucceeded, URL: "https://example.com", Text: "article"}}
	handler := &NativeWebReadHandler{reads: fake}
	request := httptest.NewRequest(http.MethodGet, "/v1/hahacode/read/b2ca5ed7-14c5-478a-a4f7-7463cba8c711", nil)
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = request
	context.Params = gin.Params{{Key: "operation_id", Value: "b2ca5ed7-14c5-478a-a4f7-7463cba8c711"}}
	context.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 9, UserID: 4, Purpose: "ordinary"})
	handler.Get(context)

	require.Equal(t, http.StatusOK, response.Code)
	require.EqualValues(t, 4, fake.userID)
	require.EqualValues(t, 9, fake.keyID)
	require.Zero(t, fake.groupID)
	require.Equal(t, "ordinary", fake.purpose)
	require.Equal(t, "b2ca5ed7-14c5-478a-a4f7-7463cba8c711", fake.operation)
	var envelope serviceResponseEnvelope
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
	require.Equal(t, "article", envelope.Data["text"])
}

func TestNativeWebReadHandlerPurgesOnlyTheAuthenticatedKeyPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeNativeWebReadAPI{}
	handler := &NativeWebReadHandler{reads: fake}
	request := httptest.NewRequest(http.MethodDelete, "/v1/hahacode/read/b2ca5ed7-14c5-478a-a4f7-7463cba8c711", nil)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = request
	context.Params = gin.Params{{Key: "operation_id", Value: "b2ca5ed7-14c5-478a-a4f7-7463cba8c711"}}
	context.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 9, UserID: 4, Purpose: "ordinary"})
	handler.Delete(context)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.True(t, fake.purged)
	require.EqualValues(t, 4, fake.userID)
	require.EqualValues(t, 9, fake.keyID)
	require.Equal(t, "ordinary", fake.purpose)
}

type serviceResponseEnvelope struct {
	Code int            `json:"code"`
	Data map[string]any `json:"data"`
}

type testWorkbenchWebToolConfig struct{ config service.WorkbenchConfig }

func (s testWorkbenchWebToolConfig) GetWorkbenchConfig(context.Context) (*service.WorkbenchConfig, error) {
	return &s.config, nil
}

type testWorkbenchWebToolKey func(userID, groupID int64) (*service.APIKey, error)

func (f testWorkbenchWebToolKey) GetWorkbenchKey(_ context.Context, userID, groupID int64) (*service.APIKey, error) {
	return f(userID, groupID)
}

func TestWorkbenchWebReadBindsManagedKeyToAuthenticatedUserAndConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const operationID = "b2ca5ed7-14c5-478a-a4f7-7463cba8c711"
	fake := &fakeNativeWebReadAPI{
		submitted: service.NativeWebReadReceipt{OperationID: operationID, Status: service.NativeWebReadRunning},
		got:       service.NativeWebReadReceipt{OperationID: operationID, Status: service.NativeWebReadSucceeded, Text: "article"},
	}
	handler := &NativeWebReadHandler{reads: fake}
	settings := &testWorkbenchWebToolConfig{config: service.WorkbenchConfig{
		ChatEnabled: true, BrowserNativeEnabled: true, SearchEnabled: true, AgentGroupID: 11,
	}}
	calls := 0
	keys := testWorkbenchWebToolKey(func(userID, groupID int64) (*service.APIKey, error) {
		require.EqualValues(t, 4, userID)
		require.EqualValues(t, 11, groupID)
		calls++
		return &service.APIKey{ID: 9, UserID: userID, Purpose: service.APIKeyPurposeWorkbench, GroupID: &groupID}, nil
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") == "Bearer test-jwt" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 4})
		}
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 20, UserID: 25})
	})
	group := router.Group("/workbench/read", workbenchWebToolAuth(settings, keys, service.ErrNativeWebReadDisabled))
	group.POST("", handler.Submit)
	group.GET("/:operation_id", handler.Get)
	for _, test := range []struct {
		method, path, body string
		authenticated      bool
		status             int
	}{
		{http.MethodGet, "/workbench/read/" + operationID, "", false, http.StatusUnauthorized},
		{http.MethodPost, "/workbench/read", `{"operation_id":"` + operationID + `","url":"https://example.com"}`, true, http.StatusAccepted},
		{http.MethodGet, "/workbench/read/" + operationID, "", true, http.StatusOK},
	} {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		if test.authenticated {
			request.Header.Set("Authorization", "Bearer test-jwt")
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		require.Equal(t, test.status, recorder.Code, recorder.Body.String())
		require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
	}
	require.Equal(t, 2, calls)
	require.EqualValues(t, 4, fake.userID)
	require.EqualValues(t, 9, fake.keyID)
	require.EqualValues(t, 11, fake.groupID)
	require.Equal(t, service.APIKeyPurposeWorkbench, fake.purpose)
	require.Equal(t, operationID, fake.operation)
}
