// Package notify delivers async job results to a notification channel using
// shoutrrr, which supports Slack, Telegram, Discord, email, generic webhooks
// and more behind a single URL scheme.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/containrrr/shoutrrr"

	"github.com/menta2k/docker-executor/internal/executor"
)

// Notifier delivers a job result to the configured channel.
type Notifier interface {
	Notify(ctx context.Context, res executor.Result) error
}

// maxFieldLen bounds stdout/stderr length included in a notification so we stay
// within the message-size limits of services like Slack and Telegram.
const maxFieldLen = 1500

// New returns a Notifier for the given shoutrrr URL. When the URL is empty it
// returns a notifier that logs results instead of sending them, so async jobs
// still surface somewhere.
func New(url string, logger *slog.Logger) Notifier {
	if strings.TrimSpace(url) == "" {
		return &logNotifier{logger: logger}
	}
	return &shoutrrrNotifier{url: url, send: shoutrrr.Send}
}

// shoutrrrNotifier sends formatted results via shoutrrr.
type shoutrrrNotifier struct {
	url  string
	send func(rawURL, message string) error
}

func (n *shoutrrrNotifier) Notify(_ context.Context, res executor.Result) error {
	if err := n.send(n.url, FormatMessage(res)); err != nil {
		return fmt.Errorf("notify: send to channel: %w", err)
	}
	return nil
}

// logNotifier is the fallback used when no notification URL is configured.
type logNotifier struct {
	logger *slog.Logger
}

func (n *logNotifier) Notify(_ context.Context, res executor.Result) error {
	n.logger.Info("async job result (no notification channel configured)",
		"job", res.JobName,
		"container", res.ContainerName,
		"succeeded", res.Succeeded(),
		"exit_code", res.ExitCode,
		"error", res.Error,
	)
	return nil
}

// FormatMessage renders a human-readable summary of a job result.
func FormatMessage(res executor.Result) string {
	status := "✅ SUCCESS"
	if !res.Succeeded() {
		status = "❌ FAILURE"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s job %q on container %s\n", status, res.JobName, containerLabel(res))
	fmt.Fprintf(&b, "command: %s\n", res.Command)
	fmt.Fprintf(&b, "exit code: %d | duration: %s\n", res.ExitCode, res.Duration)
	if res.Error != "" {
		fmt.Fprintf(&b, "error: %s\n", res.Error)
	}
	if out := strings.TrimSpace(res.Stdout); out != "" {
		fmt.Fprintf(&b, "stdout:\n%s\n", truncate(out))
	}
	if errOut := strings.TrimSpace(res.Stderr); errOut != "" {
		fmt.Fprintf(&b, "stderr:\n%s\n", truncate(errOut))
	}
	return b.String()
}

func containerLabel(res executor.Result) string {
	if res.ContainerName != "" {
		return res.ContainerName
	}
	if len(res.ContainerID) > 12 {
		return res.ContainerID[:12]
	}
	return res.ContainerID
}

func truncate(s string) string {
	if len(s) <= maxFieldLen {
		return s
	}
	return s[:maxFieldLen] + "\n…(truncated)"
}
