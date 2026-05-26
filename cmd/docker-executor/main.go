// Command docker-executor watches Docker containers labelled
// com.docker.executor.enabled=true, reads their docker-executor.yaml job
// definitions, and exposes those jobs over an API-key-protected HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/menta2k/docker-executor/internal/api"
	"github.com/menta2k/docker-executor/internal/config"
	"github.com/menta2k/docker-executor/internal/dockercli"
	"github.com/menta2k/docker-executor/internal/executor"
	"github.com/menta2k/docker-executor/internal/notify"
	"github.com/menta2k/docker-executor/internal/registry"
	"github.com/menta2k/docker-executor/internal/watcher"
)

const (
	envPrefix           = "DOCKER_EXECUTOR"
	shutdownGracePeriod = 15 * time.Second
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "docker-executor:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "docker-executor",
		Short:         "Trigger commands declared by Docker containers over an HTTP API",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, _ []string) error {
			return run(c.Context())
		},
	}

	flags := cmd.Flags()
	flags.String("api-key", "", "API key protecting the HTTP API (required)")
	flags.String("listen", config.DefaultListenAddr, "address the HTTP API binds to")
	flags.String("notification-url", "", "shoutrrr URL for async job results (e.g. slack://...)")
	flags.String("enable-label", config.DefaultEnableLabel, "container label that opts a container in")
	flags.String("config-path-label", config.DefaultConfigPathLabel, "label letting a container override its config path")
	flags.String("config-path", config.DefaultConfigPath, "in-container path to docker-executor.yaml")
	flags.Duration("exec-timeout", config.DefaultExecTimeout, "maximum duration for a single job")
	flags.String("shell", config.DefaultShell, "in-container shell used to run commands")
	flags.Int("max-async", config.DefaultMaxConcurrentAsync, "maximum concurrent async jobs")
	flags.Float64("rate-limit", config.DefaultRateLimitPerSecond, "global API requests/second (0 disables)")
	flags.Int("rate-limit-burst", config.DefaultRateLimitBurst, "global API rate-limit burst capacity")

	bindFlags(cmd)
	return cmd
}

// bindFlags wires every flag to viper and enables matching environment
// variables (DOCKER_EXECUTOR_API_KEY, DOCKER_EXECUTOR_LISTEN, ...).
func bindFlags(cmd *cobra.Command) {
	viper.SetEnvPrefix(envPrefix)
	viper.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	viper.AutomaticEnv()
	if err := viper.BindPFlags(cmd.Flags()); err != nil {
		panic(fmt.Sprintf("bind flags: %v", err))
	}
}

func run(ctx context.Context) error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.New(config.Config{
		APIKey:             viper.GetString("api-key"),
		ListenAddr:         viper.GetString("listen"),
		NotificationURL:    viper.GetString("notification-url"),
		EnableLabel:        viper.GetString("enable-label"),
		ConfigPathLabel:    viper.GetString("config-path-label"),
		DefaultConfigPath:  viper.GetString("config-path"),
		ExecTimeout:        viper.GetDuration("exec-timeout"),
		Shell:              viper.GetString("shell"),
		MaxConcurrentAsync: viper.GetInt("max-async"),
		RateLimitPerSecond: viper.GetFloat64("rate-limit"),
		RateLimitBurst:     viper.GetInt("rate-limit-burst"),
	})
	if err != nil {
		return err
	}

	// Nudge operators away from passing the key on the command line, where it
	// is visible in /proc/<pid>/cmdline and `docker inspect`.
	if os.Getenv(envPrefix+"_API_KEY") == "" {
		logger.Warn("API key was not sourced from DOCKER_EXECUTOR_API_KEY; " +
			"if passed via --api-key it is visible in the process list and `docker inspect` — prefer the environment variable")
	}

	dockerClient, err := dockercli.New()
	if err != nil {
		return err
	}
	defer dockerClient.Close()

	reg := registry.New()
	runner := executor.New(dockerClient, cfg.Shell, cfg.ExecTimeout)
	notifier := notify.New(cfg.NotificationURL, logger)
	apiServer := api.NewServer(api.Settings{
		APIKey:             cfg.APIKey,
		MaxConcurrentAsync: cfg.MaxConcurrentAsync,
		RateLimitPerSecond: cfg.RateLimitPerSecond,
		RateLimitBurst:     cfg.RateLimitBurst,
	}, reg, runner, notifier, logger)
	w := watcher.New(dockerClient, reg, cfg.EnableLabel, cfg.ConfigPathLabel, cfg.DefaultConfigPath, logger)

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		if err := w.Run(ctx); err != nil && ctx.Err() == nil {
			logger.Error("watcher stopped unexpectedly", "error", err)
		}
	}()

	return serveHTTP(ctx, cfg, apiServer, logger)
}

// serveHTTP starts the API server and shuts it down gracefully when ctx is
// cancelled, waiting for in-flight async jobs to finish.
func serveHTTP(ctx context.Context, cfg config.Config, apiServer *api.Server, logger *slog.Logger) error {
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		// A sync job may legitimately run for up to ExecTimeout, so the write
		// deadline must exceed it plus time to flush the response.
		WriteTimeout: cfg.ExecTimeout + 30*time.Second,
		IdleTimeout:  120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("docker-executor listening", "addr", cfg.ListenAddr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received; draining")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGracePeriod)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http shutdown", "error", err)
	}

	// Wait for in-flight async jobs, but never longer than the grace period —
	// a stuck job or unreachable notification target must not block exit.
	asyncCtx, asyncCancel := context.WithTimeout(context.Background(), shutdownGracePeriod)
	defer asyncCancel()
	apiServer.WaitForAsync(asyncCtx)

	logger.Info("shutdown complete")
	return nil
}
