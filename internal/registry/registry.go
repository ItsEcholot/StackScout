// Package registry looks up image tags and image metadata through the OCI Distribution API.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"
)

// ErrUnsupportedRegistry is returned for images that are not hosted on a supported registry.
var ErrUnsupportedRegistry = errors.New("unsupported registry")

// ErrNotAccessible is returned when a repository or tag does not exist or is not public.
// Registries deliberately do not distinguish between the two.
var ErrNotAccessible = errors.New("not found or not public")

// ErrQuotaReserve is returned instead of making a request that counts against the
// registry's pull quota while no more than quotaReserve pulls are left.
var ErrQuotaReserve = errors.New("pull quota reserve reached")

const (
	// tagPageSize is the number of tags requested per page.
	tagPageSize = 1000
	// maxPages caps how many tag pages are fetched for a single image. Tags are not
	// ordered by recency, so exceeding it is an error rather than a partial result.
	maxPages = 100
	// lookupTimeout bounds a whole lookup, including authentication and all requests.
	lookupTimeout = 60 * time.Second
	// maxAttempts is how often a rate limited request is tried in total. GHCR
	// throttles busy repositories across all users, usually for a moment only.
	maxAttempts = 5
	// defaultRetryDelay is the wait before the first retry; it doubles each time.
	defaultRetryDelay = 500 * time.Millisecond
	// quotaReserve is the number of pulls always left to the Docker hosts sharing
	// our IP address. Reading an image's creation date counts as a pull on Docker Hub.
	quotaReserve = 30
	// maxCachedDates bounds the creation date cache; it is cleared when full.
	maxCachedDates = 10000
	// maxBodySize bounds the size of the JSON documents that are read.
	maxBodySize = 4 << 20
	// defaultTokenLifetime applies to tokens issued without an expiry.
	defaultTokenLifetime = 60 * time.Second
	// tokenExpiryMargin is subtracted from a token's lifetime before reusing it.
	tokenExpiryMargin = 10 * time.Second
)

// manifestTypes are the accepted manifest formats, for single and multi platform images.
var manifestTypes = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

// minPlausibleCreated is the earliest creation date taken at face value. Reproducible
// builds often record the Unix epoch, which says nothing about when an image was built.
var minPlausibleCreated = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// ImageInfo describes the image a tag or digest refers to.
type ImageInfo struct {
	// Digest is the digest of the manifest or manifest list.
	Digest string
	// Created is when the image was built; zero if unknown.
	Created time.Time
}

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

type cachedToken struct {
	token   string
	expires time.Time
}

// Client queries Docker Hub and the GitHub Container Registry anonymously.
// It is safe for concurrent use.
type Client struct {
	httpClient *http.Client
	endpoints  map[string]endpoint
	retryDelay time.Duration
	now        func() time.Time
	// platform selects the image of a multi platform manifest list, e.g. "linux/amd64".
	platform string

	mu     sync.Mutex
	tokens map[string]cachedToken // by token URL and repository
	dates  map[string]time.Time   // creation date by manifest digest; immutable
}

// NewClient returns a Client. If httpClient is nil, one with a 15s timeout is used.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{
		httpClient: httpClient,
		endpoints:  defaultEndpoints(),
		retryDelay: defaultRetryDelay,
		now:        time.Now,
		platform:   "linux/" + runtime.GOARCH,
		tokens:     map[string]cachedToken{},
		dates:      map[string]time.Time{},
	}
}

// repository is an image repository on a supported registry.
type repository struct {
	domain string
	path   string
	ep     endpoint
}

func (c *Client) resolve(image string) (repository, error) {
	domain, path, err := parseImage(image)
	if err != nil {
		return repository{}, err
	}
	ep, ok := c.endpoints[domain]
	if !ok {
		return repository{}, fmt.Errorf("%w: %s", ErrUnsupportedRegistry, domain)
	}
	return repository{domain: domain, path: path, ep: ep}, nil
}

