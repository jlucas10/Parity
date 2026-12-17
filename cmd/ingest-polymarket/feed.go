package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/coder/websocket"
)

// feed holds everything needed to keep one subscription alive. The timings are
// fields, not constants, so tests can use milliseconds instead of seconds.
type feed struct {
	url      string
	assetIDs []string

	pingInterval time.Duration
	readTimeout  time.Duration // no traffic for this long means the link is dead
	minDelay     time.Duration // first reconnect wait
	maxDelay     time.Duration // longest reconnect wait
	stableAfter  time.Duration // a connection this old resets the wait
}

// run keeps the feed connected until ctx is cancelled. It calls newHandler for
// each connection and passes that connection's frames to the handler. If the
// handler returns an error, run drops the connection and starts over.
func (f feed) run(ctx context.Context, newHandler func() func(data []byte) error) {
	attempt := 0
	for {
		started := time.Now()
		err := f.stream(ctx, newHandler()) // blocks for as long as the connection works
		if ctx.Err() != nil {
			return // we were asked to stop
		}

		if time.Since(started) >= f.stableAfter {
			attempt = 0
		}
		wait := backoff(attempt, f.minDelay, f.maxDelay)
		attempt++
		slog.Warn("disconnected, will reconnect", "error", err, "wait", wait.Round(time.Millisecond))

		// Not time.Sleep, because Ctrl+C must work while we are waiting.
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// backoff doubles the wait on every failed attempt, up to max. It then picks a
// random point in the upper half ("jitter"), so that many clients do not all
// retry at the same instant.
func backoff(attempt int, min, max time.Duration) time.Duration {
	d := min
	for i := 0; i < attempt && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	return d/2 + rand.N(d/2+1)
}

// stream handles one connection from dial to failure.
func (f feed) stream(ctx context.Context, handle func(data []byte) error) error {
	// Cancelling on return stops this connection's ping goroutine. Without it,
	// every reconnect would leave one more goroutine behind (a "leak").
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	conn, err := f.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	slog.Info("subscribed", "assets", len(f.assetIDs))

	// The buffer lets the reader get ahead during a short burst.
	frames := make(chan []byte, 100)
	readErr := make(chan error, 1)

	go func() { readErr <- f.readLoop(ctx, conn, frames) }()
	go f.pingLoop(ctx, conn)

	// This loop ends when readLoop closes the channel.
	for data := range frames {
		if err := handle(data); err != nil {
			return err // the deferred cancel stops the other goroutines
		}
	}
	return <-readErr
}

// connect dials the feed and sends the subscribe message.
func (f feed) connect(ctx context.Context) (*websocket.Conn, error) {
	// A separate, shorter deadline so a hanging dial fails instead of waiting.
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	conn, _, err := websocket.Dial(dialCtx, f.url, nil)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	conn.SetReadLimit(readLimit)

	sub, err := json.Marshal(map[string]any{"assets_ids": f.assetIDs, "type": "market"})
	if err != nil {
		conn.CloseNow()
		return nil, fmt.Errorf("encode subscribe: %w", err)
	}
	if err := conn.Write(dialCtx, websocket.MessageText, sub); err != nil {
		conn.CloseNow()
		return nil, fmt.Errorf("subscribe: %w", err)
	}
	return conn, nil
}

// readLoop copies frames from the socket into out until something fails or ctx
// is cancelled. "chan<-" means this function may only send on the channel.
// The sender closes a channel, never the receiver.
func (f feed) readLoop(ctx context.Context, conn *websocket.Conn, out chan<- []byte) error {
	defer close(out)
	for {
		// A fresh deadline for every read. PONGs arrive every ping interval, so
		// hitting it means the server has stopped talking to us.
		readCtx, cancel := context.WithTimeout(ctx, f.readTimeout)
		_, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}
		// Also watch ctx: if stream has stopped receiving and the channel is
		// full, a plain send would block this goroutine forever.
		select {
		case out <- data:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// pingLoop sends the heartbeat. It is safe to write here while readLoop reads.
func (f feed) pingLoop(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(f.pingInterval)
	defer ticker.Stop()
	for {
		// select waits for whichever of these happens first.
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := conn.Write(ctx, websocket.MessageText, []byte("PING")); err != nil {
				// readLoop will hit the same broken connection and report it.
				return
			}
		}
	}
}
