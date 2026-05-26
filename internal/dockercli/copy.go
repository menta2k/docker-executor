package dockercli

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
)

// maxCopyBytes caps how much we read out of a container archive, guarding
// against a hostile or misconfigured container streaming an enormous file.
const maxCopyBytes = 4 << 20 // 4 MiB

// CopyFile extracts a single regular file from the container's filesystem using
// the Docker copy (archive) API. It works regardless of whether the container
// is running and executes nothing inside the container.
func (c *realClient) CopyFile(ctx context.Context, containerID, path string) ([]byte, error) {
	rc, _, err := c.api.CopyFromContainer(ctx, containerID, path)
	if err != nil {
		return nil, fmt.Errorf("dockercli: copy %s from %s: %w", path, short(containerID), err)
	}
	defer rc.Close()

	data, err := firstRegularFile(rc)
	if err != nil {
		return nil, fmt.Errorf("dockercli: %s in container %s: %w", path, short(containerID), err)
	}
	return data, nil
}

// errNoRegularFile is returned when an archive contains no regular file entry.
var errNoRegularFile = errors.New("no regular file in archive")

// firstRegularFile reads the first regular file from a tar stream (the Docker
// copy API returns the requested file wrapped in a tar archive), bounding the
// amount read.
func firstRegularFile(r io.Reader) ([]byte, error) {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errNoRegularFile
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue // skip directories, symlinks, etc.
		}

		data, err := io.ReadAll(io.LimitReader(tr, maxCopyBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read entry: %w", err)
		}
		if len(data) > maxCopyBytes {
			return nil, fmt.Errorf("file exceeds %d bytes", maxCopyBytes)
		}
		return data, nil
	}
}
