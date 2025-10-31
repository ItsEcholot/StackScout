package main

import (
	"context"
	"fmt"
	"log"
	"os/signal"
	"syscall"
	"time"

	"stackscout/internal/config"
	"stackscout/internal/docker"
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

	log.Printf("starting StackScout polling every %s", cfg.PollInterval)

	// Immediate first run
	if err := runOnce(cfg, infClient); err != nil {
		log.Printf("run failed: %v", err)
	}

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("received shutdown signal, exiting")
			return
		case <-ticker.C:
			if err := runOnce(cfg, infClient); err != nil {
				log.Printf("run failed: %v", err)
			}
		}
	}
}

// Performs a single scan of workloads and writes the report to influx.
func runOnce(cfg config.Config, infClient *influx.Client) error {
	workloads, err := docker.ListWorkloads(cfg)
	if err != nil {
		return fmt.Errorf("unable to list workloads: %w", err)
	}

	client := registry.NewDockerHubClient(registry.DockerHubOptions{})

	var entries []report.Entry
	for _, w := range workloads {
		image := w.Image
		currentTag := w.Tag
		latestTags, err := client.GetNewTags(image, currentTag)
		if err != nil {
			log.Printf("registry lookup failed for %s: %v", image, err)
			continue
		}
		fmt.Printf("Workload (%s): %s, Image: %s, Current Tag: %s, Latest Tags: %v\n", w.Kind, w.Name, image, currentTag, latestTags)

		matchingTags := version.GetMatchingTags(currentTag, latestTags)
		updateAvailable := len(matchingTags) > 0
		entries = append(entries, report.Entry{
			Service:         w.Name,
			Image:           image,
			CurrentTag:      currentTag,
			LatestTags:      matchingTags,
			UpdateAvailable: updateAvailable,
		})
	}

	out := report.Report{GeneratedAt: time.Now(), Entries: entries}
	if err := infClient.WriteReport(out); err != nil {
		return fmt.Errorf("failed writing report to influx: %w", err)
	}
	return nil
}
