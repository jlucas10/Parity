package streams

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Entry is one item read from a stream.
type Entry struct {
	ID     string
	Fields map[string]string
}

// Consumer reads a stream as part of a consumer group. Redis remembers which
// entries the group has been given and which have been acknowledged.
type Consumer struct {
	rdb    *redis.Client
	stream string
	group  string
	name   string // identifies this consumer inside the group
}

// NewConsumer prepares a client. Call EnsureGroup before reading.
func NewConsumer(addr, stream, group, name string) *Consumer {
	return &Consumer{
		rdb: redis.NewClient(&redis.Options{
			Addr:        addr,
			DialTimeout: time.Second,
			// Must be longer than the longest BLOCK we ask for in ReadNew,
			// or the client would give up before Redis answers.
			ReadTimeout:  10 * time.Second,
			WriteTimeout: time.Second,
			MaxRetries:   -1,
		}),
		stream: stream,
		group:  group,
		name:   name,
	}
}

// EnsureGroup creates the group if it does not exist yet. A new group starts
// at the very beginning of the stream, so it also gets the entries that were
// added before it existed. MKSTREAM creates the stream if the ingestor has
// not written anything yet.
func (c *Consumer) EnsureGroup(ctx context.Context) error {
	err := c.rdb.XGroupCreateMkStream(ctx, c.stream, c.group, "0").Err()
	// "BUSYGROUP" means it already exists, which is exactly what we want.
	if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("create group %s: %w", c.group, err)
	}
	return nil
}

// ReadPending returns entries that were given to this consumer earlier but
// never acknowledged, for example because we crashed. It does not wait.
func (c *Consumer) ReadPending(ctx context.Context, count int64) ([]Entry, error) {
	return c.read(ctx, "0", count, -1)
}

// ReadNew waits up to block for entries nobody in the group has seen yet.
// An empty result after the wait is normal on a quiet stream.
func (c *Consumer) ReadNew(ctx context.Context, count int64, block time.Duration) ([]Entry, error) {
	return c.read(ctx, ">", count, block)
}

func (c *Consumer) read(ctx context.Context, id string, count int64, block time.Duration) ([]Entry, error) {
	streams, err := c.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    c.group,
		Consumer: c.name,
		Streams:  []string{c.stream, id},
		Count:    count,
		Block:    block, // negative means do not wait at all
	}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil // nothing arrived within the wait
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", c.stream, err)
	}

	var entries []Entry
	for _, s := range streams {
		for _, m := range s.Messages {
			fields := make(map[string]string, len(m.Values))
			for k, v := range m.Values {
				fields[k] = fmt.Sprint(v)
			}
			entries = append(entries, Entry{ID: m.ID, Fields: fields})
		}
	}
	return entries, nil
}

// Ack tells Redis these entries are fully handled and must not be delivered
// again.
func (c *Consumer) Ack(ctx context.Context, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := c.rdb.XAck(ctx, c.stream, c.group, ids...).Err(); err != nil {
		return fmt.Errorf("ack: %w", err)
	}
	return nil
}

// Close releases the connection.
func (c *Consumer) Close() error { return c.rdb.Close() }
