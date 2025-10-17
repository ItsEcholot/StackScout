package config

import (
	"errors"
	"os"
	"time"
)

type Config struct {
	PollInterval       time.Duration
	DockerHost         string
	IncludeServices    string
	ExcludeServices    string
}

func Default() Config {
	return Config{
		PollInterval:    300 * time.Second,
		DockerHost:      os.Getenv("DOCKER_HOST"),
		IncludeServices: "",
		ExcludeServices: "",
	}
}

func Load(path string) (Config, error) {
	// Placeholder: in future parse YAML
	if _, err := os.Stat(path); err != nil {
		return Default(), errors.New("config file not found")
	}
	return Default(), nil
}
