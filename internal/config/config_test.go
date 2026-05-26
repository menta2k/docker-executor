package config

import (
	"testing"
	"time"
)

func TestNewAppliesDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := New(Config{APIKey: "0123456789abcdef"})
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}

	if cfg.ListenAddr != DefaultListenAddr {
		t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, DefaultListenAddr)
	}
	if cfg.EnableLabel != DefaultEnableLabel {
		t.Errorf("EnableLabel = %q, want %q", cfg.EnableLabel, DefaultEnableLabel)
	}
	if cfg.DefaultConfigPath != DefaultConfigPath {
		t.Errorf("DefaultConfigPath = %q, want %q", cfg.DefaultConfigPath, DefaultConfigPath)
	}
	if cfg.ExecTimeout != DefaultExecTimeout {
		t.Errorf("ExecTimeout = %v, want %v", cfg.ExecTimeout, DefaultExecTimeout)
	}
	if cfg.Shell != DefaultShell {
		t.Errorf("Shell = %q, want %q", cfg.Shell, DefaultShell)
	}
	if cfg.MaxConcurrentAsync != DefaultMaxConcurrentAsync {
		t.Errorf("MaxConcurrentAsync = %d, want %d", cfg.MaxConcurrentAsync, DefaultMaxConcurrentAsync)
	}
	if cfg.RateLimitBurst != DefaultRateLimitBurst {
		t.Errorf("RateLimitBurst = %d, want %d", cfg.RateLimitBurst, DefaultRateLimitBurst)
	}
}

func TestNewClampsNegativeRateLimit(t *testing.T) {
	t.Parallel()

	cfg, err := New(Config{APIKey: "0123456789abcdef", RateLimitPerSecond: -5})
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}
	if cfg.RateLimitPerSecond != 0 {
		t.Errorf("RateLimitPerSecond = %v, want 0 (disabled)", cfg.RateLimitPerSecond)
	}
}

func TestNewDoesNotMutateInput(t *testing.T) {
	t.Parallel()

	in := Config{APIKey: "0123456789abcdef"}
	_, err := New(in)
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}
	if in.ListenAddr != "" {
		t.Errorf("New() mutated input ListenAddr to %q", in.ListenAddr)
	}
}

func TestNewValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      Config
		wantErr bool
	}{
		{
			name:    "missing api key",
			in:      Config{},
			wantErr: true,
		},
		{
			name:    "short api key",
			in:      Config{APIKey: "tooshort"},
			wantErr: true,
		},
		{
			name:    "relative config path",
			in:      Config{APIKey: "0123456789abcdef", DefaultConfigPath: "relative.yaml"},
			wantErr: true,
		},
		{
			name: "valid with overrides",
			in: Config{
				APIKey:            "0123456789abcdef",
				ListenAddr:        ":9090",
				NotificationURL:   "slack://token@channel",
				DefaultConfigPath: "/etc/docker-executor.yaml",
				ExecTimeout:       30 * time.Second,
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("New() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}
