package rawdata

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
)

type contextKey struct{}

type capture struct {
	manager *Manager
	snap    *snapshot
	mu      sync.Mutex
	started bool
	done    bool
	broken  string
	final   bool
	record  record
}

type record struct {
	ID string `json:"capture_id"`
	// RequestID is the client's own request ID when it sent one, else its Codex
	// thread identity, else the gateway's X-Client-Request-ID echoed to the client
	// (see middleware.rawdataRequestID). It is not unique per request.
	RequestID string    `json:"request_id,omitempty"`
	Schema    int       `json:"schema_version"`
	Started   time.Time `json:"started_at"`
	Version   int64     `json:"config_version"`
	GroupID   int64     `json:"group_id"`
	// Model uses the historical JSON key for archive consumers. Its value is the upstream model.
	Model          string     `json:"requested_model,omitempty"`
	Omitted        int        `json:"omitted_attempts"`
	Attempts       []*Attempt `json:"-"`
	reserved       int64
	socketTurn     bool
	clientSession  string
	sessionChecked bool
}

type payload struct {
	bytes []byte
	ends  []int
}

type Attempt struct {
	capture     *capture
	batchModel  string
	Ordinal     int    `json:"ordinal"`
	Provider    string `json:"provider"`
	Model       string `json:"upstream_model"`
	Protocol    string `json:"protocol"`
	Boundary    string `json:"capture_boundary"`
	Status      int    `json:"status_code,omitempty"`
	ResponseID  string `json:"response_id,omitempty"`
	Completion  string `json:"completion"`
	request     payload
	response    payload
	requestDone bool
}

// Begin opens a capture. requestID becomes the archived request_id; pass "" and
// call SetRequestID once the capture is active when resolving it is costly. Any
// non-blank value is kept as-is (only surrounding whitespace is trimmed).
func (m *Manager) Begin(ctx context.Context, groupID, userID int64, requestID string) context.Context {
	if m == nil || !m.Ready() || userID < 1 {
		return ctx
	}
	snap := m.config.Load()
	if !snap.valid() || m.suspended.Load() {
		return ctx
	}
	if _, ok := snap.groups[groupID]; !ok {
		return ctx
	}
	_, listed := snap.users[userID]
	if (snap.UserScope == UserScopeExcluded && listed) || (snap.UserScope == UserScopeSelected && !listed) {
		return ctx
	}
	c := &capture{manager: m, snap: snap, record: record{
		Schema: 1, Version: snap.Version, GroupID: groupID, Started: time.Now().UTC(),
		RequestID: strings.TrimSpace(requestID),
	}}
	return context.WithValue(ctx, contextKey{}, c)
}

// SetRequestID replaces the archived request_id of an open capture. Blank values
// are ignored; surrounding whitespace is trimmed. It has no effect outside a
// capture or once the capture is finished.
func SetRequestID(ctx context.Context, id string) {
	c := session(ctx)
	id = strings.TrimSpace(id)
	if c == nil || id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.done {
		c.record.RequestID = id
	}
}

// SetTurnResponseID links the current generation to its observed upstream
// response ID. Turns on one WebSocket connection share handshake request IDs.
// Any non-blank upstream value is kept as-is apart from surrounding whitespace.
func SetTurnResponseID(ctx context.Context, id string) {
	c := session(ctx)
	id = strings.TrimSpace(id)
	if c == nil || id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.done && c.final && len(c.record.Attempts) > 0 {
		c.record.Attempts[len(c.record.Attempts)-1].ResponseID = id
	}
}

func session(ctx context.Context) *capture {
	c, _ := ctx.Value(contextKey{}).(*capture)
	return c
}

func Active(ctx context.Context) bool { return session(ctx) != nil }

// ObserveClientSession reads existing request identifiers before the gateway
// applies provider fingerprinting. It also records an observed absence.
func ObserveClientSession(ctx context.Context, body []byte, headerSession string) {
	c := session(ctx)
	if c == nil {
		return
	}
	id := deliverySessionID(gjson.ParseBytes(body))
	if id == "" && strings.TrimSpace(headerSession) != "" {
		id = headerSession
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.done && !c.record.sessionChecked {
		c.record.sessionChecked = true
		c.record.clientSession = id
	}
}

func Start(ctx context.Context, provider, model, protocol, boundary string) *Attempt {
	c := session(ctx)
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done || c.broken != "" {
		return nil
	}
	if !c.manager.accepts(c.snap.Version) {
		c.breakLocked("config_changed")
		return nil
	}
	ordinal := len(c.record.Attempts) + c.record.Omitted + 1
	batchModel := c.snap.matchModel(provider, model)
	c.final = batchModel != ""
	if !c.final {
		c.record.Omitted++
		return nil
	}
	if !c.started {
		c.started = true
		c.manager.active.Add(1)
	}
	a := &Attempt{capture: c, batchModel: batchModel, Ordinal: ordinal, Provider: provider, Model: model, Protocol: protocol, Boundary: boundary}
	c.record.Attempts = append(c.record.Attempts, a)
	return a
}

func Finish(ctx context.Context) {
	if c := session(ctx); c != nil {
		c.finish()
	}
}

func (c *capture) finish() {
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return
	}
	c.done = true
	if c.started {
		defer c.manager.active.Add(-1)
	}
	entry := c.record
	c.record = record{}
	broken := c.broken
	c.mu.Unlock()
	switch {
	case len(entry.Attempts) == 0 && broken == "":
	case broken != "":
		c.manager.drop(broken)
	case !c.final:
		c.manager.drop("final_model_excluded")
	case !c.manager.accepts(c.snap.Version):
		c.manager.drop("config_changed")
	default:
		if c.manager.submit(queuedRecord{entry, c.snap.Config}) {
			return
		}
		c.manager.drop("shutdown")
	}
	c.manager.release(&entry)
}

