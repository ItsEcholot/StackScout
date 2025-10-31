package main

import (
	"encoding/json"
	"fmt"
	"log"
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

	workloads, err := docker.ListWorkloads(cfg)
	if err != nil {
		log.Fatalf("unable to list workloads: %v", err)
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

	infClient, err := influx.New(cfg)
	if err != nil {
		log.Fatalf("failed to init influx client: %v", err)
	}
	defer infClient.Close()
	if err := infClient.WriteReport(out); err != nil {
		log.Fatalf("failed writing report to influx: %v", err)
	}
	enc := json.NewEncoder(log.Writer())
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Println("failed to encode report:", err)
	}
}
