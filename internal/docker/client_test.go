package docker

import (
	"errors"
	"testing"

	"github.com/docker/docker/api/types"
	dockerswarm "github.com/docker/docker/api/types/swarm"
)

func TestSplitImage(t *testing.T) {
	cases := []struct {
		ref   string
		image string
		tag   string
	}{
		{ref: "nginx:1.27.0", image: "nginx", tag: "1.27.0"},
		{ref: "nginx", image: "nginx", tag: ""},
		{ref: "docker.io/library/nginx:alpine", image: "nginx", tag: "alpine"},
		{ref: "ghcr.io/itsecholot/stackscout:latest", image: "ghcr.io/itsecholot/stackscout", tag: "latest"},
		{ref: "itsecholot/stackscout:1.2.3", image: "itsecholot/stackscout", tag: "1.2.3"},
		{ref: "registry.example.com:5000/team/app:2.0", image: "registry.example.com:5000/team/app", tag: "2.0"},
		// Swarm pins images by digest; the tag must still be recovered.
		{ref: "nginx:1.27.0@sha256:0000000000000000000000000000000000000000000000000000000000000000", image: "nginx", tag: "1.27.0"},
		// Digest only references have no tag to compare against.
		{ref: "nginx@sha256:0000000000000000000000000000000000000000000000000000000000000000", image: "nginx", tag: ""},
		// A bare image ID is not a repository named "sha256".
		{ref: "sha256:0000000000000000000000000000000000000000000000000000000000000000", image: "sha256:0000000000000000000000000000000000000000000000000000000000000000", tag: ""},
		// Unparseable reference: fall back to splitting on the last colon.
		{ref: "NOT A REF:7", image: "NOT A REF", tag: "7"},
	}
	for _, tc := range cases {
		t.Run(tc.ref, func(t *testing.T) {
			image, tag := splitImage(tc.ref)
			if image != tc.image || tag != tc.tag {
				t.Errorf("splitImage(%q) = %q, %q; want %q, %q", tc.ref, image, tag, tc.image, tc.tag)
			}
		})
	}
}

func TestParseExclude(t *testing.T) {
	got := parseExclude(" traefik , ,helper, ")
	if len(got) != 2 {
		t.Fatalf("parseExclude returned %d entries: %v", len(got), got)
	}
	for _, want := range []string{"traefik", "helper"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if len(parseExclude("")) != 0 {
		t.Error("empty exclude list should yield no entries")
	}
}

func TestConvertServices(t *testing.T) {
	var pluginService dockerswarm.Service // no ContainerSpec, must not panic
	pluginService.ID = "id-plugin"
	pluginService.Spec.Name = "plugin-svc"

	src := []dockerswarm.Service{
		newService("svc-a", "nginx:1.27.0"),
		newService("svc-skip", "redis:7"),
		pluginService,
	}
	got := convertServices(src, parseExclude("svc-skip"))
	if len(got) != 1 {
		t.Fatalf("got %d workloads, want 1: %v", len(got), got)
	}
	want := Workload{Kind: "service", ID: "id-svc-a", Name: "svc-a", Image: "nginx", Tag: "1.27.0"}
	if got[0] != want {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
}

func TestConvertContainers(t *testing.T) {
	src := []types.Container{
		{ID: "c1", Names: []string{"/app", "/app-alias"}, Image: "itsecholot/stackscout:1.2.3"},
		{ID: "c2", Names: []string{"/helper"}, Image: "redis:7"},
		{ID: "c3", Image: "nginx:alpine"}, // container without a name
	}
	got := convertContainers(src, parseExclude("helper"))
	if len(got) != 2 {
		t.Fatalf("got %d workloads, want 2: %v", len(got), got)
	}
	want := Workload{Kind: "container", ID: "c1", Name: "app", Image: "itsecholot/stackscout", Tag: "1.2.3"}
	if got[0] != want {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
	if got[1].Name != "" || got[1].Image != "nginx" {
		t.Errorf("unexpected workload for unnamed container: %+v", got[1])
	}
}

func TestRestoreImageRefs(t *testing.T) {
	containers := []types.Container{
		{ID: "named", Image: "redis:7"},
		{ID: "moved", Image: "sha256:abc"},
		{ID: "gone", Image: "sha256:def"},
	}
	restoreImageRefs(containers, func(id string) (string, error) {
		switch id {
		case "moved":
			return "nginx:1.27", nil
		case "gone":
			return "", errors.New("no such container")
		}
		t.Errorf("unexpected inspect of %q", id)
		return "", nil
	})
	for i, want := range []string{"redis:7", "nginx:1.27", "sha256:def"} {
		if got := containers[i].Image; got != want {
			t.Errorf("container %s image = %q, want %q", containers[i].ID, got, want)
		}
	}
}

func newService(name, image string) dockerswarm.Service {
	var s dockerswarm.Service
	s.ID = "id-" + name
	s.Spec.Name = name
	s.Spec.TaskTemplate.ContainerSpec = &dockerswarm.ContainerSpec{Image: image}
	return s
}
