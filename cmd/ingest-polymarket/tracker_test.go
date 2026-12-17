package main

import (
	"errors"
	"testing"

	"parity/internal/book"
)

// Raw frames in, book state out.
func TestTrackerHandle(t *testing.T) {
	tr := newTracker([]string{"1"})

	frames := []string{
		`[{"event_type":"book","asset_id":"1","bids":[{"price":"0.4","size":"10"}],"asks":[{"price":"0.6","size":"10"}]}]`,
		`{"event_type":"price_change","timestamp":"1000","price_changes":[
			{"asset_id":"1","price":"0.45","size":"5","side":"BUY","epoch":"a","seq":1},
			{"asset_id":"2","price":"0.55","size":"5","side":"SELL","epoch":"a","seq":1}]}`,
	}
	for _, frame := range frames {
		if err := tr.handle([]byte(frame)); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := tr.books["1"].BestBid(); got.Price != 0.45 {
		t.Errorf("best bid = %v, want 0.45", got.Price)
	}

	// seq 2 never arrives, so seq 3 must be reported as a gap.
	err := tr.handle([]byte(`{"event_type":"price_change","timestamp":"1000","price_changes":[
		{"asset_id":"1","price":"0.46","size":"5","side":"BUY","epoch":"a","seq":3}]}`))
	if !errors.Is(err, book.ErrOutOfSync) {
		t.Errorf("error = %v, want out of sync", err)
	}
}
