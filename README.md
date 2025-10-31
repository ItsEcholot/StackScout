# StackScout

StackScout periodically inspects Docker workloads and reports if container images have newer versions available in their source registries (initial focus: Docker Hub). If the connected Docker host is part of an active Swarm, StackScout lists Swarm services; otherwise it lists running standalone containers.

## Development Environment (Devcontainer)
All development occurs inside a VS Code devcontainer. The container includes Go, Docker CLI (via host socket mount), and common tooling.

### Opening
Open the folder in VS Code; with Remote Containers / Dev Containers extension installed it will build automatically.

### Post Create
Dependencies are downloaded and the project builds: `go mod download && go build ./...`.

## Configuration
StackScout is configured entirely via environment variables.

| Variable | Type | Purpose | Default |
|----------|------|---------|---------|
| `STACKSCOUT_POLL_INTERVAL` | duration | How often to perform a scan (e.g. `30m`, `6h`, `1h15m`). Must parse with Go `time.ParseDuration`. | `6h` |
| `STACKSCOUT_DOCKER_HOST` | string | Docker host/daemon to query. Supports socket or TCP. | `unix:///var/run/docker.sock` |
| `STACKSCOUT_EXCLUDE_SERVICES` | string (comma list) | Names of Swarm services or standalone containers to skip. | (empty) |
| `STACKSCOUT_INFLUX_URL` | string | Base URL of InfluxDB v2 server. | `http://localhost:8086` |
| `STACKSCOUT_INFLUX_TOKEN` | string | InfluxDB API token (can be empty if auth disabled). | (empty) |
| `STACKSCOUT_INFLUX_ORG` | string | InfluxDB organization name. | `default` |
| `STACKSCOUT_INFLUX_BUCKET` | string | InfluxDB bucket to write points into. | `stackscout` |
| `STACKSCOUT_INFLUX_MEASUREMENT` | string | Measurement name for points (series). | `stackscout` |

### Example (Docker Compose)
```yaml
services:
	stackscout:
		image: ghcr.io/itsecholot/stackscout:latest
		environment:
			STACKSCOUT_POLL_INTERVAL: 1h
			STACKSCOUT_INFLUX_URL: http://influxdb:8086
			STACKSCOUT_INFLUX_TOKEN: ${INFLUX_TOKEN}
			STACKSCOUT_INFLUX_ORG: myorg
			STACKSCOUT_INFLUX_BUCKET: metrics
			STACKSCOUT_EXCLUDE_SERVICES: traefik,helper
		volumes:
			- /var/run/docker.sock:/var/run/docker.sock:ro
```

## Running
Use Makefile targets:
```
make build
make run
make test
```
The current run prints a JSON report with stub data.

### Docker Image
An official container image is published to GitHub Container Registry (GHCR) on every push to the `main` branch.

Image reference:
```
ghcr.io/itsecholot/stackscout:latest
```

Additional immutable tags use the short commit SHA (e.g. `ghcr.io/itsecholot/stackscout:abc1234`).

#### Run via Docker
```
docker run --rm \
	-e STACKSCOUT_POLL_INTERVAL=1h \
	-e STACKSCOUT_INFLUX_URL=http://influxdb:8086 \
	-e STACKSCOUT_INFLUX_TOKEN=your_token \
	-e STACKSCOUT_INFLUX_ORG=myorg \
	-e STACKSCOUT_INFLUX_BUCKET=metrics \
	-e STACKSCOUT_EXCLUDE_SERVICES=traefik,helper \
	-v /var/run/docker.sock:/var/run/docker.sock:ro \
	ghcr.io/itsecholot/stackscout:latest
```

#### Local Build
```
docker build -t stackscout:dev .
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock:ro stackscout:dev
```

### Continuous Integration (Image Build)
GitHub Actions workflow `.github/workflows/docker-image.yml` builds a multi-architecture image (amd64 + arm64) and pushes to GHCR when commits land on `main`.

Key steps:
1. Checkout source
2. Set up QEMU & Buildx for multi-arch
3. Login to GHCR using the repo's `GITHUB_TOKEN`
4. Generate tags (`latest` + short commit SHA)
5. Build & push with build cache (GitHub Actions cache backend)

The Dockerfile uses multi-stage builds to produce a small, distroless-based final image with a statically linked binary and non-root user.

## Code Structure
```
cmd/stackscout/main.go      # entrypoint
internal/docker             # workload discovery (auto-detect swarm services vs containers)
internal/registry           # (stub) registry querying logic
internal/version            # semver comparison helpers
internal/config             # config loading & defaults
internal/report             # report data structures
```

### Report Fields
Each workload entry includes:
- `currentTag` – currently deployed tag
- `latestTags` – all maximal upgrade candidates (ordered shortest version segment length to longest; last is recommended)
- `updateAvailable` – boolean indicating whether an upgrade is possible (true if `latestTags` non-empty and last differs from `currentTag`)

InfluxDB point fields written:
- `current_tag`
- `latest_tags` (comma-separated list of candidates; last is recommended)
- `update_available`
