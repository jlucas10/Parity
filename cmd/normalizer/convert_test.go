package main

import (
	"testing"

	"parity/internal/streams"
)

func TestEntriesToRows(t *testing.T) {
	entry := func(id, data, received string) streams.Entry {
		return streams.Entry{ID: id, Fields: map[string]string{"data": data, "received_ms": received}}
	}

	entries := []streams.Entry{
		// A snapshot with one bid and one ask becomes 2 rows.
		entry("1-0", `[{"event_type":"book","asset_id":"t","timestamp":"900","bids":[{"price":"0.4","size":"1"}],"asks":[{"price":"0.6","size":"1"}]}]`, "1000"),
		// An update with two changes becomes 2 rows.
		entry("2-0", `{"event_type":"price_change","timestamp":"1900","price_changes":[
			{"asset_id":"t","price":"0.5","size":"3","side":"BUY","epoch":"e","seq":1},
			{"asset_id":"u","price":"0.5","size":"3","side":"SELL","epoch":"e","seq":1}]}`, "2000"),
		entry("3-0", `PONG`, "3000"),           // nothing to store, and not an error
		entry("4-0", `{"event_type":`, "4000"), // garbage
		entry("5-0", `{}`, "not a number"),     // no usable receive time
	}

	rows, bad := entriesToRows(entries)

	if len(rows) != 4 || bad != 2 {
		t.Fatalf("rows = %d, bad = %d; want 4 and 2", len(rows), bad)
	}
	// Keys must be stable and unique: (entry ID, index within the entry).
	want := []struct {
		id  string
		idx int
	}{{"1-0", 0}, {"1-0", 1}, {"2-0", 0}, {"2-0", 1}}
	for i, w := range want {
		if rows[i].SourceID != w.id || rows[i].SourceIdx != w.idx {
			t.Errorf("row %d key = (%s, %d), want (%s, %d)", i, rows[i].SourceID, rows[i].SourceIdx, w.id, w.idx)
		}
	}
	if !rows[0].Event.IsSnapshot || rows[2].Event.IsSnapshot {
		t.Error("snapshot flag is wrong")
	}
	if rows[0].Event.ReceivedTS.UnixMilli() != 1000 {
		t.Errorf("received = %v", rows[0].Event.ReceivedTS)
	}
}
