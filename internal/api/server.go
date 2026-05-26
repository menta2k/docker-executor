// Package api exposes the HTTP interface for listing and triggering jobs. Every
// mutating endpoint is protected by an API key and a global rate limit.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"golang.org/x/time/rate"

	"github.com/menta2k/docker-executor/internal/executor"
	"github.com/menta2k/docker-executor/internal/notify"
	"github.com/menta2k/docker-executor/internal/registry"
)

// Settings holds the API server tunables, grouped so the constructor stays
// readable as options grow.
type Settings struct {
	// APIKey protects every /v1 endpoint. Required.
	APIKey string
	// MaxConcurrentAsync caps simultaneously-running async jobs (>=1).
	MaxConcurrentAsync int
	// RateLimitPerSecond is the global token-bucket rate; <=0 disables it.
	RateLimitPerSecond float64
	// RateLimitBurst is the global token-bucket capacity.
	RateLimitBurst int
}

// Server wires the registry, executor and notifier into HTTP handlers.
type Server struct {
	apiKey   string
	reg      *registry.Registry
	runner   *executor.Executor
	notifier notify.Notifier
	logger   *slog.Logger

	// limiter throttles the protected API; nil means rate limiting is off.
	limiter *rate.Limiter
	// asyncSem bounds concurrent async jobs; a free slot is a buffered send.
	asyncSem chan struct{}
	// asyncWG tracks in-flight async jobs so shutdown can wait for them.
	asyncWG sync.WaitGroup
	// asyncCtx is the parent context for async jobs; cancelled on shutdown so
	// in-flight executions abort instead of outliving the process.
	asyncCtx    context.Context
	cancelAsync context.CancelFunc
}

// NewServer constructs a Server. APIKey must be non-empty; callers validate it
// via config before reaching here.
func NewServer(s Settings, reg *registry.Registry, runner *executor.Executor, notifier notify.Notifier, logger *slog.Logger) *Server {
	maxAsync := s.MaxConcurrentAsync
	if maxAsync <= 0 {
		maxAsync = 1
	}
	var limiter *rate.Limiter
	if s.RateLimitPerSecond > 0 {
		limiter = rate.NewLimiter(rate.Limit(s.RateLimitPerSecond), s.RateLimitBurst)
	}
	ctx, cancel := context.WithCancel(context.Background())

	return &Server{
		apiKey:      s.APIKey,
		reg:         reg,
		runner:      runner,
		notifier:    notifier,
		logger:      logger,
		limiter:     limiter,
		asyncSem:    make(chan struct{}, maxAsync),
		asyncCtx:    ctx,
		cancelAsync: cancel,
	}
}

// Handler builds the routed http.Handler. Health is unauthenticated; the v1 API
// is gated behind the rate limiter and then the API key. Rate limiting wraps
// auth so unauthenticated key-guessing is throttled too.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)

	authed := http.NewServeMux()
	authed.HandleFunc("GET /v1/jobs", s.handleListJobs)
	authed.HandleFunc("POST /v1/containers/{container}/jobs/{job}/run", s.handleRunJob)

	mux.Handle("/v1/", rateLimit(s.limiter, apiKeyAuth(s.apiKey, authed)))
	return mux
}

// WaitForAsync blocks until all in-flight async jobs finish or ctx is done.
// On timeout it cancels the async context to abort in-flight executions and
// returns so a bounded graceful shutdown can complete. Call after the HTTP
// server has stopped accepting requests.
func (s *Server) WaitForAsync(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		s.asyncWG.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		s.logger.Warn("api: async jobs did not finish within grace period; abandoning")
	}
	s.cancelAsync()
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
