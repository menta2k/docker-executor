package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/menta2k/docker-executor/internal/executor"
)

func sampleResult() executor.Result {
	return executor.Result{
		JobName:       "deploy",
		ContainerID:   "abcdef1234567890",
		ContainerName: "web",
		Command:       "echo hi",
		Async:         true,
		ExitCode:      0,
		Stdout:        "hi\n",
		Duration:      250 * time.Millisecond,
	}
}

func TestShoutrrrNotifierSends(t *testing.T) {
	t.Parallel()

	var gotURL, gotMsg string
	n := &shoutrrrNotifier{
		url: "slack://token@channel",
		send: func(rawURL, message string) error {
			gotURL, gotMsg = rawURL, message
			return nil
		},
	}

	if err := n.Notify(context.Background(), sampleResult()); err != nil {
		t.Fatalf("Notify() error: %v", err)
	}
	if gotURL != "slack://token@channel" {
		t.Errorf("url = %q", gotURL)
	}
	if !strings.Contains(gotMsg, "SUCCESS") || !strings.Contains(gotMsg, "deploy") {
		t.Errorf("message missing expected content: %q", gotMsg)
	}
}

func TestShoutrrrNotifierError(t *testing.T) {
	t.Parallel()

	n := &shoutrrrNotifier{
		url:  "slack://x",
		send: func(_, _ string) error { return errors.New("network down") },
	}
	if err := n.Notify(context.Background(), sampleResult()); err == nil {
		t.Fatal("expected error to propagate")
	}
}

func TestNewFallsBackToLogger(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	n := New("", logger)

	if _, ok := n.(*logNotifier); !ok {
		t.Fatalf("expected logNotifier for empty url, got %T", n)
	}
	if err := n.Notify(context.Background(), sampleResult()); err != nil {
		t.Fatalf("log notifier Notify() error: %v", err)
	}
	if !strings.Contains(buf.String(), "deploy") {
		t.Errorf("log output missing job name: %q", buf.String())
	}
}

func TestFormatMessageFailure(t *testing.T) {
	t.Parallel()

	res := sampleResult()
	res.ExitCode = 1
	res.Stderr = "boom"
	msg := FormatMessage(res)

	if !strings.Contains(msg, "FAILURE") {
		t.Errorf("expected FAILURE marker: %q", msg)
	}
	if !strings.Contains(msg, "boom") {
		t.Errorf("expected stderr in message: %q", msg)
	}
}

func TestTruncate(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", maxFieldLen+100)
	got := truncate(long)
	if !strings.Contains(got, "truncated") {
		t.Error("expected truncation marker")
	}
	if len(got) > maxFieldLen+50 {
		t.Errorf("truncated output too long: %d", len(got))
	}
}
