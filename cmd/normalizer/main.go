// Command normalizer reads raw exchange frames from a Redis stream, converts
// them into BookEvents and stores them in TimescaleDB.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"parity/internal/store"
	"parity/internal/streams"
)

const (
	group     = "normalizer"
	batchSize = 500
	// How long to wait for new entries. Short, so Ctrl+C is noticed quickly.
	blockFor = 2 * time.Second
	// How long to wait after a failure before trying again.
	retryAfter = 2 * time.Second
	// How often to report progress.
	reportEvery = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("normalizer stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	dbURL, redisAddr := os.Getenv("DATABASE_URL"), os.Getenv("REDIS_ADDR")
	if dbURL == "" || redisAddr == "" {
		return errors.New("DATABASE_URL and REDIS_ADDR must be set (see .env.example)")
	}
	// The consumer name identifies this process inside the group. It must stay
	// the same across restarts, or pending entries would belong to a ghost.
	name := os.Getenv("NORMALIZER_NAME")
	if name == "" {
		name = "normalizer-1"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer db.Close()
	// The normalizer owns the database layout, so it applies migrations.
	if err := db.Migrate(ctx); err != nil {
		return err
	}

	c := streams.NewConsumer(redisAddr, streams.RawPolymarket, group, name)
	defer c.Close()
	if err := c.EnsureGroup(ctx); err != nil {
		return err
	}
	slog.Info("normalizer started", "stream", streams.RawPolymarket, "group", group, "consumer", name)

	var total stats
	lastReport := time.Now()
	for ctx.Err() == nil {
		s, err := step(ctx, c, db)
		total.add(s)
		if err != nil {
			if ctx.Err() != nil {
				break // we were asked to stop; this error is expected
			}
			slog.Error("batch failed, will retry", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(retryAfter):
			}
		}
		if time.Since(lastReport) >= reportEvery && total.entries > 0 {
			slog.Info("progress", "entries", total.entries, "rows_new", total.inserted,
				"rows_duplicate", total.events-total.inserted, "bad", total.bad)
			lastReport = time.Now()
		}
	}
	slog.Info("shut down cleanly", "entries", total.entries, "rows_new", total.inserted)
	return nil
}

type stats struct{ entries, events, inserted, bad int }

func (s *stats) add(o stats) {
	s.entries += o.entries
	s.events += o.events
	s.inserted += o.inserted
	s.bad += o.bad
}

// step handles one batch: read, convert, save, then acknowledge.
func step(ctx context.Context, c *streams.Consumer, db *store.Store) (stats, error) {
	// Entries we were given earlier but never finished come first.
	entries, err := c.ReadPending(ctx, batchSize)
	if err == nil && len(entries) == 0 {
		entries, err = c.ReadNew(ctx, batchSize, blockFor)
	}
	if err != nil || len(entries) == 0 {
		return stats{}, err
	}

	rows, bad := entriesToRows(entries)
	inserted, err := db.InsertEvents(ctx, rows)
	if err != nil {
		return stats{}, err // not acknowledged: they stay pending and are retried
	}

	// Acknowledge only after the rows are safely stored.
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	if err := c.Ack(ctx, ids...); err != nil {
		return stats{}, err // rows are stored; the retry will skip them as duplicates
	}
	return stats{entries: len(entries), events: len(rows), inserted: inserted, bad: bad}, nil
}
