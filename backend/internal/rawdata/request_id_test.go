package rawdata

import (
	"encoding/hex"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentCapturesGenerateDistinctRequestIDs(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	const count = 64
	ids := make(chan string, count)
	var wg sync.WaitGroup
	for range count {
		wg.Go(func() {
			ctx := m.Begin(t.Context(), 12, 9)
			ids <- session(ctx).record.RequestID
			Finish(ctx)
		})
	}
	wg.Wait()
	close(ids)
	seen := make(map[string]bool)
	for id := range ids {
		b, err := hex.DecodeString(id)
		if err != nil || len(b) != 16 || id != strings.ToLower(id) || seen[id] {
			t.Fatalf("invalid or repeated gateway ID %q", id)
		}
		seen[id] = true
	}
}
