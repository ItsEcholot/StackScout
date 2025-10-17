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
		{Name: "web", Image: "library/nginx", Tag: "1.25.1"},
		{Name: "api", Image: "library/redis", Tag: "7.2.1"},
	}
	return services, nil
}
