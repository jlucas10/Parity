// Package book keeps an in-memory copy of one order book: the total size
// resting at each price, for one outcome of one market.
package book

import (
	"errors"
	"fmt"

	"parity/internal/schema"
)

// ErrOutOfSync means updates were missed, so the book can no longer be trusted.
// The caller has to get a fresh snapshot.
var ErrOutOfSync = errors.New("order book out of sync")

// Level is the total size resting at one price.
type Level struct {
	Price float64
	Size  float64
}

// Book is not safe for use by several goroutines at once. Today only one
// goroutine touches it, so it has no lock.
type Book struct {
	// price -> size. Using a float as a key is safe here because we only store
	// and look up parsed values and never do math on them.
	bids map[float64]float64
	asks map[float64]float64

	ready bool // false until the first snapshot
	epoch string
	seq   int64
}

// New returns an empty book that is waiting for a snapshot.
func New() *Book {
	return &Book{}
}

// Snapshot replaces the whole book. epoch and seq are "" and 0 when the
// exchange did not number the snapshot.
func (b *Book) Snapshot(bids, asks []Level, epoch string, seq int64) {
	// An older snapshot than what we already have would move us backwards.
	if b.ready && epoch != "" && epoch == b.epoch && seq < b.seq {
		return
	}
	b.bids = toMap(bids)
	b.asks = toMap(asks)
	b.epoch, b.seq = epoch, seq
	b.ready = true
}

func toMap(levels []Level) map[float64]float64 {
	m := make(map[float64]float64, len(levels))
	for _, l := range levels {
		if l.Size > 0 {
			m[l.Price] = l.Size
		}
	}
	return m
}

// Apply changes one price level. ev.Size is the new total at ev.Price, and 0
// removes the level.
func (b *Book) Apply(ev schema.BookEvent) error {
	// Without a snapshot there is nothing to apply a change to.
	if !b.ready {
		return nil
	}

	switch {
	case ev.Epoch == "":
		// An unnumbered update is fine only if we were never numbered.
		if b.epoch != "" {
			return fmt.Errorf("%w: unnumbered update after seq %d", ErrOutOfSync, b.seq)
		}
	case b.epoch == "":
		// First numbered update after an unnumbered snapshot: start here.
	case ev.Epoch != b.epoch:
		return fmt.Errorf("%w: epoch changed", ErrOutOfSync)
	case ev.Seq <= b.seq:
		return nil // already applied
	case ev.Seq != b.seq+1:
		return fmt.Errorf("%w: expected seq %d, got %d", ErrOutOfSync, b.seq+1, ev.Seq)
	}

	var side map[float64]float64
	switch ev.Side {
	case "bid":
		side = b.bids
	case "ask":
		side = b.asks
	default:
		return fmt.Errorf("unknown side %q", ev.Side)
	}

	if ev.Size == 0 {
		delete(side, ev.Price)
	} else {
		side[ev.Price] = ev.Size
	}
	b.epoch, b.seq = ev.Epoch, ev.Seq
	return nil
}

// BestBid is the highest price someone will buy at. ok is false if there are
// no bids.
func (b *Book) BestBid() (level Level, ok bool) {
	for price, size := range b.bids {
		if !ok || price > level.Price {
			level, ok = Level{price, size}, true
		}
	}
	return level, ok
}

// BestAsk is the lowest price someone will sell at.
func (b *Book) BestAsk() (level Level, ok bool) {
	for price, size := range b.asks {
		if !ok || price < level.Price {
			level, ok = Level{price, size}, true
		}
	}
	return level, ok
}
