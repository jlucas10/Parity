package store

import (
	"context"
	"os"
	"testing"
	"time"

	"parity/internal/schema"
)

// Needs the real database (run `make up` first). It is skipped when there is
// none, so a skipped run proves nothing: CI has no database yet.
func TestMigrateAndInsert(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://parity:parity@localhost:5433/parity?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	s, err := Open(ctx, url)
	if err != nil {
		t.Skipf("no database: %v", err)
	}
	defer s.Close()

	// Running migrations twice must be harmless.
	for i := 0; i < 2; i++ {
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// A unique source ID, so this test never collides with real data.
	source := "test-" + time.Now().Format(time.RFC3339Nano)
	defer s.pool.Exec(ctx, `DELETE FROM book_events WHERE source_id = $1`, source)

	rows := []Row{
		{SourceID: source, SourceIdx: 0, Event: schema.BookEvent{
			Exchange: "polymarket", MarketID: "tok", Side: "bid", Price: 0.4, Size: 10,
			Epoch: "e", Seq: 1, ExchangeTS: time.UnixMilli(1000), ReceivedTS: time.UnixMilli(2000)}},
		{SourceID: source, SourceIdx: 1, Event: schema.BookEvent{ // no exchange timestamp
			Exchange: "polymarket", MarketID: "tok", Side: "ask", Price: 0.6, Size: 5,
			IsSnapshot: true, ReceivedTS: time.UnixMilli(2000)}},
	}

	got, err := s.InsertEvents(ctx, rows)
	if err != nil || got != 2 {
		t.Fatalf("first insert = %d, %v; want 2, nil", got, err)
	}
	// The same rows again must be ignored, not duplicated and not an error.
	got, err = s.InsertEvents(ctx, rows)
	if err != nil || got != 0 {
		t.Fatalf("repeat insert = %d, %v; want 0, nil", got, err)
	}

	var n int
	var nullTS bool
	err = s.pool.QueryRow(ctx,
		`SELECT count(*), bool_or(exchange_ts IS NULL) FROM book_events WHERE source_id = $1`, source).Scan(&n, &nullTS)
	if err != nil || n != 2 || !nullTS {
		t.Errorf("rows = %d, null timestamp present = %v, err = %v", n, nullTS, err)
	}
}
