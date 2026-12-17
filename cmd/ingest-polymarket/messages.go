package main

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// level is one price level in a book snapshot.
// Polymarket sends numbers as strings, so we keep them as strings here and
// convert only when we need to do math.
type level struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

// priceChange is one level that changed. Size is the new total at that price.
type priceChange struct {
	AssetID string `json:"asset_id"`
	Price   string `json:"price"`
	Size    string `json:"size"`
	Side    string `json:"side"` // "BUY" or "SELL"
	Epoch   string `json:"epoch"`
	Seq     int64  `json:"seq"`
}

// message holds the fields of every message type we care about.
// EventType says which fields are filled in; the rest stay empty.
type message struct {
	EventType string `json:"event_type"`
	Market    string `json:"market"`
	Timestamp string `json:"timestamp"` // Unix milliseconds

	// Filled in for "book".
	AssetID string  `json:"asset_id"`
	Bids    []level `json:"bids"`
	Asks    []level `json:"asks"`
	Epoch   string  `json:"epoch"`
	Seq     int64   `json:"seq"`

	// Filled in for "price_change".
	PriceChanges []priceChange `json:"price_changes"`
}

// parseMessages turns one websocket frame into zero or more messages.
func parseMessages(data []byte) ([]message, error) {
	data = bytes.TrimSpace(data)

	// The heartbeat reply is plain text, not JSON.
	if string(data) == "PONG" {
		return nil, nil
	}

	// The first snapshot arrives as an array, later updates as single objects.
	if len(data) > 0 && data[0] == '[' {
		var msgs []message
		if err := json.Unmarshal(data, &msgs); err != nil {
			return nil, fmt.Errorf("parse message array: %w", err)
		}
		return msgs, nil
	}

	var msg message
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, fmt.Errorf("parse message: %w", err)
	}
	return []message{msg}, nil
}
