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
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("loading config: %v", err)
	}
	games, err := config.LoadGames(cfg.GamesDir)
	if err != nil {
		log.Fatalf("loading games: %v", err)
	}
	for _, g := range games {
		log.Printf("loaded game definition: %s (match %q)", g.Name, g.Match)
	}

	emu := retroarch.New(cfg.RetroArchAddr, 500*time.Millisecond)
	disp := dispenser.New(cfg.TicketMachineURL)
	done := make(chan struct{})
	go disp.Run(done)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	w := watcher.New(games, emu, disp)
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
