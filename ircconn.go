package main

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// IRCMessage represents a parsed IRC protocol message.
type IRCMessage struct {
	Tags    map[string]string
	Source  string
	Command string
	Params  []string
}

// parseIRCMessage parses a raw IRC line into an IRCMessage.
func parseIRCMessage(line string) *IRCMessage {
	msg := &IRCMessage{Tags: make(map[string]string)}

	// Parse tags: @key1=val1;key2=val2
	if strings.HasPrefix(line, "@") {
		idx := strings.Index(line, " ")
		if idx == -1 {
			return nil
		}
		for _, t := range strings.Split(line[1:idx], ";") {
			kv := strings.SplitN(t, "=", 2)
			if len(kv) == 2 {
				msg.Tags[kv[0]] = kv[1]
			} else {
				msg.Tags[kv[0]] = ""
			}
		}
		line = strings.TrimLeft(line[idx+1:], " ")
	}

	// Parse source/prefix: :nick!user@host
	if strings.HasPrefix(line, ":") {
		idx := strings.Index(line, " ")
		if idx == -1 {
			return nil
		}
		msg.Source = line[1:idx]
		line = strings.TrimLeft(line[idx+1:], " ")
	}

	// Parse command and params (trailing param after " :")
	if idx := strings.Index(line, " :"); idx != -1 {
		parts := strings.Fields(line[:idx])
		if len(parts) == 0 {
			return nil
		}
		msg.Command = strings.ToUpper(parts[0])
		msg.Params = append(parts[1:], line[idx+2:])
	} else {
		parts := strings.Fields(line)
		if len(parts) == 0 {
			return nil
		}
		msg.Command = strings.ToUpper(parts[0])
		msg.Params = parts[1:]
	}

	return msg
}

// IRCConn is a single IRC connection with IRCv3 CAP negotiation
// and draft/metadata-2 support.
type IRCConn struct {
	nick     string
	user     string
	realName string
	server   string
	port     string
	useTLS   bool
	channel  string

	conn    net.Conn
	reader  *bufio.Reader
	writeMu sync.Mutex

	registered  bool
	metadataOK  bool
	pendingCaps string

	// Callbacks
	OnPrivmsg    func(nick, channel, message string)
	OnRegistered func()
	OnDisconnect func()

	quitOnce sync.Once
	quit     chan struct{}
	done     chan struct{}
}

// NewIRCConn creates a new IRC connection (not yet connected).
func NewIRCConn(server, port, nick, user, realName, channel string, useTLS bool) *IRCConn {
	return &IRCConn{
		nick:     nick,
		user:     user,
		realName: realName,
		server:   server,
		port:     port,
		useTLS:   useTLS,
		channel:  channel,
		quit:     make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// Connect establishes the TCP/TLS connection and starts CAP negotiation.
func (c *IRCConn) Connect() error {
	addr := net.JoinHostPort(c.server, c.port)
	var conn net.Conn
	var err error

	if c.useTLS {
		conn, err = tls.DialWithDialer(
			&net.Dialer{Timeout: 15 * time.Second},
			"tcp", addr,
			&tls.Config{ServerName: c.server},
		)
	} else {
		conn, err = net.DialTimeout("tcp", addr, 15*time.Second)
	}
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}

	c.conn = conn
	c.reader = bufio.NewReaderSize(conn, 4096)

	// Start IRCv3 capability negotiation
	c.sendRaw("CAP LS 302")
	c.sendRaw("NICK " + c.nick)
	c.sendRaw("USER " + c.user + " 0 * :" + c.realName)

	go c.readLoop()
	return nil
}

func (c *IRCConn) sendRaw(line string) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn != nil {
		_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(c.conn, "%s\r\n", line)
	}
}

func (c *IRCConn) readLoop() {
	defer close(c.done)
	defer func() {
		if c.OnDisconnect != nil {
			c.OnDisconnect()
		}
	}()

	for {
		select {
		case <-c.quit:
			return
		default:
		}

		_ = c.conn.SetReadDeadline(time.Now().Add(300 * time.Second))
		line, err := c.reader.ReadString('\n')
		if err != nil {
			select {
			case <-c.quit:
				// intentional disconnect, don't log
			default:
				log.Printf("[irc:%s] read error: %v", c.nick, err)
			}
			return
		}

		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}

		msg := parseIRCMessage(line)
		if msg == nil {
			continue
		}
		c.handleMessage(msg)
	}
}

