package rawdata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// deliveryStreamEvent is one ordered upstream stream payload. Event keeps the
// SSE event: name when present so consumers can recover types that only appear
// there. Data is the data: JSON body, or the string "[DONE]".
type deliveryStreamEvent struct {
	Event string          `json:"event,omitempty"`
	Data  json.RawMessage `json:"data"`
}

// deliveryRecord describes one completed call in the customer-facing format.
type deliveryRecord struct {
	SessionID       string          `json:"session_id,omitempty"`
	RequestID       string          `json:"request_id,omitempty"`
	Timestamp       time.Time       `json:"timestamp"`
	StatusCode      int             `json:"status_code,omitempty"`
	ReasoningEffort *string         `json:"reasoning_effort"`
	Request         json.RawMessage `json:"request"`
	Response        struct {
		Data         json.RawMessage       `json:"response_data"`
		StreamEvents []deliveryStreamEvent `json:"stream_events,omitempty"`
	} `json:"response"`
}

func encodeDelivery(entry *record, attempt *Attempt) ([]byte, error) {
	request := attempt.request.bytes
	if attempt.Protocol == "websocket" {
		request = nil
		for frame := range payloadFrames(attempt.request) {
			if gjson.GetBytes(frame, "type").String() == "response.create" {
				request = frame
				break
			}
		}
		if len(request) == 0 && len(attempt.request.ends) == 1 {
			request = attempt.request.bytes
		}
	}
	requestObject := gjson.ParseBytes(request)
	if !requestObject.IsObject() {
		return nil, fmt.Errorf("missing upstream request object")
	}

	response, events, err := deliveryResponseAndEvents(attempt)
	if err != nil {
		return nil, err
	}
	// The request ID resolved at capture time is delivered as-is; blank stays absent.
	id := entry.RequestID
	sessionID := entry.clientSession
	if !entry.sessionChecked && !entry.socketTurn {
		sessionID = deliverySessionID(requestObject)
	}
	item := deliveryRecord{
		SessionID:  sessionID,
		RequestID:  id,
		Timestamp:  entry.Started.UTC(),
		StatusCode: attempt.Status,
		Request:    request,
	}
	for _, key := range []string{"reasoning.effort", "reasoning_effort", "output_config.effort", "generationConfig.thinkingConfig.thinkingLevel", "request.generationConfig.thinkingConfig.thinkingLevel"} {
		if effort := requestObject.Get(key); effort.Type == gjson.String && strings.TrimSpace(effort.Str) != "" {
			item.ReasoningEffort = &effort.Str
			break
		}
	}
	item.Response.Data = response
	item.Response.StreamEvents = events
	return json.Marshal(&item)
}

func deliverySessionID(request gjson.Result) string {
	// A cache key, thread ID, or generated fingerprint is never used as a fallback.
	for _, obj := range []gjson.Result{request, request.Get("request")} {
		for _, key := range []string{"session_id", "client_metadata.session_id", "metadata.session_id"} {
			if value := obj.Get(key); value.Type == gjson.String && strings.TrimSpace(value.Str) != "" {
				return value.Str
			}
		}
		metadata := obj.Get("client_metadata.x-codex-turn-metadata")
		if metadata.Type == gjson.String {
			metadata = gjson.Parse(metadata.Str)
		}
		if value := metadata.Get("session_id"); value.Type == gjson.String && strings.TrimSpace(value.Str) != "" {
			return value.Str
		}
	}
	return ""
}

// estimateDeliveryBytes reserves a conservative bound for the encoder's output
// and intermediate values. JSON marshaling can expand HTML characters to
// six-byte escapes, and each stream event adds its own JSON framing.
func estimateDeliveryBytes(attempt *Attempt) int64 {
	if attempt == nil {
		return 0
	}
	req := int64(len(attempt.request.bytes))
	resp := int64(len(attempt.response.bytes))
	const framing = 4096
	const payloadMultiplier = 32
	const frameOverhead = 64
	maxInt64 := int64(^uint64(0) >> 1)
	if req > maxInt64-resp {
		return maxInt64
	}
	inputBytes := req + resp
	if inputBytes > (maxInt64-framing)/payloadMultiplier {
		return maxInt64
	}
	estimate := inputBytes*payloadMultiplier + framing
	switch attempt.Protocol {
	case "websocket":
		requestFrames := int64(len(attempt.request.ends))
		responseFrames := int64(len(attempt.response.ends))
		if requestFrames > maxInt64-responseFrames {
			return maxInt64
		}
		frames := requestFrames + responseFrames
		if frames > (maxInt64-estimate)/frameOverhead {
			return maxInt64
		}
		estimate += frames * frameOverhead
	}
	return estimate
}

