package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"stackscout/internal/config"
	"stackscout/internal/registry"
	"stackscout/internal/report"
	"stackscout/internal/swarm"
	"stackscout/internal/version"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	services, err := swarm.ListServices(cfg)
	if err != nil {
		log.Fatalf("unable to list services: %v", err)
	}

	client := registry.NewDockerHubClient(registry.DockerHubOptions{})

	var entries []report.Entry
	for _, s := range services {
		image := s.Image
		currentTag := s.Tag
		latestTags, err := client.GetNewTags(image, currentTag)
		if err != nil {
			log.Printf("registry lookup failed for %s: %v", image, err)
			continue
		}
		fmt.Printf("Service: %s, Image: %s, Current Tag: %s, Latest Tags: %v\n", s.Name, image, currentTag, latestTags)

		matchingTags := version.GetMatchingTags(currentTag, latestTags)

		fmt.Printf("Matching tags %v\n", matchingTags)

		// updateAvailable := version.IsUpdateAvailable(currentTag, latest)
		// entries = append(entries, report.Entry{
		// 	Service:         s.Name,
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
