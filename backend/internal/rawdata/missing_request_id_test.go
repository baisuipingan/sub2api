package rawdata

import "testing"

func TestCaptureWithoutClientRequestIDIsIgnoredAndCounted(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	for _, id := range []string{"", "   "} {
		ctx := m.Begin(t.Context(), 12, 9, id)
		sendAttempt(ctx, "openai", "gpt-6-astra", "{}", "{}")
		Finish(ctx)
	}
	s := m.Stats()
	if got := s.Dropped["missing_request_id"]; got != 2 {
		t.Fatalf("missing_request_id drops = %d, want 2 (stats %+v)", got, s.Dropped)
	}
	if s.Saved != 0 || s.QueueDepth != 0 {
		t.Fatalf("records without request id must not be saved: saved=%d queue=%d", s.Saved, s.QueueDepth)
	}
}