// deliveryResponseAndEvents walks a stream once: assemble the terminal response
// and retain ordered raw events (including SSE event names and [DONE]).
// Non-stream HTTP JSON responses omit stream_events. Websocket frame Data values
// alias attempt.response.bytes until encodeDelivery returns; SSE event bodies are
// copied into one arena so visitSSE's reused buffer is safe.
func deliveryResponseAndEvents(attempt *Attempt) (json.RawMessage, []deliveryStreamEvent, error) {
	switch attempt.Protocol {
	case "websocket":
		var stream deliveryStream
		var events []deliveryStreamEvent
		for frame := range payloadFrames(attempt.response) {
			events = append(events, deliveryStreamEvent{Data: json.RawMessage(frame)})
			if err := stream.observe(frame); err != nil {
				return nil, nil, err
			}
		}
		final, err := stream.result()
		return final, events, err
	case "sse", "http_sse":
		var stream deliveryStream
		var events []deliveryStreamEvent
		var arena []byte
		if reason := visitSSE(attempt.response.bytes, func(name string, event []byte) bool {
			item := deliveryStreamEvent{Event: name}
			if bytes.Equal(event, []byte("[DONE]")) {
				item.Data = json.RawMessage(`"[DONE]"`)
				events = append(events, item)
				return true
			}
			start := len(arena)
			arena = append(arena, event...)
			item.Data = arena[start:len(arena):len(arena)]
			events = append(events, item)
			stream.err = stream.observeNamed(name, event)
			return stream.err == nil
		}); reason != "" {
			return nil, nil, fmt.Errorf("invalid upstream stream: %s", reason)
		}
		if stream.err != nil {
			return nil, nil, stream.err
		}
		final, err := stream.result()
		return final, events, err
	default:
		if !gjson.ParseBytes(attempt.response.bytes).IsObject() {
			return nil, nil, fmt.Errorf("missing upstream response object")
		}
		return attempt.response.bytes, nil, nil
	}
}

func payloadFrames(value payload) func(func([]byte) bool) {
	return func(yield func([]byte) bool) {
		start := 0
		for _, end := range value.ends {
			if !yield(value.bytes[start:end]) {
				return
			}
			start = end
		}
	}
}

type deliveryStream struct {
	final     json.RawMessage
	doneItems map[int64]json.RawMessage
	anthropic *anthropicDelivery
	gemini    *geminiDelivery
	chat      *chatDelivery
	err       error
}

func (s *deliveryStream) observe(event []byte) error {
	return s.observeNamed("", event)
}

func (s *deliveryStream) observeNamed(name string, event []byte) error {
	if bytes.Equal(event, []byte("[DONE]")) {
		return nil
	}
	value := gjson.ParseBytes(event)
	kind := value.Get("type").String()
	if kind == "" {
		kind = name
	}
	switch kind {
	case "response.completed", "response.done", "response.incomplete":
		if result := value.Get("response"); result.IsObject() {
			s.final = json.RawMessage(result.Raw)
		}
	case "response.output_item.done":
		if item, index := value.Get("item"), value.Get("output_index"); item.IsObject() && index.Type == gjson.Number && index.Int() >= 0 {
			if s.doneItems == nil {
				s.doneItems = make(map[int64]json.RawMessage)
			}
			s.doneItems[index.Int()] = json.RawMessage(item.Raw)
		}
	case "message_start", "content_block_start", "content_block_delta", "content_block_stop", "message_delta", "message_stop":
		if s.anthropic == nil {
			s.anthropic = &anthropicDelivery{blocks: make(map[int64]*anthropicDeliveryBlock)}
		}
		return s.anthropic.observe(kind, value)
	default:
		if value.Get("object").String() == "chat.completion.chunk" || (s.chat != nil && value.Get("usage").Exists()) {
			if s.chat == nil {
				s.chat = &chatDelivery{choices: make(map[int64]*chatDeliveryChoice)}
			}
			return s.chat.observe(value)
		}
		if inner := value.Get("response"); inner.IsObject() {
			if inner.Get("candidates").Exists() || inner.Get("usageMetadata").Exists() || s.gemini != nil {
				value = inner
			}
		}
		if s.gemini != nil || value.Get("candidates").Exists() || value.Get("usageMetadata").Exists() || value.Get("promptFeedback").Exists() {
			if s.gemini == nil {
				s.gemini = &geminiDelivery{candidates: make(map[int64]*geminiDeliveryCandidate)}
			}
			return s.gemini.observe(value)
		}
	}
	return nil
}

