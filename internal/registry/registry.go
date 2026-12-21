package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ErrUnsupportedRegistry is returned for images that are not hosted on supported registry.
var ErrUnsupportedRegistry = errors.New("unsupported registry")

// maxPages caps how many tag pages are fetched for a single image, so that a
// repository with a very large number of tags cannot stall a scan indefinitely.
const maxPages = 10

// tagPageSize is the number of tags requested per page (Docker Hub allows up to 100).
const tagPageSize = 100

type DockerHubOptions struct {
	// BaseURL allows overriding the Docker Hub API base URL (defaults to https://hub.docker.com/v2).
	BaseURL string
	// HTTPClient can be provided to customize transport, timeouts, etc. If nil, a default client with 15s timeout is used.
	HTTPClient *http.Client
}

type DockerHubClient struct {
	opts DockerHubOptions
}

// NewDockerHubClient returns a new DockerHubClient with sane defaults applied.
func NewDockerHubClient(opts DockerHubOptions) *DockerHubClient {
	if opts.BaseURL == "" {
		opts.BaseURL = "https://hub.docker.com/v2"
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &DockerHubClient{opts: opts}
}

// Represents the subset of fields needed from the tags API response.
type dockerHubTagsResponse struct {
	Results []struct {
		Name string `json:"name"`
	} `json:"results"`
	Next string `json:"next"`
}

// GetNewTags returns the tags of image that were pushed more recently than currentTag.
//
// Behavior:
//   - Tags are read newest first and traversal stops as soon as currentTag is seen,
//     or after maxPages pages if it never is.
//   - An image that has no newer tags yields an empty slice and a nil error; only a
//     genuine lookup failure returns an error.
//   - Images outside Docker Hub return ErrUnsupportedRegistry.
//   - The returned slice is ordered newest -> oldest and excludes currentTag itself.
func (c *DockerHubClient) GetNewTags(ctx context.Context, image, currentTag string) ([]string, error) {
	if currentTag == "" {
		return nil, fmt.Errorf("no current tag for image %q", image)
	}
	namespace, repo, err := parseImage(image)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	base, err := url.Parse(c.opts.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}

	// Build initial URL: /repositories/{namespace}/{repo}/tags?page_size=100&ordering=last_updated
	base.Path = strings.TrimSuffix(base.Path, "/") + fmt.Sprintf("/repositories/%s/%s/tags", namespace, repo)
	query := base.Query()
	query.Set("page_size", fmt.Sprint(tagPageSize))
	query.Set("ordering", "last_updated") // newest first; the traversal below relies on it
	base.RawQuery = query.Encode()

	newer := []string{}
	urlToFetch := base.String()

	for page := 0; page < maxPages && urlToFetch != ""; page++ {
		parsed, err := c.fetchTagPage(ctx, urlToFetch)
		if err != nil {
			return nil, err
		}
		if parsed == nil { // repository not found
			return nil, nil
		}
		for _, r := range parsed.Results {
			if r.Name == "" {
				continue
			}
			if r.Name == currentTag { // reached current tag -> done early
				return newer, nil
			}
			if !slices.Contains(newer, r.Name) {
				newer = append(newer, r.Name)
			}
		}
		urlToFetch = parsed.Next
	}

	return newer, nil
}

// fetchTagPage retrieves and decodes a single page of tags. A nil response with a
// nil error means the repository does not exist.
func (c *DockerHubClient) fetchTagPage(ctx context.Context, pageURL string) (*dockerHubTagsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	resp, err := c.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching tags: %w", err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("rate limited by Docker Hub")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("unexpected status %d from Docker Hub", resp.StatusCode)
	}

	var parsed dockerHubTagsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return &parsed, nil
}

// parseImage splits a familiar image name into the Docker Hub namespace and repository.
// If no namespace is provided, "library" is assumed (Docker Hub official images).
// Images hosted on another registry return ErrUnsupportedRegistry.
func parseImage(image string) (namespace, repo string, err error) {
	if image == "" {
		return "", "", errors.New("empty image reference")
	}
	parts := strings.Split(image, "/")

	// A leading path element is a registry host if it looks like a domain,
	// carries a port, or is localhost.
	if len(parts) > 1 && isRegistryHost(parts[0]) {
		if !isDockerHubHost(parts[0]) {
			return "", "", fmt.Errorf("%w: %s", ErrUnsupportedRegistry, parts[0])
		}
		parts = parts[1:]
	}

	switch len(parts) {
	case 1:
		if parts[0] == "" {
			return "", "", fmt.Errorf("invalid image reference: %q", image)
		}
		return "library", parts[0], nil
	case 2:
		if parts[0] == "" || parts[1] == "" {
			return "", "", fmt.Errorf("invalid image reference: %q", image)
		}
		return parts[0], parts[1], nil
	default:
		// Docker Hub repositories are always namespace/repo.
		return "", "", fmt.Errorf("%w: nested repository %q", ErrUnsupportedRegistry, image)
	}
}

func isRegistryHost(part string) bool {
	return strings.ContainsAny(part, ".:") || part == "localhost"
}

func isDockerHubHost(host string) bool {
	switch host {
	case "docker.io", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		return true
	}
	return false
}
