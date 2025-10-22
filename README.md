# StackScout

StackScout periodically inspects Docker Swarm services and reports if container images have newer versions available in their source registries (initial focus: Docker Hub).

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
- `STACKSCOUT_EXCLUDE_SERVICES` (string) — Comma-separated list of service names to exclude from update checks. Default: empty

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
internal/swarm              # (stub) swarm service discovery
internal/registry           # (stub) registry querying logic
internal/version            # semver comparison helpers
internal/config             # config loading & defaults
internal/report             # report data structures
```
