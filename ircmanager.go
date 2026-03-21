package main

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
)

// PlayerBot represents an IRC bot connection for a single game player.
type PlayerBot struct {
	Player Player
	Conn   *IRCConn
	Color  [3]uint8 // learned from chat webhooks
}

// IRCManager manages the relay bot and per-player IRC bots.
type IRCManager struct {
	cfg       *Config
	mu        sync.RWMutex
	relay     *IRCConn
	bots      map[string]*PlayerBot // player name → bot
	botNicks  map[string]string     // player name → IRC nick
	nickUsers map[string]string     // lowercase IRC nick → player name

	// Called when a real IRC user (not one of our bots) sends a message
	OnIRCChat func(nick, message string)

	spawnQueue chan Player
	quitQueue  chan string
	stopCh     chan struct{}
}

var nickCleanRe = regexp.MustCompile(`[^a-zA-Z0-9_\-\[\]\\` + "`" + `^{}|]`)

// sanitizeNick converts a game player name to a valid IRC nick.
func sanitizeNick(name string) string {
	nick := nickCleanRe.ReplaceAllString(name, "")
	if len(nick) < 2 {
		// Name was mostly special chars — generate from hash
		var h uint32
		for _, c := range name {
			h = h*31 + uint32(c)
		}
		nick = fmt.Sprintf("sig%05x", h&0xFFFFF)
	}
	// IRC nicks must not start with a digit
	if len(nick) > 0 && nick[0] >= '0' && nick[0] <= '9' {
		nick = "_" + nick
	}
	if len(nick) > 18 {
		nick = nick[:18]
	}
	return nick
}

// NewIRCManager creates a new bot manager.
func NewIRCManager(cfg *Config) *IRCManager {
	return &IRCManager{
		cfg:        cfg,
		bots:       make(map[string]*PlayerBot),
		botNicks:   make(map[string]string),
		nickUsers:  make(map[string]string),
		spawnQueue: make(chan Player, 200),
		quitQueue:  make(chan string, 200),
		stopCh:     make(chan struct{}),
	}
}

// Start connects the relay bot and starts the spawn/quit worker.
func (m *IRCManager) Start() error {
	m.relay = NewIRCConn(
		m.cfg.IRCServer, m.cfg.IRCPort,
		m.cfg.IRCRelayNick, "sigmally", "Sigmally Game Bridge",
		m.cfg.IRCChannel, m.cfg.IRCTLS,
	)
	m.relay.OnPrivmsg = m.handleRelayPrivmsg

	if err := m.relay.Connect(); err != nil {
		return fmt.Errorf("relay connect: %w", err)
	}
	if !m.relay.WaitRegistered(30 * time.Second) {
		return fmt.Errorf("relay bot registration timeout (30s)")
	}

	// Reserve relay nick so player bots don't collide with it
	m.mu.Lock()
	m.nickUsers[strings.ToLower(m.relay.Nick())] = "__relay__"
	m.mu.Unlock()

	log.Printf("[irc] relay bot connected as %s (metadata: %v)",
		m.relay.Nick(), m.relay.MetadataSupported())

	go m.worker()
	return nil
}

// worker processes the spawn and quit queues with throttled spawns.
func (m *IRCManager) worker() {
	for {
		select {
		case <-m.stopCh:
			return
		case p := <-m.spawnQueue:
			m.spawnBot(p)
			// Throttle IRC connections to avoid server-side flood protection
			select {
			case <-m.stopCh:
				return
			case <-time.After(m.cfg.SpawnDelay):
			}
		case name := <-m.quitQueue:
			m.quitBot(name)
		}
	}
}

// allocNick picks a unique IRC nick for a player name.
func (m *IRCManager) allocNick(name string) string {
	base := sanitizeNick(name)
	nick := base

	m.mu.RLock()
	defer m.mu.RUnlock()

	for i := 1; ; i++ {
		if _, exists := m.nickUsers[strings.ToLower(nick)]; !exists {
			return nick
		}
		nick = fmt.Sprintf("%s%d", base, i)
		if len(nick) > 20 {
			nick = fmt.Sprintf("s%d", i)
		}
	}
}

func (m *IRCManager) spawnBot(p Player) {
	m.mu.RLock()
	_, exists := m.bots[p.Name]
	m.mu.RUnlock()
	if exists {
		return // already tracked
	}

	nick := m.allocNick(p.Name)
	realName := p.Name
	if p.Clan != "" {
		realName = "[" + p.Clan + "] " + p.Name
	}

	conn := NewIRCConn(
		m.cfg.IRCServer, m.cfg.IRCPort,
		nick, "sigmally", realName,
		m.cfg.IRCChannel, m.cfg.IRCTLS,
	)

	// Auto-remove on unexpected disconnect so next Sync() respawns
	conn.OnDisconnect = func() {
		m.mu.Lock()
		if _, ok := m.bots[p.Name]; ok {
			n := m.botNicks[p.Name]
			delete(m.bots, p.Name)
			delete(m.botNicks, p.Name)
			delete(m.nickUsers, strings.ToLower(n))
			log.Printf("[irc] bot %s for %q disconnected unexpectedly", n, p.Name)
		}
		m.mu.Unlock()
	}

	if err := conn.Connect(); err != nil {
		log.Printf("[irc] failed to spawn bot for %q: %v", p.Name, err)
		return
	}

	if !conn.WaitRegistered(30 * time.Second) {
		log.Printf("[irc] registration timeout for bot %q", p.Name)
		conn.Quit("timeout")
		return
	}

	// Set IRCv3 metadata (display-name, avatar from skin, color if known)
	conn.SetMetadata("display-name", p.Name)
	if p.Skin != "" {
		conn.SetMetadata("avatar", m.cfg.SkinBaseURL+"/"+p.Skin+".png")
	}
	if p.Effect != "" {
		conn.SetMetadata("bot.effect", p.Effect)
	}

	actualNick := conn.Nick()

	m.mu.Lock()
	m.bots[p.Name] = &PlayerBot{Player: p, Conn: conn}
	m.botNicks[p.Name] = actualNick
	m.nickUsers[strings.ToLower(actualNick)] = p.Name
	m.mu.Unlock()

	log.Printf("[irc] spawned bot %s for player %q (skin=%s, effect=%s)",
		actualNick, p.Name, p.Skin, p.Effect)
}

