# 003: Normalizer and event storage

- **Date:** 2026-12-17
- **Status:** Accepted

## Decision

- The `normalizer` reads `raw:polymarket` with a Redis consumer group, converts frames to `BookEvent`s (`internal/polymarket`), and inserts them into the `book_events` hypertable.
- **Save first, acknowledge second.** A crash can cause redelivery but never loss.
- **Redelivery is harmless.** Each row is keyed by `(source_id, source_idx)` (Redis entry ID plus position inside it), and inserts use `ON CONFLICT DO NOTHING`.
- A snapshot is stored as **one row per price level** with `is_snapshot = true`. Replaying history means: on a snapshot, clear the book and load these levels; on any other row, set that level to that size (0 removes it).
- Migrations are plain numbered SQL files in `migrations/`, embedded in the program and applied by the normalizer at startup.

## What we measured

One test run (about 55 seconds, one market, live feed):

| Check | Result |
| --- | --- |
| Rows in the database vs. rows counted independently from the raw stream | 321 and 321 |
| Entries left unacknowledged | 0 |
| Sequence gaps for the subscribed token over 15 minutes | 0 (25 rows) |
| Whole stream replayed to the same consumer group | 321 duplicates refused, 0 new rows |

The normalizer was also killed with SIGKILL and restarted mid-run. The kill happened between batches, so it did not test redelivery by itself; the replay test did.

## Things to know

- **Both tokens of a market are stored.** The feed mirrors every change onto the market's other token, so roughly half the update rows are redundant. We keep them for now (they are cheap and complete); we can drop them or compress later.
- **`outcome` is empty** for Polymarket rows until we load market metadata (Gamma API) into a `markets` table and join on `market_id`.
- **An empty snapshot stores no rows**, so history cannot show a book that was emptied completely. Unlikely in practice.
- **Unreadable frames are logged, counted and acknowledged**, not retried. Later: move them to a dead-letter stream.
- **A dead consumer's pending entries are not taken over by another consumer** (`XAUTOCLAIM`). Fine for one normalizer; needed before running several.
- **Prices are `double precision`**, matching `float64` in Go. We never add or multiply stored prices without care; revisit if money amounts ever need exactness.
- Two services migrating at the same instant could collide. Fine with one normalizer.
- The database and Redis tests need real services. CI starts both as service containers and fails (does not skip) if they are missing.
