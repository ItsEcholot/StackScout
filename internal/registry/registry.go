package registry

import "fmt"

type DockerHubOptions struct{}

type DockerHubClient struct{
	opts DockerHubOptions
}

func NewDockerHubClient(opts DockerHubOptions) *DockerHubClient {
	return &DockerHubClient{opts: opts}
}

// GetLatestTag returns a stubbed tag. TODO: call Docker Hub API, handle auth, pagination.
func (c *DockerHubClient) GetLatestTag(image string) (string, error) {
	// naive stub: pretend latest is +patch
	return "latest", nil
}

// Future: generic registry interface

type Client interface {
	GetLatestTag(image string) (string, error)
}

var _ Client = (*DockerHubClient)(nil)

func ErrNotFound(image string) error { return fmt.Errorf("image %s not found", image) }
