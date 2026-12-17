// Package polymarket knows the shape of Polymarket's market feed. It turns raw
// websocket frames into our own BookEvent type. Nothing else in the project
// should need to know what Polymarket's JSON looks like.
package polymarket

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"parity/internal/schema"
)

// Level is one price level in a book snapshot.
// Polymarket sends numbers as strings, so we keep them as strings here and
// convert only when we build events.
type Level struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

// PriceChange is one level that changed. Size is the new total at that price.
type PriceChange struct {
	AssetID string `json:"asset_id"`
	Price   string `json:"price"`
	Size    string `json:"size"`
	Side    string `json:"side"` // "BUY" or "SELL"
	Epoch   string `json:"epoch"`
	Seq     int64  `json:"seq"`
}

// Message holds the fields of every message type we care about.
// EventType says which fields are filled in; the rest stay empty.
type Message struct {
	EventType string `json:"event_type"`
	Market    string `json:"market"`
	Timestamp string `json:"timestamp"` // Unix milliseconds

	// Filled in for "book".
	AssetID string  `json:"asset_id"`
	Bids    []Level `json:"bids"`
	Asks    []Level `json:"asks"`
	Epoch   string  `json:"epoch"`
	Seq     int64   `json:"seq"`

	// Filled in for "price_change".
	PriceChanges []PriceChange `json:"price_changes"`
}

// Parse turns one websocket frame into zero or more messages.
func Parse(data []byte) ([]Message, error) {
	data = bytes.TrimSpace(data)

	// The heartbeat reply is plain text, not JSON.
	if string(data) == "PONG" {
		return nil, nil
	}

	// The first snapshot arrives as an array, later updates as single objects.
	if len(data) > 0 && data[0] == '[' {
		var msgs []Message
		if err := json.Unmarshal(data, &msgs); err != nil {
			return nil, fmt.Errorf("parse message array: %w", err)
		}
		return msgs, nil
	}

	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, fmt.Errorf("parse message: %w", err)
	}
	return []Message{msg}, nil
}

// Events converts a message into our shared BookEvent type.
//
//   - "book" becomes one event per price level, all marked IsSnapshot.
//   - "price_change" becomes one event per changed level.
//   - Any other message type produces no events.
//
// For Polymarket, MarketID holds the token (asset) ID, because that is what
// the feed identifies a book by. Outcome stays empty: the feed does not say
// which outcome a token is, so that has to come from market metadata later.
func (m Message) Events(received time.Time) ([]schema.BookEvent, error) {
	exchangeTS, err := parseMillis(m.Timestamp)
	if err != nil {
		return nil, err
	}

	switch m.EventType {
	case "book":
		events := make([]schema.BookEvent, 0, len(m.Bids)+len(m.Asks))
		for _, side := range []struct {
			name   string
			levels []Level
		}{{"bid", m.Bids}, {"ask", m.Asks}} {
			for _, l := range side.levels {
				price, size, err := parseLevel(l.Price, l.Size)
				if err != nil {
					return nil, err
				}
				if size == 0 {
					continue // an empty level is not worth storing
				}
				events = append(events, schema.BookEvent{
					Exchange: "polymarket", MarketID: m.AssetID, Side: side.name,
					Price: price, Size: size, Epoch: m.Epoch, Seq: m.Seq,
					IsSnapshot: true, ExchangeTS: exchangeTS, ReceivedTS: received,
				})
			}
		}
		return events, nil

	case "price_change":
		events := make([]schema.BookEvent, 0, len(m.PriceChanges))
		for _, c := range m.PriceChanges {
			side, ok := map[string]string{"BUY": "bid", "SELL": "ask"}[c.Side]
			if !ok {
				return nil, fmt.Errorf("unknown side %q", c.Side)
			}
			price, size, err := parseLevel(c.Price, c.Size)
			if err != nil {
				return nil, err
			}
			events = append(events, schema.BookEvent{
				Exchange: "polymarket", MarketID: c.AssetID, Side: side,
				Price: price, Size: size, Epoch: c.Epoch, Seq: c.Seq,
				ExchangeTS: exchangeTS, ReceivedTS: received,
			})
		}
		return events, nil
	}
	return nil, nil
}

func parseLevel(priceText, sizeText string) (price, size float64, err error) {
	if price, err = strconv.ParseFloat(priceText, 64); err != nil {
		return 0, 0, fmt.Errorf("price: %w", err)
	}
	if size, err = strconv.ParseFloat(sizeText, 64); err != nil {
		return 0, 0, fmt.Errorf("size: %w", err)
	}
	return price, size, nil
}

// parseMillis reads a Unix-milliseconds string. The docs mark the timestamp
// as optional on some messages, so empty gives the zero time, not an error.
func parseMillis(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("timestamp: %w", err)
	}
	return time.UnixMilli(ms), nil
}
