package config

import (
	"fmt"
	"os"
	"time"
)

const (
	EnvPollInterval          = "STACKSCOUT_POLL_INTERVAL"
	EnvDockerHost            = "STACKSCOUT_DOCKER_HOST"
	EnvExcludeServices       = "STACKSCOUT_EXCLUDE_SERVICES"
	EnvInfluxURL             = "STACKSCOUT_INFLUX_URL"
	EnvInfluxToken           = "STACKSCOUT_INFLUX_TOKEN"
	EnvInfluxOrg             = "STACKSCOUT_INFLUX_ORG"
	EnvInfluxBucket          = "STACKSCOUT_INFLUX_BUCKET"
	EnvInfluxMeasurement     = "STACKSCOUT_INFLUX_MEASUREMENT"
	DefaultPollInterval      = 6 * time.Hour
	DefaultDockerHost        = "unix:///var/run/docker.sock"
	DefaultInfluxURL         = "http://localhost:8086"
	DefaultInfluxOrg         = "default"
	DefaultInfluxBucket      = "stackscout"
	DefaultInfluxMeasurement = "stackscout"
)

type Config struct {
	PollInterval      time.Duration
	DockerHost        string
	ExcludeServices   string
	InfluxURL         string
	InfluxToken       string
	InfluxOrg         string
	InfluxBucket      string
	InfluxMeasurement string
}

// Load reads the configuration from the environment, applying defaults for
// anything that is not set.
func Load() (Config, error) {
	pollInterval := DefaultPollInterval
	if envInterval := os.Getenv(EnvPollInterval); envInterval != "" {
		parsed, err := time.ParseDuration(envInterval)
		if err != nil {
			return Config{}, fmt.Errorf("invalid %s value %q: %w", EnvPollInterval, envInterval, err)
		}
		if parsed <= 0 {
			return Config{}, fmt.Errorf("invalid %s value %q: must be positive", EnvPollInterval, envInterval)
		}
		pollInterval = parsed
	}

	dockerHost := DefaultDockerHost
	if envHost := os.Getenv(EnvDockerHost); envHost != "" {
		dockerHost = envHost
	}

	influxURL := os.Getenv(EnvInfluxURL)
	if influxURL == "" {
		influxURL = DefaultInfluxURL
	}
	influxOrg := os.Getenv(EnvInfluxOrg)
	if influxOrg == "" {
		influxOrg = DefaultInfluxOrg
	}
	influxBucket := os.Getenv(EnvInfluxBucket)
	if influxBucket == "" {
		influxBucket = DefaultInfluxBucket
	}
	influxMeasurement := os.Getenv(EnvInfluxMeasurement)
	if influxMeasurement == "" {
		influxMeasurement = DefaultInfluxMeasurement
	}

	return Config{
		PollInterval:      pollInterval,
		DockerHost:        dockerHost,
		ExcludeServices:   os.Getenv(EnvExcludeServices),
		InfluxURL:         influxURL,
		InfluxToken:       os.Getenv(EnvInfluxToken),
		InfluxOrg:         influxOrg,
		InfluxBucket:      influxBucket,
		InfluxMeasurement: influxMeasurement,
	}, nil
}
