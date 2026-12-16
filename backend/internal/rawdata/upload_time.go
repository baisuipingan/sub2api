package rawdata

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Names have second precision and no UUID. Remember the most recent slot
// after cleanup too, so a quick restart cannot overwrite an uploaded object.
const uploadTimesFile = ".upload-times.json"

func (s *spool) loadUploadTimes() error {
	data, err := os.ReadFile(filepath.Join(s.dir, uploadTimesFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &s.lastUpload); err != nil {
		return err
	}
	if s.lastUpload == nil {
		return errors.New("invalid rawdata upload times")
	}
	return nil
}

func (s *spool) observeUpload(b Batch) {
	at := b.UploadAt
	if !b.NameOnUpload && b.DataDate != "" {
		// Pending legacy objects keep their original key for multipart resume.
		at, _ = time.ParseInLocation(time.DateTime, b.DataDate+" "+b.CreatedAt.In(archiveZone).Format(time.TimeOnly), archiveZone)
	}
	if model := b.model(); model != "" && at.After(s.lastUpload[model]) {
		s.lastUpload[model] = at.UTC()
	}
}

// Only the single upload worker allocates times. Wait for a real free second
// instead of inventing tomorrow's date at 23:59:59. Never block the writer.
func (s *spool) assignUploadTime(ctx context.Context, batch Batch) (Batch, error) {
	model := batch.model()
	if model == "" {
		return Batch{}, errors.New("missing rawdata upload model")
	}
	next := s.lastUpload[model].Add(time.Second)
	if delay := time.Until(next); delay > 0 {
		// A clock correction must not hold up other models in the queue.
		if delay > 2*time.Second {
			return Batch{}, errors.New("rawdata upload clock moved backwards")
		}
		select {
		case <-ctx.Done():
			return Batch{}, ctx.Err()
		case <-time.After(delay):
		}
	}
	if err := ctx.Err(); err != nil {
		return Batch{}, err
	}
	batch.UploadAt = time.Now().UTC().Truncate(time.Second)
	if batch.UploadAt.Before(next) {
		return Batch{}, errors.New("rawdata upload timestamp already reserved")
	}
	for key, at := range s.lastUpload {
		if at.Before(batch.UploadAt.Add(-24 * time.Hour)) {
			delete(s.lastUpload, key)
		}
	}
	s.lastUpload[model] = batch.UploadAt
	times, err := json.Marshal(s.lastUpload)
	if err != nil {
		return Batch{}, err
	}
	if err := replaceSynced(s.dir, uploadTimesFile, times); err != nil {
		return Batch{}, err
	}
	// Persist before the first network write. Retries and restarts reuse
	// this exact key, while local paths and multipart checkpoints stay put.
	body, err := json.Marshal(batch)
	if err != nil {
		return Batch{}, err
	}
	if err := replaceSynced(filepath.Join(s.dir, batch.ID), "manifest.json", body); err != nil {
		return Batch{}, err
	}
	s.mu.Lock()
	s.items[batch.ID] = batch
	s.mu.Unlock()
	return batch, nil
}