func (c *IRCConn) handleMessage(msg *IRCMessage) {
	switch msg.Command {
	case "PING":
		if len(msg.Params) > 0 {
			c.sendRaw("PONG :" + msg.Params[0])
		} else {
			c.sendRaw("PONG")
		}

	case "CAP":
		c.handleCAP(msg)

	case "001": // RPL_WELCOME — registration complete
		c.registered = true
		if c.channel != "" {
			c.sendRaw("JOIN " + c.channel)
		}
		if c.OnRegistered != nil {
			c.OnRegistered()
		}

	case "433": // ERR_NICKNAMEINUSE
		c.nick += "_"
		c.sendRaw("NICK " + c.nick)

	case "PRIVMSG":
		if len(msg.Params) >= 2 {
			nick := msg.Source
			if i := strings.Index(nick, "!"); i != -1 {
				nick = nick[:i]
			}
			text := msg.Params[1]

			// Handle CTCP requests
			if strings.HasPrefix(text, "\x01") && strings.HasSuffix(text, "\x01") {
				ctcp := text[1 : len(text)-1]
				if strings.HasPrefix(ctcp, "VERSION") {
					c.sendRaw("NOTICE " + nick + " :\x01VERSION sigmally-bridge 1.0\x01")
				} else if strings.HasPrefix(ctcp, "PING") {
					c.sendRaw("NOTICE " + nick + " :\x01" + ctcp + "\x01")
				}
				return
			}

			if c.OnPrivmsg != nil {
				c.OnPrivmsg(nick, msg.Params[0], text)
			}
		}

	case "ERROR":
		log.Printf("[irc:%s] server ERROR: %s", c.nick, strings.Join(msg.Params, " "))
	}
}

func (c *IRCConn) handleCAP(msg *IRCMessage) {
	if len(msg.Params) < 3 {
		return
	}

	sub := msg.Params[1]
	switch sub {
	case "LS":
		// CAP * LS * :caps...  (multiline, * = more coming)
		// CAP * LS :caps...    (final line)
		isMulti := len(msg.Params) >= 4 && msg.Params[2] == "*"
		c.pendingCaps += " " + msg.Params[len(msg.Params)-1]

		if !isMulti {
			caps := c.pendingCaps
			var req []string
			if strings.Contains(caps, "draft/metadata-2") {
				req = append(req, "draft/metadata-2")
			}
			if strings.Contains(caps, "batch") {
				req = append(req, "batch")
			}
			if strings.Contains(caps, "message-tags") {
				req = append(req, "message-tags")
			}

			if len(req) > 0 {
				c.sendRaw("CAP REQ :" + strings.Join(req, " "))
			} else {
				c.sendRaw("CAP END")
			}
			c.pendingCaps = ""
		}

	case "ACK":
		acked := msg.Params[len(msg.Params)-1]
		if strings.Contains(acked, "draft/metadata-2") {
			c.metadataOK = true
		}
		c.sendRaw("CAP END")

	case "NAK":
		c.sendRaw("CAP END")
	}
}

// SetMetadata sets an IRCv3 metadata key on this connection's nick.
// No-op if draft/metadata-2 was not negotiated.
func (c *IRCConn) SetMetadata(key, value string) {
	if !c.metadataOK {
		return
	}
	c.sendRaw("METADATA * SET " + key + " :" + value)
}

// Privmsg sends a PRIVMSG to the given target (channel or nick).
func (c *IRCConn) Privmsg(target, message string) {
	// Split long messages to avoid truncation (safe limit ~400 bytes)
	for len(message) > 400 {
		c.sendRaw("PRIVMSG " + target + " :" + message[:400])
		message = message[400:]
	}
	if message != "" {
		c.sendRaw("PRIVMSG " + target + " :" + message)
	}
}

// Quit cleanly disconnects from the server.
func (c *IRCConn) Quit(reason string) {
	c.quitOnce.Do(func() {
		c.sendRaw("QUIT :" + reason)
		close(c.quit)
		if c.conn != nil {
			time.Sleep(500 * time.Millisecond)
			c.conn.Close()
		}
	})
	// Wait for read loop to finish
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
	}
}

// Nick returns the current nick (may differ from original if collision occurred).
func (c *IRCConn) Nick() string { return c.nick }

// IsRegistered returns true after RPL_WELCOME (001) is received.
func (c *IRCConn) IsRegistered() bool { return c.registered }

// MetadataSupported returns true if draft/metadata-2 was successfully negotiated.
func (c *IRCConn) MetadataSupported() bool { return c.metadataOK }

// WaitRegistered blocks until registration completes or timeout.
func (c *IRCConn) WaitRegistered(timeout time.Duration) bool {
	deadline := time.After(timeout)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline:
			return false
		case <-c.done:
			return false
		case <-tick.C:
			if c.registered {
				return true
			}
		}
	}
}
