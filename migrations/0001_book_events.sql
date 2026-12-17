-- One row per order book level event, from any exchange.
-- Matches schema.BookEvent in Go, plus where the row came from.
CREATE EXTENSION IF NOT EXISTS timescaledb;

CREATE TABLE book_events (
    received_ts timestamptz      NOT NULL, -- when we got it; also the time-partition column
    exchange_ts timestamptz,               -- exchange's clock; NULL if it did not send one
    exchange    text             NOT NULL, -- 'kalshi' | 'polymarket'
    market_id   text             NOT NULL, -- exchange-native ID (for Polymarket: the token ID)
    outcome     text             NOT NULL DEFAULT '', -- 'YES' | 'NO' | '' if not known yet
    side        text             NOT NULL CHECK (side IN ('bid', 'ask')),
    price       double precision NOT NULL, -- 0.00 to 1.00
    size        double precision NOT NULL, -- total at this price after the event; 0 = level gone
    epoch       text             NOT NULL DEFAULT '',
    seq         bigint           NOT NULL DEFAULT 0,
    is_snapshot boolean          NOT NULL DEFAULT false,
    source_id   text             NOT NULL, -- Redis stream entry ID this came from
    source_idx  integer          NOT NULL  -- position of the event inside that entry
);

-- Turns the table into a hypertable, split into chunks by received_ts.
SELECT create_hypertable('book_events', 'received_ts');

-- Makes a repeated insert of the same Redis entry a no-op (see ON CONFLICT
-- in the store). Unique indexes on a hypertable must include the time column.
CREATE UNIQUE INDEX book_events_source ON book_events (source_id, source_idx, received_ts);

-- For "show me market X over the last N minutes".
CREATE INDEX book_events_market_time ON book_events (exchange, market_id, received_ts DESC);