// ListTags returns all tags of image, in no meaningful order.
//
// Images on other registries return ErrUnsupportedRegistry; missing and private
// repositories return ErrNotAccessible.
func (c *Client) ListTags(ctx context.Context, image string) ([]string, error) {
	repo, err := c.resolve(image)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	token, err := c.token(ctx, repo)
	if err != nil {
		return nil, err
	}

	pageURL, err := url.Parse(fmt.Sprintf("%s/v2/%s/tags/list?n=%d", repo.ep.baseURL, repo.path, tagPageSize))
	if err != nil {
		return nil, fmt.Errorf("building tags URL: %w", err)
	}

	var tags []string
	for range maxPages {
		var page struct {
			Tags []string `json:"tags"`
		}
		header, err := c.getJSON(ctx, pageURL.String(), token, "", &page)
		if err != nil {
			return nil, fmt.Errorf("listing tags on %s: %w", repo.domain, err)
		}
		tags = append(tags, page.Tags...)

		next, err := nextPage(pageURL, header)
		if err != nil {
			return nil, fmt.Errorf("listing tags on %s: %w", repo.domain, err)
		}
		if next == nil {
			return tags, nil
		}
		pageURL = next
	}
	return nil, fmt.Errorf("listing tags on %s: more than %d pages", repo.domain, maxPages)
}

// Inspect returns the digest and creation date of the image that ref, a tag or a
// digest, refers to in image's repository.
//
// The digest is resolved with a HEAD request, which does not count against Docker
// Hub's pull quota. Reading the creation date does, so it is cached by digest and
// skipped with ErrQuotaReserve, but with the digest filled in, once the remaining
// quota reaches quotaReserve. A creation date that is missing or implausibly old is
// returned as the zero time.
func (c *Client) Inspect(ctx context.Context, image, ref string) (ImageInfo, error) {
	repo, err := c.resolve(image)
	if err != nil {
		return ImageInfo{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	token, err := c.token(ctx, repo)
	if err != nil {
		return ImageInfo{}, err
	}
	manifestURL := func(ref string) string {
		return fmt.Sprintf("%s/v2/%s/manifests/%s", repo.ep.baseURL, repo.path, ref)
	}

	resp, err := c.send(ctx, http.MethodHead, manifestURL(ref), token, manifestTypes)
	if err != nil {
		return ImageInfo{}, fmt.Errorf("resolving %s:%s: %w", image, ref, err)
	}
	resp.Body.Close()
	info := ImageInfo{Digest: resp.Header.Get("Docker-Content-Digest")}
	if info.Digest == "" {
		return ImageInfo{}, fmt.Errorf("resolving %s:%s: registry returned no digest", image, ref)
	}

	if created, ok := c.cachedDate(info.Digest); ok {
		info.Created = created
		return info, nil
	}
	if remaining, ok := remainingQuota(resp.Header); ok && remaining <= quotaReserve {
		return info, fmt.Errorf("%w on %s (%d pulls left)", ErrQuotaReserve, repo.domain, remaining)
	}

	created, err := c.fetchCreated(ctx, manifestURL, repo, token, info.Digest)
	if err != nil {
		return info, fmt.Errorf("reading creation date of %s@%s: %w", image, info.Digest, err)
	}
	if created.Before(minPlausibleCreated) {
		created = time.Time{}
	}
	c.storeDate(info.Digest, created)
	info.Created = created
	return info, nil
}

// fetchCreated reads the creation date from the image config, choosing c.platform
// from a manifest list.
func (c *Client) fetchCreated(ctx context.Context, manifestURL func(string) string, repo repository, token, digest string) (time.Time, error) {
	type manifest struct {
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
			} `json:"platform"`
		} `json:"manifests"`
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	var m manifest
	if _, err := c.getJSON(ctx, manifestURL(digest), token, manifestTypes, &m); err != nil {
		return time.Time{}, err
	}
	if len(m.Manifests) > 0 {
		chosen := ""
		for _, entry := range m.Manifests {
			platform := entry.Platform.OS + "/" + entry.Platform.Architecture
			if platform == c.platform {
				chosen = entry.Digest
				break
			}
			// Attestations are listed with the platform unknown/unknown.
			if chosen == "" && entry.Platform.OS != "unknown" {
				chosen = entry.Digest
			}
		}
		if chosen == "" {
			return time.Time{}, errors.New("manifest list contains no image")
		}
		m = manifest{}
		if _, err := c.getJSON(ctx, manifestURL(chosen), token, manifestTypes, &m); err != nil {
			return time.Time{}, err
		}
	}
	if m.Config.Digest == "" {
		return time.Time{}, errors.New("manifest has no config")
	}

	var config struct {
		Created time.Time `json:"created"`
	}
	blobURL := fmt.Sprintf("%s/v2/%s/blobs/%s", repo.ep.baseURL, repo.path, m.Config.Digest)
	if _, err := c.getJSON(ctx, blobURL, token, "", &config); err != nil {
		return time.Time{}, err
	}
	return config.Created, nil
}

func (c *Client) cachedDate(digest string) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	created, ok := c.dates[digest]
	return created, ok
}

