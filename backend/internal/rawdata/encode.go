package rawdata

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
)

// archive/zip closes the preceding entry when the next one begins. Close
// its compressor on append so idle models do not each hold a deflate buffer.
var zipEntryPool sync.Pool

type zipEntryDeflater struct{ *flate.Writer }

func (b *batchWriter) newZipEntry(out io.Writer) (io.WriteCloser, error) {
	encoder, ok := zipEntryPool.Get().(*flate.Writer)
	if ok {
		encoder.Reset(out)
	} else {
		var err error
		encoder, err = flate.NewWriter(out, 5) // archive/zip's default level
		if err != nil {
			return nil, err
		}
	}
	b.zipEntry = &zipEntryDeflater{encoder}
	return b.zipEntry, nil
}

func (entry *zipEntryDeflater) Close() error {
	if entry.Writer == nil {
		return nil
	}
	err := entry.Writer.Close()
	zipEntryPool.Put(entry.Writer)
	entry.Writer = nil
	return err
}

func (b *batchWriter) append(entry *record, expected int64, delivery []byte) error {
	if b.config.ArchiveFormat == "jsonl" {
		out := bufio.NewWriterSize(io.MultiWriter(b.file, b.digest), 16<<10)
		if _, err := out.Write(delivery); err != nil {
			return err
		}
		if err := out.WriteByte('\n'); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
		b.size += expected + 1
	} else if b.zipWriter != nil {
		// ZIP 模式：每次调用作为压缩包内一个独立的 .json 文件（纯 JSON 对象而非数组）
		header := &zip.FileHeader{
			Name:     fmt.Sprintf("%04d_%s.json", b.Records+1, entry.ID),
			Method:   zip.Deflate,
			Modified: entry.Started,
		}
		entryWriter, err := b.zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}
		out := bufio.NewWriterSize(entryWriter, 16<<10)
		if err := writeRecord(out, entry); err != nil {
			return err
		}
		if err := out.WriteByte('\n'); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
		if err := b.zipEntry.Close(); err != nil {
			return err
		}
		if err := b.zipWriter.Flush(); err != nil {
			return err
		}
		// 按实际压缩落盘字节数统计（并预留 ZIP 中央目录开销），避免高压缩比 JSON 被未压缩体积误触发 32 MiB 提前切包
		if pos, err := b.file.Seek(0, io.SeekCurrent); err == nil {
			b.size = pos + int64(b.Records+1)*256
		} else {
			b.size += expected + 1
		}
	} else {
		out := bufio.NewWriterSize(b.file, 16<<10)
		if b.Records > 0 {
			if err := out.WriteByte(','); err != nil {
				return err
			}
			b.size++
		}
		if err := writeRecord(out, entry); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
		b.size += expected
	}
	b.Records++
	b.Models[b.model]++
	b.updateOpenUsage()
	return nil
}

type countWriter int64

func (w *countWriter) Write(p []byte) (int, error) {
	*w += countWriter(len(p))
	return len(p), nil
}

func (w *countWriter) WriteString(s string) (int, error) {
	*w += countWriter(len(s))
	return len(s), nil
}

type recordWriter interface {
	io.Writer
	io.StringWriter
}

func measureRecord(entry *record) (int64, error) {
	entry.ID = uuid.NewString()
	var count countWriter
	err := writeRecord(&count, entry)
	return int64(count), err
}

func writeRecord(out recordWriter, entry *record) error {
	meta, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if _, err := out.Write(meta[:len(meta)-1]); err != nil {
		return err
	}
	if _, err := out.WriteString(`,"attempts":[`); err != nil {
		return err
	}
	for index, attempt := range entry.Attempts {
		if index > 0 {
			if _, err := out.WriteString(","); err != nil {
				return err
			}
		}
		if err := writeAttempt(out, attempt); err != nil {
			return err
		}
	}
	_, err = out.WriteString("]}")
	return err
}

func writeAttempt(out recordWriter, attempt *Attempt) error {
	meta, err := json.Marshal(attempt)
	if err != nil {
		return err
	}
	if _, err := out.Write(meta[:len(meta)-1]); err != nil {
		return err
	}
	if _, err := out.WriteString(`,"Request":`); err != nil {
		return err
	}
	if err := writePayload(out, attempt.request, attempt.Protocol == "websocket"); err != nil {
		return err
	}
	if _, err := out.WriteString(`,"Response":`); err != nil {
		return err
	}
	if attempt.Completion == "transport_error" {
		_, err = out.WriteString("null")
	} else {
		err = writePayload(out, attempt.response, attempt.Protocol == "websocket")
	}
	if err != nil {
		return err
	}
	_, err = out.WriteString("}")
	return err
}

func writePayload(out recordWriter, value payload, frames bool) error {
	if !frames {
		return writeText(out, value.bytes)
	}
	if _, err := out.WriteString("["); err != nil {
		return err
	}
	start := 0
	for index, end := range value.ends {
		if index > 0 {
			if _, err := out.WriteString(","); err != nil {
				return err
			}
		}
		if err := writeText(out, value.bytes[start:end]); err != nil {
			return err
		}
		start = end
	}
	_, err := out.WriteString("]")
	return err
}

func writeText(out recordWriter, data []byte) error {
	if _, err := out.WriteString(`"`); err != nil {
		return err
	}
	for len(data) > 0 {
		end := min(16<<10, len(data))
		for end < len(data) && !utf8.RuneStart(data[end]) {
			end--
		}
		part, err := json.Marshal(string(data[:end]))
		if err != nil {
			return err
		}
		if _, err := out.Write(part[1 : len(part)-1]); err != nil {
			return err
		}
		data = data[end:]
	}
	_, err := out.WriteString(`"`)
	return err
}
