package config

import (
	"fmt"

	"github.com/BurntSushi/toml"
)

// Config is the top-level goosebucks.toml.
type Config struct {
	RetroArchAddr    string `toml:"retroarch_addr"`
	TicketMachineURL string `toml:"ticket_machine_url"`
	PollIntervalMS   int    `toml:"poll_interval_ms"`
	GamesDir         string `toml:"games_dir"`
	DryRun           bool   `toml:"dry_run"`
	Verbose          bool   `toml:"verbose"`
}

// Load reads the config file, applying defaults for everything except
// ticket_machine_url, which is required. poll_interval_ms must be
// positive (default 250).
func Load(path string) (Config, error) {
	cfg := Config{
		RetroArchAddr:  "127.0.0.1:55355",
		PollIntervalMS: 250,
		GamesDir:       "./games",
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.TicketMachineURL == "" {
		return Config{}, fmt.Errorf("%s: ticket_machine_url is required", path)
	}
	if cfg.PollIntervalMS < 1 {
		return Config{}, fmt.Errorf("%s: poll_interval_ms must be positive", path)
	}
	return cfg, nil
}
