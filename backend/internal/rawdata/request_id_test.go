package rawdata

import "testing"

func TestSetRequestIDFillsOpenCapture(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())

	ctx := m.Begin(t.Context(), 12, 9, "")
	SetRequestID(ctx, "  thread-abc  ")
	if got := session(ctx).record.RequestID; got != "thread-abc" {
		t.Fatalf("request id = %q, want %q", got, "thread-abc")
	}
	// Blank values never erase an ID that was already resolved.
	SetRequestID(ctx, "   ")
	if got := session(ctx).record.RequestID; got != "thread-abc" {
		t.Fatalf("blank overwrote request id: %q", got)
	}
	c := session(ctx)
	Finish(ctx)
	// finish hands the record off and clears it; late writes must not land.
	SetRequestID(ctx, "late")
	if got := c.record.RequestID; got != "" {
		t.Fatalf("finished capture accepted request id: %q", got)
	}
}

func TestSetRequestIDOutsideCaptureIsNoop(t *testing.T) {
	SetRequestID(t.Context(), "ignored")
}
