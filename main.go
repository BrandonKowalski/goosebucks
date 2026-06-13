package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"goosebucks/config"
	"goosebucks/dispenser"
	"goosebucks/retroarch"
	"goosebucks/watcher"
)

func main() {
	configPath := flag.String("config", "goosebucks.toml", "path to config file")
	dryRun := flag.Bool("dry-run", false, "log payouts instead of dispensing (overrides config)")
	verbose := flag.Bool("verbose", false, "log live memory reads while a game is loaded (overrides config)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("loading config: %v", err)
	}
	// CLI flags override config only when explicitly passed.
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "dry-run":
			if !*dryRun && cfg.DryRun {
				log.Printf("WARNING: -dry-run=false overrides config dry_run=true; payouts will be LIVE")
			}
			cfg.DryRun = *dryRun
		case "verbose":
			cfg.Verbose = *verbose
		}
	})

	games, err := config.LoadGames(cfg.GamesDir)
	if err != nil {
		log.Fatalf("loading games: %v", err)
	}
	for _, g := range games {
		log.Printf("loaded game definition: %s (match %q)", g.Name, g.Match)
	}

	emu := retroarch.New(cfg.RetroArchAddr, 500*time.Millisecond)

	var dispOpts []dispenser.Option
	if cfg.DryRun {
		dispOpts = append(dispOpts, dispenser.WithDryRun())
		log.Printf("DRY RUN mode: payouts will be logged, not dispensed")
	}
	disp := dispenser.New(cfg.TicketMachineURL, dispOpts...)
	done := make(chan struct{})
	go disp.Run(done)

	var watchOpts []watcher.Option
	if cfg.Verbose {
		watchOpts = append(watchOpts, watcher.WithVerbose())
		log.Printf("verbose mode: live memory reads will be logged on change")
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	w := watcher.New(games, emu, disp, watchOpts...)
	log.Printf("goosebucks watching retroarch at %s, dispensing via %s",
		cfg.RetroArchAddr, cfg.TicketMachineURL)
	ticker := time.NewTicker(time.Duration(cfg.PollIntervalMS) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			log.Println("shutdown signal received, stopping")
			close(done)
			return
		case <-ticker.C:
			w.Tick()
		}
	}
}
