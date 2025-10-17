package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"stackscout/internal/config"
	"stackscout/internal/report"
	"stackscout/internal/registry"
	"stackscout/internal/swarm"
	"stackscout/internal/version"
)

func main() {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Printf("config load warning: %v (using defaults)", err)
		cfg = config.Default()
	}

	// Placeholder swarm service list
	services, err := swarm.ListServices(cfg)
	if err != nil {
		log.Fatalf("unable to list services: %v", err)
	}

	client := registry.NewDockerHubClient(registry.DockerHubOptions{})

	var entries []report.Entry
	for _, s := range services {
		image := s.Image
		currentTag := s.Tag
		latest, err := client.GetLatestTag(image)
		if err != nil {
			log.Printf("registry lookup failed for %s: %v", image, err)
			continue
		}
		updateAvailable := version.IsUpdateAvailable(currentTag, latest)
		entries = append(entries, report.Entry{
			Service:         s.Name,
			Image:           image,
			CurrentTag:      currentTag,
			LatestTag:       latest,
			UpdateAvailable: updateAvailable,
		})
	}

	out := report.Report{GeneratedAt: time.Now(), Entries: entries}
	enc := json.NewEncoder(log.Writer())
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Println("failed to encode report:", err)
	}
}
