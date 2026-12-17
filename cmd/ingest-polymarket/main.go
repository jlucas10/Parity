// Command ingest-polymarket connects to Polymarket's public market feed and
// prints live order book updates.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	feedURL     = "wss://ws-subscriptions-clob.polymarket.com/ws/market"
	dialTimeout = 10 * time.Second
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

	f := feed{
		url:          feedURL,
		assetIDs:     assetIDs,
		pingInterval: 10 * time.Second, // required by Polymarket
		readTimeout:  30 * time.Second, // three missed PONGs
		minDelay:     time.Second,
		maxDelay:     30 * time.Second,
		stableAfter:  time.Minute,
	}

	// Each connection gets a new tracker, so no book survives a reconnect.
	f.run(ctx, func() func([]byte) error { return newTracker(assetIDs).handle })

	slog.Info("shut down cleanly")
	return nil
}
