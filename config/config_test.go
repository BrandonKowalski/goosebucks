package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "goosebucks.toml")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	p := writeConfig(t, `ticket_machine_url = "http://10.0.0.5:8080"`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RetroArchAddr != "127.0.0.1:55355" {
		t.Errorf("RetroArchAddr = %q", cfg.RetroArchAddr)
	}
	if cfg.PollIntervalMS != 250 {
		t.Errorf("PollIntervalMS = %d", cfg.PollIntervalMS)
	}
	if cfg.GamesDir != "./games" {
		t.Errorf("GamesDir = %q", cfg.GamesDir)
	}
	if cfg.TicketMachineURL != "http://10.0.0.5:8080" {
		t.Errorf("TicketMachineURL = %q", cfg.TicketMachineURL)
	}
}

func TestLoadOverrides(t *testing.T) {
	p := writeConfig(t, `
ticket_machine_url = "http://10.0.0.5:8080"
retroarch_addr = "10.0.0.9:55355"
poll_interval_ms = 100
games_dir = "/etc/goosebucks/games"
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RetroArchAddr != "10.0.0.9:55355" || cfg.PollIntervalMS != 100 || cfg.GamesDir != "/etc/goosebucks/games" {
		t.Errorf("overrides not applied: %+v", cfg)
	}
}

func TestLoadRequiresTicketMachineURL(t *testing.T) {
	p := writeConfig(t, `poll_interval_ms = 100`)
	_, err := Load(p)
	if err == nil {
		t.Fatal("expected error for missing ticket_machine_url")
	}
	if !strings.Contains(err.Error(), "ticket_machine_url") {
		t.Fatalf("error %q does not mention ticket_machine_url", err)
	}
}

func TestLoadRejectsNonPositivePollInterval(t *testing.T) {
	p := writeConfig(t, `
ticket_machine_url = "http://10.0.0.5:8080"
poll_interval_ms = 0
`)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for poll_interval_ms = 0")
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load("/nonexistent/goosebucks.toml"); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoadDryRunVerbose(t *testing.T) {
	p := writeConfig(t, `
ticket_machine_url = "http://10.0.0.5:8080"
dry_run = true
verbose = true
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.DryRun || !cfg.Verbose {
		t.Fatalf("DryRun=%v Verbose=%v, want both true", cfg.DryRun, cfg.Verbose)
	}
}

func TestLoadDryRunVerboseDefaultFalse(t *testing.T) {
	p := writeConfig(t, `ticket_machine_url = "http://10.0.0.5:8080"`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DryRun || cfg.Verbose {
		t.Fatalf("DryRun=%v Verbose=%v, want both false by default", cfg.DryRun, cfg.Verbose)
	}
}
