package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	cfg := LoadConfig()

	if cfg.ChatToken == "" {
		log.Fatal("CHAT_BRIDGE_TOKEN is required")
	}

	log.Printf("sigmally-bridge starting")
	log.Printf("  Game API:  %s", cfg.GameAPIURL)
	log.Printf("  IRC:       %s:%s %s (TLS=%v)", cfg.IRCServer, cfg.IRCPort, cfg.IRCChannel, cfg.IRCTLS)
	log.Printf("  Webhook:   %s", cfg.WebhookAddr)
	log.Printf("  Poll:      %s", cfg.PollInterval)
	log.Printf("  Game bots: %v", cfg.IncludeGameBots)
	log.Printf("  Skins URL: %s", cfg.SkinBaseURL)

	bridge := NewBridge(cfg)
	if err := bridge.Start(); err != nil {
		log.Fatalf("failed to start: %v", err)
	}

	log.Printf("bridge running — press Ctrl+C to stop")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Printf("shutting down...")
	bridge.Stop()
	log.Printf("bye")
}
