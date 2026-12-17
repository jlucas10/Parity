// Package streams is our thin wrapper around Redis Streams, so the services
// share one way of talking to Redis and the Redis library stays in one place.
package streams

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// The Redis library prints its own log lines. Send them through slog instead,
// at debug level, since we already report failures ourselves.
type quietLogger struct{}

func (quietLogger) Printf(ctx context.Context, format string, v ...interface{}) {
	slog.Debug(fmt.Sprintf(format, v...))
}

func init() { redis.SetLogger(quietLogger{}) }

// Stream names. Services that write and read the same stream must agree on
// the name, so they live here and not in each service.
const (
	RawPolymarket = "raw:polymarket"
)

// maxLen is roughly how many entries a stream keeps. Without a limit a stream
// would grow until Redis runs out of memory.
const maxLen = 100_000

// Publisher appends entries to Redis streams.
type Publisher struct {
	rdb *redis.Client
}

// NewPublisher prepares a client. It does not connect yet; call Ping to check.
func NewPublisher(addr string) *Publisher {
	return &Publisher{rdb: redis.NewClient(&redis.Options{
		Addr: addr,
		// Fail fast. The defaults retry and wait for seconds, and the caller
		// is our live feed loop, which must not be held up by a dead Redis.
		DialTimeout:  time.Second,
		ReadTimeout:  time.Second,
		WriteTimeout: time.Second,
		MaxRetries:   -1, // -1 turns the library's automatic retries off
	})}
}

// Ping checks that Redis is reachable.
func (p *Publisher) Ping(ctx context.Context) error {
	if err := p.rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

// Publish adds one entry (a set of field/value pairs) to the end of a stream
// and returns the ID Redis gave it. IDs look like "1797387349182-0": the
// millisecond time plus a counter, and they always increase.
func (p *Publisher) Publish(ctx context.Context, stream string, fields map[string]any) (string, error) {
	id, err := p.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: stream,
		MaxLen: maxLen,
		Approx: true, // "~": trim in whole chunks, which is much cheaper
		Values: fields,
	}).Result()
	if err != nil {
		return "", fmt.Errorf("add to %s: %w", stream, err)
	}
	return id, nil
}

// Close releases the connection.
func (p *Publisher) Close() error {
	return p.rdb.Close()
}
