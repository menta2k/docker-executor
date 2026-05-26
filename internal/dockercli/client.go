// Package dockercli wraps the Docker Engine API behind a small interface so the
// rest of the daemon depends on domain types rather than the Docker SDK, which
// also keeps unit tests free of a live Docker daemon.
package dockercli

import "context"

// Container is the subset of container metadata the daemon cares about.
type Container struct {
	ID     string
	Name   string
	Labels map[string]string
	// State is the Docker container state, e.g. "running", "created", "exited".
	State string
}

// Running reports whether the container is currently running and therefore
// able to accept exec commands.
func (c Container) Running() bool { return c.State == "running" }

// ExecResult is the outcome of running a command inside a container.
type ExecResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// Event is a normalized Docker container lifecycle event.
type Event struct {
	// Action is the lifecycle action, e.g. "start", "die", "destroy".
	Action      string
	ContainerID string
}

// Client is the abstraction over the Docker Engine API used by the daemon.
type Client interface {
	// ListRunningContainers returns running containers carrying the given
	// label key set to "true".
	ListRunningContainers(ctx context.Context, enableLabel string) ([]Container, error)

	// InspectContainer returns metadata for a single container.
	InspectContainer(ctx context.Context, id string) (Container, error)

	// CopyFile extracts the file at path from the container's filesystem.
	// It works on created and stopped containers and never executes anything.
	CopyFile(ctx context.Context, containerID, path string) ([]byte, error)

	// Exec runs argv inside a running container and returns its output and
	// exit code.
	Exec(ctx context.Context, containerID string, argv []string) (ExecResult, error)

	// Events streams container lifecycle events until ctx is cancelled. The
	// error channel reports stream failures.
	Events(ctx context.Context, enableLabel string) (<-chan Event, <-chan error)

	// Close releases the underlying Docker connection.
	Close() error
}
