package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestParseImage(t *testing.T) {
	cases := []struct {
		image     string
		namespace string
		repo      string
		wantErr   error
	}{
		{image: "nginx", namespace: "library", repo: "nginx"},
		{image: "itsecholot/stackscout", namespace: "itsecholot", repo: "stackscout"},
		{image: "docker.io/library/nginx", namespace: "library", repo: "nginx"},
		{image: "index.docker.io/itsecholot/stackscout", namespace: "itsecholot", repo: "stackscout"},
		{image: "docker.io/nginx", namespace: "library", repo: "nginx"},
		{image: "ghcr.io/itsecholot/stackscout", wantErr: ErrUnsupportedRegistry},
		{image: "quay.io/prometheus/node-exporter", wantErr: ErrUnsupportedRegistry},
		{image: "registry.example.com:5000/team/app", wantErr: ErrUnsupportedRegistry},
		{image: "localhost/app", wantErr: ErrUnsupportedRegistry},
		{image: "gitlab.example.com/group/sub/app", wantErr: ErrUnsupportedRegistry},
		{image: "a/b/c", wantErr: ErrUnsupportedRegistry},
		{image: "", wantErr: errors.New("empty")},
	}
	for _, tc := range cases {
		t.Run(tc.image, func(t *testing.T) {
			ns, repo, err := parseImage(tc.image)
			if tc.wantErr != nil {
				if err == nil {
					t.Fatalf("parseImage(%q) = %q/%q, want error", tc.image, ns, repo)
				}
				if errors.Is(tc.wantErr, ErrUnsupportedRegistry) && !errors.Is(err, ErrUnsupportedRegistry) {
					t.Fatalf("parseImage(%q) error = %v, want ErrUnsupportedRegistry", tc.image, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseImage(%q) unexpected error: %v", tc.image, err)
			}
			if ns != tc.namespace || repo != tc.repo {
				t.Errorf("parseImage(%q) = %q/%q, want %q/%q", tc.image, ns, repo, tc.namespace, tc.repo)
			}
		})
	}
}

func TestGetNewTagsStopsAtCurrentTag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Path; got != "/v2/repositories/library/nginx/tags" {
			t.Errorf("unexpected path %q", got)
		}
		fmt.Fprint(w, `{"results":[{"name":"1.2.3"},{"name":"1.2.2"},{"name":"1.2.1"}],"next":""}`)
	}))
	defer srv.Close()

	c := NewDockerHubClient(DockerHubOptions{BaseURL: srv.URL + "/v2"})
	got, err := c.GetNewTags(context.Background(), "nginx", "1.2.2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"1.2.3"}; !slices.Equal(got, want) {
		t.Errorf("GetNewTags = %v, want %v", got, want)
	}
}

func TestGetNewTagsUpToDateIsNotAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[{"name":"1.2.3"}],"next":""}`)
	}))
	defer srv.Close()

	c := NewDockerHubClient(DockerHubOptions{BaseURL: srv.URL + "/v2"})
	got, err := c.GetNewTags(context.Background(), "nginx", "1.2.3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("GetNewTags = %v, want no tags", got)
	}
}

func TestGetNewTagsFollowsPagesAndRespectsCap(t *testing.T) {
	var requests int
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		// Every page points at a next page and never contains the current tag.
		fmt.Fprintf(w, `{"results":[{"name":"9.9.%d"}],"next":%q}`, requests, srv.URL+"/v2/next")
	}))
	defer srv.Close()

	c := NewDockerHubClient(DockerHubOptions{BaseURL: srv.URL + "/v2"})
	got, err := c.GetNewTags(context.Background(), "nginx", "not-present")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requests != maxPages {
		t.Errorf("fetched %d pages, want %d", requests, maxPages)
	}
	if len(got) != maxPages {
		t.Errorf("GetNewTags returned %d tags, want %d", len(got), maxPages)
	}
}

func TestGetNewTagsMissingRepository(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := NewDockerHubClient(DockerHubOptions{BaseURL: srv.URL + "/v2"})
	got, err := c.GetNewTags(context.Background(), "nginx", "1.2.3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Errorf("GetNewTags = %v, want nil", got)
	}
}

func TestGetNewTagsServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewDockerHubClient(DockerHubOptions{BaseURL: srv.URL + "/v2"})
	if _, err := c.GetNewTags(context.Background(), "nginx", "1.2.3"); err == nil {
		t.Error("expected an error for a 500 response")
	}
}

func TestGetNewTagsEmptyCurrentTag(t *testing.T) {
	c := NewDockerHubClient(DockerHubOptions{BaseURL: "http://127.0.0.1:0/v2"})
	if _, err := c.GetNewTags(context.Background(), "nginx", ""); err == nil {
		t.Error("expected an error when the current tag is unknown")
	}
}
