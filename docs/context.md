# Parity — Project Context

## 1. What this is

**Parity is a real-time prediction-market data platform.** It streams live order books from Kalshi and Polymarket, normalizes them into one format, stores every update, finds pricing gaps between the two markets, backtests simple strategies on recorded data, and uses an AI agent to explain sharp price moves with sourced, grounding-checked summaries.

**One-line pitch:** A small version of what trading firms build internally: market data in, signals out, strategies tested before real money, plus an AI layer you can trust.

## 2. Why I'm building it

- **Career goal:** backend, microservices, and applied AI engineering roles, focused on **fintech** and **AI agents / AI reliability**.
- **What it proves:**
  - Backend and microservices: Go services, streams, a time-series DB, APIs, and AWS infrastructure.
  - Algorithms: order book analytics, cross-market gap detection, a backtester.
  - AI reliability: an agent with grounding checks, evals, adversarial tests, and tracing.
- **Story:** "I build AI agents for finance and the tools to prove they're reliable."

## 3. Hard rules

1. **Read-only data and paper trading only.** No real orders. Trading eligibility on these platforms varies by location.
2. **No secrets in code.** API keys go in environment variables (`.env`, gitignored). Commit `.env.example` only.
3. **The AI never invents numbers.** Every figure in an agent's output must trace back to stored data or a cited source, or the output is rejected.
4. **Measure everything.** Throughput, latency, and eval scores get recorded. Resume bullets come from real numbers, never estimates.
5. **Ship small, every week.** Each week ends with something demoable and postable.

## 4. Architecture

```
Kalshi WS ───┐
             ├─> Ingestors (Go) ─> Redis Streams ─> Normalizer (Go) ─> TimescaleDB
Polymarket WS┘                                           │
                                                         ├─> Analytics/Signal engine (Go) ─> alerts (Discord/X)
                                                         ├─> Backtester + Paper exchange (Go)
                                                         ├─> REST API (Go) ─> Dashboard (React/TS)
                                                         └─> AI Explainer (Python/FastAPI) on large moves
                                                                   └─> Eval kit (grounding, evals, injection tests)
```

### Services

