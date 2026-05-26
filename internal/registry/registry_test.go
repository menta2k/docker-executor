package registry

import (
	"sync"
	"testing"

	"github.com/menta2k/docker-executor/internal/jobspec"
)

func sampleEntry(id, name string) Entry {
	return Entry{
		ContainerID:   id,
		ContainerName: name,
		Jobs: []jobspec.Job{
			{Name: "deploy", Command: "ls -al"},
			{Name: "notify", Command: "echo hi", Async: true},
		},
	}
}

func TestRegisterAndResolve(t *testing.T) {
	t.Parallel()

	r := New()
	r.Register(sampleEntry("abcdef1234567890", "web"))

	t.Run("by full id", func(t *testing.T) {
		if _, ok := r.Resolve("abcdef1234567890"); !ok {
			t.Fatal("Resolve by full id failed")
		}
	})
	t.Run("by name", func(t *testing.T) {
		if _, ok := r.Resolve("web"); !ok {
			t.Fatal("Resolve by name failed")
		}
	})
	t.Run("by id prefix", func(t *testing.T) {
		if _, ok := r.Resolve("abcdef123456"); !ok {
			t.Fatal("Resolve by 12-char prefix failed")
		}
	})
	t.Run("short prefix rejected", func(t *testing.T) {
		if _, ok := r.Resolve("abc"); ok {
			t.Fatal("Resolve should reject sub-12-char prefixes")
		}
	})
	t.Run("unknown", func(t *testing.T) {
		if _, ok := r.Resolve("nope"); ok {
			t.Fatal("Resolve returned ok for unknown ref")
		}
	})
}

func TestDeregister(t *testing.T) {
	t.Parallel()

	r := New()
	r.Register(sampleEntry("id1", "one"))
	r.Register(sampleEntry("id2", "two"))
	r.Deregister("id1")

	if _, ok := r.Resolve("id1"); ok {
		t.Fatal("id1 should be gone after Deregister")
	}
	if _, ok := r.Resolve("id2"); !ok {
		t.Fatal("id2 should remain after deregistering id1")
	}
	if got := len(r.List()); got != 1 {
		t.Fatalf("List() len = %d, want 1", got)
	}
}

func TestFindJob(t *testing.T) {
	t.Parallel()

	r := New()
	r.Register(sampleEntry("id1", "one"))

	_, job, ok := r.FindJob("one", "notify")
	if !ok {
		t.Fatal("FindJob(one, notify) ok = false")
	}
	if !job.Async {
		t.Fatal("expected notify job to be async")
	}

	if _, _, ok := r.FindJob("one", "missing"); ok {
		t.Fatal("FindJob for missing job should be false")
	}
	if _, _, ok := r.FindJob("ghost", "notify"); ok {
		t.Fatal("FindJob for missing container should be false")
	}
}

// TestSnapshotImmutability verifies a List() snapshot taken before a mutation
// is unaffected by it (copy-on-write guarantee).
func TestSnapshotImmutability(t *testing.T) {
	t.Parallel()

	r := New()
	r.Register(sampleEntry("id1", "one"))

	before := r.List()
	r.Register(sampleEntry("id2", "two"))

	if len(before) != 1 {
		t.Fatalf("earlier snapshot mutated: len = %d, want 1", len(before))
	}
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()

	r := New()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			id := string(rune('a'+n%26)) + "000000000000"
			r.Register(sampleEntry(id, id))
			_ = r.List()
			_, _ = r.Resolve(id)
		}(i)
	}
	wg.Wait()
}
