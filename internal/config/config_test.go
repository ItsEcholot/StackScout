package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	// Load treats an empty value as unset, so this isolates the test from the
	// environment it happens to run in.
	for _, key := range []string{EnvPollInterval, EnvDockerHost, EnvExcludeServices,
		EnvInfluxURL, EnvInfluxToken, EnvInfluxOrg, EnvInfluxBucket, EnvInfluxMeasurement} {
		t.Setenv(key, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PollInterval != DefaultPollInterval {
		t.Errorf("PollInterval = %s, want %s", cfg.PollInterval, DefaultPollInterval)
	}
	if cfg.DockerHost != DefaultDockerHost {
		t.Errorf("DockerHost = %q, want %q", cfg.DockerHost, DefaultDockerHost)
	}
	if cfg.InfluxURL != DefaultInfluxURL || cfg.InfluxOrg != DefaultInfluxOrg ||
		cfg.InfluxBucket != DefaultInfluxBucket || cfg.InfluxMeasurement != DefaultInfluxMeasurement {
		t.Errorf("unexpected influx defaults: %+v", cfg)
	}
}

func TestLoadFromEnv(t *testing.T) {
	t.Setenv(EnvPollInterval, "1h15m")
	t.Setenv(EnvDockerHost, "tcp://docker:2375")
	t.Setenv(EnvExcludeServices, "traefik,helper")
	t.Setenv(EnvInfluxURL, "http://influxdb:8086")
	t.Setenv(EnvInfluxToken, "token")
	t.Setenv(EnvInfluxOrg, "myorg")
	t.Setenv(EnvInfluxBucket, "metrics")
	t.Setenv(EnvInfluxMeasurement, "images")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := Config{
		PollInterval:      75 * time.Minute,
		DockerHost:        "tcp://docker:2375",
		ExcludeServices:   "traefik,helper",
		InfluxURL:         "http://influxdb:8086",
		InfluxToken:       "token",
		InfluxOrg:         "myorg",
		InfluxBucket:      "metrics",
		InfluxMeasurement: "images",
	}
	if cfg != want {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
}

func TestLoadRejectsBadPollInterval(t *testing.T) {
	for _, value := range []string{"nonsense", "0", "0s", "-5m"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(EnvPollInterval, value)
			if _, err := Load(); err == nil {
				t.Errorf("Load() accepted %s=%q", EnvPollInterval, value)
			}
		})
	}
}
