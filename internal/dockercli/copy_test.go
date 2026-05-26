package dockercli

import (
	"archive/tar"
	"bytes"
	"errors"
	"strings"
	"testing"
)

// tarball builds an in-memory tar archive from name->content entries, in order.
func tarball(t *testing.T, entries ...[2]string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		name, content := e[0], e[1]
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}
		if strings.HasSuffix(name, "/") {
			hdr.Typeflag = tar.TypeDir
			hdr.Size = 0
			content = ""
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header: %v", err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("write body: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	return &buf
}

func TestFirstRegularFile(t *testing.T) {
	t.Parallel()

	want := "jobs:\n  - name: a\n    command: ls\n"
	buf := tarball(t, [2]string{"docker-executor.yaml", want})

	got, err := firstRegularFile(buf)
	if err != nil {
		t.Fatalf("firstRegularFile() error: %v", err)
	}
	if string(got) != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestFirstRegularFileSkipsDirs(t *testing.T) {
	t.Parallel()

	buf := tarball(t,
		[2]string{"etc/", ""},
		[2]string{"etc/config.yaml", "data"},
	)
	got, err := firstRegularFile(buf)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if string(got) != "data" {
		t.Errorf("content = %q, want data", got)
	}
}

func TestFirstRegularFileEmptyArchive(t *testing.T) {
	t.Parallel()

	buf := tarball(t) // no entries
	_, err := firstRegularFile(buf)
	if !errors.Is(err, errNoRegularFile) {
		t.Fatalf("error = %v, want errNoRegularFile", err)
	}
}

func TestFirstRegularFileTooLarge(t *testing.T) {
	t.Parallel()

	big := strings.Repeat("x", maxCopyBytes+1)
	buf := tarball(t, [2]string{"big.yaml", big})
	if _, err := firstRegularFile(buf); err == nil {
		t.Fatal("expected error for oversized file")
	}
}
