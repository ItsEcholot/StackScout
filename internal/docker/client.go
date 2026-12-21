package docker

import (
	"context"
	"errors"
	"log"
	"strings"

	"stackscout/internal/config"

	"github.com/distribution/reference"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	dockerswarm "github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
)

// Workload represents either a Swarm service or a standalone container.
// If Kind == "service" then ID is the service ID, Name is the service name, Image/Tag from its task template.
// If Kind == "container" then ID is the container ID, Name is the container name (without leading '/').
// Exclusion list applies to Name for both kinds.
// Tag may be empty.
// TODO: Might extend with Labels later.
// NOTE: Keep fields exported for reporting.
type Workload struct {
	Kind  string // service | container
	ID    string
	Name  string
	Image string
	Tag   string
}

// ListWorkloads connects to Docker and returns either swarm services (if node is part of a swarm)
// or running containers otherwise. It respects cfg.ExcludeServices as a comma separated list
// of names to skip (works for both services and containers).
func ListWorkloads(ctx context.Context, cfg config.Config) ([]Workload, error) {
	cli, err := client.NewClientWithOpts(client.WithHost(cfg.DockerHost), client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, err
	}
	defer cli.Close()

	// Detect swarm by attempting to fetch swarm info via Info() which returns Swarm struct.
	info, err := cli.Info(ctx)
	if err != nil {
		return nil, err
	}

	isSwarm := info.Swarm.NodeID != "" && info.Swarm.LocalNodeState == "active"

	exclude := parseExclude(cfg.ExcludeServices)

	if isSwarm {
		services, err := cli.ServiceList(ctx, types.ServiceListOptions{})
		if err != nil {
			return nil, err
		}
		return convertServices(services, exclude), nil
	}

	containers, err := cli.ContainerList(ctx, container.ListOptions{})
	if err != nil {
		return nil, err
	}
	restoreImageRefs(containers, func(id string) (string, error) {
		inspected, err := cli.ContainerInspect(ctx, id)
		if err != nil {
			return "", err
		}
		if inspected.Config == nil {
			return "", errors.New("container has no config")
		}
		return inspected.Config.Image, nil
	})
	return convertContainers(containers, exclude), nil
}

// restoreImageRefs replaces bare image IDs with the reference the container was
// created from. Docker lists the ID once the original tag points to another image,
// e.g. after pulling an update without recreating the container.
func restoreImageRefs(containers []types.Container, configuredImage func(id string) (string, error)) {
	for i, c := range containers {
		if !isImageID(c.Image) {
			continue
		}
		ref, err := configuredImage(c.ID)
		if err != nil {
			log.Printf("resolving image reference of container %s: %v", c.ID, err)
			continue
		}
		containers[i].Image = ref
	}
}

// isImageID reports whether ref is an image ID rather than a name.
func isImageID(ref string) bool { return strings.HasPrefix(ref, "sha256:") }

func parseExclude(raw string) map[string]struct{} {
	m := map[string]struct{}{}
	if raw == "" {
		return m
	}
	for _, name := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			m[trimmed] = struct{}{}
		}
	}
	return m
}

func convertServices(src []dockerswarm.Service, exclude map[string]struct{}) []Workload {
	out := make([]Workload, 0, len(src))
	for _, s := range src {
		if _, skip := exclude[s.Spec.Name]; skip {
			continue
		}
		// ContainerSpec is nil for services with a non container runtime
		// (e.g. plugin services); those have no image to track.
		if s.Spec.TaskTemplate.ContainerSpec == nil {
			continue
		}
		refStr := s.Spec.TaskTemplate.ContainerSpec.Image
		imgName, tag := splitImage(refStr)
		out = append(out, Workload{Kind: "service", ID: s.ID, Name: s.Spec.Name, Image: imgName, Tag: tag})
	}
	return out
}

func convertContainers(src []types.Container, exclude map[string]struct{}) []Workload {
	out := make([]Workload, 0, len(src))
	for _, c := range src {
		// Container names can have leading '/'; typically first name is canonical.
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		if _, skip := exclude[name]; skip {
			continue
		}
		imgName, tag := splitImage(c.Image)
		out = append(out, Workload{Kind: "container", ID: c.ID, Name: name, Image: imgName, Tag: tag})
	}
	return out
}

// splitImage extracts the image name (without tag or digest) and the tag from an
// image reference. The tag is empty for references that only carry a digest and for
// bare image IDs, which would otherwise parse as a repository named "sha256".
func splitImage(refStr string) (string, string) {
	if isImageID(refStr) {
		return refStr, ""
	}
	imgName := refStr
	tag := ""
	if named, err := reference.ParseNormalizedNamed(refStr); err == nil {
		imgName = reference.FamiliarName(reference.TrimNamed(named))
		if tagged, ok := named.(reference.Tagged); ok {
			tag = tagged.Tag()
		}
	} else {
		lastSlash := strings.LastIndex(refStr, "/")
		lastColon := strings.LastIndex(refStr, ":")
		if lastColon > lastSlash {
			imgName = refStr[:lastColon]
			tag = refStr[lastColon+1:]
		}
	}
	return imgName, tag
}
