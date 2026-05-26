// Package executor runs a single declared job inside its container and captures
// the outcome as an immutable Result.
package executor

import (
	"context"
	"time"

	"github.com/menta2k/docker-executor/internal/dockercli"
	"github.com/menta2k/docker-executor/internal/jobspec"
)

// Result is the immutable outcome of running one job.
type Result struct {
	JobName       string    `json:"job"`
	ContainerID   string    `json:"container_id"`
	ContainerName string    `json:"container_name"`
	Command       string    `json:"command"`
	Async         bool      `json:"async"`
	ExitCode      int       `json:"exit_code"`
	Stdout        string    `json:"stdout"`
	Stderr        string    `json:"stderr"`
	StartedAt     time.Time `json:"started_at"`
	// Duration marshals as an integer count of nanoseconds (the encoding of
	// time.Duration), hence the _ns suffix — it is NOT milliseconds.
	Duration time.Duration `json:"duration_ns"`
	// Error describes an execution failure (e.g. container gone, attach
	// failed). It is empty when the command itself ran, even if it exited
	// non-zero. Inspect ExitCode for command-level success.
	Error string `json:"error,omitempty"`
}

// Succeeded reports whether the command ran to completion with exit code 0.
func (r Result) Succeeded() bool { return r.Error == "" && r.ExitCode == 0 }

// Target identifies the container a job runs in, decoupling the executor from
// the registry.
type Target struct {
	ContainerID   string
	ContainerName string
}

// Executor runs jobs via a Docker client using a fixed shell and timeout.
type Executor struct {
	docker  dockercli.Client
	shell   string
	timeout time.Duration
}

// New builds an Executor.
func New(client dockercli.Client, shell string, timeout time.Duration) *Executor {
	return &Executor{docker: client, shell: shell, timeout: timeout}
}

// Run executes job inside target and returns its Result. It never returns an
// error: execution failures are recorded in Result.Error so both sync and async
// callers handle a single, uniform value.
func (e *Executor) Run(ctx context.Context, target Target, job jobspec.Job) Result {
	started := time.Now()
	result := Result{
		JobName:       job.Name,
		ContainerID:   target.ContainerID,
		ContainerName: target.ContainerName,
		Command:       job.Command,
		Async:         job.Async,
		StartedAt:     started,
	}

	runCtx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()

	argv := []string{e.shell, "-c", job.Command}
	execResult, err := e.docker.Exec(runCtx, target.ContainerID, argv)
	result.Duration = time.Since(started)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	result.ExitCode = execResult.ExitCode
	result.Stdout = execResult.Stdout
	result.Stderr = execResult.Stderr
	return result
}
