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

// fakeRegistry serves a multi platform image "library/app" whose tag "1.0" points
// to a manifest list, and counts the requests it receives.
type fakeRegistry struct {
	t           *testing.T
	created     string // creation date in the image config
	remaining   string // ratelimit-remaining header value; empty for none
	tokens      int
	heads       int
	manifestGET int
	blobGET     int
}

const (
	listDigest   = "sha256:1111"
	amd64Digest  = "sha256:2222"
	arm64Digest  = "sha256:3333"
	attestDigest = "sha256:4444"
)

func (f *fakeRegistry) client() *Client {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokens++
		fmt.Fprint(w, `{"token":"secret","expires_in":300}`)
	})
	mux.HandleFunc("/v2/library/app/manifests/", func(w http.ResponseWriter, r *http.Request) {
		if f.remaining != "" {
			w.Header().Set("Ratelimit-Remaining", f.remaining)
		}
		ref := r.URL.Path[len("/v2/library/app/manifests/"):]
		if r.Method == http.MethodHead {
			f.heads++
			if ref != "1.0" && ref != listDigest {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Docker-Content-Digest", listDigest)
			return
		}
		f.manifestGET++
		switch ref {
		case listDigest:
			fmt.Fprintf(w, `{"manifests":[
				{"digest":%q,"platform":{"os":"unknown","architecture":"unknown"}},
				{"digest":%q,"platform":{"os":"linux","architecture":"arm64"}},
				{"digest":%q,"platform":{"os":"linux","architecture":"amd64"}}]}`,
				attestDigest, arm64Digest, amd64Digest)
		case amd64Digest:
			fmt.Fprint(w, `{"config":{"digest":"sha256:c-amd64"}}`)
		case arm64Digest:
			fmt.Fprint(w, `{"config":{"digest":"sha256:c-arm64"}}`)
		default:
			f.t.Errorf("unexpected manifest request %q", ref)
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/v2/library/app/blobs/", func(w http.ResponseWriter, r *http.Request) {
		f.blobGET++
		if got := r.URL.Path; got != "/v2/library/app/blobs/sha256:c-amd64" {
			f.t.Errorf("read config %q, want the amd64 one", got)
		}
		fmt.Fprintf(w, `{"created":%q,"architecture":"amd64"}`, f.created)
	})
	srv := httptest.NewServer(mux)
	f.t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.platform = "linux/amd64"
	c.endpoints = map[string]endpoint{"docker.io": {baseURL: srv.URL, tokenURL: srv.URL + "/token"}}
	return c
}

func TestInspectReadsCreationDateOnce(t *testing.T) {
	f := &fakeRegistry{t: t, created: "2026-12-20T06:44:41.99Z", remaining: "89;w=3600"}
	c := f.client()
	want := ImageInfo{Digest: listDigest, Created: time.Date(2026, 12, 20, 6, 44, 41, 990000000, time.UTC)}

	for i := range 3 {
		got, err := c.Inspect(context.Background(), "app", "1.0")
		if err != nil {
			t.Fatalf("lookup %d: unexpected error: %v", i, err)
		}
		if got.Digest != want.Digest || !got.Created.Equal(want.Created) {
			t.Errorf("lookup %d: Inspect = %+v, want %+v", i, got, want)
		}
	}
	// Only the first lookup reads the manifests; later ones need just the free HEAD.
	if f.manifestGET != 2 || f.blobGET != 1 || f.heads != 3 {
		t.Errorf("requests: %d HEAD, %d manifest GET, %d blob GET; want 3, 2, 1", f.heads, f.manifestGET, f.blobGET)
	}
	if f.tokens != 1 {
		t.Errorf("fetched %d tokens, want 1", f.tokens)
	}
}

func TestInspectByDigest(t *testing.T) {
	f := &fakeRegistry{t: t, created: "2026-12-20T00:00:00Z"}
	got, err := f.client().Inspect(context.Background(), "app", listDigest)
	if err != nil || got.Digest != listDigest || got.Created.IsZero() {
		t.Errorf("Inspect = %+v, %v; want digest and date", got, err)
	}
}

func TestInspectKeepsQuotaReserve(t *testing.T) {
	f := &fakeRegistry{t: t, created: "2026-12-20T00:00:00Z", remaining: fmt.Sprintf("%d;w=3600", quotaReserve)}
	got, err := f.client().Inspect(context.Background(), "app", "1.0")
	if !errors.Is(err, ErrQuotaReserve) {
		t.Fatalf("error = %v, want ErrQuotaReserve", err)
	}
	if got.Digest != listDigest || !got.Created.IsZero() {
		t.Errorf("Inspect = %+v, want only the digest", got)
	}
	if f.manifestGET != 0 || f.blobGET != 0 {
		t.Errorf("made %d manifest and %d blob requests despite the reserve", f.manifestGET, f.blobGET)
	}
}

func TestInspectIgnoresImplausibleDate(t *testing.T) {
	f := &fakeRegistry{t: t, created: "1970-01-01T00:00:00Z"}
	c := f.client()
	for range 2 {
		got, err := c.Inspect(context.Background(), "app", "1.0")
		if err != nil || !got.Created.IsZero() {
			t.Errorf("Inspect = %+v, %v; want zero date", got, err)
		}
	}
	if f.blobGET != 1 {
		t.Errorf("read the config %d times, want the unknown date cached too", f.blobGET)
	}
}

func TestInspectMissingTag(t *testing.T) {
	f := &fakeRegistry{t: t}
	if _, err := f.client().Inspect(context.Background(), "app", "9.9"); !errors.Is(err, ErrNotAccessible) {
		t.Errorf("error = %v, want ErrNotAccessible", err)
	}
}

func TestTokenIsRenewedAfterExpiry(t *testing.T) {
	f := &fakeRegistry{t: t, created: "2026-12-20T00:00:00Z"}
	c := f.client()
	now := time.Now()
	c.now = func() time.Time { return now }
	for range 2 {
		if _, err := c.Inspect(context.Background(), "app", "1.0"); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(300 * time.Second)
	if _, err := c.Inspect(context.Background(), "app", "1.0"); err != nil {
		t.Fatal(err)
	}
	if f.tokens != 2 {
		t.Errorf("fetched %d tokens, want 2", f.tokens)
	}
}

func TestRemainingQuota(t *testing.T) {
	cases := map[string]int{"89;w=3600": 89, "0": 0, " 5 ;w=60": 5}
	for value, want := range cases {
		h := http.Header{}
		h.Set("Ratelimit-Remaining", value)
		if got, ok := remainingQuota(h); !ok || got != want {
			t.Errorf("remainingQuota(%q) = %d, %v; want %d", value, got, ok, want)
		}
	}
	if _, ok := remainingQuota(http.Header{}); ok {
		t.Error("missing header should be unknown")
	}
}
