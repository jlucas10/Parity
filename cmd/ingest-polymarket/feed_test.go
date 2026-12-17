package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		full    time.Duration // the wait before jitter
	}{
		{0, time.Second},
		{1, 2 * time.Second},
		{3, 8 * time.Second},
		{10, 30 * time.Second},   // capped
		{1000, 30 * time.Second}, // must not overflow
	}
	for _, tt := range tests {
		got := backoff(tt.attempt, time.Second, 30*time.Second)
		if got < tt.full/2 || got > tt.full {
			t.Errorf("attempt %d: got %v, want between %v and %v", tt.attempt, got, tt.full/2, tt.full)
		}
	}
}

// Both cases run a fake server on this machine. Each connection gets one
// message, and then the server misbehaves. A second message can only arrive if
// the client reconnected and subscribed again.
func TestRunReconnects(t *testing.T) {
	tests := []struct {
		name   string
		silent bool  // true: stay connected but say nothing. false: hang up.
		reject error // returned by the handler for the first message
	}{
		{name: "server hangs up", silent: false},
		{name: "server goes silent", silent: true},
		{name: "handler rejects a message", silent: true, reject: errors.New("gap")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				if _, _, err := conn.Read(r.Context()); err != nil { // the subscribe
					return
				}
				conn.Write(r.Context(), websocket.MessageText, []byte("hello"))
				if tt.silent {
					conn.Read(r.Context()) // blocks until the client gives up
				}
			}))
			defer server.Close()

			f := feed{
				url:          server.URL,
				assetIDs:     []string{"1"},
				pingInterval: time.Minute, // no pings during this short test
				readTimeout:  50 * time.Millisecond,
				minDelay:     time.Millisecond,
				maxDelay:     10 * time.Millisecond,
				stableAfter:  time.Minute,
			}

			// The timeout stops the test from hanging if reconnect is broken.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			received := 0
			f.run(ctx, func() func([]byte) error {
				return func([]byte) error {
					received++
					if received == 2 {
						cancel()
						return nil
					}
					return tt.reject
				}
			})

			if received < 2 {
				t.Fatalf("received %d messages, want 2 (no reconnect)", received)
			}
		})
	}
}
