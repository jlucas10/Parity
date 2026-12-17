package polymarket

import (
	"testing"
	"time"
)

// A table-driven test: each row is one case, and one loop runs them all.
// The samples are shortened versions of what the live feed sent.
func TestParse(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantTypes []string
		wantErr   bool
	}{
		{name: "heartbeat reply is ignored", input: `PONG`},
		{name: "empty list for a closed market", input: `[]`},
		{
			name:      "snapshot arrives as an array",
			input:     `[{"event_type":"book","asset_id":"1","bids":[{"price":"0.5","size":"10"}],"asks":[]}]`,
			wantTypes: []string{"book"},
		},
		{
			name:      "update arrives as an object",
			input:     `{"event_type":"price_change","price_changes":[{"asset_id":"1","price":"0.5","size":"0","side":"BUY","epoch":"abc","seq":42}]}`,
			wantTypes: []string{"price_change"},
		},
		{name: "broken JSON is an error", input: `{"event_type":`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, err := Parse([]byte(tt.input))
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr = %v", err, tt.wantErr)
			}
			if len(msgs) != len(tt.wantTypes) {
				t.Fatalf("got %d messages, want %d", len(msgs), len(tt.wantTypes))
			}
			for i, m := range msgs {
				if m.EventType != tt.wantTypes[i] {
					t.Errorf("message %d type = %q, want %q", i, m.EventType, tt.wantTypes[i])
				}
			}
		})
	}
}

func TestEvents(t *testing.T) {
	received := time.UnixMilli(2000)

	t.Run("snapshot makes one event per level", func(t *testing.T) {
		msg := Message{
			EventType: "book", AssetID: "tok", Timestamp: "1000",
			Bids: []Level{{"0.4", "10"}, {"0.3", "0"}}, // the zero-size level is dropped
			Asks: []Level{{"0.6", "5"}},
		}
		events, err := msg.Events(received)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 2 {
			t.Fatalf("got %d events, want 2", len(events))
		}
		for _, e := range events {
			if !e.IsSnapshot || e.MarketID != "tok" || e.Exchange != "polymarket" {
				t.Errorf("unexpected event %+v", e)
			}
			if e.ExchangeTS != time.UnixMilli(1000) || e.ReceivedTS != received {
				t.Errorf("timestamps wrong: %+v", e)
			}
		}
	})

	t.Run("price change maps BUY to bid and SELL to ask", func(t *testing.T) {
		msg := Message{
			EventType: "price_change", Timestamp: "1000",
			PriceChanges: []PriceChange{
				{AssetID: "a", Price: "0.5", Size: "7", Side: "BUY", Epoch: "e", Seq: 9},
				{AssetID: "b", Price: "0.5", Size: "0", Side: "SELL", Epoch: "e", Seq: 9},
			},
		}
		events, err := msg.Events(received)
		if err != nil {
			t.Fatal(err)
		}
		if events[0].Side != "bid" || events[1].Side != "ask" {
			t.Errorf("sides = %s, %s", events[0].Side, events[1].Side)
		}
		if events[0].Seq != 9 || events[0].Epoch != "e" || events[0].IsSnapshot {
			t.Errorf("event = %+v", events[0])
		}
	})

	t.Run("bad data is an error, other types are ignored", func(t *testing.T) {
		bad := Message{EventType: "price_change", PriceChanges: []PriceChange{{Side: "SIDEWAYS"}}}
		if _, err := bad.Events(received); err == nil {
			t.Error("expected an error for an unknown side")
		}
		if events, err := (Message{EventType: "last_trade_price"}).Events(received); err != nil || events != nil {
			t.Errorf("got %v, %v; want nothing", events, err)
		}
	})
}