func (m *IRCManager) quitBot(name string) {
	m.mu.Lock()
	bot, exists := m.bots[name]
	if !exists {
		m.mu.Unlock()
		return
	}
	nick := m.botNicks[name]
	delete(m.bots, name)
	delete(m.botNicks, name)
	delete(m.nickUsers, strings.ToLower(nick))
	m.mu.Unlock()

	bot.Conn.Quit("Left the game")
	log.Printf("[irc] quit bot %s for player %q", nick, name)
}

// handleRelayPrivmsg is called when anyone speaks in the channel on the relay connection.
func (m *IRCManager) handleRelayPrivmsg(senderNick, channel, message string) {
	if !strings.EqualFold(channel, m.cfg.IRCChannel) {
		return
	}

	// Ignore messages from our own bots and the relay itself
	m.mu.RLock()
	_, isOurBot := m.nickUsers[strings.ToLower(senderNick)]
	m.mu.RUnlock()

	if isOurBot {
		return
	}

	if m.OnIRCChat != nil {
		m.OnIRCChat(senderNick, message)
	}
}

// Sync compares the current player list with tracked bots and spawns/quits as needed.
func (m *IRCManager) Sync(players []Player) {
	current := make(map[string]Player, len(players))
	for _, p := range players {
		current[p.Name] = p
	}

	m.mu.RLock()

	// Players that left → queue quit
	var toRemove []string
	for name := range m.bots {
		if _, ok := current[name]; !ok {
			toRemove = append(toRemove, name)
		}
	}

	// Players that joined → queue spawn
	var toAdd []Player
	for name, p := range current {
		if _, ok := m.bots[name]; !ok {
			toAdd = append(toAdd, p)
		}
	}

	// Players still here → check for metadata updates (skin/effect changes)
	for name, p := range current {
		if bot, ok := m.bots[name]; ok {
			if bot.Player.Skin != p.Skin && p.Skin != "" {
				bot.Conn.SetMetadata("avatar", m.cfg.SkinBaseURL+"/"+p.Skin+".png")
				bot.Player.Skin = p.Skin
			}
			if bot.Player.Effect != p.Effect && p.Effect != "" {
				bot.Conn.SetMetadata("bot.effect", p.Effect)
				bot.Player.Effect = p.Effect
			}
		}
	}

	m.mu.RUnlock()

	for _, name := range toRemove {
		select {
		case m.quitQueue <- name:
		default:
			log.Printf("[irc] quit queue full, dropping %s", name)
		}
	}
	for _, p := range toAdd {
		select {
		case m.spawnQueue <- p:
		default:
			log.Printf("[irc] spawn queue full, dropping %s", p.Name)
		}
	}
}

// SendAsPlayer sends a chat message to IRC as the player's bot.
// Falls back to the relay bot with a name prefix if the player's bot isn't available.
func (m *IRCManager) SendAsPlayer(playerName, message string) {
	m.mu.RLock()
	bot, exists := m.bots[playerName]
	m.mu.RUnlock()

	if exists && bot.Conn.IsRegistered() {
		bot.Conn.Privmsg(m.cfg.IRCChannel, message)
	} else {
		// Fallback: relay bot with player name prefix
		m.relay.Privmsg(m.cfg.IRCChannel, "<"+playerName+"> "+message)
	}
}

// UpdateColor sets the color metadata on a player's bot.
func (m *IRCManager) UpdateColor(playerName string, color [3]uint8) {
	m.mu.RLock()
	bot, exists := m.bots[playerName]
	m.mu.RUnlock()

	if exists {
		bot.Color = color
		hexColor := fmt.Sprintf("#%02X%02X%02X", color[0], color[1], color[2])
		bot.Conn.SetMetadata("color", hexColor)
	}
}

// Stop cleanly shuts down all bots and the relay.
func (m *IRCManager) Stop() {
	close(m.stopCh)

	// Collect all bot names
	m.mu.RLock()
	names := make([]string, 0, len(m.bots))
	for name := range m.bots {
		names = append(names, name)
	}
	m.mu.RUnlock()

	for _, name := range names {
		m.quitBot(name)
	}

	if m.relay != nil {
		m.relay.Quit("Bridge shutting down")
	}
}
