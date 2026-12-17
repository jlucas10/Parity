package main

import (
	"context"
	"log/slog"
	"time"

	"parity/internal/streams"
)

// publisher is the part of the Redis wrapper we use. Naming it here lets the
// tests pass in a fake that fails on demand.
type publisher interface {
	Publish(ctx context.Context, stream string, fields map[string]any) (string, error)
}

// rawPublisher copies every frame we receive onto the raw stream, untouched.
// A nil *rawPublisher is allowed and does nothing, for print-only mode.
type rawPublisher struct {
	pub     publisher
	dropped int       // frames we did not publish
	pauseTo time.Time // after a failure, do not try again before this time
}

// cooldown is how long we leave a failing Redis alone. Trying on every frame
// would slow the feed loop down for as long as Redis is broken.
const cooldown = 5 * time.Second

// publish never returns an error. A Redis outage must not stop the live feed,
// which cannot be replayed, so we count the failure and carry on.
func (r *rawPublisher) publish(ctx context.Context, data []byte, received time.Time) {
	if r == nil || string(data) == "PONG" { // PONG is the heartbeat, not market data
		return
	}
	if received.Before(r.pauseTo) {
		r.dropped++
		return
	}
	_, err := r.pub.Publish(ctx, streams.RawPolymarket, map[string]any{
		"data":        string(data), // the frame exactly as it arrived
		"received_ms": received.UnixMilli(),
	})
	if err != nil {
		r.pauseTo = received.Add(cooldown)
		r.dropped++
		// Log the first failure and then every 100th, so an outage does not
		// fill the terminal with thousands of identical lines.
		if r.dropped == 1 || r.dropped%100 == 0 {
			slog.Warn("could not publish to redis", "error", err, "dropped_total", r.dropped)
		}
	}
}
