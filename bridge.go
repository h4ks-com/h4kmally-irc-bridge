package main

import (
	"log"
	"time"
)

// Bridge coordinates the game ↔ IRC link.
type Bridge struct {
	cfg  *Config
	game *GameClient
	irc  *IRCManager
}

// NewBridge creates and wires up the bridge components.
func NewBridge(cfg *Config) *Bridge {
	return &Bridge{
		cfg:  cfg,
		game: NewGameClient(cfg.GameAPIURL, cfg.ChatToken),
		irc:  NewIRCManager(cfg),
	}
}

// Start connects the relay bot, starts polling, and starts the webhook listener.
func (b *Bridge) Start() error {
	// Wire IRC→Game callback
	b.irc.OnIRCChat = b.handleIRCMessage

	// Connect relay bot + start bot worker
	if err := b.irc.Start(); err != nil {
		return err
	}

	// Start polling /api/status
	go b.pollLoop()

	// Start webhook HTTP server for game→IRC chat
	go b.startWebhook()

	return nil
}

// Stop gracefully shuts down all IRC connections.
func (b *Bridge) Stop() {
	b.irc.Stop()
}

// pollLoop periodically fetches game status and syncs IRC bots.
func (b *Bridge) pollLoop() {
	b.poll() // initial poll immediately

	ticker := time.NewTicker(b.cfg.PollInterval)
	defer ticker.Stop()
	for range ticker.C {
		b.poll()
	}
}

func (b *Bridge) poll() {
	status, err := b.game.FetchStatus()
	if err != nil {
		log.Printf("[bridge] poll error: %v", err)
		return
	}

	// Merge real players + optionally game bots
	players := make([]Player, 0, len(status.Players)+len(status.Bots))
	players = append(players, status.Players...)
	if b.cfg.IncludeGameBots {
		players = append(players, status.Bots...)
	}

	b.irc.Sync(players)
}

// handleIRCMessage relays an IRC user's message into the game.
func (b *Bridge) handleIRCMessage(nick, message string) {
	color := hashColor(nick)
	if err := b.game.SendChat(nick, message, color); err != nil {
		log.Printf("[bridge] IRC→game relay failed: %v", err)
	}
}

// handleGameChat relays a game player's chat message to IRC via their bot.
func (b *Bridge) handleGameChat(name, message string, color [3]uint8) {
	// Update the player bot's color metadata (learned from webhook payload)
	b.irc.UpdateColor(name, color)
	// Send as that player's IRC bot
	b.irc.SendAsPlayer(name, message)
}

// hashColor generates a deterministic bright color from a string.
func hashColor(s string) [3]uint8 {
	var h uint32
	for _, c := range s {
		h = h*31 + uint32(c)
	}
	return [3]uint8{
		uint8(100 + h%156),
		uint8(100 + (h>>8)%156),
		uint8(100 + (h>>16)%156),
	}
}
