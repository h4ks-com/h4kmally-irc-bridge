package main

import (
	"os"
	"strconv"
	"time"
)

// Config holds all bridge configuration, loaded from environment variables.
type Config struct {
	GameAPIURL      string
	ChatToken       string
	IRCServer       string
	IRCPort         string
	IRCTLS          bool
	IRCChannel      string
	IRCRelayNick    string
	WebhookAddr     string
	PollInterval    time.Duration
	IncludeGameBots bool
	SkinBaseURL     string
	SpawnDelay      time.Duration
}

func LoadConfig() *Config {
	cfg := &Config{
		GameAPIURL:      envOr("GAME_API_URL", "http://localhost:3002"),
		ChatToken:       os.Getenv("CHAT_BRIDGE_TOKEN"),
		IRCServer:       envOr("IRC_SERVER", "irc.h4ks.com"),
		IRCPort:         envOr("IRC_PORT", "6697"),
		IRCTLS:          envOr("IRC_TLS", "true") == "true",
		IRCChannel:      envOr("IRC_CHANNEL", "#h4kmally"),
		IRCRelayNick:    envOr("IRC_RELAY_NICK", "sigmally"),
		WebhookAddr:     envOr("WEBHOOK_ADDR", ":8080"),
		SkinBaseURL:     envOr("SKIN_BASE_URL", ""),
		IncludeGameBots: envOr("INCLUDE_GAME_BOTS", "false") == "true",
	}

	if cfg.SkinBaseURL == "" {
		cfg.SkinBaseURL = cfg.GameAPIURL + "/skins"
	}

	pollSec, _ := strconv.Atoi(envOr("POLL_INTERVAL_SEC", "5"))
	if pollSec < 1 {
		pollSec = 5
	}
	cfg.PollInterval = time.Duration(pollSec) * time.Second

	delaySec, _ := strconv.Atoi(envOr("SPAWN_DELAY_SEC", "2"))
	if delaySec < 0 {
		delaySec = 2
	}
	cfg.SpawnDelay = time.Duration(delaySec) * time.Second

	return cfg
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
