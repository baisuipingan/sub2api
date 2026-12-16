package rawdata

import (
	"path"
	"slices"
	"strings"
	"time"
)

// Overview is this node's capture state and its local files. Counters cover
// the time since the process started.
type Overview struct {
	Ready            bool              `json:"ready"`
	Capturing        bool              `json:"capturing"`
	Paused           bool              `json:"paused"`
	Since            time.Time         `json:"since"`
	Written          uint64            `json:"written"`
	Dropped          map[string]uint64 `json:"dropped"`
	MemoryBytes      int64             `json:"memory_bytes"`
	MemoryLimitBytes int64             `json:"memory_limit_bytes"`
	DiskBytes        int64             `json:"disk_bytes"`
	DiskLimitBytes   int64             `json:"disk_limit_bytes"`
	SealBytes        int64             `json:"seal_bytes"`
	Upload           *UploadProgress   `json:"upload"`
	LastUploadError  string            `json:"last_upload_error"`
	Models           []ModelFiles      `json:"models"`
}

// ModelFiles is one model's open file and its sealed files waiting for upload.
type ModelFiles struct {
	Model   string      `json:"model"`
	Writing *LocalFile  `json:"writing"`
	Pending []LocalFile `json:"pending"`
}

// LocalFile is one file in this node's spool.
type LocalFile struct {
	ID          string     `json:"id"`
	Filename    string     `json:"filename"`
	DataDate    string     `json:"data_date"`
	CreatedAt   time.Time  `json:"created_at"`
	Records     int        `json:"records"`
	Bytes       int64      `json:"bytes"`
	State       string     `json:"state"`
	Error       string     `json:"error"`
	NextRetryAt *time.Time `json:"next_retry_at,omitempty"`
}

// Overview lists every allowlisted model, even without files, then other
// models that still have local files, then legacy multi-model files under "".
func (m *Manager) Overview() Overview {
	out := Overview{Dropped: map[string]uint64{}, Models: []ModelFiles{}}
	if m == nil {
		return out
	}
	cfg := m.config.Load()
	out.Ready = m.Ready()
	out.Capturing = m.Enabled() && cfg.Destination != ""
	out.Paused = cfg != nil && cfg.PauseUpload
	out.Since, out.Written, out.MemoryBytes, out.Dropped = m.since, m.written.Load(), m.memory.Load(), m.dropped()
	out.MemoryLimitBytes, out.DiskLimitBytes, out.SealBytes = m.limits()
	byModel := make(map[string]*ModelFiles)
	var order []string
	add := func(model string) *ModelFiles {
		if files, ok := byModel[model]; ok {
			return files
		}
		files := &ModelFiles{Model: model, Pending: []LocalFile{}}
		byModel[model] = files
		order = append(order, model)
		return files
	}
	if cfg != nil {
		for _, model := range cfg.ModelAllowlist {
			add(model)
		}
	}
	listed := len(order)
	if m.spool != nil {
		open, sealed, used := m.spool.files()
		out.DiskBytes = used
		// Match the writer order when several older partials were recovered.
		slices.SortFunc(open, func(a, b openFile) int {
			if order := a.created.Compare(b.created); order != 0 {
				return order
			}
			return strings.Compare(a.id, b.id)
		})
		for _, f := range open {
			file := LocalFile{ID: f.id, Filename: f.filename, DataDate: f.day, CreatedAt: f.created,
				Records: f.records, Bytes: f.bytes, State: "writing"}
			if files := add(f.model); files.Writing == nil {
				files.Writing = &file
			} else {
				files.Pending = append(files.Pending, file)
			}
		}
		now := time.Now()
		m.uploadMu.Lock()
		if m.uploadProgress != nil {
			progress := m.uploadProgress.snapshot()
			out.Upload = &progress
		}
		out.LastUploadError = m.lastUploadError
		for _, b := range sealed {
			day, name := b.DataDate, b.Filename
			if !b.UploadAt.IsZero() {
				day, name = captureDate(b.UploadAt), path.Base(b.RemoteName())
			} else if day == "" {
				day = captureDate(b.CreatedAt)
			}
			file := LocalFile{ID: b.ID, Filename: name, DataDate: day, CreatedAt: b.CreatedAt,
				Records: b.Records, Bytes: b.Bytes, Error: m.uploadErrors[b.ID]}
			file.State, file.NextRetryAt = m.pendingStateLocked(b.ID, cfg, now)
			files := add(b.model())
			files.Pending = append(files.Pending, file)
		}
		m.uploadMu.Unlock()
	}
	slices.SortFunc(order[listed:], func(a, b string) int {
		if (a == "") != (b == "") {
			if a == "" {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	out.Models = make([]ModelFiles, 0, len(order))
	for _, model := range order {
		out.Models = append(out.Models, *byModel[model])
	}
	return out
}

func (m *Manager) pendingStateLocked(id string, cfg *snapshot, now time.Time) (string, *time.Time) {
	if id == m.uploadingBatch {
		return "uploading", nil
	}
	if cfg != nil && cfg.PauseUpload {
		return "paused", nil
	}
	if state, ok := m.retries[id]; ok {
		if cfg != nil && state.rejectedVersion == cfg.Version {
			return "failed", nil
		}
		if now.Before(state.until) {
			until := state.until.UTC()
			return "retry_wait", &until
		}
	}
	return "queued", nil
}
