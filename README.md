# Parity

A real-time prediction-market data platform. It streams live order books from Kalshi and Polymarket, normalizes them into one format, stores every update, finds pricing gaps between the two markets, backtests simple strategies, and uses an AI agent to explain sharp price moves with sourced, grounding-checked summaries.

Read-only data and paper trading only. No real orders.

See [docs/context.md](docs/context.md) for the architecture, roadmap, and conventions.

## Status

Live Polymarket order book updates print to the terminal. The feed keeps an in-memory order book, detects missed updates, and reconnects automatically. Raw frames flow through Redis into TimescaleDB (`book_events`). Next: Kalshi.

```sh
POLYMARKET_ASSET_IDS=<token id> go run ./cmd/ingest-polymarket
```

Token IDs come from Polymarket's Gamma API (see [the feed notes](docs/decisions/001-polymarket-feed.md)). Stop with Ctrl+C.

To also publish raw frames to Redis, start the local services and set `REDIS_ADDR`:

```sh
make up
REDIS_ADDR=localhost:6379 POLYMARKET_ASSET_IDS=<token id> go run ./cmd/ingest-polymarket
make down   # stops the containers, keeps the data
```

To store events, also run the normalizer (it creates the table on first start):

```sh
DATABASE_URL='postgres://parity:parity@localhost:5433/parity?sslmode=disable' REDIS_ADDR=localhost:6379 go run ./cmd/normalizer
```
