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
	"slices"
	"strconv"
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

	f.run(ctx, func(data []byte) {
		msgs, err := parseMessages(data)
		if err != nil {
			// One bad message should not take down the whole feed.
			slog.Warn("skipping message", "error", err)
			return
		}
		// A closed or unknown market gets an empty list, then silence. Without
		// this warning that looks the same as a quiet market.
		if string(data) == "[]" {
			slog.Warn("server returned no book: is the market closed or the token ID wrong?")
		}
		for _, msg := range msgs {
			printMessage(msg, assetIDs, time.Now())
		}
	})

	slog.Info("shut down cleanly")
	return nil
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
