package main

import (
	"fmt"
	"log/slog"
	"time"

	"parity/internal/book"
	"parity/internal/polymarket"
	"parity/internal/schema"
)

// tracker turns feed messages into up-to-date order books, one per token we
// asked for. A tracker lives only as long as one connection.
type tracker struct {
	books map[string]*book.Book // key: token ID
}

func newTracker(assetIDs []string) *tracker {
	books := make(map[string]*book.Book, len(assetIDs))
	for _, id := range assetIDs {
		books[id] = book.New()
	}
	return &tracker{books: books}
}

// handle processes one websocket frame. An error means our books can no longer
// be trusted, and the caller should reconnect to get new snapshots.
func (t *tracker) handle(data []byte) error {
	received := time.Now()

	// A closed or unknown market gets an empty list, then silence. Without
	// this warning that looks the same as a quiet market.
	if string(data) == "[]" {
		slog.Warn("server returned no book: is the market closed or the token ID wrong?")
		return nil
	}

	msgs, err := polymarket.Parse(data)
	if err != nil {
		// Do not reconnect for one unreadable message. If it held a book
		// change, the next seq check will notice the gap.
		slog.Warn("skipping message", "error", err)
		return nil
	}

	for _, msg := range msgs {
		events, err := msg.Events(received)
		if err != nil {
			return err
		}
		switch msg.EventType {
		case "book":
			t.snapshot(msg, events)
		case "price_change":
			err = t.changes(events)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *tracker) snapshot(msg polymarket.Message, events []schema.BookEvent) {
	b, ok := t.books[msg.AssetID]
	if !ok {
		return // not a token we asked for
	}
	var bids, asks []book.Level
	for _, ev := range events {
		l := book.Level{Price: ev.Price, Size: ev.Size}
		if ev.Side == "bid" {
			bids = append(bids, l)
		} else {
			asks = append(asks, l)
		}
	}
	b.Snapshot(bids, asks, msg.Epoch, msg.Seq)

	fmt.Printf("BOOK   %s  bids=%d asks=%d  %s\n", short(msg.AssetID), len(bids), len(asks), top(b))
}

func (t *tracker) changes(events []schema.BookEvent) error {
	for _, ev := range events {
		// The feed also sends the mirrored change for the market's other
		// outcome. We only keep books for the tokens we asked for.
		b, ok := t.books[ev.MarketID]
		if !ok {
			continue
		}
		if err := b.Apply(ev); err != nil {
			return fmt.Errorf("token %s: %w", short(ev.MarketID), err)
		}
		fmt.Printf("CHANGE %s  %s %v size=%v  seq=%d  %s  lag=%s\n",
			short(ev.MarketID), ev.Side, ev.Price, ev.Size, ev.Seq, top(b),
			ev.ReceivedTS.Sub(ev.ExchangeTS).Round(time.Millisecond))
	}
	return nil
}

// top describes the best bid and ask of a book.
func top(b *book.Book) string {
	bid, ask := "-", "-"
	if l, ok := b.BestBid(); ok {
		bid = fmt.Sprint(l.Price)
	}
	if l, ok := b.BestAsk(); ok {
		ask = fmt.Sprint(l.Price)
	}
	return "best_bid=" + bid + " best_ask=" + ask
}

// short trims the very long token IDs so lines stay readable.
func short(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}
