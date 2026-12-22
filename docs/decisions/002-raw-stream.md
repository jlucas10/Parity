# 002: Raw frames go to a Redis stream

- **Date:** 2026-12-17
- **Status:** Accepted

## Decision

The ingestor appends every frame it receives, unchanged, to the Redis stream `raw:polymarket`. Each entry has two fields:

- `data`: the frame text exactly as received
- `received_ms`: when we received it, in Unix milliseconds

Heartbeat `PONG` replies are not published.

## Why

- **Raw, not parsed.** If the normalizer has a bug we can fix it and re-read the original data. Parsing happens in one place only.
- **A stream between services** lets the ingestor and normalizer run, crash and restart independently.
- **Capped at about 100,000 entries** (`MAXLEN ~`), so Redis memory cannot grow without limit. This also means the stream is a buffer, not the archive. TimescaleDB is the archive.

## What happens when Redis is down

- At startup: the program refuses to start, because a wrong address is a setup mistake.
- While running: the live feed keeps going and the frames that cannot be published are dropped and counted. The feed cannot be replayed, and Redis can be restarted. Data published during the outage is lost.
- After a failed publish we stop trying for 5 seconds, so a dead Redis cannot slow the read loop. Without this, retries held up the read loop for about a second per frame.

## Known limits

- The drop count is only logged, not exported as a metric yet.
- The Redis test is skipped on a machine without Redis. In CI it fails instead (see the workflow), and CI runs a Redis service.
- Ports are on `127.0.0.1` only. TimescaleDB uses 5433 because 5432 may already be taken locally.
