// Package dockerclitest provides a configurable in-memory fake implementation
// of dockercli.Client for use in unit tests, so no Docker daemon is required.
package dockerclitest

import (
	"context"
	"errors"

	"github.com/menta2k/docker-executor/internal/dockercli"
)

// Fake is a programmable dockercli.Client. Set the function fields to control
// behavior; unset functions return zero values or a not-implemented error.
type Fake struct {
	ListFn    func(ctx context.Context, enableLabel string) ([]dockercli.Container, error)
	InspectFn func(ctx context.Context, id string) (dockercli.Container, error)
	CopyFn    func(ctx context.Context, containerID, path string) ([]byte, error)
	ExecFn    func(ctx context.Context, containerID string, argv []string) (dockercli.ExecResult, error)
	EventsFn  func(ctx context.Context, enableLabel string) (<-chan dockercli.Event, <-chan error)
	CloseFn   func() error
}

var _ dockercli.Client = (*Fake)(nil)

func (f *Fake) ListRunningContainers(ctx context.Context, enableLabel string) ([]dockercli.Container, error) {
	if f.ListFn == nil {
		return nil, nil
	}
	return f.ListFn(ctx, enableLabel)
}

func (f *Fake) InspectContainer(ctx context.Context, id string) (dockercli.Container, error) {
	if f.InspectFn == nil {
		return dockercli.Container{}, errors.New("dockerclitest: InspectFn not set")
	}
	return f.InspectFn(ctx, id)
}

func (f *Fake) CopyFile(ctx context.Context, containerID, path string) ([]byte, error) {
	if f.CopyFn == nil {
		return nil, errors.New("dockerclitest: CopyFn not set")
	}
	return f.CopyFn(ctx, containerID, path)
}

func (f *Fake) Exec(ctx context.Context, containerID string, argv []string) (dockercli.ExecResult, error) {
	if f.ExecFn == nil {
		return dockercli.ExecResult{}, errors.New("dockerclitest: ExecFn not set")
	}
	return f.ExecFn(ctx, containerID, argv)
}

func (f *Fake) Events(ctx context.Context, enableLabel string) (<-chan dockercli.Event, <-chan error) {
	if f.EventsFn == nil {
		out := make(chan dockercli.Event)
		errs := make(chan error)
		close(out)
		close(errs)
		return out, errs
	}
	return f.EventsFn(ctx, enableLabel)
}

func (f *Fake) Close() error {
	if f.CloseFn == nil {
		return nil
	}
	return f.CloseFn()
}
