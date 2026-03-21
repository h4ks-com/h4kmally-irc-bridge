package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

// WebhookPayload matches the outgoing chat webhook from the game server.
type WebhookPayload struct {
	Name         string   `json:"name"`
	Message      string   `json:"message"`
	Color        [3]uint8 `json:"color"`
	IsSubscriber bool     `json:"isSubscriber"`
	Clan         string   `json:"clan"`
}

// startWebhook runs the HTTP server that receives game chat webhooks.
func (b *Bridge) startWebhook() {
	mux := http.NewServeMux()
	mux.HandleFunc("/webhook", b.webhookHandler)

	log.Printf("[webhook] listening on %s", b.cfg.WebhookAddr)
	if err := http.ListenAndServe(b.cfg.WebhookAddr, mux); err != nil {
		log.Fatalf("[webhook] server error: %v", err)
	}
}

func (b *Bridge) webhookHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Validate bearer token
	if b.cfg.ChatToken != "" {
		auth := r.Header.Get("Authorization")
		expected := "Bearer " + b.cfg.ChatToken
		if !strings.EqualFold(auth, expected) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}

	var payload WebhookPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	if payload.Name == "" || payload.Message == "" {
		http.Error(w, "missing name or message", http.StatusBadRequest)
		return
	}

	b.handleGameChat(payload.Name, payload.Message, payload.Color)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"ok":true}`))
}