func (s *deliveryStream) result() (json.RawMessage, error) {
	switch {
	case s.final != nil:
		if len(s.doneItems) > 0 {
			final := gjson.ParseBytes(s.final)
			output := final.Get("output")
			if output.Type == gjson.Null || (output.IsArray() && len(output.Array()) == 0) {
				fields, err := readDeliveryFields(final)
				if err != nil {
					return nil, err
				}
				if err := fields.set("output", orderedDeliveryValues(s.doneItems)); err != nil {
					return nil, err
				}
				return json.Marshal(fields)
			}
		}
		return s.final, nil
	case s.anthropic != nil:
		return s.anthropic.result()
	case s.gemini != nil:
		return s.gemini.result()
	case s.chat != nil:
		return s.chat.result()
	default:
		return nil, fmt.Errorf("missing upstream terminal response")
	}
}

type deliveryFields map[string]json.RawMessage

func (dst deliveryFields) set(key string, value any) error {
	raw, err := json.Marshal(value)
	if err == nil {
		dst[key] = raw
	}
	return err
}

func (dst deliveryFields) merge(src deliveryFields) {
	for key, value := range src {
		dst[key] = value
	}
}

func readDeliveryFields(value gjson.Result) (deliveryFields, error) {
	var fields deliveryFields
	if !value.IsObject() {
		return nil, fmt.Errorf("expected JSON object")
	}
	err := json.Unmarshal([]byte(value.Raw), &fields)
	return fields, err
}

func orderedDeliveryValues[T any](items map[int64]T) []T {
	indices := make([]int64, 0, len(items))
	for index := range items {
		indices = append(indices, index)
	}
	slices.Sort(indices)
	values := make([]T, 0, len(indices))
	for _, index := range indices {
		values = append(values, items[index])
	}
	return values
}

type anthropicDelivery struct {
	message deliveryFields
	usage   deliveryFields
	blocks  map[int64]*anthropicDeliveryBlock
	stopped bool
}

type anthropicDeliveryBlock struct {
	fields   deliveryFields
	deltas   map[string]*strings.Builder
	finished bool
}

func (a *anthropicDelivery) observe(kind string, event gjson.Result) error {
	switch kind {
	case "message_start":
		if a.message != nil {
			return fmt.Errorf("duplicate Anthropic message start")
		}
		message, err := readDeliveryFields(event.Get("message"))
		if err != nil {
			return err
		}
		a.message = message
	case "content_block_start":
		index := event.Get("index").Int()
		if index < 0 || a.blocks[index] != nil {
			return fmt.Errorf("invalid Anthropic content block index")
		}
		fields, err := readDeliveryFields(event.Get("content_block"))
		if err != nil {
			return err
		}
		a.blocks[index] = &anthropicDeliveryBlock{fields: fields, deltas: make(map[string]*strings.Builder)}
	case "content_block_delta":
		block := a.blocks[event.Get("index").Int()]
		if block == nil || block.finished {
			return fmt.Errorf("received Anthropic content delta without an open block")
		}
		delta := event.Get("delta")
		for _, key := range []string{"text", "thinking", "signature", "partial_json"} {
			value := delta.Get(key)
			if value.Type != gjson.String {
				continue
			}
			if block.deltas[key] == nil {
				block.deltas[key] = new(strings.Builder)
			}
			_, _ = block.deltas[key].WriteString(value.Str)
		}
		if citations := delta.Get("citation"); citations.Exists() {
			var all []json.RawMessage
			if raw, ok := block.fields["citations"]; ok {
				if err := json.Unmarshal(raw, &all); err != nil {
					return err
				}
			}
			all = append(all, json.RawMessage(citations.Raw))
			return block.fields.set("citations", all)
		}
	case "content_block_stop":
		block := a.blocks[event.Get("index").Int()]
		if block == nil {
			return fmt.Errorf("received Anthropic content stop without an open block")
		}
		block.finished = true
	case "message_delta":
		if a.message == nil {
			return fmt.Errorf("received Anthropic message delta without a message start")
		}
		if delta := event.Get("delta"); delta.IsObject() {
			fields, err := readDeliveryFields(delta)
			if err != nil {
				return err
			}
			a.message.merge(fields)
		}
		if usage := event.Get("usage"); usage.IsObject() {
			fields, err := readDeliveryFields(usage)
			if err != nil {
				return err
			}
			if a.usage == nil {
				a.usage = make(deliveryFields)
				if raw := a.message["usage"]; len(raw) != 0 && !bytes.Equal(raw, []byte("null")) {
					if err := json.Unmarshal(raw, &a.usage); err != nil {
						return err
					}
				}
			}
			for key, value := range fields {
				if !bytes.Equal(value, []byte("null")) || a.usage[key] == nil {
					a.usage[key] = value
				}
			}
		}
	case "message_stop":
		a.stopped = true
	}
	return nil
}

