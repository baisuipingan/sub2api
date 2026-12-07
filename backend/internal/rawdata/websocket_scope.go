package rawdata

import (
	"context"
	"sync"
)

type socketScope struct {
	groupID    int64
	userID     int64
	requestID  string
	credential string
	mu         sync.Mutex
	turn       *capture
}

type socketScopeKey struct{}
type socketAttemptKey struct{}

// SocketScope records authenticated identity for a long-lived connection.
// Eligibility is evaluated again for each generation turn.
func SocketScope(ctx context.Context, groupID, userID int64, requestID, credential string) context.Context {
	return context.WithValue(ctx, socketScopeKey{}, &socketScope{groupID: groupID, userID: userID, requestID: requestID, credential: credential})
}

func HasSocketScope(ctx context.Context) bool {
	scope, _ := ctx.Value(socketScopeKey{}).(*socketScope)
	return scope != nil
}

func BeginSocketTurn(ctx context.Context, model string) context.Context {
	scope, _ := ctx.Value(socketScopeKey{}).(*socketScope)
	if scope == nil || Active(ctx) {
		return ctx
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	if scope.turn != nil {
		return context.WithValue(ctx, contextKey{}, scope.turn)
	}
	turnCtx := Default().Begin(ctx, scope.groupID, scope.userID, scope.requestID, model, scope.credential)
	scope.turn = session(turnCtx)
	return turnCtx
}

// FinishSocketTurn seals one logical turn, leaving the connection live.
func FinishSocketTurn(ctx context.Context) {
	scope, _ := ctx.Value(socketScopeKey{}).(*socketScope)
	if scope == nil {
		return
	}
	scope.mu.Lock()
	turn := scope.turn
	scope.turn = nil
	scope.mu.Unlock()
	if turn != nil {
		turn.finish("")
	}
}

func WithSocketAttempt(ctx context.Context, attempt *Attempt) context.Context {
	if attempt == nil {
		return ctx
	}
	return context.WithValue(ctx, socketAttemptKey{}, attempt)
}

func SocketAttempt(ctx context.Context) *Attempt {
	attempt, _ := ctx.Value(socketAttemptKey{}).(*Attempt)
	return attempt
}
