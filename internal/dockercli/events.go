package dockercli

import (
	"context"

	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
)

// Events streams container lifecycle events for containers labelled
// enableLabel=true. It normalizes the Docker SDK event into our Event type and
// forwards stream errors on the returned error channel. Both channels close
// when ctx is cancelled.
func (c *realClient) Events(ctx context.Context, enableLabel string) (<-chan Event, <-chan error) {
	out := make(chan Event)
	errs := make(chan error, 1)

	args := filters.NewArgs(
		filters.Arg("type", "container"),
		filters.Arg("label", enableLabel+"=true"),
	)
	msgs, srcErrs := c.api.Events(ctx, events.ListOptions{Filters: args})

	go func() {
		defer close(out)
		defer close(errs)
		for {
			select {
			case <-ctx.Done():
				return
			case err, ok := <-srcErrs:
				if !ok {
					return
				}
				if err != nil && ctx.Err() == nil {
					errs <- err
				}
				return
			case msg, ok := <-msgs:
				if !ok {
					return
				}
				select {
				case out <- Event{Action: string(msg.Action), ContainerID: msg.Actor.ID}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	return out, errs
}
