package docker

import (
	"errors"
	"testing"
	"time"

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
	want := Workload{Kind: "service", ID: "id-svc-a", Name: "svc-a", Image: "nginx", Tag: "1.27.0", localRef: "nginx:1.27.0"}
	if got[0] != want {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
}

func TestConvertContainers(t *testing.T) {
	src := []types.Container{
		{ID: "c1", Names: []string{"/app", "/app-alias"}, Image: "itsecholot/stackscout:1.2.3", ImageID: "sha256:aaa"},
		{ID: "c2", Names: []string{"/helper"}, Image: "redis:7"},
		{ID: "c3", Image: "nginx:alpine"}, // container without a name
	}
	got := convertContainers(src, parseExclude("helper"))
	if len(got) != 2 {
		t.Fatalf("got %d workloads, want 2: %v", len(got), got)
	}
	want := Workload{Kind: "container", ID: "c1", Name: "app", Image: "itsecholot/stackscout", Tag: "1.2.3", localRef: "sha256:aaa"}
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

func TestConvertServicesKeepsPinnedDigest(t *testing.T) {
	const digest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	got := convertServices([]dockerswarm.Service{newService("svc", "nginx:1.27.0@"+digest)}, nil)
	if len(got) != 1 || got[0].Digest != digest {
		t.Errorf("convertServices = %+v, want digest %s", got, digest)
	}
}

func TestDescribeImages(t *testing.T) {
	const (
		pinned = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		pulled = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
		other  = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	)
	workloads := []Workload{
		{Name: "a", Image: "nginx", localRef: "sha256:img"},
		{Name: "b", Image: "nginx", localRef: "sha256:img"}, // same image: inspected once
		{Name: "svc", Image: "redis", Digest: pinned, localRef: "redis:7@" + pinned},
		{Name: "remote", Image: "traefik", localRef: "traefik:v3"},
	}
	inspected := map[string]int{}
	describeImages(workloads, func(ref string) (types.ImageInspect, error) {
		inspected[ref]++
		switch ref {
		case "sha256:img":
			return types.ImageInspect{
				Created:     "2026-12-20T06:44:41.99Z",
				RepoDigests: []string{"ghcr.io/x/nginx@" + other, "nginx@" + pulled},
			}, nil
		case "redis:7@" + pinned:
			return types.ImageInspect{Created: "2026-01-02T00:00:00Z", RepoDigests: []string{"redis@" + other}}, nil
		}
		return types.ImageInspect{}, errors.New("no such image")
	})

	if inspected["sha256:img"] != 1 {
		t.Errorf("inspected shared image %d times, want 1", inspected["sha256:img"])
	}
	wantCreated := time.Date(2026, 12, 20, 6, 44, 41, 990000000, time.UTC)
	for _, w := range workloads[:2] {
		if w.Digest != pulled || !w.Created.Equal(wantCreated) {
			t.Errorf("%s: digest %q created %v; want %q, %v", w.Name, w.Digest, w.Created, pulled, wantCreated)
		}
	}
	if w := workloads[2]; w.Digest != pinned || w.Created.IsZero() {
		t.Errorf("svc: digest %q created %v; want pinned digest kept and a date", w.Digest, w.Created)
	}
	if w := workloads[3]; w.Digest != "" || !w.Created.IsZero() {
		t.Errorf("remote: got digest %q created %v, want neither", w.Digest, w.Created)
	}
}

func newService(name, image string) dockerswarm.Service {
	var s dockerswarm.Service
	s.ID = "id-" + name
	s.Spec.Name = name
	s.Spec.TaskTemplate.ContainerSpec = &dockerswarm.ContainerSpec{Image: image}
	return s
}
