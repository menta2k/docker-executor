// Package watcher connects Docker container lifecycle events to the job
// registry: it reads docker-executor.yaml from opted-in containers and keeps
// the registry in sync as containers come and go.
package watcher

import (
	"context"
	"log/slog"
	"time"

	"github.com/menta2k/docker-executor/internal/dockercli"
	"github.com/menta2k/docker-executor/internal/jobspec"
	"github.com/menta2k/docker-executor/internal/registry"
)

// reconnectDelay is how long to wait before re-subscribing after the event
// stream fails.
const reconnectDelay = 3 * time.Second

// Watcher syncs the registry with Docker container state.
type Watcher struct {
	docker            dockercli.Client
	reg               *registry.Registry
	enableLabel       string
	configPathLabel   string
	defaultConfigPath string
	logger            *slog.Logger
}

// New builds a Watcher.
func New(client dockercli.Client, reg *registry.Registry, enableLabel, configPathLabel, defaultConfigPath string, logger *slog.Logger) *Watcher {
	return &Watcher{
		docker:            client,
		reg:               reg,
		enableLabel:       enableLabel,
		configPathLabel:   configPathLabel,
		defaultConfigPath: defaultConfigPath,
		logger:            logger,
	}
}

// Run performs an initial scan of running containers, then streams events until
// ctx is cancelled, reconnecting if the stream fails.
func (w *Watcher) Run(ctx context.Context) error {
	w.scanExisting(ctx)

	for ctx.Err() == nil {
		if err := w.watch(ctx); err != nil && ctx.Err() == nil {
			w.logger.Error("watcher: event stream failed; reconnecting", "error", err, "delay", reconnectDelay)
			select {
			case <-ctx.Done():
			case <-time.After(reconnectDelay):
			}
		}
	}
	return ctx.Err()
}

// scanExisting registers every already-running opted-in container at startup.
func (w *Watcher) scanExisting(ctx context.Context) {
	containers, err := w.docker.ListRunningContainers(ctx, w.enableLabel)
	if err != nil {
		w.logger.Error("watcher: list running containers", "error", err)
		return
	}
	for _, c := range containers {
		w.registerContainer(ctx, c)
	}
	w.logger.Info("watcher: initial scan complete", "containers", len(containers))
}

// watch consumes a single event subscription, returning an error if the stream
// fails so the caller can reconnect.
func (w *Watcher) watch(ctx context.Context) error {
	events, errs := w.docker.Events(ctx, w.enableLabel)
	for {
		select {
		case <-ctx.Done():
			return nil
		case err, ok := <-errs:
			if !ok {
				return nil
			}
			if err != nil {
				return err
			}
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			w.handleEvent(ctx, ev)
		}
	}
}

// handleEvent registers a container when it starts and deregisters it when it
// stops or is removed.
func (w *Watcher) handleEvent(ctx context.Context, ev dockercli.Event) {
	switch ev.Action {
	case "start":
		container, err := w.docker.InspectContainer(ctx, ev.ContainerID)
		if err != nil {
			w.logger.Error("watcher: inspect on start", "container", short(ev.ContainerID), "error", err)
			return
		}
		w.registerContainer(ctx, container)
	case "die", "stop", "kill", "destroy":
		if _, ok := w.reg.Resolve(ev.ContainerID); ok {
			w.reg.Deregister(ev.ContainerID)
			w.logger.Info("watcher: deregistered container", "container", short(ev.ContainerID), "action", ev.Action)
		}
	}
}

// registerContainer reads and parses the container's docker-executor.yaml and
// registers its jobs. Containers without the file, or with an invalid file, are
// skipped with a log line rather than failing the watcher.
func (w *Watcher) registerContainer(ctx context.Context, c dockercli.Container) {
	path := w.configPathFor(c)

	data, err := w.docker.CopyFile(ctx, c.ID, path)
	if err != nil {
		w.logger.Warn("watcher: no executor config; skipping",
			"container", containerLabel(c), "path", path, "error", err)
		return
	}

	spec, err := jobspec.Parse(data)
	if err != nil {
		w.logger.Error("watcher: invalid executor config; skipping",
			"container", containerLabel(c), "path", path, "error", err)
		return
	}

	w.reg.Register(registry.Entry{
		ContainerID:   c.ID,
		ContainerName: c.Name,
		Jobs:          spec.Jobs,
	})
	w.logger.Info("watcher: registered container jobs",
		"container", containerLabel(c), "jobs", len(spec.Jobs))
}

// configPathFor returns the in-container config path, honoring a per-container
// label override.
func (w *Watcher) configPathFor(c dockercli.Container) string {
	if override, ok := c.Labels[w.configPathLabel]; ok && override != "" {
		return override
	}
	return w.defaultConfigPath
}

func containerLabel(c dockercli.Container) string {
	if c.Name != "" {
		return c.Name
	}
	return short(c.ID)
}

func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
