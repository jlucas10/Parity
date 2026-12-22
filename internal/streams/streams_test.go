package streams

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// This test needs a real Redis (run `make up` first). If there isn't one, it
// is skipped on a developer machine and fails in CI.
func TestPublishAndRead(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	p := NewPublisher(addr)
	defer p.Close()
	if err := p.Ping(ctx); err != nil {
		skipOrFail(t, "no Redis at %s: %v", addr, err)
	}

	// A throwaway stream name, so the test never touches real data.
	stream := "test:" + t.Name()
	defer p.rdb.Del(ctx, stream)

	id, err := p.Publish(ctx, stream, map[string]any{"data": `{"hello":"world"}`, "received_ms": 123})
	if err != nil {
		t.Fatal(err)
	}

	// XRANGE reads entries back; "-" and "+" mean "from the start to the end".
	entries, err := p.rdb.XRange(ctx, stream, "-", "+").Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != id {
		t.Fatalf("got %v, want one entry with id %s", entries, id)
	}
	if got := entries[0].Values["data"]; got != `{"hello":"world"}` {
		t.Errorf("data = %v", got)
	}
	_ = redis.Nil // keep the import explicit for readers: redis.Nil means "not found"
}

// skipOrFail is for tests that need a service we could not reach. On a
// developer machine we skip. In CI (GitHub sets CI=true) a missing service is
// a broken setup, and a skipped test would hide it.
func skipOrFail(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("CI") != "" {
		t.Fatalf(format, args...)
	}
	t.Skipf(format, args...)
}
