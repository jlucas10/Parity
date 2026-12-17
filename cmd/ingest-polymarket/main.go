// Command ingest-polymarket connects to Polymarket's public market feed and
// prints live order book updates.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"parity/internal/streams"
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

	// Redis is optional: without REDIS_ADDR we only print.
	var rawPub *rawPublisher
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		p := streams.NewPublisher(addr)
		defer p.Close()
		// Failing here is deliberate: a wrong address is a setup mistake and
		// should be loud. (An outage later on is handled differently.)
		if err := p.Ping(ctx); err != nil {
			return fmt.Errorf("redis not reachable at %s (is `make up` running?): %w", addr, err)
		}
		rawPub = &rawPublisher{pub: p}
		slog.Info("publishing raw frames", "stream", streams.RawPolymarket, "redis", addr)
	}

	// Each connection gets a new tracker, so no book survives a reconnect.
	f.run(ctx, func() func([]byte) error {
		t := newTracker(assetIDs)
		return func(data []byte) error {
			// Publish first: the raw frame is worth keeping even if the book
			// then tells us we have fallen out of sync.
			rawPub.publish(ctx, data, time.Now())
			return t.handle(data)
		}
	})

	slog.Info("shut down cleanly")
	return nil
}
