package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Player represents a player/bot/spectator from the game status API.
type Player struct {
	Name   string `json:"name"`
	Skin   string `json:"skin,omitempty"`
	Effect string `json:"effect,omitempty"`
	Score  int    `json:"score"`
	Cells  int    `json:"cells"`
	IsBot  bool   `json:"isBot"`
	Clan   string `json:"clan,omitempty"`
}

// Spectator represents a spectator from the game status API.
type Spectator struct {
	Name string `json:"name"`
}

// StatusResponse is the JSON shape returned by GET /api/status.
type StatusResponse struct {
	PlayerCount    int         `json:"playerCount"`
	BotCount       int         `json:"botCount"`
	SpectatorCount int         `json:"spectatorCount"`
	Players        []Player    `json:"players"`
	Bots           []Player    `json:"bots"`
	Spectators     []Spectator `json:"spectators"`
}

// GameClient talks to the h4kmally server HTTP API.
type GameClient struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewGameClient creates a new game API client.
func NewGameClient(baseURL, token string) *GameClient {
	return &GameClient{
		baseURL: baseURL,
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// FetchStatus polls GET /api/status for current players/bots/spectators.
func (g *GameClient) FetchStatus() (*StatusResponse, error) {
	resp, err := g.http.Get(g.baseURL + "/api/status")
	if err != nil {
		return nil, fmt.Errorf("fetch status: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch status: HTTP %d", resp.StatusCode)
	}

	var s StatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return nil, fmt.Errorf("decode status: %w", err)
	}
	return &s, nil
}

// SendChat posts a message into the game's in-game chat via the chat bridge API.
func (g *GameClient) SendChat(name, message string, color [3]uint8) error {
	payload := map[string]interface{}{
		"name":    name,
		"message": message,
		"color":   color,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal chat: %w", err)
	}

	req, err := http.NewRequest("POST", g.baseURL+"/api/chat/send", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.token)

	resp, err := g.http.Do(req)
	if err != nil {
		return fmt.Errorf("send chat: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("send chat: HTTP %d", resp.StatusCode)
	}
	return nil
}
