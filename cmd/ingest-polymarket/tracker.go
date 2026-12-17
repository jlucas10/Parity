package main

import (
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"parity/internal/book"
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

	msgs, err := parseMessages(data)
	if err != nil {
		// Do not reconnect for one unreadable message. If it held a book
		// change, the next seq check will notice the gap.
		slog.Warn("skipping message", "error", err)
		return nil
	}

	for _, msg := range msgs {
		switch msg.EventType {
		case "book":
			err = t.snapshot(msg)
		case "price_change":
			err = t.changes(msg, received)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *tracker) snapshot(msg message) error {
	b, ok := t.books[msg.AssetID]
	if !ok {
		return nil // not a token we asked for
	}
	bids, err := toLevels(msg.Bids)
	if err != nil {
		return fmt.Errorf("bids: %w", err)
	}
	asks, err := toLevels(msg.Asks)
	if err != nil {
		return fmt.Errorf("asks: %w", err)
	}
	b.Snapshot(bids, asks, msg.Epoch, msg.Seq)

	fmt.Printf("BOOK   %s  bids=%d asks=%d  %s\n", short(msg.AssetID), len(bids), len(asks), top(b))
	return nil
}

func (t *tracker) changes(msg message, received time.Time) error {
	for _, c := range msg.PriceChanges {
		// The feed also sends the mirrored change for the market's other
		// outcome. We only keep books for the tokens we asked for.
		b, ok := t.books[c.AssetID]
		if !ok {
			continue
		}
		ev, err := toEvent(msg, c, received)
		if err != nil {
			return err
		}
		if err := b.Apply(ev); err != nil {
			return fmt.Errorf("token %s: %w", short(c.AssetID), err)
		}
		fmt.Printf("CHANGE %s  %s %v size=%v  seq=%d  %s  lag=%s\n",
			short(ev.MarketID), ev.Side, ev.Price, ev.Size, ev.Seq, top(b),
			ev.ReceivedTS.Sub(ev.ExchangeTS).Round(time.Millisecond))
	}
	return nil
}

// toEvent converts Polymarket's format into our shared BookEvent. Outcome is
// left empty: the feed does not say which outcome a token is.
func toEvent(msg message, c priceChange, received time.Time) (schema.BookEvent, error) {
	sides := map[string]string{"BUY": "bid", "SELL": "ask"}
	side, ok := sides[c.Side]
	if !ok {
		return schema.BookEvent{}, fmt.Errorf("unknown side %q", c.Side)
	}
	l, err := toLevel(level{Price: c.Price, Size: c.Size})
	if err != nil {
		return schema.BookEvent{}, err
	}
	millis, err := strconv.ParseInt(msg.Timestamp, 10, 64)
	if err != nil {
		return schema.BookEvent{}, fmt.Errorf("timestamp: %w", err)
	}
	return schema.BookEvent{
		Exchange:   "polymarket",
		MarketID:   c.AssetID,
		Side:       side,
		Price:      l.Price,
		Size:       l.Size,
		Epoch:      c.Epoch,
		Seq:        c.Seq,
		ExchangeTS: time.UnixMilli(millis),
		ReceivedTS: received,
	}, nil
}

// toLevel converts Polymarket's number strings.
func toLevel(l level) (book.Level, error) {
	price, err := strconv.ParseFloat(l.Price, 64)
	if err != nil {
		return book.Level{}, fmt.Errorf("price: %w", err)
	}
	size, err := strconv.ParseFloat(l.Size, 64)
	if err != nil {
		return book.Level{}, fmt.Errorf("size: %w", err)
	}
	return book.Level{Price: price, Size: size}, nil
}

func toLevels(in []level) ([]book.Level, error) {
	out := make([]book.Level, 0, len(in))
	for _, l := range in {
		converted, err := toLevel(l)
		if err != nil {
			return nil, err
		}
		out = append(out, converted)
	}
	return out, nil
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