func (a *anthropicDelivery) result() (json.RawMessage, error) {
	if a.message == nil || !a.stopped {
		return nil, fmt.Errorf("missing Anthropic message start or stop")
	}
	if len(a.blocks) > 0 {
		content := make([]deliveryFields, 0, len(a.blocks))
		for _, block := range orderedDeliveryValues(a.blocks) {
			if !block.finished {
				return nil, fmt.Errorf("incomplete Anthropic content block")
			}
			for field, builder := range block.deltas {
				if field == "partial_json" {
					input := json.RawMessage(builder.String())
					if !json.Valid(input) {
						return nil, fmt.Errorf("incomplete Anthropic tool input")
					}
					block.fields["input"] = input
				} else {
					original := gjson.ParseBytes(block.fields[field]).String()
					if err := block.fields.set(field, original+builder.String()); err != nil {
						return nil, err
					}
				}
			}
			content = append(content, block.fields)
		}
		if err := a.message.set("content", content); err != nil {
			return nil, err
		}
	}
	if a.usage != nil {
		if err := a.message.set("usage", a.usage); err != nil {
			return nil, err
		}
	}
	return json.Marshal(a.message)
}

type geminiDelivery struct {
	fields     deliveryFields
	candidates map[int64]*geminiDeliveryCandidate
}

type geminiDeliveryCandidate struct {
	fields  deliveryFields
	content deliveryFields
	parts   []json.RawMessage
}

func (g *geminiDelivery) observe(event gjson.Result) error {
	fields, err := readDeliveryFields(event)
	if err != nil {
		return err
	}
	if g.fields == nil {
		g.fields = make(deliveryFields)
	}
	for key, raw := range fields {
		if key != "candidates" && !bytes.Equal(raw, []byte("null")) {
			if key == "usageMetadata" {
				// Some compatible endpoints send only updated usage fields.
				var usage deliveryFields
				if previous := g.fields[key]; len(previous) != 0 {
					if err := json.Unmarshal(previous, &usage); err != nil {
						return err
					}
				}
				if usage == nil {
					usage = make(deliveryFields)
				}
				delta, err := readDeliveryFields(gjson.ParseBytes(raw))
				if err != nil {
					return err
				}
				usage.merge(delta)
				if err := g.fields.set(key, usage); err != nil {
					return err
				}
				continue
			}
			g.fields[key] = raw
		}
	}
	for ordinal, candidate := range event.Get("candidates").Array() {
		index := int64(ordinal)
		if value := candidate.Get("index"); value.Exists() {
			index = value.Int()
		}
		entry := g.candidates[index]
		if entry == nil {
			entry = &geminiDeliveryCandidate{fields: make(deliveryFields), content: make(deliveryFields)}
			g.candidates[index] = entry
		}
		values, err := readDeliveryFields(candidate)
		if err != nil {
			return err
		}
		for key, raw := range values {
			if key != "content" && !bytes.Equal(raw, []byte("null")) {
				entry.fields[key] = raw
			}
		}
		if content := candidate.Get("content"); content.IsObject() {
			contentFields, err := readDeliveryFields(content)
			if err != nil {
				return err
			}
			delete(contentFields, "parts")
			entry.content.merge(contentFields)
			for _, part := range content.Get("parts").Array() {
				entry.parts = append(entry.parts, json.RawMessage(part.Raw))
			}
		}
	}
	return nil
}

func (g *geminiDelivery) result() (json.RawMessage, error) {
	if len(g.candidates) > 0 {
		candidates := make([]deliveryFields, 0, len(g.candidates))
		for _, entry := range orderedDeliveryValues(g.candidates) {
			if gjson.ParseBytes(entry.fields["finishReason"]).String() == "" {
				return nil, fmt.Errorf("missing Gemini candidate finish reason")
			}
			if len(entry.parts) > 0 {
				if err := entry.content.set("parts", entry.parts); err != nil {
					return nil, err
				}
			}
			if len(entry.content) > 0 {
				if err := entry.fields.set("content", entry.content); err != nil {
					return nil, err
				}
			}
			candidates = append(candidates, entry.fields)
		}
		if err := g.fields.set("candidates", candidates); err != nil {
			return nil, err
		}
	}
	return json.Marshal(g.fields)
}

