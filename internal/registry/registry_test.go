package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestParseImage(t *testing.T) {
	cases := []struct {
		image  string
		domain string
		repo   string
	}{
		{image: "nginx", domain: "docker.io", repo: "library/nginx"},
		{image: "itsecholot/stackscout", domain: "docker.io", repo: "itsecholot/stackscout"},
		{image: "docker.io/nginx", domain: "docker.io", repo: "library/nginx"},
		{image: "index.docker.io/itsecholot/stackscout", domain: "docker.io", repo: "itsecholot/stackscout"},
		{image: "registry-1.docker.io/nginx", domain: "docker.io", repo: "library/nginx"},
		{image: "ghcr.io/itsecholot/stackscout", domain: "ghcr.io", repo: "itsecholot/stackscout"},
		{image: "ghcr.io/org/team/app", domain: "ghcr.io", repo: "org/team/app"},
		{image: "registry.example.com:5000/team/app", domain: "registry.example.com:5000", repo: "team/app"},
	}
	for _, tc := range cases {
		t.Run(tc.image, func(t *testing.T) {
			domain, repo, err := parseImage(tc.image)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if domain != tc.domain || repo != tc.repo {
				t.Errorf("parseImage(%q) = %q, %q; want %q, %q", tc.image, domain, repo, tc.domain, tc.repo)
			}
		})
	}
	for _, image := range []string{"", "NOT A REF"} {
		if _, _, err := parseImage(image); err == nil {
			t.Errorf("parseImage(%q) should fail", image)
		}
	}
}

// newTestClient returns a client whose docker.io endpoint is a test server that
// issues the token "secret" and serves tag requests with the given handler.
func newTestClient(t *testing.T, tags http.HandlerFunc) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("scope"); got != "repository:library/nginx:pull" {
			t.Errorf("unexpected scope %q", got)
		}
		if got := r.URL.Query().Get("service"); got != "test" {
			t.Errorf("unexpected service %q", got)
		}
		fmt.Fprint(w, `{"token":"secret"}`)
	})
	mux.HandleFunc("/v2/library/nginx/tags/list", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("unexpected Authorization header %q", got)
		}
		tags(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.retryDelay = time.Millisecond
	c.endpoints = map[string]endpoint{
		"docker.io": {baseURL: srv.URL, tokenURL: srv.URL + "/token", service: "test"},
	}
	return c
}

func TestListTagsFollowsPages(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("last") == "" {
			w.Header().Set("Link", `</v2/library/nginx/tags/list?last=1.1&n=1000>; rel="next"`)
			fmt.Fprint(w, `{"tags":["1.0","1.1"]}`)
			return
		}
		fmt.Fprint(w, `{"tags":["1.2"]}`)
	})
	got, err := c.ListTags(context.Background(), "nginx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"1.0", "1.1", "1.2"}; !slices.Equal(got, want) {
		t.Errorf("ListTags = %v, want %v", got, want)
	}
}

func TestListTagsPageCapIsAnError(t *testing.T) {
	requests := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Link", `</v2/library/nginx/tags/list?last=x>; rel="next"`)
		fmt.Fprint(w, `{"tags":["1.0"]}`)
	})
	if got, err := c.ListTags(context.Background(), "nginx"); err == nil {
		t.Errorf("ListTags = %d tags, want an error instead of a partial result", len(got))
	}
	if requests != maxPages {
		t.Errorf("fetched %d pages, want %d", requests, maxPages)
	}
}

func TestListTagsRejectsForeignNextPage(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", `<http://other.invalid/v2/library/nginx/tags/list>; rel="next"`)
		fmt.Fprint(w, `{"tags":["1.0"]}`)
	})
	if _, err := c.ListTags(context.Background(), "nginx"); err == nil {
		t.Error("expected an error for a next page on another host")
	}
}

func TestListTagsRetriesWhenRateLimited(t *testing.T) {
	requests := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests < maxAttempts {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `{"tags":["1.0"]}`)
	})
	got, err := c.ListTags(context.Background(), "nginx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"1.0"}; !slices.Equal(got, want) {
		t.Errorf("ListTags = %v, want %v", got, want)
	}
}

func TestListTagsRetryStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	if _, err := c.ListTags(ctx, "nginx"); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestListTagsErrorStatus(t *testing.T) {
	cases := []struct {
		status        int
		notAccessible bool
	}{
		{status: http.StatusUnauthorized, notAccessible: true},
		{status: http.StatusForbidden, notAccessible: true},
		{status: http.StatusNotFound, notAccessible: true},
		{status: http.StatusTooManyRequests},
		{status: http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			})
			_, err := c.ListTags(context.Background(), "nginx")
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := errors.Is(err, ErrNotAccessible); got != tc.notAccessible {
				t.Errorf("errors.Is(%v, ErrNotAccessible) = %v, want %v", err, got, tc.notAccessible)
			}
		})
	}
}

// GHCR already refuses to issue a token for missing and private repositories.
func TestListTagsTokenDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c := NewClient(nil)
	c.endpoints = map[string]endpoint{"ghcr.io": {baseURL: srv.URL, tokenURL: srv.URL + "/token"}}
	if _, err := c.ListTags(context.Background(), "ghcr.io/a/b"); !errors.Is(err, ErrNotAccessible) {
		t.Errorf("error = %v, want ErrNotAccessible", err)
	}
}

func TestListTagsUnsupportedRegistry(t *testing.T) {
	c := NewClient(nil)
	for _, image := range []string{"quay.io/prometheus/node-exporter", "localhost/app"} {
		if _, err := c.ListTags(context.Background(), image); !errors.Is(err, ErrUnsupportedRegistry) {
			t.Errorf("ListTags(%q) error = %v, want ErrUnsupportedRegistry", image, err)
		}
	}
}
