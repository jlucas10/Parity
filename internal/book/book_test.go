package book

import (
	"errors"
	"testing"

	"parity/internal/schema"
)

func TestApply(t *testing.T) {
	// update is a short way to write one change in the table below.
	update := func(side string, price, size float64, epoch string, seq int64) schema.BookEvent {
		return schema.BookEvent{Side: side, Price: price, Size: size, Epoch: epoch, Seq: seq}
	}

	// Every case starts from: bids 0.40 x 10, asks 0.60 x 10.
	tests := []struct {
		name    string
		epoch   string // of the starting snapshot
		seq     int64
		updates []schema.BookEvent
		wantBid Level
		wantErr bool // out of sync on the last update
	}{
		{
			name:  "next seq applies",
			epoch: "a", seq: 5,
			updates: []schema.BookEvent{update("bid", 0.45, 3, "a", 6)},
			wantBid: Level{0.45, 3},
		},
		{
			name:  "size zero removes the level",
			epoch: "a", seq: 5,
			updates: []schema.BookEvent{
				update("bid", 0.45, 3, "a", 6),
				update("bid", 0.45, 0, "a", 7),
			},
			wantBid: Level{0.40, 10},
		},
		{
			name:  "size replaces, it is not added",
			epoch: "a", seq: 5,
			updates: []schema.BookEvent{update("bid", 0.40, 4, "a", 6)},
			wantBid: Level{0.40, 4},
		},
		{
			name:  "duplicate is ignored",
			epoch: "a", seq: 5,
			updates: []schema.BookEvent{update("bid", 0.45, 3, "a", 5)},
			wantBid: Level{0.40, 10},
		},
		{
			name:  "skipped seq is a gap",
			epoch: "a", seq: 5,
			updates: []schema.BookEvent{update("bid", 0.45, 3, "a", 7)},
			wantBid: Level{0.40, 10},
			wantErr: true,
		},
		{
			name:  "new epoch is out of sync",
			epoch: "a", seq: 5,
			updates: []schema.BookEvent{update("bid", 0.45, 3, "b", 6)},
			wantBid: Level{0.40, 10},
			wantErr: true,
		},
		{
			name: "unnumbered snapshot adopts the first number, then checks it",
			updates: []schema.BookEvent{
				update("bid", 0.45, 3, "a", 100),
				update("bid", 0.50, 1, "a", 102),
			},
			wantBid: Level{0.45, 3},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := New()
			b.Snapshot([]Level{{0.40, 10}}, []Level{{0.60, 10}}, tt.epoch, tt.seq)

			var err error
			for _, u := range tt.updates {
				err = b.Apply(u)
			}

			if errors.Is(err, ErrOutOfSync) != tt.wantErr {
				t.Fatalf("error = %v, want out of sync: %v", err, tt.wantErr)
			}
			if got, _ := b.BestBid(); got != tt.wantBid {
				t.Errorf("best bid = %v, want %v", got, tt.wantBid)
			}
		})
	}
}

func TestEmptyBook(t *testing.T) {
	b := New()

	// An update before any snapshot is ignored, not stored.
	if err := b.Apply(schema.BookEvent{Side: "bid", Price: 0.5, Size: 1}); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.BestBid(); ok {
		t.Error("expected no best bid")
	}
	if _, ok := b.BestAsk(); ok {
		t.Error("expected no best ask")
	}
}
