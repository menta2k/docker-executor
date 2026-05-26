package dockercli

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
)

// maxExecOutputBytes caps captured stdout/stderr per stream so a runaway
// command cannot exhaust daemon memory.
const maxExecOutputBytes = 1 << 20 // 1 MiB

// Exec runs argv inside a running container, capturing stdout and stderr
// separately and returning the command's exit code.
func (c *realClient) Exec(ctx context.Context, containerID string, argv []string) (ExecResult, error) {
	created, err := c.api.ContainerExecCreate(ctx, containerID, container.ExecOptions{
		Cmd:          argv,
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return ExecResult{}, fmt.Errorf("dockercli: exec create on %s: %w", short(containerID), err)
	}

	attach, err := c.api.ContainerExecAttach(ctx, created.ID, container.ExecAttachOptions{})
	if err != nil {
		return ExecResult{}, fmt.Errorf("dockercli: exec attach on %s: %w", short(containerID), err)
	}
	defer attach.Close()

	var outBuf, errBuf bytes.Buffer
	// stdcopy demultiplexes the single attached stream into stdout/stderr.
	if _, err := stdcopy.StdCopy(
		limitWriter(&outBuf, maxExecOutputBytes),
		limitWriter(&errBuf, maxExecOutputBytes),
		attach.Reader,
	); err != nil {
		return ExecResult{}, fmt.Errorf("dockercli: read exec output from %s: %w", short(containerID), err)
	}

	inspect, err := c.api.ContainerExecInspect(ctx, created.ID)
	if err != nil {
		return ExecResult{}, fmt.Errorf("dockercli: exec inspect on %s: %w", short(containerID), err)
	}

	return ExecResult{
		ExitCode: inspect.ExitCode,
		Stdout:   outBuf.String(),
		Stderr:   errBuf.String(),
	}, nil
}

// limitWriter returns a writer that silently discards bytes beyond limit,
// bounding captured output without failing the exec.
func limitWriter(buf *bytes.Buffer, limit int) io.Writer {
	return &cappedWriter{buf: buf, remaining: limit}
}

type cappedWriter struct {
	buf       *bytes.Buffer
	remaining int
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	if w.remaining <= 0 {
		return len(p), nil // pretend success; drop overflow
	}
	if len(p) > w.remaining {
		w.buf.Write(p[:w.remaining])
		w.remaining = 0
		return len(p), nil
	}
	w.remaining -= len(p)
	return w.buf.Write(p)
}
