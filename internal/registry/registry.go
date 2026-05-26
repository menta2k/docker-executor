// Package registry maintains the live mapping of containers to their declared
// jobs. It is safe for concurrent use and updates its state copy-on-write so
// readers always observe a consistent, immutable snapshot.
package registry

import (
	"maps"
	"sort"
	"strings"
	"sync"

	"github.com/menta2k/docker-executor/internal/jobspec"
)

// Entry is the set of jobs registered for one container.
type Entry struct {
	ContainerID   string
	ContainerName string
	Jobs          []jobspec.Job
}

// Registry holds container entries keyed by full container ID.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]Entry
}

// New returns an empty Registry.
func New() *Registry {
	return &Registry{entries: map[string]Entry{}}
}

// Register stores (or replaces) the entry for a container. It rebuilds the
// internal map rather than mutating it, so snapshots handed to readers remain
// valid and unchanged.
func (r *Registry) Register(entry Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()

	next := make(map[string]Entry, len(r.entries)+1)
	maps.Copy(next, r.entries)
	next[entry.ContainerID] = entry
	r.entries = next
}

// Deregister removes a container's entry, if present.
func (r *Registry) Deregister(containerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.entries[containerID]; !ok {
		return
	}
	next := make(map[string]Entry, len(r.entries))
	for id, e := range r.entries {
		if id == containerID {
			continue
		}
		next[id] = e
	}
	r.entries = next
}

// List returns all entries sorted by container name for stable output.
func (r *Registry) List() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Entry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ContainerName != out[j].ContainerName {
			return out[i].ContainerName < out[j].ContainerName
		}
		return out[i].ContainerID < out[j].ContainerID
	})
	return out
}

// Resolve finds the entry for a container reference, which may be a full ID, an
// ID prefix (at least 12 chars recommended), or an exact container name.
func (r *Registry) Resolve(ref string) (Entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if e, ok := r.entries[ref]; ok {
		return e, true
	}
	for id, e := range r.entries {
		if e.ContainerName == ref {
			return e, true
		}
		if len(ref) >= 12 && strings.HasPrefix(id, ref) {
			return e, true
		}
	}
	return Entry{}, false
}

// FindJob resolves a container reference and then the named job within it.
func (r *Registry) FindJob(containerRef, jobName string) (Entry, jobspec.Job, bool) {
	entry, ok := r.Resolve(containerRef)
	if !ok {
		return Entry{}, jobspec.Job{}, false
	}
	job, ok := jobspec.Spec{Jobs: entry.Jobs}.Find(jobName)
	if !ok {
		return Entry{}, jobspec.Job{}, false
	}
	return entry, job, true
}
