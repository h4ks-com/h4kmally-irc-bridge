# h4kmally IRC Bridge

Bridges [h4kmally](https://github.com/h4ks-com/h4kmally-server) game chat with IRC channel `#h4kmally` on `irc.h4ks.com`.

Each in-game player gets their own IRC bot (`sig-NNNNN`) that joins the channel when they spawn and quits when they leave. Chat flows both directions — IRC messages appear in-game, and in-game messages appear on IRC via the player's bot.

Uses [IRCv3 `draft/metadata-2`](https://ircv3.net/specs/extensions/metadata) to propagate player display names, skin avatars, and cell colors to IRC.

## How it works

| Direction | Flow |
|---|---|
| Player joins game | `/api/status` poll detects them → IRC bot spawns with `sig-NNNNN` nick |
| Player leaves game | Next poll detects absence → IRC bot QUITs |
| Game chat → IRC | Game server POSTs webhook → player's IRC bot sends PRIVMSG |
| IRC chat → Game | Relay bot catches PRIVMSG → POSTs to `/api/chat/send` |

### IRCv3 Metadata

When `draft/metadata-2` is negotiated, each player bot sets:

| Key | Value | Example |
|---|---|---|
| `display-name` | Player's in-game name | `Alice` |
| `avatar` | Skin image URL | `http://api.example.com/skins/g.png` |
| `color` | Cell color as hex | `#C896FA` |
| `h4ks.com/bot.effect` | Visual effect ID | `neon`, `blackhole` |

## Quick start

```bash
export CHAT_BRIDGE_TOKEN=your-secret-token
export GAME_API_URL=http://localhost:3002

# Build and run
go build -o sigmally-bridge .
./sigmally-bridge
```

### Docker

```bash
CHAT_BRIDGE_TOKEN=your-secret-token docker compose up -d
```

### Docker build only

```bash
docker build -t sigmally-bridge .
docker run -e CHAT_BRIDGE_TOKEN=token -e GAME_API_URL=http://host.docker.internal:3002 sigmally-bridge
```

## Configuration

All configuration is via environment variables.

| Variable | Default | Description |
|---|---|---|
| `CHAT_BRIDGE_TOKEN` | **(required)** | Bearer token matching the game server's `CHAT_BRIDGE_TOKEN` |
| `GAME_API_URL` | `http://localhost:3002` | Game server base URL |
| `IRC_SERVER` | `irc.h4ks.com` | IRC server hostname |
| `IRC_PORT` | `6697` | IRC server port |
| `IRC_TLS` | `true` | Use TLS (`true`/`false`) |
| `IRC_CHANNEL` | `#h4kmally` | Channel to join |
| `IRC_RELAY_NICK` | `sigmally` | Nick for the always-on relay bot |
| `WEBHOOK_ADDR` | `:8080` | Listen address for incoming game chat webhooks |
| `POLL_INTERVAL_SEC` | `5` | How often to poll `/api/status` (seconds) |
| `SPAWN_DELAY_SEC` | `2` | Delay between spawning IRC bots (flood protection) |
| `INCLUDE_GAME_BOTS` | `false` | Also spawn IRC bots for AI bots (`true`/`false`) |
| `SKIN_BASE_URL` | `$GAME_API_URL/skins` | Base URL for skin avatar images |

## Game server setup

On the h4kmally game server, set these env vars to enable the chat bridge:

```bash
CHAT_BRIDGE_TOKEN=your-secret-token
CHAT_WEBHOOK_URL=http://localhost:8080/webhook
```

The game server will POST every in-game chat message to the webhook URL, and the bridge will accept incoming messages via `POST /api/chat/send` with the same bearer token.

## Architecture

```
┌─────────────┐       poll /api/status       ┌─────────────────┐
│  h4kmally   │◄─────────────────────────────│                 │
│   server    │                               │  sigmally-bridge│
│             │  POST /api/chat/send          │                 │
│  (port 3002)│◄──────────────────────────────│  (port 8080)    │
│             │                               │                 │
│             │  POST /webhook                │                 │
│             │──────────────────────────────►│                 │
└─────────────┘                               └────────┬────────┘
                                                       │
                                              IRC (TLS 6697)
                                                       │
                                              ┌────────▼────────┐
                                              │  irc.h4ks.com   │
                                              │  #h4kmally      │
                                              │                 │
                                              │  sigmally (relay)│
                                              │  sig-48271      │
                                              │  sig-19044      │
                                              │  ...            │
                                              └─────────────────┘
```

## License

[MIT](LICENSE)
