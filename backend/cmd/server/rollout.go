package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/rollout"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

// The status socket is local to one container. It exposes counters only,
// never request data or a public endpoint that can change the serving role.
type rolloutStatus struct {
	active, upgrades atomic.Int64
	seen             atomic.Uint64
	db               *sql.DB
	cache            *redis.Client
	pool             *service.UsageRecordWorkerPool
	models           *service.BrowserModelOperations
	reads            *service.NativeWebReadService
	billing          *service.UsageBillingLaneCombiner
	raw              *service.RawdataControl
}

func newRolloutStatus(db *sql.DB, cache *redis.Client, pool *service.UsageRecordWorkerPool,
	models *service.BrowserModelOperations, reads *service.NativeWebReadService,
	billing *service.UsageBillingLaneCombiner, raw *service.RawdataControl) *rolloutStatus {
	return &rolloutStatus{db: db, cache: cache, pool: pool, models: models, reads: reads, billing: billing, raw: raw}
}

func (s *rolloutStatus) track(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Forward the original writer including Flusher, Hijacker and Pusher.
		// Container socket counts additionally cover long-lived upgrades.
		if r.URL.Path != "/health" {
			s.active.Add(1)
			defer s.active.Add(-1)
			s.seen.Add(1)
		}
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			s.upgrades.Add(1)
			defer s.upgrades.Add(-1)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *rolloutStatus) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	ready := s.db.PingContext(ctx) == nil && s.cache.Ping(ctx).Err() == nil
	raw := s.raw.Manager()
	stats := s.pool.Stats()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"version": Version, "commit": Commit, "role": rollout.Current(), "ready": ready,
		"requests": s.seen.Load(), "active": s.active.Load(), "upgrades": s.upgrades.Load(),
		"models": s.models.ActiveCount(), "reads": s.reads.ActiveCount(), "billing": s.billing.ActiveCount(),
		"waiting": stats.WaitingTasks, "submitted": stats.SubmittedTasks, "completed": stats.CompletedTasks,
		"failed": stats.FailedTasks, "dropped": stats.DroppedTasks, "queue_full": stats.DroppedQueueFull,
		"pool_stopped": stats.DroppedPoolStopped, "archive_ready": raw.Ready(), "capturing": raw.Enabled(),
	})
}

func (s *rolloutStatus) start(server *http.Server) (func(), error) {
	dir := filepath.Join(os.TempDir(), "hahacode-rollout")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("rollout status requires a private runtime directory")
	}
	path := filepath.Join(dir, "status.sock")
	// One process per container. Never replace an active socket.
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("rollout status is already running")
		}
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	local := &http.Server{Handler: s, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 3 * time.Second}
	server.Handler = s.track(server.Handler)
	go func() {
		if err := local.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("local rollout status unavailable: %v", err)
		}
	}()
	return func() { _ = local.Close() }, nil
}
