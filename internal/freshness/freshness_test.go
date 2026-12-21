package freshness

import (
	"context"
	"errors"
	"testing"
	"time"

	"stackscout/internal/docker"
	"stackscout/internal/registry"
)

type fakeRegistry struct {
	images map[string]registry.ImageInfo // by ref
	errs   map[string]error
	calls  map[string]int
}

func (f *fakeRegistry) Inspect(_ context.Context, image, ref string) (registry.ImageInfo, error) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[ref]++
	return f.images[ref], f.errs[ref]
}

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func TestAcceptor(t *testing.T) {
	reg := &fakeRegistry{
		images: map[string]registry.ImageInfo{
			"newer":   {Digest: "sha256:new", Created: day(21)},
			"older":   {Digest: "sha256:old", Created: day(1)},
			"same":    {Digest: "sha256:running", Created: day(21)},
			"undated": {Digest: "sha256:undated"},
			"quota":   {Digest: "sha256:quota"},
		},
		errs: map[string]error{
			"missing": registry.ErrNotAccessible,
			"quota":   registry.ErrQuotaReserve,
		},
	}
	accept := New(reg).Acceptor(context.Background(), docker.Workload{Image: "app", Digest: "sha256:running", Created: day(20)})

	cases := map[string]bool{
		"newer":   true,
		"older":   false,
		"same":    false,
		"undated": true,
		"missing": true,
		"quota":   true,
	}
	for tag, want := range cases {
		if got := accept(tag); got != want {
			t.Errorf("accept(%q) = %v, want %v", tag, got, want)
		}
	}
	if reg.calls["sha256:running"] != 0 {
		t.Error("looked up the deployed image although its date was known locally")
	}
}

func TestAcceptorLooksUpDeployedImageByDigest(t *testing.T) {
	reg := &fakeRegistry{images: map[string]registry.ImageInfo{
		"sha256:running": {Digest: "sha256:running", Created: day(20)},
		"older":          {Digest: "sha256:old", Created: day(1)},
	}}
	checker := New(reg)
	w := docker.Workload{Image: "app", Digest: "sha256:running"}
	for range 2 { // a second workload with the same image reuses the lookups
		if checker.Acceptor(context.Background(), w)("older") {
			t.Error("accepted a candidate older than the deployed image")
		}
	}
	if reg.calls["sha256:running"] != 1 || reg.calls["older"] != 1 {
		t.Errorf("lookups = %v, want each ref once", reg.calls)
	}
}

func TestAcceptorWithoutDeployedDateMakesNoLookups(t *testing.T) {
	reg := &fakeRegistry{errs: map[string]error{"sha256:running": errors.New("boom")}}
	checker := New(reg)
	for _, w := range []docker.Workload{
		{Image: "app"},                           // nothing known
		{Image: "app", Digest: "sha256:running"}, // lookup fails
	} {
		if !checker.Acceptor(context.Background(), w)("1.2.3") {
			t.Errorf("%+v: rejected a candidate without evidence", w)
		}
	}
	if reg.calls["1.2.3"] != 0 {
		t.Errorf("looked up the candidate %d times, want none", reg.calls["1.2.3"])
	}
}

func TestAcceptorIsLazy(t *testing.T) {
	reg := &fakeRegistry{}
	New(reg).Acceptor(context.Background(), docker.Workload{Image: "app", Digest: "sha256:running"})
	if len(reg.calls) != 0 {
		t.Errorf("made lookups %v before any candidate was offered", reg.calls)
	}
}
