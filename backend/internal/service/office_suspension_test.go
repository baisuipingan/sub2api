package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type officeSuspensionTestRepo struct {
	*officeBridgeTestRepo
	suspendedCode    string
	suspendedMessage string
}

func (r *officeSuspensionTestRepo) SuspendRun(_ context.Context, _ OfficeRunLease, code, message string) (*OfficeRun, error) {
	r.suspendedCode, r.suspendedMessage = code, message
	r.active = false
	run := r.lease.Run
	run.Status = OfficeRunNeedsConfirmation
	return &run, nil
}

func TestOfficeSuspensionReplacesUntrustedReasonWithFixedSafeCopy(t *testing.T) {
	svc, base := officeBridgeFixture(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	repo := &officeSuspensionTestRepo{officeBridgeTestRepo: base}
	svc.repo = repo
	_, err := svc.Suspend(context.Background(), base.lease, "provider-secret-token-and-raw-error")
	require.NoError(t, err)
	require.Equal(t, "RUN_RESULT_UNCONFIRMED", repo.suspendedCode)
	require.NotContains(t, repo.suspendedMessage, "provider-secret")
}
