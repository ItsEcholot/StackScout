// Package registry looks up image tags through the OCI Distribution API.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/distribution/reference"
)

// ErrUnsupportedRegistry is returned for images that are not hosted on a supported registry.
var ErrUnsupportedRegistry = errors.New("unsupported registry")

// ErrNotAccessible is returned when a repository does not exist or is not public.
// Registries deliberately do not distinguish between the two.
var ErrNotAccessible = errors.New("repository not found or not public")

const (
	// tagPageSize is the number of tags requested per page.
	tagPageSize = 1000
	// maxPages caps how many tag pages are fetched for a single image. Tags are not
	// ordered by recency, so exceeding it is an error rather than a partial result.
	maxPages = 100
	// lookupTimeout bounds a whole lookup, including authentication and all pages.
	lookupTimeout = 60 * time.Second
	// maxAttempts is how often a rate limited request is tried in total. GHCR
	// throttles busy repositories across all users, usually for a moment only.
	maxAttempts = 5
	// defaultRetryDelay is the wait before the first retry; it doubles each time.
	defaultRetryDelay = 500 * time.Millisecond
)

// endpoint describes how to reach a registry and obtain anonymous pull tokens for it.
type endpoint struct {
	baseURL  string
	tokenURL string
	service  string
}

// defaultEndpoints maps the domain of a normalized image reference to its registry.
func defaultEndpoints() map[string]endpoint {
	return map[string]endpoint{
		"docker.io": {
			baseURL:  "https://registry-1.docker.io",
			tokenURL: "https://auth.docker.io/token",
			service:  "registry.docker.io",
		},
		"ghcr.io": {
			baseURL:  "https://ghcr.io",
			tokenURL: "https://ghcr.io/token",
			service:  "ghcr.io",
		},
	}
}

// Client lists image tags from Docker Hub and the GitHub Container Registry.
type Client struct {
	httpClient *http.Client
	endpoints  map[string]endpoint
	retryDelay time.Duration
}

// NewClient returns a Client. If httpClient is nil, one with a 15s timeout is used.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{httpClient: httpClient, endpoints: defaultEndpoints(), retryDelay: defaultRetryDelay}
}

// ListTags returns all tags of image, in no meaningful order.
//
// Images on other registries return ErrUnsupportedRegistry; missing and private
// repositories return ErrNotAccessible.
func (c *Client) ListTags(ctx context.Context, image string) ([]string, error) {
	domain, repo, err := parseImage(image)
	if err != nil {
		return nil, err
	}
	ep, ok := c.endpoints[domain]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedRegistry, domain)
	}

	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	token, err := c.fetchToken(ctx, ep, repo)
	if err != nil {
		return nil, fmt.Errorf("authenticating with %s: %w", domain, err)
	}

	pageURL, err := url.Parse(fmt.Sprintf("%s/v2/%s/tags/list?n=%d", ep.baseURL, repo, tagPageSize))
	if err != nil {
		return nil, fmt.Errorf("building tags URL: %w", err)
	}

	var tags []string
	for range maxPages {
		var page struct {
			Tags []string `json:"tags"`
		}
		header, err := c.getJSON(ctx, pageURL.String(), token, &page)
		if err != nil {
			return nil, fmt.Errorf("listing tags on %s: %w", domain, err)
		}
		tags = append(tags, page.Tags...)

		next, err := nextPage(pageURL, header)
		if err != nil {
			return nil, fmt.Errorf("listing tags on %s: %w", domain, err)
		}
		if next == nil {
			return tags, nil
		}
		pageURL = next
	}
	return nil, fmt.Errorf("listing tags on %s: more than %d pages", domain, maxPages)
}

// fetchToken obtains an anonymous pull token for repo.
func (c *Client) fetchToken(ctx context.Context, ep endpoint, repo string) (string, error) {
	query := url.Values{"service": {ep.service}, "scope": {"repository:" + repo + ":pull"}}
	var parsed struct {
		Token string `json:"token"`
	}
	if _, err := c.getJSON(ctx, ep.tokenURL+"?"+query.Encode(), "", &parsed); err != nil {
		return "", err
	}
	if parsed.Token == "" {
		return "", errors.New("response contains no token")
	}
	return parsed.Token, nil
}

// getJSON fetches rawURL, decodes the body into out and returns the response headers.
func (c *Client) getJSON(ctx context.Context, rawURL, token string, out any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.doWithRetry(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, fmt.Errorf("%w (status %d)", ErrNotAccessible, resp.StatusCode)
	case http.StatusTooManyRequests:
		return nil, errors.New("rate limited")
	default:
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return resp.Header, nil
}

// doWithRetry sends a request without a body, retrying while the registry responds
// with 429. A longer Retry-After header takes precedence over the default delay.
func (c *Client) doWithRetry(req *http.Request) (*http.Response, error) {
	delay := c.retryDelay
	for attempt := 1; ; attempt++ {
		resp, err := c.httpClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || attempt == maxAttempts {
			return resp, err
		}
		resp.Body.Close()

		wait := delay
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			wait = max(wait, time.Duration(seconds)*time.Second)
		}
		select {
		case <-req.Context().Done():
			return nil, fmt.Errorf("rate limited: %w", req.Context().Err())
		case <-time.After(wait):
		}
		delay *= 2
	}
}

// nextPage resolves the `Link: <url>; rel="next"` header against the current page.
// It returns nil on the last page.
func nextPage(current *url.URL, header http.Header) (*url.URL, error) {
	for _, link := range header.Values("Link") {
		target, params, ok := strings.Cut(link, ">")
		target = strings.TrimSpace(target)
		if !ok || !strings.HasPrefix(target, "<") || !strings.Contains(params, `rel="next"`) {
			continue
		}
		next, err := current.Parse(target[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid next page link: %w", err)
		}
		// The token must not be sent anywhere but the registry it was issued for.
		if next.Scheme != current.Scheme || next.Host != current.Host {
			return nil, fmt.Errorf("next page link points to another host: %s", next.Host)
		}
		return next, nil
	}
	return nil, nil
}

// parseImage splits an image name into its registry domain and repository path,
// applying Docker's defaults ("nginx" -> "docker.io", "library/nginx").
func parseImage(image string) (domain, repo string, err error) {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", "", fmt.Errorf("invalid image reference %q: %w", image, err)
	}
	domain, repo = reference.Domain(named), reference.Path(named)
	switch domain {
	case "registry-1.docker.io", "registry.hub.docker.com": // aliases reference does not normalize
		domain = "docker.io"
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	return domain, repo, nil
}
