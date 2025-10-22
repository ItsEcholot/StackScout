package swarm

import "stackscout/internal/config"

type Service struct {
	Name  string
	Image string
	Tag   string
}

// ListServices currently returns stub data. TODO: implement Docker Swarm API interaction.
func ListServices(cfg config.Config) ([]Service, error) {
	services := []Service{
		{Name: "metric_victoriametric", Image: "victoriametrics/victoria-logs", Tag: "v1.35.0-scratch"},
		{Name: "metric_telegraf", Image: "telegraf", Tag: "1.36-alpine"},
	}
	return services, nil
}