| Service             | Language           | Responsibility                                                                                                                                                                     |
| ------------------- | ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ingest-kalshi`     | Go                 | Keeps a websocket connection alive, auto-reconnects with backoff, rebuilds the order book from snapshot + deltas, and detects sequence gaps. Publishes raw events to Redis.        |
| `ingest-polymarket` | Go                 | Same, for Polymarket's order book feed.                                                                                                                                            |
| `normalizer`        | Go                 | Consumes raw streams and converts them to the canonical event schema (below). Writes to TimescaleDB and republishes normalized events.                                             |
| `analytics`         | Go                 | Live spread, depth, order book imbalance, and cross-market gap detection after fees. Emits signals and alerts.                                                                     |
| `backtester`        | Go                 | Replays stored events through a strategy interface and reports P&L, win rate, max drawdown, and trade count. Includes a paper exchange that simulates fills against the live book. |
| `api`               | Go                 | REST endpoints for markets, price history, order books, signals, and backtest results.                                                                                             |
| `explainer`         | Python (FastAPI)   | Triggered on sharp moves. Pulls recent news, writes a short sourced explanation, and passes it through the grounding check before publishing.                                      |
| `dashboard`         | React + TypeScript | Price charts, cross-market comparison, live signals, and backtest results.                                                                                                         |

### Tech stack

- **Go** for every data-path service. Use the standard library first; add `gorilla/websocket` or `nhooyr.io/websocket`, `go-redis`, and `pgx`.
- **Redis Streams** for the message bus, with consumer groups.
- **TimescaleDB** (Postgres) for time-series storage.
- **Python + FastAPI + Pydantic** for the AI explainer and eval kit.
- **React + TypeScript** for the dashboard.
- **Docker Compose** locally. **Terraform on AWS** (ECS, RDS, ElastiCache, VPC) in phase 8.
- **GitHub Actions** for CI: tests, lint, evals.
- **OpenTelemetry** tracing, sent to SigNoz or Langfuse.

## 5. Canonical data model

```go
// One normalized order book update, from either exchange.
type BookEvent struct {
    Exchange   string    // "kalshi" | "polymarket"
    MarketID   string    // exchange-native ID
    EventKey   string    // our cross-exchange ID (set after matching), nullable
    Outcome    string    // "YES" | "NO"
    Side       string    // "bid" | "ask"
    Price      float64   // normalized to 0.00–1.00 (implied probability)
    Size       float64   // contracts/shares
    Epoch      string    // exchange server instance; Seq restarts when it changes
    Seq        int64     // exchange sequence number, for gap detection
    ExchangeTS time.Time // exchange timestamp
    ReceivedTS time.Time // our receive time (latency = ReceivedTS - ExchangeTS)
}
```

### Core tables (TimescaleDB)

- `markets`: id, exchange, market_id, title, close_time, status, fee_model
- `market_matches`: event_key, kalshi_market_id, polymarket_market_id, confidence, confirmed_by_human (bool)
- `book_events` (hypertable): the fields above
- `top_of_book` (hypertable or continuous aggregate): market, ts, best_bid, best_ask, spread, mid, imbalance
- `signals`: id, type (gap | imbalance | move), market(s), value, ts, payload JSONB
- `backtests`: id, strategy, params JSONB, start, end, pnl, win_rate, max_drawdown, trades
- `explanations`: id, signal_id, text, sources JSONB, grounding_passed, eval_score

## 6. Key algorithms

- **Order book rebuild:** apply snapshot + deltas in sequence order. On a sequence gap, drop state and resubscribe for a fresh snapshot.
- **Imbalance:** `(bid_size - ask_size) / (bid_size + ask_size)` over the top N levels.
- **Cross-market gap after fees:** compare the effective cost of buying YES on one exchange and NO on the other, including each fee model. Flag when the combined cost is below 1.00 minus a buffer. Record it, never trade it.
- **Market matching:** candidate pairs from text similarity on titles and close dates; an LLM proposes matches with a confidence score; a human confirms before `confirmed_by_human = true`. Only confirmed matches feed gap detection.
- **Backtester:** event-driven replay. The strategy interface receives `BookEvent`s and returns orders; the simulator fills at the visible book with conservative assumptions (no queue priority, full fees).

## 7. AI reliability layer

- **Grounding check:** extract every number and claim from an explanation. Each number must match stored data, and each claim must map to a cited source. Otherwise, reject and retry once, then drop.
- **Eval harness:** a fixed set of past moves with known causes. Score accuracy, citation validity, and refusal when the cause is unclear. Runs in CI on every prompt or model change.
- **Adversarial tests:** news inputs with embedded instructions ("ignore previous instructions…"). Measure the injection success rate before and after defenses.
- **Tracing:** OpenTelemetry spans per tool call, with latency and token cost. Failed runs are replayable.
- Reuses and later feeds the standalone **finance agent eval kit** (separate repo).

## 8. Repo layout

```
parity/
├── cmd/                     # one main.go per Go service
│   ├── ingest-kalshi/
│   ├── ingest-polymarket/
│   ├── normalizer/
│   ├── analytics/
│   ├── backtester/
│   └── api/
├── internal/
│   ├── book/                # order book data structure + rebuild logic
│   ├── schema/              # BookEvent and shared types
│   ├── streams/             # Redis Streams helpers
│   ├── store/               # TimescaleDB access (pgx)
│   ├── fees/                # per-exchange fee models
│   └── strategy/            # strategy interface + examples
├── explainer/               # Python FastAPI service + evals
├── dashboard/               # React + TS
├── migrations/              # SQL migrations
├── deploy/
│   ├── docker-compose.yml
│   └── terraform/           # phase 8
├── docs/
│   ├── context.md           # this file
│   └── decisions/           # short ADRs: one file per major decision
├── .env.example
└── Makefile
```

## 9. Roadmap

| Phase | Weeks | Build                                                                    | Done when                                                                    |
| ----- | ----- | ------------------------------------------------------------------------ | ---------------------------------------------------------------------------- |
| 1     | 1–2   | Ingestors, Redis Streams, normalizer, TimescaleDB, Docker Compose        | Both feeds stream into the DB for 24 hours without crashing; reconnects work |
| 2     | 3     | Order book analytics and the REST API                                    | Live spread and imbalance via the API; first chart                           |
| 3     | 4–5   | Market matching and cross-market gap detection                           | 20+ confirmed matched pairs; gaps logged after fees                          |
| 4     | 6     | Backtester and paper exchange                                            | One strategy backtested on 1+ week of recorded data, with honest results     |
| 5     | 7     | AI explainer, grounding check, evals                                     | Alerts with sourced explanations; eval score in CI                           |
| 6     | 8     | Terraform on AWS, tracing, metrics, README and architecture write-up     | Running on AWS; throughput and latency numbers published                     |
| 7     | later | Adversarial tests, dashboard polish, paper-trading exchange improvements | Before/after injection results published                                     |

## 10. Metrics to capture (for posts and the resume)

- Events per second ingested, per exchange and combined
- Median and p99 latency (exchange timestamp → stored)
- Uptime and reconnect count over 7 days
- Total events stored
- Number of matched markets, gaps found, average gap size
- Backtest results per strategy
- Eval score, grounding rejection rate, injection success rate before and after

## 11. Conventions

- Go: `gofmt`, `golangci-lint`, table-driven tests, context-aware cancellation, structured logging (`log/slog`).
- Every service: health endpoint, graceful shutdown, config from env vars.
- Tests: unit tests for book rebuild, fees, imbalance and gap math. Integration tests against real Redis and TimescaleDB in Docker.
- Commits: small and descriptive. Each phase gets a short write-up in `docs/decisions/`.
- **Verify all exchange API details** (endpoints, auth, message formats, rate limits, fees) against the official docs before coding. Don't trust memory or old examples.

## 12. Non-goals (for now)

- Real-money trading or order placement
- High-frequency / microsecond optimization
- Supporting exchanges beyond Kalshi and Polymarket
- User accounts, auth, or multi-tenancy

## 13. Current status

- [x] Repo created, Go module initialized
- [ ] Kalshi account + API key
- [x] Polymarket feed connected, live prices printing to the terminal
- [x] Docker Compose with Redis + TimescaleDB

**Next action:** Kalshi account + API key, then `ingest-kalshi` (same shape as the Polymarket ingestor, publishing to its own raw stream). Then a 24-hour soak run with both feeds.
