package jobspec

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		input     string
		wantJobs  int
		wantErr   bool
		errSubstr string
	}{
		{
			name: "valid spec from the project example",
			input: `jobs:
  - name: test_command_1
    command: ls -al
    async: false
  - name: test_command_2
    command: echo "test command 2"
    async: true`,
			wantJobs: 2,
		},
		{
			name:      "empty document",
			input:     "",
			wantErr:   true,
			errSubstr: "empty document",
		},
		{
			name:      "no jobs",
			input:     "jobs: []",
			wantErr:   true,
			errSubstr: "no jobs declared",
		},
		{
			name: "empty name",
			input: `jobs:
  - name: ""
    command: ls`,
			wantErr:   true,
			errSubstr: "empty name",
		},
		{
			name: "empty command",
			input: `jobs:
  - name: job1
    command: "  "`,
			wantErr:   true,
			errSubstr: "empty command",
		},
		{
			name: "duplicate names",
			input: `jobs:
  - name: dup
    command: ls
  - name: dup
    command: pwd`,
			wantErr:   true,
			errSubstr: "duplicate job name",
		},
		{
			name: "unknown field rejected",
			input: `jobs:
  - name: job1
    command: ls
    schedule: "* * * * *"`,
			wantErr:   true,
			errSubstr: "invalid yaml",
		},
		{
			name:      "malformed yaml",
			input:     "jobs: [unterminated",
			wantErr:   true,
			errSubstr: "invalid yaml",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec, err := Parse([]byte(tt.input))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Parse() expected error containing %q, got nil", tt.errSubstr)
				}
				if !strings.Contains(err.Error(), tt.errSubstr) {
					t.Fatalf("Parse() error = %q, want substring %q", err, tt.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}
			if len(spec.Jobs) != tt.wantJobs {
				t.Fatalf("Parse() jobs = %d, want %d", len(spec.Jobs), tt.wantJobs)
			}
		})
	}
}

func TestParseTooLarge(t *testing.T) {
	t.Parallel()

	big := make([]byte, MaxConfigSize+1)
	for i := range big {
		big[i] = 'a'
	}
	if _, err := Parse(big); err == nil {
		t.Fatal("Parse() expected error for oversized input, got nil")
	}
}

func TestFind(t *testing.T) {
	t.Parallel()

	spec := Spec{Jobs: []Job{
		{Name: "a", Command: "ls"},
		{Name: "b", Command: "pwd", Async: true},
	}}

	got, ok := spec.Find("b")
	if !ok {
		t.Fatal("Find(b) ok = false, want true")
	}
	if !got.Async || got.Command != "pwd" {
		t.Fatalf("Find(b) = %+v, want async pwd", got)
	}

	if _, ok := spec.Find("missing"); ok {
		t.Fatal("Find(missing) ok = true, want false")
	}
}
