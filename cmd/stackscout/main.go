package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"stackscout/internal/config"
	"stackscout/internal/docker"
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

		fmt.Printf("Matching tags %v\n", matchingTags)

		// updateAvailable := version.IsUpdateAvailable(currentTag, latest)
		// entries = append(entries, report.Entry{
		// 	Service:         w.Name,
		// 	Image:           image,
		// 	CurrentTag:      currentTag,
		// 	LatestTag:       latest,
		// 	UpdateAvailable: updateAvailable,
		// })
	}

	out := report.Report{GeneratedAt: time.Now(), Entries: entries}
	enc := json.NewEncoder(log.Writer())
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Println("failed to encode report:", err)
	}
}
