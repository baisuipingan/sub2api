package rawdata

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var archiveZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func captureDate(t time.Time) string {
	return t.In(archiveZone).Format(time.DateOnly)
}

func modelSegment(model string) string {
	out := make([]byte, 0, len(model))
	for i := 0; i < len(model); i++ {
		ch := model[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("._-", rune(ch)) {
			_, _ = out.Write([]byte{ch})
		} else {
			out = append(out, '~', "0123456789ABCDEF"[ch>>4], "0123456789ABCDEF"[ch&0x0F])
		}
	}
	name := string(out)
	if len(name) > 140 {
		hash := sha256.Sum256([]byte(model))
		name = name[:100] + "~H" + hex.EncodeToString(hash[:16])
	}
	return name
}

func jsonlNames(model, day string, created time.Time, id string) (string, string) {
	segment := modelSegment(model)
	name := segment + "-" + day + "-" + created.In(archiveZone).Format("150405") + "-" + id + ".jsonl"
	return name, day + "/" + segment + "/" + name
}

func validJSONLBatch(b Batch, id string) bool {
	if b.ID != id || len(b.Models) != 1 || b.CreatedAt.IsZero() || b.DataDate == "" {
		return false
	}
	if _, err := time.Parse(time.DateOnly, b.DataDate); err != nil {
		return false
	}
	for model := range b.Models {
		if !modelID.MatchString(model) {
			return false
		}
		name, key := jsonlNames(model, b.DataDate, b.CreatedAt, id)
		return b.Filename == name && b.ObjectKey == key
	}
	return false
}

// Recover completed records from a partial JSONL file. The private metadata
// is durably written before the first record. A partial final line is discarded.
func (s *spool) recoverJSONL(id string) error {
	dir := filepath.Join(s.dir, id+".partial")
	meta, err := os.Open(filepath.Join(dir, "partial.json"))
	if errors.Is(err, os.ErrNotExist) {
		return os.RemoveAll(dir) // legacy, unsealed archive
	}
	if err != nil {
		return err
	}
	var record manifest
	err = json.NewDecoder(io.LimitReader(meta, 256<<10)).Decode(&record)
	_ = meta.Close()
	if err != nil || !validJSONLBatch(record.Batch, id) {
		return errors.New("invalid partial JSONL manifest")
	}
	info, err := os.Lstat(filepath.Join(dir, record.Filename))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxJSONLBytes {
		return errors.New("invalid partial JSONL file")
	}
	file, err := os.OpenFile(filepath.Join(dir, record.Filename), os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReaderSize(file, 64<<10)
	var offset, complete int64
	var lines int
	for {
		part, readErr := reader.ReadSlice('\n')
		offset += int64(len(part))
		if readErr == nil {
			complete = offset
			lines++
			continue
		}
		if errors.Is(readErr, bufio.ErrBufferFull) {
			continue
		}
		if !errors.Is(readErr, io.EOF) {
			return readErr
		}
		break
	}
	if complete == 0 {
		return os.RemoveAll(dir)
	}
	if err := file.Truncate(complete); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	digest := sha256.New()
	if n, err := io.Copy(digest, file); err != nil || n != complete {
		return errors.New("partial JSONL checksum failed")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	record.Bytes, record.Records, record.Checksum = complete, lines, hex.EncodeToString(digest.Sum(nil))
	for model := range record.Models {
		record.Models[model] = lines
	}
	body, err := json.Marshal(record)
	if err != nil {
		return err
	}
	// Replace any interrupted final manifest only after the recovered file is durable.
	tmp := filepath.Join(dir, "recover.manifest")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeSynced(tmp, body); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "manifest.json")); err != nil {
		return err
	}
	if err := syncFolder(dir); err != nil {
		return err
	}
	if err := os.Rename(dir, filepath.Join(s.dir, id)); err != nil {
		return err
	}
	return syncFolder(s.dir)
}
