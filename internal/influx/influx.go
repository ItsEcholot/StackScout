package influx

import (
	context "context"
	"fmt"
	"strings"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"
	"github.com/influxdata/influxdb-client-go/v2/api/write"

	"stackscout/internal/config"
	"stackscout/internal/report"
)

type Client struct {
	cfg      config.Config
	client   influxdb2.Client
	writeAPI api.WriteAPIBlocking
}

// Creates a new influx client. Token may be empty for setups without auth.
func New(cfg config.Config) (*Client, error) {
	if cfg.InfluxURL == "" || cfg.InfluxOrg == "" || cfg.InfluxBucket == "" {
		return nil, fmt.Errorf("influx configuration incomplete: url=%q org=%q bucket=%q", cfg.InfluxURL, cfg.InfluxOrg, cfg.InfluxBucket)
	}
	c := influxdb2.NewClient(cfg.InfluxURL, cfg.InfluxToken)
	return &Client{cfg: cfg, client: c, writeAPI: c.WriteAPIBlocking(cfg.InfluxOrg, cfg.InfluxBucket)}, nil
}

// Writes all entries as individual points
func (c *Client) WriteReport(r report.Report) error {
	if c == nil {
		return fmt.Errorf("influx client is nil")
	}
	measurement := c.cfg.InfluxMeasurement
	if measurement == "" {
		measurement = "stackscout" // default measurement
	}
	points := make([]*write.Point, 0, len(r.Entries))
	for _, e := range r.Entries {
		tags := map[string]string{
			"service":     e.Service,
			"image":       e.Image,
			"current_tag": e.CurrentTag,
			"latest_tags": strings.Join(e.LatestTags, ","),
		}
		fields := map[string]interface{}{
			"update_available": e.UpdateAvailable,
		}
		p := write.NewPoint(measurement, tags, fields, r.GeneratedAt)
		points = append(points, p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, p := range points {
		if err := c.writeAPI.WritePoint(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// Releases underlying client resources
func (c *Client) Close() {
	if c == nil {
		return
	}
	c.client.Close()
}
