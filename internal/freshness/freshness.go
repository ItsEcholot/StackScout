// Package freshness rejects upgrade candidates that were built before the deployed
// image. Registries keep the tags of abandoned version lines, and a tag with a higher
// version number is no upgrade if it is older than what is running.
package freshness

import (
	"context"
	"errors"
	"log"
	"time"

	"stackscout/internal/docker"
	"stackscout/internal/registry"
)

// Registry looks up the digest and creation date of an image tag or digest.
type Registry interface {
	Inspect(ctx context.Context, image, ref string) (registry.ImageInfo, error)
}

// Checker decides whether candidate tags are newer than the deployed image. Lookups
// are remembered for its lifetime, so use one Checker per scan: tags move over time.
type Checker struct {
	reg     Registry
	lookups map[string]lookup // by image and ref
}

type lookup struct {
	info registry.ImageInfo
	err  error
}

// New returns a Checker for one scan.
func New(reg Registry) *Checker {
	return &Checker{reg: reg, lookups: map[string]lookup{}}
}

// Acceptor returns a function reporting whether a candidate tag of w's image may be
// offered as an upgrade. A candidate is rejected if it is the deployed image itself,
// or if it was built before the deployed image. When either date is unknown the
// candidate is accepted: the check only ever removes candidates it has evidence against.
//
// Nothing is looked up until the returned function is first called.
func (c *Checker) Acceptor(ctx context.Context, w docker.Workload) func(tag string) bool {
	current, resolved := w.Created, false
	return func(tag string) bool {
		if !resolved {
			resolved = true
			if current.IsZero() && w.Digest != "" {
				current = c.inspect(ctx, w.Image, w.Digest).info.Created
			}
		}
		if current.IsZero() {
			// Without the deployed image's date there is nothing to compare against,
			// so spare the lookup.
			return true
		}

		res := c.inspect(ctx, w.Image, tag)
		if res.info.Digest != "" && res.info.Digest == w.Digest {
			log.Printf("%s %s: ignoring %s:%s, it is the deployed image", w.Kind, w.Name, w.Image, tag)
			return false
		}
		if res.info.Created.IsZero() || !res.info.Created.Before(current) {
			return true
		}
		log.Printf("%s %s: ignoring %s:%s, built %s before the deployed image (%s)",
			w.Kind, w.Name, w.Image, tag, res.info.Created.Format(time.DateOnly), current.Format(time.DateOnly))
		return false
	}
}

func (c *Checker) inspect(ctx context.Context, image, ref string) lookup {
	key := image + "@" + ref
	if res, ok := c.lookups[key]; ok {
		return res
	}
	var res lookup
	res.info, res.err = c.reg.Inspect(ctx, image, ref)
	if res.err != nil && !errors.Is(res.err, context.Canceled) {
		log.Printf("build date check skipped for %s:%s: %v", image, ref, res.err)
	}
	c.lookups[key] = res
	return res
}
