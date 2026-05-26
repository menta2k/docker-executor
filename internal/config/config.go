// Package config holds the runtime configuration for the docker-executor
// daemon and validates it at startup.
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Default values used when a setting is not provided.
const (
	DefaultListenAddr         = ":8080"
	DefaultConfigPath         = "/docker-executor.yaml"
	DefaultEnableLabel        = "com.docker.executor.enabled"
	DefaultConfigPathLabel    = "com.docker.executor.config-path"
	DefaultExecTimeout        = 5 * time.Minute
	DefaultShell              = "/bin/sh"
	DefaultMaxConcurrentAsync = 16
	DefaultRateLimitPerSecond = 20
	DefaultRateLimitBurst     = 40
)

// Config is the validated daemon configuration.
//
// It is treated as immutable once constructed: callers receive a copy and never
// mutate it in place.
type Config struct {
	// APIKey protects every mutating API endpoint. Required.
	APIKey string
	// ListenAddr is the host:port the HTTP API binds to.
	ListenAddr string
	// NotificationURL is a shoutrrr URL (e.g. slack://, telegram://,
	// generic://). Optional; when empty async results are only logged.
	NotificationURL string
	// EnableLabel is the container label that opts a container in.
	EnableLabel string
	// ConfigPathLabel lets a container override the in-container config path.
	ConfigPathLabel string
	// DefaultConfigPath is where docker-executor.yaml is read from when a
	// container does not override it.
	DefaultConfigPath string
	// ExecTimeout bounds how long a single job command may run.
	ExecTimeout time.Duration
	// Shell is the in-container shell used to run commands (sh -c "...").
	Shell string
	// MaxConcurrentAsync caps the number of async jobs running at once.
	// Additional async triggers are rejected with 429 until a slot frees.
	MaxConcurrentAsync int
	// RateLimitPerSecond is the global token-bucket refill rate for the
	// protected API. Zero disables rate limiting.
	RateLimitPerSecond float64
	// RateLimitBurst is the global token-bucket capacity.
	RateLimitBurst int
}

// New builds a Config from the provided values, applying defaults for any
// empty optional fields and validating the result. It never mutates its input.
func New(in Config) (Config, error) {
	out := in // copy; we mutate only the local copy

	if out.ListenAddr == "" {
		out.ListenAddr = DefaultListenAddr
	}
	if out.EnableLabel == "" {
		out.EnableLabel = DefaultEnableLabel
	}
	if out.ConfigPathLabel == "" {
		out.ConfigPathLabel = DefaultConfigPathLabel
	}
	if out.DefaultConfigPath == "" {
		out.DefaultConfigPath = DefaultConfigPath
	}
	if out.ExecTimeout <= 0 {
		out.ExecTimeout = DefaultExecTimeout
	}
	if out.Shell == "" {
		out.Shell = DefaultShell
	}
	if out.MaxConcurrentAsync <= 0 {
		out.MaxConcurrentAsync = DefaultMaxConcurrentAsync
	}
	if out.RateLimitPerSecond < 0 {
		out.RateLimitPerSecond = 0 // negative is meaningless; treat as disabled
	}
	if out.RateLimitBurst <= 0 {
		out.RateLimitBurst = DefaultRateLimitBurst
	}

	if err := out.validate(); err != nil {
		return Config{}, err
	}
	return out, nil
}

// validate enforces required fields. We fail fast at startup so the daemon
// never runs with an unprotected API.
func (c Config) validate() error {
	if strings.TrimSpace(c.APIKey) == "" {
		return errors.New("config: API key is required (set --api-key or DOCKER_EXECUTOR_API_KEY)")
	}
	if len(c.APIKey) < 16 {
		return fmt.Errorf("config: API key must be at least 16 characters, got %d", len(c.APIKey))
	}
	if !strings.HasPrefix(c.DefaultConfigPath, "/") {
		return fmt.Errorf("config: default config path must be absolute, got %q", c.DefaultConfigPath)
	}
	return nil
}
