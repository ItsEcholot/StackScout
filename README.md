# StackScout

StackScout periodically inspects Docker workloads and reports if container images have newer versions available in their source registries (initial focus: Docker Hub). If the connected Docker host is part of an active Swarm, StackScout lists Swarm services; otherwise it lists running standalone containers.

## Development Environment (Devcontainer)
All development occurs inside a VS Code devcontainer. The container includes Go, Docker CLI (via host socket mount), and common tooling.

### Opening
Open the folder in VS Code; with Remote Containers / Dev Containers extension installed it will build automatically.

### Post Create
Dependencies are downloaded and the project builds: `go mod download && go build ./...`.

## Configuration
StackScout is now configured via environment variables (no config file required). The following options are available:

- `STACKSCOUT_POLL_INTERVAL` (duration, e.g. "6h", "30m") — How often to poll for updates. Default: `6h`
- `STACKSCOUT_DOCKER_HOST` (string) — Docker host to connect to. Default: `unix:///var/run/docker.sock`
- `STACKSCOUT_EXCLUDE_SERVICES` (string) — Comma-separated list of names to exclude from update checks. Applies to Swarm service names or container names depending on mode. Default: empty

## Running
Use Makefile targets:
```
make build
make run
make test
```
The current run prints a JSON report with stub data.

## Code Structure
```
cmd/stackscout/main.go      # entrypoint
internal/docker             # workload discovery (auto-detect swarm services vs containers)
internal/registry           # (stub) registry querying logic
internal/version            # semver comparison helpers
internal/config             # config loading & defaults
internal/report             # report data structures
```
