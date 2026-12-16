// Command ingest-polymarket connects to Polymarket's public market feed and
// prints live order book updates.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

const (
	feedURL      = "wss://ws-subscriptions-clob.polymarket.com/ws/market"
	pingInterval = 10 * time.Second // required by Polymarket
	dialTimeout  = 10 * time.Second
	// The library rejects messages over 32 KB by default. A snapshot of a busy
	// book can be bigger than that, so we raise the limit.
	readLimit = 16 << 20 // 16 MB
)

// main only handles the exit code. The work is in run, because os.Exit skips
// deferred cleanup, so we don't want it in a function that uses defer.
func main() {
	if err := run(); err != nil {
		slog.Error("ingest-polymarket stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	// Config comes from the environment, e.g. POLYMARKET_ASSET_IDS=123,456
	raw := os.Getenv("POLYMARKET_ASSET_IDS")
	if raw == "" {
		return errors.New("POLYMARKET_ASSET_IDS is not set (comma-separated token IDs)")
	}
	assetIDs := strings.Split(raw, ",")

	// ctx is cancelled on Ctrl+C (SIGINT) or a "please stop" from Docker
	// (SIGTERM). Everything that takes ctx then stops.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conn, err := connect(ctx, assetIDs)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	slog.Info("subscribed", "assets", len(assetIDs))

	// The buffer lets the reader get ahead during a short burst.
	frames := make(chan []byte, 100)
	readErr := make(chan error, 1)

	go func() { readErr <- readLoop(ctx, conn, frames) }()
	go pingLoop(ctx, conn)

	// This loop ends when readLoop closes the channel.
	for data := range frames {
		msgs, err := parseMessages(data)
		if err != nil {
			// One bad message should not take down the whole feed.
			slog.Warn("skipping message", "error", err)
			continue
		}
		for _, msg := range msgs {
			printMessage(msg, assetIDs, time.Now())
		}
	}

	err = <-readErr
	// If we asked to stop, the read error is expected and is not a failure.
	if ctx.Err() != nil {
		slog.Info("shut down cleanly")
		return nil
	}
	return err
}

// connect dials the feed and sends the subscribe message.
func connect(ctx context.Context, assetIDs []string) (*websocket.Conn, error) {
	// A separate, shorter deadline so a hanging dial fails instead of waiting.
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	conn, _, err := websocket.Dial(dialCtx, feedURL, nil)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	conn.SetReadLimit(readLimit)

	sub, err := json.Marshal(map[string]any{"assets_ids": assetIDs, "type": "market"})
	if err != nil {
		conn.CloseNow()
		return nil, fmt.Errorf("encode subscribe: %w", err)
	}
	if err := conn.Write(dialCtx, websocket.MessageText, sub); err != nil {
		conn.CloseNow()
		return nil, fmt.Errorf("subscribe: %w", err)
	}
	return conn, nil
}

// readLoop copies frames from the socket into out until something fails or ctx
// is cancelled. "chan<-" means this function may only send on the channel.
// The sender closes a channel, never the receiver.
func readLoop(ctx context.Context, conn *websocket.Conn, out chan<- []byte) error {
	defer close(out)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}
		out <- data
	}
}

// pingLoop sends the heartbeat. It is safe to write here while readLoop reads.
func pingLoop(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		// select waits for whichever of these happens first.
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := conn.Write(ctx, websocket.MessageText, []byte("PING")); err != nil {
				// readLoop will hit the same broken connection and report it.
				return
			}
		}
	}
}

// printMessage shows the assets we asked for. The feed also sends the mirrored
// changes for a market's other outcome, which we leave out here.
func printMessage(msg message, assetIDs []string, received time.Time) {
	switch msg.EventType {
	case "book":
		fmt.Printf("BOOK   %s  bids=%d asks=%d  best_bid=%s best_ask=%s\n",
			short(msg.AssetID), len(msg.Bids), len(msg.Asks),
			best(msg.Bids, true), best(msg.Asks, false))
	case "price_change":
		for _, c := range msg.PriceChanges {
			if !slices.Contains(assetIDs, c.AssetID) {
				continue
			}
			fmt.Printf("CHANGE %s  %-4s price=%s size=%s  seq=%d lag=%s\n",
				short(c.AssetID), c.Side, c.Price, c.Size, c.Seq, lag(msg.Timestamp, received))
		}
	}
}

// best returns the highest bid or the lowest ask. We search the whole list
// because the docs don't promise any ordering.
func best(levels []level, highest bool) string {
	bestText, bestValue := "-", 0.0
	for _, l := range levels {
		v, err := strconv.ParseFloat(l.Price, 64)
		if err != nil {
			continue
		}
		if bestText == "-" || (highest && v > bestValue) || (!highest && v < bestValue) {
			bestText, bestValue = l.Price, v
		}
	}
	return bestText
}

// lag is our receive time minus the exchange's timestamp. It includes any
// difference between the two computers' clocks, so treat it as approximate.
func lag(timestampMillis string, received time.Time) string {
	ms, err := strconv.ParseInt(timestampMillis, 10, 64)
	if err != nil {
		return "?"
	}
	return received.Sub(time.UnixMilli(ms)).Round(time.Millisecond).String()
}

// short trims the very long token IDs so lines stay readable.
func short(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}
