// Package store reads and writes TimescaleDB. It is the only package that
// knows SQL, so the rest of the project deals in Go types.
package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"parity/internal/schema"
)

// Store wraps a pool of database connections. A pool keeps several
// connections open and lends them out, which is faster than connecting for
// every query.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to the database and checks that it answers.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases all connections.
func (s *Store) Close() { s.pool.Close() }

// Row is an event plus where it came from. SourceID and SourceIdx together
// identify a row, which is what makes inserting the same row twice harmless.
type Row struct {
	Event     schema.BookEvent
	SourceID  string // Redis stream entry ID
	SourceIdx int    // position of the event inside that entry
}

const insertSQL = `
INSERT INTO book_events
    (received_ts, exchange_ts, exchange, market_id, outcome, side, price, size,
     epoch, seq, is_snapshot, source_id, source_idx)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT DO NOTHING`

// InsertEvents saves rows in a single round trip to the database and returns
// how many were new. Rows that already existed are skipped, not an error.
func (s *Store) InsertEvents(ctx context.Context, rows []Row) (inserted int, err error) {
	if len(rows) == 0 {
		return 0, nil
	}

	// A Batch sends all the statements together instead of waiting for an
	// answer after each one. With thousands of rows that matters a lot.
	var batch pgx.Batch
	for _, r := range rows {
		e := r.Event
		// An exchange that sent no timestamp is stored as NULL, not year 1.
		var exchangeTS *time.Time
		if !e.ExchangeTS.IsZero() {
			exchangeTS = &e.ExchangeTS
		}
		batch.Queue(insertSQL, e.ReceivedTS, exchangeTS, e.Exchange, e.MarketID, e.Outcome,
			e.Side, e.Price, e.Size, e.Epoch, e.Seq, e.IsSnapshot, r.SourceID, r.SourceIdx)
	}

	results := s.pool.SendBatch(ctx, &batch)
	defer results.Close()
	for range rows {
		tag, err := results.Exec()
		if err != nil {
			return inserted, fmt.Errorf("insert: %w", err)
		}
		inserted += int(tag.RowsAffected())
	}
	return inserted, nil
}
