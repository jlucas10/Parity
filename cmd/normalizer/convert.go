package main

import (
	"log/slog"
	"strconv"
	"time"

	"parity/internal/polymarket"
	"parity/internal/store"
	"parity/internal/streams"
)

// entriesToRows turns raw stream entries into database rows. It does no I/O,
// which makes it easy to test.
//
// bad counts entries or messages we could not understand. They are skipped
// (and logged), not retried: retrying garbage would never succeed.
func entriesToRows(entries []streams.Entry) (rows []store.Row, bad int) {
	for _, entry := range entries {
		received, ok := receivedTime(entry)
		if !ok {
			slog.Warn("entry has no valid received_ms", "id", entry.ID)
			bad++
			continue
		}

		msgs, err := polymarket.Parse([]byte(entry.Fields["data"]))
		if err != nil {
			slog.Warn("cannot parse frame", "id", entry.ID, "error", err)
			bad++
			continue
		}

		// idx numbers the events inside one entry. Together with the entry ID
		// it identifies a row, so the same entry always produces the same keys.
		idx := 0
		for _, msg := range msgs {
			events, err := msg.Events(received)
			if err != nil {
				slog.Warn("cannot convert message", "id", entry.ID, "error", err)
				bad++
				continue
			}
			for _, ev := range events {
				rows = append(rows, store.Row{Event: ev, SourceID: entry.ID, SourceIdx: idx})
				idx++
			}
		}
	}
	return rows, bad
}

func receivedTime(entry streams.Entry) (time.Time, bool) {
	ms, err := strconv.ParseInt(entry.Fields["received_ms"], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.UnixMilli(ms), true
}