func (c *Client) storeDate(digest string, created time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.dates) >= maxCachedDates {
		clear(c.dates)
	}
	c.dates[digest] = created
}

// remainingQuota parses Docker Hub's "ratelimit-remaining: 89;w=3600" header.
// Registries without a pull quota, and images exempt from it, send none.
func remainingQuota(header http.Header) (int, bool) {
	value, _, _ := strings.Cut(header.Get("Ratelimit-Remaining"), ";")
	remaining, err := strconv.Atoi(strings.TrimSpace(value))
	return remaining, err == nil
}

// token returns an anonymous pull token for repo, reusing it until shortly before it expires.
func (c *Client) token(ctx context.Context, repo repository) (string, error) {
	key := repo.ep.tokenURL + " " + repo.path
	c.mu.Lock()
	cached, ok := c.tokens[key]
	c.mu.Unlock()
	if ok && c.now().Before(cached.expires) {
		return cached.token, nil
	}

	query := url.Values{"service": {repo.ep.service}, "scope": {"repository:" + repo.path + ":pull"}}
	var parsed struct {
		Token     string `json:"token"`
		ExpiresIn int    `json:"expires_in"`
	}
	if _, err := c.getJSON(ctx, repo.ep.tokenURL+"?"+query.Encode(), "", "", &parsed); err != nil {
		return "", fmt.Errorf("authenticating with %s: %w", repo.domain, err)
	}
	if parsed.Token == "" {
		return "", fmt.Errorf("authenticating with %s: response contains no token", repo.domain)
	}
	lifetime := defaultTokenLifetime
	if parsed.ExpiresIn > 0 {
		lifetime = time.Duration(parsed.ExpiresIn) * time.Second
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.tokens) >= maxCachedDates {
		clear(c.tokens)
	}
	c.tokens[key] = cachedToken{token: parsed.Token, expires: c.now().Add(lifetime - tokenExpiryMargin)}
	return parsed.Token, nil
}

// getJSON fetches rawURL, decodes the body into out and returns the response headers.
func (c *Client) getJSON(ctx context.Context, rawURL, token, accept string, out any) (http.Header, error) {
	resp, err := c.send(ctx, http.MethodGet, rawURL, token, accept)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodySize)).Decode(out); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return resp.Header, nil
}

// send performs a request and returns the response if its status is 200 OK.
func (c *Client) send(ctx context.Context, method, rawURL, token, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := c.doWithRetry(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, fmt.Errorf("%w (status %d)", ErrNotAccessible, resp.StatusCode)
	case http.StatusTooManyRequests:
		return nil, errors.New("rate limited")
	default:
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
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
