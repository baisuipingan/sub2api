package service

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

// openAIWSRawdataFrameConn observes the dedicated upstream socket. Capture
// admission follows response.create, so idle events cannot join another call.
type openAIWSRawdataFrameConn struct {
	openaiwsv2.FrameConn
	scope       context.Context
	provider    string
	credentials []string
	models      func(string) (string, string)
	turn        atomic.Pointer[openAIWSRawdataTurn]
	previousIDs [8]string // owned by the relay's upstream reader
}

type openAIWSRawdataTurn struct {
	attempt    *rawdata.Attempt
	ctx        context.Context
	responseID string // owned by the relay's upstream reader
}

func (c *openAIWSRawdataFrameConn) WriteFrame(ctx context.Context, messageType coderws.MessageType, payload []byte) error {
	if (messageType != coderws.MessageText && messageType != coderws.MessageBinary) || gjson.GetBytes(payload, "type").String() != "response.create" {
		turn := c.turn.Load()
		err := c.FrameConn.WriteFrame(ctx, messageType, payload)
		if err == nil && turn != nil {
			turn.attempt.Request(payload)
		}
		return err
	}
	requested, upstream := c.models(requestmodel.FromJSON(payload))
	turnCtx := rawdata.BeginSocketTurn(c.scope, requested)
	if !rawdata.Active(turnCtx) {
		return c.FrameConn.WriteFrame(ctx, messageType, payload)
	}
	attempt := rawdata.Start(turnCtx, c.provider, upstream, "websocket", "upstream", c.credentials...)
	attempt.Request(payload)
	attempt.RequestEnd()
	turn := &openAIWSRawdataTurn{attempt: attempt, ctx: turnCtx}
	c.turn.Store(turn)
	err := c.FrameConn.WriteFrame(ctx, messageType, payload)
	if err != nil && c.turn.CompareAndSwap(turn, nil) {
		attempt.Fail("websocket_write_error")
	}
	return err
}

func (c *openAIWSRawdataFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	messageType, payload, err := c.FrameConn.ReadFrame(ctx)
	if err != nil {
		return messageType, payload, err
	}
	turn := c.turn.Load()
	if turn == nil {
		return messageType, payload, nil
	}
	values := gjson.GetManyBytes(payload, "type", "response.id", "response_id", "id")
	eventType := strings.TrimSpace(values[0].String())
	if strings.HasPrefix(eventType, "session.") || eventType == "rate_limits.updated" {
		return messageType, payload, nil
	}
	terminal := isOpenAIWSTerminalEvent(eventType)
	responseID := strings.TrimSpace(values[1].String())
	if responseID == "" {
		responseID = strings.TrimSpace(values[2].String())
	}
	if responseID == "" && terminal {
		responseID = strings.TrimSpace(values[3].String())
	}
	if len(responseID) > 192 {
		turn.attempt.Incomplete("websocket_response_mismatch")
		return messageType, payload, nil
	}
	if responseID != "" {
		for _, prior := range c.previousIDs {
			if prior == responseID {
				turn.attempt.Incomplete("websocket_response_mismatch")
				return messageType, payload, nil
			}
		}
		if turn.responseID != "" && turn.responseID != responseID {
			turn.attempt.Incomplete("websocket_response_mismatch")
			return messageType, payload, nil
		}
		turn.responseID = responseID
	}
	turn.attempt.Response(payload)
	if terminal && c.turn.CompareAndSwap(turn, nil) {
		c.rememberResponse(turn.responseID)
		rawdata.SetTurnResponseID(turn.ctx, turn.responseID)
		turn.attempt.End(http.StatusSwitchingProtocols, "websocket_terminal")
		rawdata.FinishSocketTurn(c.scope)
	}
	return messageType, payload, nil
}

func (c *openAIWSRawdataFrameConn) rememberResponse(id string) {
	if id != "" && len(id) <= 192 {
		copy(c.previousIDs[1:], c.previousIDs[:len(c.previousIDs)-1])
		c.previousIDs[0] = id
	}
}

func (c *openAIWSRawdataFrameConn) endAttempt() {
	if turn := c.turn.Swap(nil); turn != nil {
		turn.attempt.End(http.StatusSwitchingProtocols, "closed")
	}
}
