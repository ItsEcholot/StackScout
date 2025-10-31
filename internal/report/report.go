package report

import "time"

type Entry struct {
	Service         string   `json:"service"`
	Image           string   `json:"image"`
	CurrentTag      string   `json:"currentTag"`
	LatestTags      []string `json:"latestTags"`
	UpdateAvailable bool     `json:"updateAvailable"`
}

type Report struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Entries     []Entry   `json:"entries"`
}
