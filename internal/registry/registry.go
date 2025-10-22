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

type DockerHubOptions struct {
	// BaseURL allows overriding the Docker Hub API base URL (defaults to https://hub.docker.com/v2).
	BaseURL string
	// HTTPClient can be provided to customize transport, timeouts, etc. If nil, a default client with 15s timeout is used.
	HTTPClient *http.Client
}

type DockerHubClient struct {
	opts DockerHubOptions
}

// Returns a new DockerHubClient with sane defaults applied.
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

// Returns the list of tags that are newer than currentTag.
//
// Behavior:
//   - If currentTag is not found after traversing all pages, all discovered tags are returned (caller can decide how to handle).
//   - Returned slice is ordered newest -> oldest (excluding currentTag itself).
func (c *DockerHubClient) GetNewTags(image, currentTag string) ([]string, error) {
	namespace, repo := parseImage(image)
	if repo == "" {
		return nil, fmt.Errorf("invalid image reference: %q", image)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	base, err := url.Parse(c.opts.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}

	// Build initial URL: /repositories/{namespace}/{repo}/tags?page_size=100
	base.Path = strings.TrimSuffix(base.Path, "/") + fmt.Sprintf("/repositories/%s/%s/tags", namespace, repo)
	query := base.Query()
	query.Set("page_size", "100") // reasonable page size to reduce number of requests
	base.RawQuery = query.Encode()

	var newer []string
	client := c.opts.HTTPClient
	urlToFetch := base.String()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlToFetch, nil)
		if err != nil {
			return nil, fmt.Errorf("creating request: %w", err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("fetching tags: %w", err)
		}
		if resp.Body == nil {
			return nil, fmt.Errorf("empty body from Docker Hub")
		}
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("unexpected status %d from Docker Hub", resp.StatusCode)
		}
		var parsed dockerHubTagsResponse
		dec := json.NewDecoder(resp.Body)
		if err := dec.Decode(&parsed); err != nil {
			return nil, fmt.Errorf("decoding response: %w", err)
		}
		resp.Body.Close()
		if len(parsed.Results) == 0 && parsed.Next == "" {
			if len(newer) == 0 {
				return nil, errors.New("no newer tags found or repository empty")
			}
			return newer, nil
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
		if parsed.Next == "" { // no more pages
			break
		}
		// Only follow next if we haven't yet encountered currentTag
		urlToFetch = parsed.Next
	}

	if len(newer) == 0 {
		return nil, errors.New("no newer tags found or repository empty")
	}
	return newer, nil
}

// Splits an image string into namespace and repository.
// If no namespace is provided, "library" is assumed (Docker Hub official images).
func parseImage(image string) (namespace, repo string) {
	parts := strings.Split(image, "/")
	if len(parts) == 1 {
		return "library", parts[0]
	}
	return parts[0], parts[1]
}
