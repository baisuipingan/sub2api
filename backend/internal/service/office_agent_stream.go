package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	officeResponsesReadChunk      = 16 << 10
	officeResponsesMaxFrame       = OfficeMaxOperationResultBytes
	officeResponsesMaxState       = 2 * OfficeMaxOperationResultBytes
	officeResponsesMaxOutputItems = 4096
)

// A process-wide limit complements per-user and upstream gateway concurrency.
// Reserve a slot before dispatch so capacity never causes a second supplier call.
var officeResponsesCaptureSlots = make(chan struct{}, 32)

// Responses repeats text in deltas and completed output items. Retain the
// parsed response and bound its working state independently of SSE wire bytes.
type officeResponsesCapture struct {
	stream workbenchNativeStream
	live   *officeLiveStream
	err    error
	used   bool
}

func (c *officeResponsesCapture) write(data []byte) error {
	c.used = true
	for len(data) > 0 && c.err == nil {
		size := min(len(data), officeResponsesReadChunk)
		remaining := officeResponsesMaxFrame - len(c.stream.pending) - len(c.stream.frame)
		if size > remaining {
			end := bytes.IndexByte(data[:size], '\n')
			if end < 0 || end > remaining {
				c.err = io.ErrShortBuffer
				break
			}
			size = end + 1
		}
		delta, err := c.stream.Write(data[:size])
		if err != nil {
			c.err = err
			break
		}
		data = data[size:]
		if c.exceedsCapacity() {
			c.err = io.ErrShortBuffer
			break
		}
		if len(c.stream.pending) == 0 && cap(c.stream.pending) > officeResponsesReadChunk {
			c.stream.pending = nil
		}
		if len(c.stream.frame) == 0 && cap(c.stream.frame) > officeResponsesReadChunk {
			c.stream.frame = nil
		}
		if c.live != nil {
			if err := c.live.writeNativeDelta(delta); err != nil {
				if !errors.Is(err, ErrOfficeBudgetExceeded) {
					return err
				}
				c.live = nil
			}
		}
	}
	if errors.Is(c.err, io.ErrShortBuffer) {
		c.stream = workbenchNativeStream{}
	}
	// A local capture failure must not stop the gateway from receiving usage.
	return nil
}

func (c *officeResponsesCapture) exceedsCapacity() bool {
	stream := &c.stream
	if len(stream.pending)+len(stream.frame) > officeResponsesMaxFrame ||
		len(stream.responseItems)+len(stream.finalOutput) > officeResponsesMaxOutputItems {
		return true
	}
	retained := stream.text.Len() + stream.summary.Len()
	for _, item := range stream.responseItems {
		retained += len(item)
	}
	for _, item := range stream.finalOutput {
		retained += len(item)
	}
	return retained > officeResponsesMaxState
}

func (c *officeResponsesCapture) result() (workbenchNativeReply, error) {
	if c.err != nil {
		return workbenchNativeReply{}, c.err
	}
	reply, err := c.stream.Result()
	if c.exceedsCapacity() {
		return workbenchNativeReply{}, io.ErrShortBuffer
	}
	return reply, err
}

func (c *officeResponsesCapture) flushProgress() error {
	if c.live == nil || c.err != nil {
		return nil
	}
	err := c.live.flush()
	if errors.Is(err, ErrOfficeBudgetExceeded) {
		return nil
	}
	return err
}

// This parser exposes only assistant text, never hidden reasoning or raw tool
// arguments. Writes are synchronous and bounded, providing backpressure.
type officeLiveStream struct {
	native    *workbenchNativeStream
	ctx       context.Context
	service   *OfficeAgentService
	lease     OfficeRunLease
	operation string
	pending   string
	text      strings.Builder
	sequence  int
	last      time.Time
}

func (s *officeLiveStream) write(data []byte) error {
	if s.native != nil {
		delta, err := s.native.Write(data)
		var upstream *workbenchNativeUpstreamError
		if err != nil && !errors.As(err, &upstream) {
			return err
		}
		return s.writeNativeDelta(delta)
	}
	s.pending += string(data)
	if len(s.pending) > 256<<10 {
		return ErrOfficeBudgetExceeded
	}
	for {
		index := strings.Index(s.pending, "\n\n")
		sep := 2
		crlf := strings.Index(s.pending, "\r\n\r\n")
		if crlf >= 0 && (index < 0 || crlf < index) {
			index = crlf
			sep = 4
		}
		if index < 0 {
			break
		}
		frame := s.pending[:index]
		s.pending = s.pending[index+sep:]
		var lines []string
		for _, line := range strings.Split(strings.ReplaceAll(frame, "\r\n", "\n"), "\n") {
			if strings.HasPrefix(line, "data:") {
				lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
		}
		value := strings.Join(lines, "\n")
		if value == "[DONE]" {
			return s.flush()
		}
		if value == "" {
			continue
		}
		var v struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(value), &v) != nil {
			continue
		}
		for _, c := range v.Choices {
			_, _ = s.text.WriteString(c.Delta.Content)
		}
		if s.text.Len() >= 256 || time.Since(s.last) > 100*time.Millisecond {
			if e := s.flush(); e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *officeLiveStream) flush() error {
	if s.text.Len() == 0 {
		return nil
	}

	text := s.text.String()
	for len(text) > 0 {
		size := min(len(text), 16<<10)
		for size < len(text) && !utf8.RuneStart(text[size]) {
			size--
		}
		if size == 0 || !utf8.ValidString(text[:size]) {
			return ErrOfficeInvalid
		}
		payload, _ := json.Marshal(map[string]string{"text": text[:size], "operation_id": s.operation})
		id := fmt.Sprintf("delta:%s:%d", officeDigest([]byte(s.operation))[:32], s.sequence)
		if _, e := s.service.repo.AppendEvent(s.ctx, s.lease, id, "assistant.delta", payload); e != nil {
			return e
		}
		s.sequence++
		text = text[size:]
	}
	s.text.Reset()
	s.last = time.Now()
	return nil
}
