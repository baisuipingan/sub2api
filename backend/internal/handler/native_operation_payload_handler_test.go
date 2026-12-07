package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeNativeOperationPayloadAPI struct {
	userID int64
	id     string
}

func (fake *fakeNativeOperationPayloadAPI) Purge(_ context.Context, userID int64, operationID string) error {
	fake.userID, fake.id = userID, operationID
	return nil
}

func TestNativeOperationPayloadHandlerUsesAuthenticatedOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeNativeOperationPayloadAPI{}
	handler := &NativeOperationPayloadHandler{payloads: fake}
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/workbench/native-operation-payloads/7b28f62e-9649-4d4b-afca-1d0de2129e44", nil)
	context.Params = gin.Params{{Key: "operation_id", Value: "7b28f62e-9649-4d4b-afca-1d0de2129e44"}}
	context.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 17})
	handler.Delete(context)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.EqualValues(t, 17, fake.userID)
	require.Equal(t, "7b28f62e-9649-4d4b-afca-1d0de2129e44", fake.id)
}
