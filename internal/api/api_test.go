package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/menta2k/docker-executor/internal/dockercli"
	"github.com/menta2k/docker-executor/internal/dockercli/dockerclitest"
	"github.com/menta2k/docker-executor/internal/executor"
	"github.com/menta2k/docker-executor/internal/jobspec"
	"github.com/menta2k/docker-executor/internal/registry"
)

const testKey = "test-api-key-1234567890"

// captureNotifier records the results it is asked to deliver.
type captureNotifier struct {
	ch chan executor.Result
}

func (n *captureNotifier) Notify(_ context.Context, res executor.Result) error {
	n.ch <- res
	return nil
}

// execFunc matches the Docker exec signature so tests can observe the context
// (needed for cancellation/timeout tests).
type execFunc func(ctx context.Context, id string, argv []string) (dockercli.ExecResult, error)

func newTestServer(t *testing.T, exec execFunc) (*Server, *captureNotifier) {
	return newTestServerWith(t, Settings{APIKey: testKey, MaxConcurrentAsync: 16}, exec)
}

func newTestServerWith(t *testing.T, settings Settings, exec execFunc) (*Server, *captureNotifier) {
	t.Helper()

	reg := registry.New()
	reg.Register(registry.Entry{
		ContainerID:   "abcdef1234567890",
		ContainerName: "web",
		Jobs: []jobspec.Job{
			{Name: "sync_job", Command: "echo sync"},
			{Name: "async_job", Command: "echo async", Async: true},
		},
	})

	fake := &dockerclitest.Fake{ExecFn: exec}
	runner := executor.New(fake, "/bin/sh", time.Minute)
	notifier := &captureNotifier{ch: make(chan executor.Result, 8)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewServer(settings, reg, runner, notifier, logger), notifier
}

func okExec(_ context.Context, _ string, _ []string) (dockercli.ExecResult, error) {
	return dockercli.ExecResult{ExitCode: 0, Stdout: "done\n"}, nil
}

func do(t *testing.T, h http.Handler, method, path, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthNoAuth(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, okExec)
	rec := do(t, s.Handler(), http.MethodGet, "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
}

func TestAuthRequired(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, okExec)
	h := s.Handler()

	if rec := do(t, h, http.MethodGet, "/v1/jobs", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no key: status = %d, want 401", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/v1/jobs", "wrong-key-000000000000"); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong key: status = %d, want 401", rec.Code)
	}
}

func TestListJobs(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, okExec)
	rec := do(t, s.Handler(), http.MethodGet, "/v1/jobs", testKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var env struct {
		Success bool                `json:"success"`
		Data    []containerJobsView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env.Success || len(env.Data) != 1 || len(env.Data[0].Jobs) != 2 {
		t.Fatalf("unexpected list payload: %+v", env)
	}
}

func TestRunSyncJob(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, okExec)
	rec := do(t, s.Handler(), http.MethodPost, "/v1/containers/web/jobs/sync_job/run", testKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var env struct {
		Success bool            `json:"success"`
		Data    executor.Result `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Data.Stdout != "done\n" {
		t.Errorf("stdout = %q, want done", env.Data.Stdout)
	}
}

func TestRunAsyncJobNotifies(t *testing.T) {
	t.Parallel()
	s, notifier := newTestServer(t, okExec)
	rec := do(t, s.Handler(), http.MethodPost, "/v1/containers/web/jobs/async_job/run", testKey)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}

	select {
	case res := <-notifier.ch:
		if res.JobName != "async_job" {
			t.Errorf("notified job = %q, want async_job", res.JobName)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async notification")
	}
	s.WaitForAsync(context.Background())
}

func TestRunUnknownJob(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, okExec)
	rec := do(t, s.Handler(), http.MethodPost, "/v1/containers/web/jobs/nope/run", testKey)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestAsyncConcurrencyLimit verifies that when the async slot is saturated, a
// further async trigger is rejected with 429 rather than spawning unbounded
// goroutines.
func TestAsyncConcurrencyLimit(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	blockingExec := func(ctx context.Context, _ string, _ []string) (dockercli.ExecResult, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return dockercli.ExecResult{ExitCode: 0}, nil
	}
	s, _ := newTestServerWith(t, Settings{APIKey: testKey, MaxConcurrentAsync: 1}, blockingExec)
	h := s.Handler()

	// First async job takes the only slot and blocks inside exec.
	if rec := do(t, h, http.MethodPost, "/v1/containers/web/jobs/async_job/run", testKey); rec.Code != http.StatusAccepted {
		t.Fatalf("first async: status = %d, want 202", rec.Code)
	}
	// Second async job finds the slot saturated -> 429.
	if rec := do(t, h, http.MethodPost, "/v1/containers/web/jobs/async_job/run", testKey); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second async: status = %d, want 429", rec.Code)
	}

	close(release)
	s.WaitForAsync(context.Background())
}

// TestRateLimit verifies the global token bucket returns 429 once exhausted.
func TestRateLimit(t *testing.T) {
	t.Parallel()

	s, _ := newTestServerWith(t,
		Settings{APIKey: testKey, MaxConcurrentAsync: 8, RateLimitPerSecond: 1, RateLimitBurst: 1},
		okExec)
	h := s.Handler()

	if rec := do(t, h, http.MethodGet, "/v1/jobs", testKey); rec.Code != http.StatusOK {
		t.Fatalf("first request: status = %d, want 200", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/v1/jobs", testKey); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request: status = %d, want 429 (rate limited)", rec.Code)
	}
}

// TestWaitForAsyncTimesOut verifies shutdown does not hang on a stuck async job:
// WaitForAsync returns when its context deadline passes and cancels in-flight
// work.
func TestWaitForAsyncTimesOut(t *testing.T) {
	t.Parallel()

	stuckExec := func(ctx context.Context, _ string, _ []string) (dockercli.ExecResult, error) {
		<-ctx.Done() // block until the async context is cancelled
		return dockercli.ExecResult{}, ctx.Err()
	}
	s, _ := newTestServerWith(t, Settings{APIKey: testKey, MaxConcurrentAsync: 1}, stuckExec)

	if rec := do(t, s.Handler(), http.MethodPost, "/v1/containers/web/jobs/async_job/run", testKey); rec.Code != http.StatusAccepted {
		t.Fatalf("async: status = %d, want 202", rec.Code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	returned := make(chan struct{})
	go func() {
		s.WaitForAsync(ctx)
		close(returned)
	}()

	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("WaitForAsync did not return after its context deadline")
	}
}
