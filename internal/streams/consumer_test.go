package streams

import (
	"context"
	"os"
	"testing"
	"time"
)

// Needs a real Redis (`make up`); skipped without one.
func TestConsumerGroupFlow(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	p := NewPublisher(addr)
	defer p.Close()
	if err := p.Ping(ctx); err != nil {
		skipOrFail(t, "no Redis at %s: %v", addr, err)
	}

	stream := "test:" + t.Name()
	defer p.rdb.Del(ctx, stream)

	// An entry that exists before the group does.
	if _, err := p.Publish(ctx, stream, map[string]any{"data": "one"}); err != nil {
		t.Fatal(err)
	}

	c := NewConsumer(addr, stream, "g", "c1")
	defer c.Close()
	for i := 0; i < 2; i++ { // creating the group twice must be harmless
		if err := c.EnsureGroup(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// 1. The group sees the old entry.
	got, err := c.ReadNew(ctx, 10, 100*time.Millisecond)
	if err != nil || len(got) != 1 || got[0].Fields["data"] != "one" {
		t.Fatalf("ReadNew = %v, %v", got, err)
	}

	// 2. Not acknowledged yet, so it is still pending and comes back.
	pending, err := c.ReadPending(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].ID != got[0].ID {
		t.Fatalf("ReadPending before ack = %v, %v", pending, err)
	}

	// 3. After the ack it is gone, and new reads see nothing.
	if err := c.Ack(ctx, got[0].ID); err != nil {
		t.Fatal(err)
	}
	if pending, _ = c.ReadPending(ctx, 10); len(pending) != 0 {
		t.Errorf("pending after ack = %v, want none", pending)
	}
	if again, _ := c.ReadNew(ctx, 10, 100*time.Millisecond); len(again) != 0 {
		t.Errorf("ReadNew after ack = %v, want none", again)
	}
}
