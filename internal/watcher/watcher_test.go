package watcher

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/menta2k/docker-executor/internal/dockercli"
	"github.com/menta2k/docker-executor/internal/dockercli/dockerclitest"
	"github.com/menta2k/docker-executor/internal/registry"
)

const validYAML = `jobs:
  - name: job1
    command: ls
  - name: job2
    command: echo hi
    async: true`

func newWatcher(fake *dockerclitest.Fake) (*Watcher, *registry.Registry) {
	reg := registry.New()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := New(fake, reg, "com.docker.executor.enabled", "com.docker.executor.config-path", "/docker-executor.yaml", logger)
	return w, reg
}

func TestRegisterContainerSuccess(t *testing.T) {
	t.Parallel()

	var gotPath string
	fake := &dockerclitest.Fake{
		CopyFn: func(_ context.Context, _, path string) ([]byte, error) {
			gotPath = path
			return []byte(validYAML), nil
		},
	}
	w, reg := newWatcher(fake)

	w.registerContainer(context.Background(), dockercli.Container{ID: "id1", Name: "web", State: "running"})

	if gotPath != "/docker-executor.yaml" {
		t.Errorf("config path = %q, want default", gotPath)
	}
	entry, ok := reg.Resolve("web")
	if !ok {
		t.Fatal("container not registered")
	}
	if len(entry.Jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(entry.Jobs))
	}
}

func TestRegisterContainerHonorsLabelOverride(t *testing.T) {
	t.Parallel()

	var gotPath string
	fake := &dockerclitest.Fake{
		CopyFn: func(_ context.Context, _, path string) ([]byte, error) {
			gotPath = path
			return []byte(validYAML), nil
		},
	}
	w, _ := newWatcher(fake)

	w.registerContainer(context.Background(), dockercli.Container{
		ID:     "id1",
		Name:   "web",
		Labels: map[string]string{"com.docker.executor.config-path": "/etc/jobs.yaml"},
	})

	if gotPath != "/etc/jobs.yaml" {
		t.Errorf("config path = %q, want label override", gotPath)
	}
}

func TestRegisterContainerMissingFileSkips(t *testing.T) {
	t.Parallel()

	fake := &dockerclitest.Fake{
		CopyFn: func(_ context.Context, _, _ string) ([]byte, error) {
			return nil, errors.New("not found")
		},
	}
	w, reg := newWatcher(fake)

	w.registerContainer(context.Background(), dockercli.Container{ID: "id1", Name: "web"})

	if _, ok := reg.Resolve("web"); ok {
		t.Fatal("container with missing config should not be registered")
	}
}

func TestRegisterContainerInvalidYAMLSkips(t *testing.T) {
	t.Parallel()

	fake := &dockerclitest.Fake{
		CopyFn: func(_ context.Context, _, _ string) ([]byte, error) {
			return []byte("jobs: [broken"), nil
		},
	}
	w, reg := newWatcher(fake)

	w.registerContainer(context.Background(), dockercli.Container{ID: "id1", Name: "web"})

	if _, ok := reg.Resolve("web"); ok {
		t.Fatal("container with invalid config should not be registered")
	}
}

func TestHandleEventDeregisters(t *testing.T) {
	t.Parallel()

	w, reg := newWatcher(&dockerclitest.Fake{})
	reg.Register(registry.Entry{ContainerID: "id1", ContainerName: "web"})

	w.handleEvent(context.Background(), dockercli.Event{Action: "die", ContainerID: "id1"})

	if _, ok := reg.Resolve("id1"); ok {
		t.Fatal("container should be deregistered after die event")
	}
}

func TestHandleEventStartRegisters(t *testing.T) {
	t.Parallel()

	fake := &dockerclitest.Fake{
		InspectFn: func(_ context.Context, id string) (dockercli.Container, error) {
			return dockercli.Container{ID: id, Name: "web", State: "running"}, nil
		},
		CopyFn: func(_ context.Context, _, _ string) ([]byte, error) {
			return []byte(validYAML), nil
		},
	}
	w, reg := newWatcher(fake)

	w.handleEvent(context.Background(), dockercli.Event{Action: "start", ContainerID: "id1"})

	if _, ok := reg.Resolve("id1"); !ok {
		t.Fatal("container should be registered after start event")
	}
}

func TestRunProcessesEventsAndStops(t *testing.T) {
	t.Parallel()

	eventCh := make(chan dockercli.Event)
	errCh := make(chan error)
	fake := &dockerclitest.Fake{
		ListFn: func(_ context.Context, _ string) ([]dockercli.Container, error) {
			return nil, nil // empty initial scan
		},
		InspectFn: func(_ context.Context, id string) (dockercli.Container, error) {
			return dockercli.Container{ID: id, Name: "web", State: "running"}, nil
		},
		CopyFn: func(_ context.Context, _, _ string) ([]byte, error) {
			return []byte(validYAML), nil
		},
		EventsFn: func(_ context.Context, _ string) (<-chan dockercli.Event, <-chan error) {
			return eventCh, errCh
		},
	}
	w, reg := newWatcher(fake)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	eventCh <- dockercli.Event{Action: "start", ContainerID: "id1"}

	// Poll until the start event has been processed.
	deadline := time.After(2 * time.Second)
	for {
		if _, ok := reg.Resolve("id1"); ok {
			break
		}
		select {
		case <-deadline:
			t.Fatal("container not registered from start event in time")
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() returned %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after cancel")
	}
}

func TestScanExisting(t *testing.T) {
	t.Parallel()

	fake := &dockerclitest.Fake{
		ListFn: func(_ context.Context, _ string) ([]dockercli.Container, error) {
			return []dockercli.Container{
				{ID: "id1", Name: "web", State: "running"},
				{ID: "id2", Name: "db", State: "running"},
			}, nil
		},
		CopyFn: func(_ context.Context, _, _ string) ([]byte, error) {
			return []byte(validYAML), nil
		},
	}
	w, reg := newWatcher(fake)

	w.scanExisting(context.Background())

	if got := len(reg.List()); got != 2 {
		t.Fatalf("registered %d containers, want 2", got)
	}
}