func (c *capture) breakLocked(reason string) {
	if c.broken == "" {
		c.broken = reason
		c.manager.release(&c.record)
		c.record.Attempts = nil
	}
}

func (a *Attempt) Request(p []byte) {
	if a != nil {
		a.copy(&a.request, p)
	}
}

func (a *Attempt) Response(p []byte) {
	if a != nil {
		a.copy(&a.response, p)
	}
}

func (a *Attempt) copy(dst *payload, data []byte) {
	if len(data) == 0 {
		return
	}
	c := a.capture
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done || c.broken != "" || a.Completion != "" {
		return
	}
	oldBytes := int64(cap(dst.bytes)) + int64(cap(dst.ends))*8
	neededBytes := sliceGrowthReservation(cap(dst.bytes), len(dst.bytes)+len(data), 1)
	neededFrames := int64(0)
	if a.Protocol == "websocket" {
		neededFrames = sliceGrowthReservation(cap(dst.ends), len(dst.ends)+1, 8)
	}
	if neededBytes > int64(^uint64(0)>>1)-neededFrames {
		c.breakLocked("memory_limit")
		return
	}
	reservation := neededBytes + neededFrames
	if !c.manager.reserveMemory(reservation, c.snap.MemoryLimitBytes) {
		c.breakLocked("memory_limit")
		return
	}
	dst.bytes = append(dst.bytes, data...)
	if a.Protocol == "websocket" {
		dst.ends = append(dst.ends, len(dst.bytes))
	}
	newBytes := int64(cap(dst.bytes)) + int64(cap(dst.ends))*8
	actualGrowth := newBytes - oldBytes
	if actualGrowth > reservation {
		extra := actualGrowth - reservation
		if !c.manager.reserveMemory(extra, c.snap.MemoryLimitBytes) {
			c.manager.memory.Add(actualGrowth - reservation)
			c.record.reserved += actualGrowth
			c.breakLocked("memory_limit")
			return
		}
	} else {
		c.manager.releaseMemory(reservation - actualGrowth)
	}
	c.record.reserved += actualGrowth
}

// sliceGrowthReservation claims room for the new backing array while the old
// array is still live. Doubling the old capacity bounds Go's slice growth and
// allocatorSlack covers size-class and page rounding.
func sliceGrowthReservation(oldCapacity, requiredLength, elementBytes int) int64 {
	if requiredLength <= oldCapacity {
		return 0
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	oldBytes := int64(oldCapacity) * int64(elementBytes)
	needed := int64(requiredLength) * int64(elementBytes)
	if needed <= oldBytes {
		return 0
	}
	target := needed
	if oldBytes <= maxInt64/2 && oldBytes*2 > target {
		target = oldBytes * 2
	}
	slack := max(int64(64), min(int64(8192), target/4+64))
	if target > maxInt64-slack {
		return maxInt64 - oldBytes
	}
	return target + slack - oldBytes
}

func (a *Attempt) update(fn func()) {
	if a != nil {
		c := a.capture
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.done && c.broken == "" {
			fn()
		}
	}
}

func (a *Attempt) RequestEnd() { a.update(func() { a.requestDone = true }) }
func (a *Attempt) SetProtocol(protocol string) {
	a.update(func() { a.Protocol = protocol })
}
func (a *Attempt) SetStatus(status int) { a.update(func() { a.Status = status }) }

func (a *Attempt) End(status int, completion string) {
	a.update(func() {
		if a.Completion == "" {
			if status != 0 {
				a.Status = status
			}
			a.Completion = completion
		}
	})
}

func (a *Attempt) Fail(_ string) { a.End(0, "transport_error") }

func (a *Attempt) Incomplete(reason string) {
	a.update(func() { a.capture.breakLocked(reason) })
}
