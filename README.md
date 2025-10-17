# StackScout

StackScout periodically inspects Docker Swarm services and reports if container images have newer versions available in their source registries (initial focus: Docker Hub). It aims to provide proactive visibility into updatable images.

## Status
Early scaffold with stub implementations. Swarm querying and Docker Hub API calls are not yet implemented.

## Features (Current / Planned)
- [x] Semver-based version comparison
- [x] Devcontainer for isolated development
- [ ] Real Docker Swarm service enumeration
- [ ] Docker Hub API tag retrieval & caching
- [ ] Multi-registry support (GHCR, Quay, private)
- [ ] Policy engine (auto-ignore pre-release, pin majors)
- [ ] CLI and HTTP endpoints

## Development Environment (Devcontainer)
All development occurs inside a VS Code devcontainer. The container includes Go, Docker CLI (via host socket mount), and common tooling.

### Opening
Open the folder in VS Code; with Remote Containers / Dev Containers extension installed it will build automatically.

### Post Create
Dependencies are downloaded and the project builds: `go mod download && go build ./...`.

## Configuration
Provide a `config.yaml` or rely on defaults. See `config.example.yaml` for documented fields:
- pollIntervalSeconds (int)
- dockerHost (string)
- includeServicesRegex (string)
- excludeServicesRegex (string)
- registryAuth (map)

Environment variables can override certain values (future enhancement).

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

## Version Comparison
`internal/version` leverages `Masterminds/semver` when tags are semver-like, falling back to simple difference detection otherwise.

## Future Enhancements
1. Implement Docker Swarm service listing using the Docker client.
2. Implement Docker Hub tag fetch with proper pagination & rate limit handling.
3. Add caching layer to reduce registry calls.
4. Add filtering of pre-release tags and configurable update policies.
5. Provide a REST API and optional Prometheus metrics.
6. Add GitHub Actions CI (lint, test, build) and container image build.
7. Add integration tests with a local Swarm and mocked registry.

## License
MIT
