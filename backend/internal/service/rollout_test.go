//go:build unit

package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/rollout"
	"github.com/stretchr/testify/require"
)

func TestRolloutSlotCleanupOnlyOnStandaloneStartup(t *testing.T) {
	for _, role := range []rollout.Role{rollout.Standalone, rollout.Bridge, rollout.Primary} {
		t.Setenv(rollout.Env, string(role))
		cache := &trackingConcurrencyCache{}
		ProvideConcurrencyService(cache, nil, nil)
		require.Equal(t, role == rollout.Standalone, cache.cleanupPrefix != "")
	}
}
