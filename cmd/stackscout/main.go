package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/signal"
	"syscall"
	"time"

	"stackscout/internal/config"
	"stackscout/internal/docker"
	"stackscout/internal/freshness"
	"stackscout/internal/influx"
	"stackscout/internal/registry"
	"stackscout/internal/report"
	"stackscout/internal/version"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	infClient, err := influx.New(cfg)
	if err != nil {
		log.Fatalf("failed to init influx client: %v", err)
	}
	defer infClient.Close()

	// Signal handling for graceful shutdown
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	regClient := registry.NewClient(nil)

	log.Printf("starting StackScout polling every %s", cfg.PollInterval)

	// Immediate first run
	run(ctx, cfg, regClient, infClient)

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("received shutdown signal, exiting")
			return
		case <-ticker.C:
			run(ctx, cfg, regClient, infClient)
		}
	}
}

// run performs a scan and logs the outcome. A run aborted by shutdown is not a failure.
func run(ctx context.Context, cfg config.Config, regClient *registry.Client, infClient *influx.Client) {
	if err := runOnce(ctx, cfg, regClient, infClient); err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("run failed: %v", err)
	}
}

// runOnce performs a single scan of workloads and writes the report to influx.
func runOnce(ctx context.Context, cfg config.Config, regClient *registry.Client, infClient *influx.Client) error {
	workloads, err := docker.ListWorkloads(ctx, cfg)
	if err != nil {
		return fmt.Errorf("unable to list workloads: %w", err)
	}

	// Workloads sharing an image share one lookup, including a failed one.
	type lookup struct {
		tags []string
		err  error
	}
	lookups := map[string]lookup{}
	checker := freshness.New(regClient)

	entries := make([]report.Entry, 0, len(workloads))
	for _, w := range workloads {
		if err := ctx.Err(); err != nil {
			return err
		}
		if w.Tag == "" {
			log.Printf("skipping %s %s: image %s has no tag to compare", w.Kind, w.Name, w.Image)
			continue
		}
		found, ok := lookups[w.Image]
		if !ok {
			found.tags, found.err = regClient.ListTags(ctx, w.Image)
			lookups[w.Image] = found
		}
		if err := found.err; err != nil {
			if errors.Is(err, registry.ErrUnsupportedRegistry) {
				log.Printf("skipping %s %s: %v", w.Kind, w.Name, err)
			} else {
				log.Printf("skipping %s %s: registry lookup failed for %s: %v", w.Kind, w.Name, w.Image, err)
			}
			continue
		}

		matchingTags := version.SelectUpgrades(w.Tag, found.tags, checker.Acceptor(ctx, w))
		log.Printf("%s %s: image=%s current=%s candidates=%v", w.Kind, w.Name, w.Image, w.Tag, matchingTags)
		entries = append(entries, report.Entry{
			Service:         w.Name,
			Image:           w.Image,
			CurrentTag:      w.Tag,
			LatestTags:      matchingTags,
			UpdateAvailable: len(matchingTags) > 0,
		})
	}

	out := report.Report{GeneratedAt: time.Now(), Entries: entries}
	writeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := infClient.WriteReport(writeCtx, out); err != nil {
		return fmt.Errorf("failed writing report to influx: %w", err)
	}
	log.Printf("wrote %d entries to influx", len(entries))
	return nil
}
