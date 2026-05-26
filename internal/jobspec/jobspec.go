// Package jobspec defines the schema for the docker-executor.yaml file that
// lives inside target containers, plus parsing and validation.
package jobspec

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Job is a single executable command declared by a container.
type Job struct {
	// Name uniquely identifies the job within a container.
	Name string `yaml:"name"`
	// Command is the shell command executed inside the container.
	Command string `yaml:"command"`
	// Async, when true, runs the job in the background and delivers the
	// result to the configured notification channel instead of returning
	// it in the HTTP response.
	Async bool `yaml:"async"`
}

// Spec is the parsed content of a docker-executor.yaml file.
type Spec struct {
	Jobs []Job `yaml:"jobs"`
}

// MaxConfigSize caps the size of a docker-executor.yaml file we will parse,
// guarding against pathological or hostile container payloads.
const MaxConfigSize = 1 << 20 // 1 MiB

// Parse decodes and validates a docker-executor.yaml document.
//
// It fails fast on malformed YAML, oversized input, or any schema violation so
// that callers never register a partially-valid set of jobs.
func Parse(data []byte) (Spec, error) {
	if len(data) == 0 {
		return Spec{}, errors.New("jobspec: empty document")
	}
	if len(data) > MaxConfigSize {
		return Spec{}, fmt.Errorf("jobspec: document exceeds %d bytes", MaxConfigSize)
	}

	var spec Spec
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true) // reject unknown keys -> fail fast on typos
	if err := dec.Decode(&spec); err != nil {
		return Spec{}, fmt.Errorf("jobspec: invalid yaml: %w", err)
	}

	if err := spec.validate(); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

// validate enforces the schema invariants the rest of the system relies on:
// at least one job, non-empty names/commands, and unique names.
func (s Spec) validate() error {
	if len(s.Jobs) == 0 {
		return errors.New("jobspec: no jobs declared")
	}

	seen := make(map[string]struct{}, len(s.Jobs))
	for i, job := range s.Jobs {
		name := strings.TrimSpace(job.Name)
		if name == "" {
			return fmt.Errorf("jobspec: job[%d] has an empty name", i)
		}
		if strings.TrimSpace(job.Command) == "" {
			return fmt.Errorf("jobspec: job %q has an empty command", name)
		}
		if _, dup := seen[name]; dup {
			return fmt.Errorf("jobspec: duplicate job name %q", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

// Find returns the job with the given name, reporting whether it was found.
func (s Spec) Find(name string) (Job, bool) {
	for _, job := range s.Jobs {
		if job.Name == name {
			return job, true
		}
	}
	return Job{}, false
}
