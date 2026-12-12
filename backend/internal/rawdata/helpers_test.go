package rawdata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

const testModel = "openai:gpt-6-astra"

func testManager(t *testing.T, dir string, upload Uploader) *Manager {
	t.Helper()
	manager := New(filepath.Join(dir, "spool"), upload)
	t.Cleanup(manager.Close)
	if !manager.Ready() {
		t.Fatal("collector spool is unavailable")
	}
	return manager
}

func testConfig() Config {
	return Config{Version: 1, Enabled: true, GroupIDs: []int64{12, 15},
		ModelAllowlist: []string{testModel, "gemini-4-carbon"}}
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

func sendAttempt(ctx context.Context, provider, model, request, response string) *Attempt {
	attempt := Start(ctx, provider, model, "http", "upstream_http_entity")
	attempt.Request([]byte(request))
	attempt.RequestEnd()
	attempt.Response([]byte(response))
	attempt.End(200, "eof")
	return attempt
}

// captureOne records one complete call for user 9 in group 12.
func captureOne(manager *Manager, provider, model string) {
	call := manager.Begin(context.Background(), 12, 9)
	sendAttempt(call, provider, model, "{}", "{}")
	Finish(call)
}

func waitWritten(t *testing.T, manager *Manager, records uint64) {
	t.Helper()
	waitUntil(t, func() bool { return manager.written.Load() == records })
}

// spoolLines returns the complete lines of every sealed and open file by
// model, sealed files first, each group oldest first.
func spoolLines(t *testing.T, manager *Manager) map[string][][]byte {
	t.Helper()
	open, sealed, _ := manager.spool.files()
	slices.SortFunc(open, func(a, b openFile) int { return a.created.Compare(b.created) })
	type source struct{ model, path string }
	sources := make([]source, 0, len(open)+len(sealed))
	for _, batch := range sealed {
		sources = append(sources, source{batch.model(), filepath.Join(manager.spool.dir, batch.ID, batch.Filename)})
	}
	for _, file := range open {
		sources = append(sources, source{file.model, filepath.Join(manager.spool.dir, file.id+".partial", file.filename)})
	}
	out := make(map[string][][]byte)
	for _, src := range sources {
		body, err := os.ReadFile(src.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range bytes.SplitAfter(body, newline) {
			if len(line) > 0 && line[len(line)-1] == '\n' {
				out[src.model] = append(out[src.model], line[:len(line)-1])
			}
		}
	}
	return out
}

func onlyLine(t *testing.T, manager *Manager) []byte {
	t.Helper()
	var all [][]byte
	for _, lines := range spoolLines(t, manager) {
		all = append(all, lines...)
	}
	if len(all) != 1 {
		t.Fatalf("expected one archived record, got %d", len(all))
	}
	return all[0]
}

func modelFiles(t *testing.T, overview Overview, model string) ModelFiles {
	t.Helper()
	for _, files := range overview.Models {
		if files.Model == model {
			return files
		}
	}
	t.Fatalf("model %q missing from overview", model)
	return ModelFiles{}
}

func sealedBatch(manager *Manager, id string) (Batch, bool) {
	manager.spool.mu.Lock()
	defer manager.spool.mu.Unlock()
	batch, ok := manager.spool.items[id]
	return batch, ok
}

type uploadCall struct {
	destination, filename, body string
	err                         error
}

// recordingStore is an Uploader that verifies checksums and keeps every
// call. A call for which hold reports true waits until it is cancelled.
type recordingStore struct {
	mu      sync.Mutex
	calls   []uploadCall
	hold    func(call int, destination string) bool
	started chan struct{}
}

func newRecordingStore(hold func(call int, destination string) bool) *recordingStore {
	return &recordingStore{hold: hold, started: make(chan struct{}, 16)}
}

func (s *recordingStore) upload(ctx context.Context, destination, filename, path, checksum string) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != checksum {
		return errors.New("checksum mismatch")
	}
	s.mu.Lock()
	index := len(s.calls)
	hold := s.hold != nil && s.hold(index, destination)
	s.calls = append(s.calls, uploadCall{destination: destination, filename: filename, body: string(body)})
	s.mu.Unlock()
	ReportUploadProgress(ctx, 0, int64(len(body)/2))
	s.started <- struct{}{}
	if !hold {
		return nil
	}
	<-ctx.Done()
	s.mu.Lock()
	s.calls[index].err = ctx.Err()
	s.mu.Unlock()
	return ctx.Err()
}

func (s *recordingStore) snapshot() []uploadCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func (s *recordingStore) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-s.started:
	case <-time.After(5 * time.Second):
		t.Fatal("upload did not start")
	}
}
