package dockercli

import (
	"context"
	"fmt"
	"strings"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
)

// realClient is the production Client backed by the Docker Engine API.
type realClient struct {
	api *client.Client
}

// New connects to the Docker daemon using the standard environment variables
// (DOCKER_HOST, etc.) and negotiates the API version with the server.
func New() (Client, error) {
	api, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("dockercli: connect to docker daemon: %w", err)
	}
	return &realClient{api: api}, nil
}

// Close releases the underlying Docker connection.
func (c *realClient) Close() error { return c.api.Close() }

// ListRunningContainers returns running containers labelled enableLabel=true.
func (c *realClient) ListRunningContainers(ctx context.Context, enableLabel string) ([]Container, error) {
	args := filters.NewArgs(
		filters.Arg("label", enableLabel+"=true"),
		filters.Arg("status", "running"),
	)
	summaries, err := c.api.ContainerList(ctx, container.ListOptions{Filters: args})
	if err != nil {
		return nil, fmt.Errorf("dockercli: list containers: %w", err)
	}

	out := make([]Container, 0, len(summaries))
	for _, s := range summaries {
		out = append(out, Container{
			ID:     s.ID,
			Name:   primaryName(s.Names),
			Labels: s.Labels,
			State:  s.State,
		})
	}
	return out, nil
}

// InspectContainer returns metadata for a single container.
func (c *realClient) InspectContainer(ctx context.Context, id string) (Container, error) {
	info, err := c.api.ContainerInspect(ctx, id)
	if err != nil {
		return Container{}, fmt.Errorf("dockercli: inspect container %s: %w", short(id), err)
	}

	labels := map[string]string{}
	if info.Config != nil {
		labels = info.Config.Labels
	}
	state := ""
	if info.State != nil {
		state = info.State.Status
	}
	return Container{
		ID:     info.ID,
		Name:   strings.TrimPrefix(info.Name, "/"),
		Labels: labels,
		State:  state,
	}, nil
}

// primaryName picks a human-friendly container name from the Docker name list,
// stripping the leading slash Docker adds.
func primaryName(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.TrimPrefix(names[0], "/")
}

// short truncates a container ID for log/error messages.
func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
