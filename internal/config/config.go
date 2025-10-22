package config

import (
	"errors"
	"os"
	"time"
)

const (
	EnvPollInterval    = "STACKSCOUT_POLL_INTERVAL"
	EnvDockerHost      = "STACKSCOUT_DOCKER_HOST"
	EnvExcludeServices = "STACKSCOUT_EXCLUDE_SERVICES"
	DefaultDockerHost  = "unix:///var/run/docker.sock"
)

type Config struct {
	PollInterval    time.Duration
	DockerHost      string
	ExcludeServices string
}

func Load() (Config, error) {
	pollInterval := 6 * time.Hour
	if envInterval := os.Getenv(EnvPollInterval); envInterval != "" {
		if parsed, err := time.ParseDuration(envInterval); err == nil {
			pollInterval = parsed
		} else {
			return Config{}, errors.New("invalid " + EnvPollInterval + " value")
		}
	}

	// Resolve docker host: allow override via env; fallback to local socket
	dockerHost := DefaultDockerHost
	if envHost := os.Getenv(EnvDockerHost); envHost != "" {
		dockerHost = envHost
	}

	return Config{
		PollInterval:    pollInterval,
		DockerHost:      dockerHost,
		ExcludeServices: os.Getenv(EnvExcludeServices),
	}, nil
}