type chatDelivery struct {
	fields  deliveryFields
	choices map[int64]*chatDeliveryChoice
}

type chatDeliveryChoice struct {
	fields  deliveryFields
	message deliveryFields
	text    map[string]*strings.Builder
	tools   map[int64]*chatDeliveryTool
}

type chatDeliveryTool struct {
	fields deliveryFields
	fn     deliveryFields
	args   strings.Builder
}

func (c *chatDelivery) observe(event gjson.Result) error {
	fields, err := readDeliveryFields(event)
	if err != nil {
		return err
	}
	if c.fields == nil {
		c.fields = make(deliveryFields)
	}
	for key, raw := range fields {
		if key != "choices" && !bytes.Equal(raw, []byte("null")) {
			c.fields[key] = raw
		}
	}
	for _, choice := range event.Get("choices").Array() {
		index := choice.Get("index").Int()
		entry := c.choices[index]
		if entry == nil {
			entry = &chatDeliveryChoice{fields: make(deliveryFields), message: make(deliveryFields),
				text: make(map[string]*strings.Builder), tools: make(map[int64]*chatDeliveryTool)}
			c.choices[index] = entry
		}
		choiceFields, err := readDeliveryFields(choice)
		if err != nil {
			return err
		}
		delete(choiceFields, "delta")
		entry.fields.merge(choiceFields)
		delta := choice.Get("delta")
		if !delta.IsObject() {
			continue
		}
		delta.ForEach(func(key, value gjson.Result) bool {
			switch key.Str {
			case "content", "reasoning_content", "refusal":
				if value.Type == gjson.String {
					if entry.text[key.Str] == nil {
						entry.text[key.Str] = new(strings.Builder)
					}
					_, _ = entry.text[key.Str].WriteString(value.Str)
				} else if value.Type != gjson.Null || entry.message[key.Str] == nil {
					entry.message[key.Str] = json.RawMessage(value.Raw)
				}
			case "tool_calls":
				// Tool arguments are fragments of one JSON string per call.
			default:
				entry.message[key.Str] = json.RawMessage(value.Raw)
			}
			return true
		})
		for _, tool := range delta.Get("tool_calls").Array() {
			idx := tool.Get("index").Int()
			item := entry.tools[idx]
			if item == nil {
				item = &chatDeliveryTool{fields: make(deliveryFields), fn: make(deliveryFields)}
				entry.tools[idx] = item
			}
			raw, err := readDeliveryFields(tool)
			if err != nil {
				return err
			}
			delete(raw, "index")
			delete(raw, "function")
			item.fields.merge(raw)
			if function := tool.Get("function"); function.IsObject() {
				raw, err := readDeliveryFields(function)
				if err != nil {
					return err
				}
				if args := function.Get("arguments"); args.Type == gjson.String {
					_, _ = item.args.WriteString(args.Str)
					delete(raw, "arguments")
				}
				item.fn.merge(raw)
			}
		}
	}
	return nil
}

func (c *chatDelivery) result() (json.RawMessage, error) {
	choices := make([]deliveryFields, 0, len(c.choices))
	for _, choice := range orderedDeliveryValues(c.choices) {
		if !gjson.ParseBytes(choice.fields["finish_reason"]).Exists() || bytes.Equal(choice.fields["finish_reason"], []byte("null")) {
			return nil, fmt.Errorf("missing Chat Completions finish reason")
		}
		for key, text := range choice.text {
			if err := choice.message.set(key, text.String()); err != nil {
				return nil, err
			}
		}
		if len(choice.tools) > 0 {
			tools := make([]deliveryFields, 0, len(choice.tools))
			for _, tool := range orderedDeliveryValues(choice.tools) {
				if err := tool.fn.set("arguments", tool.args.String()); err != nil {
					return nil, err
				}
				if err := tool.fields.set("function", tool.fn); err != nil {
					return nil, err
				}
				tools = append(tools, tool.fields)
			}
			if err := choice.message.set("tool_calls", tools); err != nil {
				return nil, err
			}
		}
		if err := choice.fields.set("message", choice.message); err != nil {
			return nil, err
		}
		choices = append(choices, choice.fields)
	}
	if err := c.fields.set("choices", choices); err != nil {
		return nil, err
	}
	if err := c.fields.set("object", "chat.completion"); err != nil {
		return nil, err
	}
	return json.Marshal(c.fields)
}
