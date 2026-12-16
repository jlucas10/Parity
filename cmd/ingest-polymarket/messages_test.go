package main

import "testing"

// A table-driven test: each row is one case, and one loop runs them all.
// The samples are shortened versions of what the live feed sent.
func TestParseMessages(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantTypes []string
		wantErr   bool
	}{
		{
			name:      "heartbeat reply is ignored",
			input:     `PONG`,
			wantTypes: nil,
		},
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
		{
			name:    "broken JSON is an error",
			input:   `{"event_type":`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, err := parseMessages([]byte(tt.input))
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

func TestBest(t *testing.T) {
	levels := []level{{Price: "0.2"}, {Price: "0.5"}, {Price: "0.1"}}

	if got := best(levels, true); got != "0.5" {
		t.Errorf("highest = %s, want 0.5", got)
	}
	if got := best(levels, false); got != "0.1" {
		t.Errorf("lowest = %s, want 0.1", got)
	}
	if got := best(nil, true); got != "-" {
		t.Errorf("empty = %s, want -", got)
	}
}
