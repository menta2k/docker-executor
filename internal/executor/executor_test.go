package executor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/menta2k/docker-executor/internal/dockercli"
	"github.com/menta2k/docker-executor/internal/dockercli/dockerclitest"
	"github.com/menta2k/docker-executor/internal/jobspec"
)

func TestRunSuccess(t *testing.T) {
	t.Parallel()

	var gotArgv []string
	fake := &dockerclitest.Fake{
		ExecFn: func(_ context.Context, _ string, argv []string) (dockercli.ExecResult, error) {
			gotArgv = argv
			return dockercli.ExecResult{ExitCode: 0, Stdout: "hello\n"}, nil
		},
	}
	e := New(fake, "/bin/sh", time.Minute)

	res := e.Run(context.Background(),
		Target{ContainerID: "id1", ContainerName: "web"},
		jobspec.Job{Name: "greet", Command: "echo hello"},
	)

	if !res.Succeeded() {
		t.Fatalf("expected success, got %+v", res)
	}
	if res.Stdout != "hello\n" {
		t.Errorf("Stdout = %q", res.Stdout)
	}
	wantArgv := []string{"/bin/sh", "-c", "echo hello"}
	if len(gotArgv) != 3 || gotArgv[0] != wantArgv[0] || gotArgv[2] != wantArgv[2] {
		t.Errorf("argv = %v, want %v", gotArgv, wantArgv)
	}
	if res.Duration <= 0 {
		t.Error("expected positive Duration")
	}
}

func TestRunNonZeroExit(t *testing.T) {
	t.Parallel()

	fake := &dockerclitest.Fake{
		ExecFn: func(_ context.Context, _ string, _ []string) (dockercli.ExecResult, error) {
			return dockercli.ExecResult{ExitCode: 2, Stderr: "boom"}, nil
		},
	}
	e := New(fake, "/bin/sh", time.Minute)

	res := e.Run(context.Background(), Target{ContainerID: "id1"}, jobspec.Job{Name: "fail", Command: "exit 2"})

	if res.Succeeded() {
		t.Fatal("expected failure for non-zero exit")
	}
	if res.Error != "" {
		t.Errorf("Error should be empty for a command-level failure, got %q", res.Error)
	}
	if res.ExitCode != 2 {
		t.Errorf("ExitCode = %d, want 2", res.ExitCode)
	}
}

func TestRunExecError(t *testing.T) {
	t.Parallel()

	fake := &dockerclitest.Fake{
		ExecFn: func(_ context.Context, _ string, _ []string) (dockercli.ExecResult, error) {
			return dockercli.ExecResult{}, errors.New("container gone")
		},
	}
	e := New(fake, "/bin/sh", time.Minute)

	res := e.Run(context.Background(), Target{ContainerID: "id1"}, jobspec.Job{Name: "x", Command: "ls"})

	if res.Succeeded() {
		t.Fatal("expected failure when exec errors")
	}
	if res.Error == "" {
		t.Error("expected Error to be populated on exec failure")
	}
}
