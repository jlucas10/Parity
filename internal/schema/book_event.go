// Package schema holds the types that every service agrees on.
package schema

import "time"

// BookEvent is one normalized order book update, from either exchange.
//
// Each exchange sends its own JSON shape. We convert both into this one struct,
// so the code downstream (storage, analytics, backtester) never needs to know
// which exchange the data came from.
type BookEvent struct {
	Exchange string // "kalshi" | "polymarket"
	MarketID string // exchange-native ID
	EventKey string // our cross-exchange ID, empty until markets are matched
	Outcome  string // "YES" | "NO"
	Side     string // "bid" | "ask"

	// Price is the implied probability, 0.00 to 1.00.
	// Note: float64 cannot store most decimals exactly (0.1+0.2 is not 0.3),
	// so never compare two prices with == after doing math on them.
	Price float64
	// Size is the total number of contracts resting at this price after the
	// update (not the change). 0 means the price level is gone.
	Size float64

	// Seq goes up by 1 per change, so a jump means we missed one. It only
	// means something within one Epoch: when the exchange's server restarts,
	// Epoch changes and Seq starts over. Both are empty/0 if none was sent.
	Epoch string
	Seq   int64

	// IsSnapshot marks events that come from a full book snapshot. A snapshot
	// is stored as one event per price level. When replaying history, a
	// snapshot means "throw the book away and start from this".
	IsSnapshot bool

	// We keep both clocks so we can measure latency: ReceivedTS - ExchangeTS.
	ExchangeTS time.Time
	ReceivedTS time.Time
}
