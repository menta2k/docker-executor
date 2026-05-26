package api

import (
	"net/http"

	"github.com/menta2k/docker-executor/internal/executor"
	"github.com/menta2k/docker-executor/internal/jobspec"
	"github.com/menta2k/docker-executor/internal/registry"
)

// jobView is the API representation of a single job.
type jobView struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Async   bool   `json:"async"`
}

// containerJobsView lists the jobs registered for one container.
type containerJobsView struct {
	ContainerID   string    `json:"container_id"`
	ContainerName string    `json:"container_name"`
	Jobs          []jobView `json:"jobs"`
}

// asyncAck is returned immediately for async jobs; the result follows on the
// notification channel.
type asyncAck struct {
	Accepted      bool   `json:"accepted"`
	Job           string `json:"job"`
	ContainerID   string `json:"container_id"`
	ContainerName string `json:"container_name"`
	Message       string `json:"message"`
}

// handleListJobs returns every registered container and its jobs.
func (s *Server) handleListJobs(w http.ResponseWriter, _ *http.Request) {
	entries := s.reg.List()
	views := make([]containerJobsView, 0, len(entries))
	for _, e := range entries {
		views = append(views, toView(e))
	}
	writeJSON(w, http.StatusOK, views)
}

// handleRunJob triggers a named job on a named container. Sync jobs return the
// result in the response; async jobs return 202 and deliver the result to the
// notification channel.
func (s *Server) handleRunJob(w http.ResponseWriter, r *http.Request) {
	containerRef := r.PathValue("container")
	jobName := r.PathValue("job")

	entry, job, ok := s.reg.FindJob(containerRef, jobName)
	if !ok {
		writeError(w, http.StatusNotFound,
			"no job named "+jobName+" registered for container "+containerRef)
		return
	}

	target := executor.Target{
		ContainerID:   entry.ContainerID,
		ContainerName: entry.ContainerName,
	}

	if job.Async {
		if !s.dispatchAsync(target, job) {
			writeError(w, http.StatusTooManyRequests,
				"too many concurrent async jobs; retry shortly")
			return
		}
		writeJSON(w, http.StatusAccepted, asyncAck{
			Accepted:      true,
			Job:           job.Name,
			ContainerID:   entry.ContainerID,
			ContainerName: entry.ContainerName,
			Message:       "job started; result will be sent to the notification channel",
		})
		return
	}

	result := s.runner.Run(r.Context(), target, job)
	writeJSON(w, http.StatusOK, result)
}

// dispatchAsync runs a job in the background and forwards its result to the
// notification channel. It returns false without starting the job if the async
// concurrency limit is currently saturated. The job runs under s.asyncCtx so it
// outlives the HTTP request but is still cancelled on shutdown, and registers
// with asyncWG so graceful shutdown can wait for it.
func (s *Server) dispatchAsync(target executor.Target, job jobspec.Job) bool {
	select {
	case s.asyncSem <- struct{}{}:
	default:
		return false // limit saturated
	}

	s.asyncWG.Go(func() {
		defer func() { <-s.asyncSem }()
		result := s.runner.Run(s.asyncCtx, target, job)
		if err := s.notifier.Notify(s.asyncCtx, result); err != nil {
			s.logger.Error("api: notify async result",
				"job", job.Name, "container", target.ContainerName, "error", err)
		}
	})
	return true
}

func toView(e registry.Entry) containerJobsView {
	jobs := make([]jobView, 0, len(e.Jobs))
	for _, j := range e.Jobs {
		jobs = append(jobs, jobView{Name: j.Name, Command: j.Command, Async: j.Async})
	}
	return containerJobsView{
		ContainerID:   e.ContainerID,
		ContainerName: e.ContainerName,
		Jobs:          jobs,
	}
}
