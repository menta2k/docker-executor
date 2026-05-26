# docker-executor

[![CI](https://github.com/menta2k/docker-executor/actions/workflows/ci.yml/badge.svg)](https://github.com/menta2k/docker-executor/actions/workflows/ci.yml)
[![Docker](https://github.com/menta2k/docker-executor/actions/workflows/docker.yml/badge.svg)](https://github.com/menta2k/docker-executor/actions/workflows/docker.yml)

A small Go daemon that lets containers **declare commands** and exposes them as
**API-triggerable jobs**.

It watches the Docker daemon for containers labelled
`com.docker.executor.enabled=true`, reads a `docker-executor.yaml` file from
inside each one, registers the jobs it declares, and serves them over an
API-key-protected HTTP API. Synchronous jobs return their output in the HTTP
response; asynchronous jobs run in the background and deliver their result to a
notification channel (Slack, Telegram, Discord, email, generic webhook, …) via
[shoutrrr](https://github.com/containrrr/shoutrrr).

Inspired by, and structurally similar to,
[watchtower](https://github.com/nicholas-fedor/watchtower) (Docker event
watching + shoutrrr notifications).

---

## How it works

```
                 ┌──────────────────────────────────────────────┐
   docker events │                docker-executor               │
  ───────────────▶  watcher ──▶ registry ◀── api (HTTP, API key) │
   (start/die)   │     │                          │              │
                 │     │ CopyFromContainer         │ exec sh -c   │
                 │     ▼                           ▼              │
                 │  read /docker-executor.yaml   run in container │
                 └──────────────────────────────────────────────┘
                                                   │ async result
                                                   ▼
                                          notification channel
```

1. **Watch** – the daemon subscribes to Docker container events (and scans
   already-running containers at startup), filtered to the enable label.
2. **Read** – on container *start*, it extracts `docker-executor.yaml` from the
   container filesystem using the Docker archive API
   (`CopyFromContainer`) — no shell or running process required to read config.
3. **Register** – the parsed jobs are stored in an in-memory registry, keyed by
   container. When a container stops or is removed, its jobs are deregistered.
4. **Trigger** – jobs run via `docker exec` (`<shell> -c "<command>"`) inside
   the declaring container.
5. **Notify** – `async` jobs return `202 Accepted` immediately and post their
   result to the configured notification channel.

## The `docker-executor.yaml` format

Place this file inside your container (default `/docker-executor.yaml`):

```yaml
jobs:
  - name: test_command_1
    command: ls -al
    async: false
  - name: test_command_2
    command: echo "test command 2"
    async: true
```

| Field     | Type   | Required | Meaning                                                              |
|-----------|--------|----------|----------------------------------------------------------------------|
| `name`    | string | yes      | Unique (within the container) job identifier used in the API path.   |
| `command` | string | yes      | Shell command run as `<shell> -c "<command>"` inside the container.  |
| `async`   | bool   | no       | When `true`, result is sent to the notification channel, not returned. |

Validation is strict: empty docs, duplicate names, empty names/commands, and
unknown keys are rejected, and such containers are skipped (with a log line)
rather than registered.

## Opting a container in

```bash
docker run -d --name demo-target \
  --label com.docker.executor.enabled=true \
  your-image:tag
```

Override the in-container config path per container:

```bash
--label com.docker.executor.config-path=/etc/jobs.yaml
```

## Running the daemon

The daemon needs access to the Docker socket. Supply the API key via the
environment (not the `--api-key` flag — see [Security notes](#security-notes)).

```bash
docker run -d --name docker-executor \
  -p 127.0.0.1:8080:8080 \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -e DOCKER_EXECUTOR_API_KEY=change-me-please-32-chars-min \
  ghcr.io/menta2k/docker-executor:latest
```

Prebuilt multi-arch images (`linux/amd64`, `linux/arm64`) are published to
`ghcr.io/menta2k/docker-executor` by CI on every push to `main` (tag `latest`)
and on version tags (`vX.Y.Z` → `X.Y.Z`, `X.Y`).

Or with the demo Compose stack (daemon + a sample target):

```bash
docker compose -f examples/docker-compose.yml up --build
```

### Configuration

Every flag has a matching `DOCKER_EXECUTOR_*` environment variable
(`--api-key` → `DOCKER_EXECUTOR_API_KEY`, `--notification-url` →
`DOCKER_EXECUTOR_NOTIFICATION_URL`, etc.).

| Flag                  | Env                                | Default                            | Description                                  |
|-----------------------|------------------------------------|------------------------------------|----------------------------------------------|
| `--api-key`           | `DOCKER_EXECUTOR_API_KEY`          | — (**required**, ≥16 chars)        | Protects every `/v1` endpoint. Prefer the env var. |
| `--listen`            | `DOCKER_EXECUTOR_LISTEN`           | `:8080`                            | HTTP bind address.                           |
| `--notification-url`  | `DOCKER_EXECUTOR_NOTIFICATION_URL` | — (logs only if unset)             | shoutrrr URL for async results.              |
| `--enable-label`      | `DOCKER_EXECUTOR_ENABLE_LABEL`     | `com.docker.executor.enabled`      | Opt-in label key.                            |
| `--config-path-label` | `DOCKER_EXECUTOR_CONFIG_PATH_LABEL`| `com.docker.executor.config-path`  | Per-container config path override label.    |
| `--config-path`       | `DOCKER_EXECUTOR_CONFIG_PATH`      | `/docker-executor.yaml`            | Default in-container config path.            |
| `--exec-timeout`      | `DOCKER_EXECUTOR_EXEC_TIMEOUT`     | `5m`                               | Per-job timeout.                             |
| `--shell`             | `DOCKER_EXECUTOR_SHELL`            | `/bin/sh`                          | In-container shell.                          |
| `--max-async`         | `DOCKER_EXECUTOR_MAX_ASYNC`        | `16`                               | Max concurrent async jobs (excess → `429`).  |
| `--rate-limit`        | `DOCKER_EXECUTOR_RATE_LIMIT`       | `20`                               | Global API requests/sec (`0` disables).      |
| `--rate-limit-burst`  | `DOCKER_EXECUTOR_RATE_LIMIT_BURST` | `40`                               | Global rate-limit burst capacity.            |

Standard Docker env vars (`DOCKER_HOST`, `DOCKER_TLS_VERIFY`, `DOCKER_CERT_PATH`)
select the daemon connection.

## HTTP API

All `/v1` endpoints require the API key, sent as either header:

```
X-API-Key: <key>
Authorization: Bearer <key>
```

Every response uses a consistent envelope:
`{ "success": bool, "data": ..., "error": ... }`.

### `GET /healthz`

Unauthenticated liveness check.

### `GET /v1/jobs`

List all registered containers and their jobs.

```bash
curl -H "X-API-Key: $KEY" http://localhost:8080/v1/jobs
```

```json
{
  "success": true,
  "data": [
    {
      "container_id": "abcdef1234567890...",
      "container_name": "demo-target",
      "jobs": [
        { "name": "test_command_1", "command": "ls -al", "async": false },
        { "name": "test_command_2", "command": "echo \"test command 2\"", "async": true }
      ]
    }
  ]
}
```

### `POST /v1/containers/{container}/jobs/{job}/run`

Trigger a job. `{container}` may be the container name, full ID, or an ID prefix
(≥12 chars).

**Synchronous job** → `200 OK` with the result:

```bash
curl -X POST -H "X-API-Key: $KEY" \
  http://localhost:8080/v1/containers/demo-target/jobs/test_command_1/run
```

```json
{
  "success": true,
  "data": {
    "job": "test_command_1",
    "container_name": "demo-target",
    "command": "ls -al",
    "async": false,
    "exit_code": 0,
    "stdout": "total 0\n...",
    "stderr": "",
    "duration_ns": 42000000
  }
}
```

> `duration_ns` is an integer count of **nanoseconds** (the wire encoding of Go's
> `time.Duration`). The example above is 42 ms.

**Asynchronous job** → `202 Accepted`; the result is sent to the notification
channel:

```json
{
  "success": true,
  "data": {
    "accepted": true,
    "job": "test_command_2",
    "container_name": "demo-target",
    "message": "job started; result will be sent to the notification channel"
  }
}
```

An async trigger returns `429 Too Many Requests` when `--max-async` jobs are
already running. Any `/v1` request returns `429` when the global rate limit
(`--rate-limit`) is exceeded.

## Security notes

- **The API key is the entire security boundary.** Triggering a job is
  equivalent to `docker exec` on the target container, which runs with that
  container's privileges. Protect the key accordingly. It is **required** at
  startup (minimum 16 characters; 32+ recommended, e.g. `openssl rand -hex 32`)
  and compared in constant time.
- **Supply the key via `DOCKER_EXECUTOR_API_KEY`, not `--api-key`.** A CLI flag
  is visible in `/proc/<pid>/cmdline` and `docker inspect`. The daemon logs a
  warning at startup if the env var is unset.
- **Docker socket access is root-equivalent.** Mounting the socket `:ro` does
  **not** restrict the daemon to read-only operations — the daemon performs
  `exec` (a write API call), which works fine over a read-only-mounted socket.
  If you need to constrain which Docker API calls are permitted, front the
  socket with a proxy such as
  [docker-socket-proxy](https://github.com/Tecnativa/docker-socket-proxy).
- **No TLS.** The API key and job output travel in plaintext. Bind to
  `127.0.0.1` (the default examples do) and place the daemon behind a
  TLS-terminating reverse proxy; never expose it directly to an untrusted
  network.
- **Abuse controls:** a global token-bucket rate limit (`--rate-limit`) throttles
  the API (including key-guessing), and `--max-async` bounds concurrent async
  jobs. Config files are size-capped (1 MiB) and command output is capped (1 MiB
  per stream).
- Async jobs are cancelled and shutdown proceeds if they do not finish within the
  15-second grace period, so a stuck job or unreachable notification target
  cannot block process exit.

## Continuous integration

GitHub Actions (`.github/workflows/`) test the code and publish multi-arch
images to GHCR (see [Running the daemon](#running-the-daemon)).

### Triggering jobs from GitLab CI

A reusable GitLab template,
[`templates/docker-executor.yml`](templates/docker-executor.yml), lets another
project **trigger a registered job from its pipeline** — e.g. run a migration or
cache-warm against a container after a deploy. It POSTs to
`/v1/containers/{container}/jobs/{job}/run`, and for synchronous jobs prints the
command output and fails the pipeline if the command exited non-zero. It is
parameterised via [`spec: inputs:`][inputs].

The API key is **not** an input: store it as a masked CI/CD variable and pass
its *name* via `api_key_variable` (default `DOCKER_EXECUTOR_API_KEY`).

```yaml
# In the consuming project's .gitlab-ci.yml.
# remote include works from anywhere (e.g. the raw GitHub file):
stages: [deploy]

include:
  - remote: 'https://raw.githubusercontent.com/menta2k/docker-executor/v0.1.1/templates/docker-executor.yml'
    inputs:
      job_name: migrate
      base_url: https://docker-executor.internal:8080
      container: web
      job: migrate
```

When the template repo lives on (or is mirrored to) a GitLab instance, use the
CI/CD Component form instead:

```yaml
include:
  - component: $CI_SERVER_FQDN/menta2k/docker-executor/docker-executor@v0.1.1
    inputs:
      base_url: https://docker-executor.internal:8080
      container: web
      job: migrate
```

| Input | Required | Default | Description |
|-------|----------|---------|-------------|
| `base_url` | yes | — | docker-executor base URL, e.g. `https://host:8080`. |
| `container` | yes | — | Container reference (name, full ID, or ≥12-char prefix). |
| `job` | yes | — | Registered job name to trigger. |
| `api_key_variable` | no | `DOCKER_EXECUTOR_API_KEY` | Name of the CI/CD variable holding the key. |
| `stage` | no | `deploy` | Stage for the generated job. |
| `job_name` | no | `trigger-docker-executor` | Name of the generated job. |
| `image` | no | `ghcr.io/menta2k/docker-executor/ci:latest` | Runner image. Default bundles curl + jq preinstalled; an override lacking them is auto-provisioned via apk (Alpine only). |
| `request_timeout` | no | `60` | curl `--max-time` seconds. |
| `fail_on_nonzero_exit` | no | `true` | Fail the pipeline on a non-zero sync exit code. |
| `insecure` | no | `false` | `curl -k` (skip TLS verification). |

The job runs in `ghcr.io/menta2k/docker-executor/ci` — a small Alpine image with
**curl + jq preinstalled** ([`Dockerfile.ci`](Dockerfile.ci)), published
alongside the daemon image by CI. This avoids any runtime package install; pin a
version (e.g. `…/ci:v0.1.1`) via the `image` input for reproducibility.

A full consumer example (sync + async jobs) is in
[`examples/gitlab-ci.example.yml`](examples/gitlab-ci.example.yml). Sync jobs
(`async: false`) return `200` with the result; async jobs return `202` and the
result is delivered to docker-executor's notification channel.

To keep the root pipeline thin, define the jobs in a separate file and include
it — `include` is recursive. See
[`examples/split/`](examples/split/) (`.gitlab-ci.yml` → `ci/triggers.yml` →
template).

[inputs]: https://docs.gitlab.com/ci/inputs/

## Development

```bash
make test     # go test -race ./...
make cover    # coverage summary
make vet      # go vet
make build    # ./bin/docker-executor
make image    # docker image
```

### Layout

```
cmd/docker-executor      entrypoint, CLI/config wiring (cobra + viper)
internal/jobspec         docker-executor.yaml schema, parsing, validation
internal/config          daemon configuration + validation
internal/dockercli       Docker Engine API wrapper behind a small interface
internal/registry        concurrency-safe, copy-on-write job registry
internal/executor        runs a job in a container, captures the result
internal/notify          shoutrrr delivery of async results
internal/api             HTTP server, API-key auth, handlers
internal/watcher         Docker events ⇄ registry synchronization
```

The Docker SDK lives behind the `dockercli.Client` interface, so every package
except `dockercli` itself is unit-tested without a Docker daemon
(see `internal/dockercli/dockerclitest`).
