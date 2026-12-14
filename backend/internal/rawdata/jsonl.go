package rawdata

import (
	"bufio"
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var archiveZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func captureDate(t time.Time) string {
	return t.In(archiveZone).Format(time.DateOnly)
}

// dayShift moves the current capture day forward; tests use it to cross midnight.
var dayShift atomic.Int64

func today() string { return captureDate(time.Now().Add(time.Duration(dayShift.Load()))) }

func modelSegment(model string) string {
	out := make([]byte, 0, len(model))
	for i := 0; i < len(model); i++ {
		ch := model[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("._-", rune(ch)) {
			out = append(out, ch)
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

// ObjectPrefix is the key prefix, relative to the store prefix, of one day's
// files, or of one model's files that day when model is not empty.
func ObjectPrefix(day, model string) string {
	if model == "" {
		return day + "/"
	}
	return day + "/" + modelSegment(model) + "/"
}

// ParseObjectKey returns the day and model of a JSONL object key relative to
// the store prefix; legacy single-file keys have neither. A model name that
// was shortened to a hash is returned in its shortened form.
func ParseObjectKey(rel string) (day, model string) {
	day, rest, ok := strings.Cut(rel, "/")
	if !ok {
		return "", ""
	}
	segment, _, ok := strings.Cut(rest, "/")
	if !ok {
		return "", ""
	}
	if strings.Contains(segment, "~H") {
		return day, segment
	}
	out := make([]byte, 0, len(segment))
	for i := 0; i < len(segment); i++ {
		if segment[i] == '~' && i+2 < len(segment) {
			if value, err := strconv.ParseUint(segment[i+1:i+3], 16, 8); err == nil {
				out = append(out, byte(value))
				i += 2
				continue
			}
		}
		out = append(out, segment[i])
	}
	return day, string(out)
}

// jsonlNames 生成新版无 UUID 的本地文件名与 S3 对象键（格式：<date>/<model>/<model>-<date>-<HHMMSS>.jsonl）。
func jsonlNames(model, day string, created time.Time, _ string) (string, string) {
	segment := modelSegment(model)
	name := segment + "-" + day + "-" + created.In(archiveZone).Format("150405") + ".jsonl"
	return name, day + "/" + segment + "/" + name
}

// legacyJSONLNames 生成历史带 UUID 后缀的文件名与对象键，仅用于启动恢复升级前已在写的本地半成品与待上传批次。
func legacyJSONLNames(model, day string, created time.Time, id string) (string, string) {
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
		if b.Filename == name && b.ObjectKey == key {
			return true
		}
		legacyName, legacyKey := legacyJSONLNames(model, b.DataDate, b.CreatedAt, id)
		return b.Filename == legacyName && b.ObjectKey == legacyKey
	}
	return false
}

// recoverJSONL cuts a partial JSONL file to its complete lines. A file of
// today is returned so writing continues; a file of an earlier day is sealed
// and left for loading. The private metadata is durably written before the
// first record, and the sha256 state comes from the same single read.
func (s *spool) recoverJSONL(id, today string) (*batchWriter, error) {
	dir := filepath.Join(s.dir, id+".partial")
	meta, err := os.Open(filepath.Join(dir, "partial.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.RemoveAll(dir) // legacy, unsealed JSON or ZIP archive
	}
	if err != nil {
		return nil, err
	}
	var record manifest
	err = json.NewDecoder(io.LimitReader(meta, 256<<10)).Decode(&record)
	_ = meta.Close()
	if err != nil || !validJSONLBatch(record.Batch, id) {
		return nil, errors.New("invalid partial JSONL manifest")
	}
	path := filepath.Join(dir, record.Filename)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("invalid partial JSONL file")
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = file.Close()
		}
	}()
	complete, lines, digest, err := hashCompleteLines(file)
	if err != nil {
		return nil, err
	}
	if complete == 0 {
		return nil, os.RemoveAll(dir)
	}
	if err := file.Truncate(complete); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	model := record.model()
	record.Records = lines
	record.Models[model] = lines
	if record.DataDate == today {
		if _, err := file.Seek(0, io.SeekEnd); err != nil {
			return nil, err
		}
		writer := &batchWriter{manifest: record, spool: s, model: model, dir: dir, file: file, size: complete, digest: digest}
		writer.updateOpenUsage()
		keep = true
		return writer, nil
	}
	record.Bytes, record.Checksum, record.SealedAt = complete, hex.EncodeToString(digest.Sum(nil)), time.Now().UTC()
	body, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	// Replace any interrupted final manifest only after the recovered file is durable.
	if err := replaceSynced(dir, "manifest.json", body); err != nil {
		return nil, err
	}
	if err := os.Rename(dir, filepath.Join(s.dir, id)); err != nil {
		return nil, err
	}
	return nil, syncFolder(s.dir)
}

// hashCompleteLines reads r once and returns the length, line count and
// sha256 state of its complete lines. A line longer than the read buffer is
// hashed as it arrives; the state saved before it is restored if the line
// turns out to be the incomplete tail.
func hashCompleteLines(r io.Reader) (int64, int, hash.Hash, error) {
	digest := sha256.New()
	marshaler, canSave := digest.(encoding.BinaryMarshaler)
	unmarshaler, canRestore := digest.(encoding.BinaryUnmarshaler)
	if !canSave || !canRestore {
		return 0, 0, nil, errors.New("sha256 state is not serializable")
	}
	reader := bufio.NewReaderSize(r, 64<<10)
	var offset, complete int64
	var lines int
	var lineStart []byte
	for {
		part, err := reader.ReadSlice('\n')
		switch {
		case err == nil:
			_, _ = digest.Write(part)
			offset += int64(len(part))
			complete, lineStart = offset, nil
			lines++
		case errors.Is(err, bufio.ErrBufferFull):
			if lineStart == nil {
				if lineStart, err = marshaler.MarshalBinary(); err != nil {
					return 0, 0, nil, err
				}
			}
			_, _ = digest.Write(part)
			offset += int64(len(part))
		case errors.Is(err, io.EOF):
			if lineStart != nil {
				if err := unmarshaler.UnmarshalBinary(lineStart); err != nil {
					return 0, 0, nil, err
				}
			}
			return complete, lines, digest, nil
		default:
			return 0, 0, nil, err
		}
	}
}
