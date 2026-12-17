# Learning notes

A running glossary of concepts we meet while building Parity. Each entry is short and in plain language. Add to it as new ideas come up.

## `cmd/` and `internal/`

- `cmd/<name>/main.go` is one runnable program (one service). Each service gets its own folder.
- `internal/` holds shared code. Go enforces that only code inside this project can import from `internal/`, which keeps our shared packages private.

## CI (Continuous Integration) and GitHub Actions
CI means an automatic robot runs your checks (format, vet, build, tests) on every push and pull request. GitHub Actions is GitHub's built-in robot; it reads workflow files in `.github/workflows/`. A red check on a PR tells you something broke before it reaches `main`. Our workflow is `.github/workflows/ci.yml`.

## `gofmt`, `go vet`, and the race detector
- `gofmt` formats code in Go's single standard style, so there are no style debates.
- `go vet` flags code that compiles but is probably wrong.
- `go test -race` watches for data races: two goroutines touching the same memory at once without coordination. We'll meet these once we use goroutines.

## Order book

The list of everyone waiting to trade. **Bids** are offers to buy, **asks** are offers to sell, and each **price level** has a total size. In a prediction market a price of `0.48` means the market thinks the outcome is about 48% likely.

## Websocket

A normal HTTP request asks once and gets one answer. A websocket stays open so the server can push messages as things happen. A **heartbeat** (`PING`/`PONG`) is a small regular message that shows the connection is still alive.

## Snapshot, updates, and gaps

The server first sends the whole book (**snapshot**), then only what changed. If one update is lost, our copy is silently wrong. A **sequence number** that goes up by 1 lets us notice: seeing 41 then 43 means 42 is missing, so we throw the book away and ask for a new snapshot.

## Normalizing

Converting different inputs into one shared shape (`BookEvent`), so only the edge of the system knows about each exchange's format.

## ADR (Architecture Decision Record)

A short file in `docs/decisions/` saying what we chose, why, and what we still don't know. It helps later, and it is good material for interviews.

## Goroutines and channels

A **goroutine** is a function that runs alongside the rest of the program (`go doThing()`). A **channel** passes values between goroutines, so they don't need to share variables. The sending side closes a channel; `for x := range ch` then ends. A **buffered** channel holds a few values; when it is full the sender waits, which is called **backpressure**.

## `context.Context` and graceful shutdown

A context carries a "please stop" signal (or a deadline) to every function that receives it. **Graceful shutdown** means reacting to Ctrl+C by finishing tidily instead of being killed mid-step.

## Table-driven tests

One list of cases (input and expected result) and one loop that checks them all. Adding a case is one new row.

## Reconnecting: backoff, jitter, timeouts

**Exponential backoff** doubles the wait after each failed attempt (1s, 2s, 4s...) up to a limit, so we don't hammer a server that is down. **Jitter** adds randomness so many clients don't retry at the same instant. A **read timeout** catches a connection that is silently dead: no error arrives, so we decide that too much silence is an error.

## Goroutine leak

A goroutine that never exits. Start one per connection without stopping it and every reconnect leaves one behind, slowly using more memory. Cancelling a per-connection context prevents it.

## Maps for an order book

A Go `map` looks up a value by key in one step, so "set the size at price 0.19" is cheap. A map has no order, so finding the best price means checking every level. That is fine for around a hundred levels; a sorted structure is the usual next step if it gets slow.

## Sentinel errors and `errors.Is`

`ErrOutOfSync` is a named error value. Code can add detail by wrapping it with `%w`, and the caller can still ask `errors.Is(err, book.ErrOutOfSync)`.

## Docker and Docker Compose

Docker runs software in an isolated **container**, so you don't install Redis or a database on your own machine. A **Compose** file describes several containers in one place. A **volume** keeps a container's data after it stops. A **healthcheck** tells Docker when a service is actually ready, not just started. Binding a port to `127.0.0.1` means only your own machine can connect.

## Redis Streams

An append-only log. `XADD` adds an entry (a set of fields) and returns an ID made of a millisecond time and a counter. Readers remember where they stopped, so a service that was down can catch up. `MAXLEN` caps the length. Later we use **consumer groups** to share one stream between several workers.

## Why a message bus between services

The ingestor writes, the normalizer reads, and neither needs the other to be running. This is **decoupling**. The price is one more thing to run and watch.

## Circuit breaker (cooldown)

When something you call is broken, stop calling it for a while instead of trying on every request. Otherwise every request pays for the failure. Check again after the cooldown.

## Interfaces for testing

`publisher` is a small interface that lists only the methods we use. In tests we pass a fake that fails on demand, so we can test outage handling without breaking a real Redis.

## Consumer groups, pending entries and acknowledgement

A **consumer group** lets Redis track what a service has read. Each entry delivered but not yet acknowledged is **pending**. After a crash the service asks for its pending entries first. **Save first, acknowledge second**: acking first can lose data, saving first can only cause a repeat.

## Delivery guarantees

*At most once* may lose data, *at least once* may repeat it, and *exactly once* is very hard. The usual answer is at-least-once delivery plus **idempotent** writes: doing the same write twice has the same effect as once. Here a unique key and `ON CONFLICT DO NOTHING` do that.

## Poison message

An entry that always fails to process. If you retry it forever, everything behind it is stuck. Log it, count it, and move on (ideally to a "dead letter" stream for later inspection).

## Hypertable and chunks

A hypertable looks like one table but is stored as **chunks**, one per time range. Queries for recent data only touch recent chunks, and old chunks can later be compressed or dropped.

## Migrations

Numbered SQL files that change the database step by step, plus a record of which have been applied. Each runs in a **transaction**: all of it applies or none of it. A change that has been applied is never edited; you add a new migration.

## Connection pool and batching

A **pool** keeps database connections open and lends them out. A **batch** sends many statements in one round trip, which matters when you insert thousands of rows.

## Pure core, thin shell

`entriesToRows` does no I/O, so tests need no Redis or database. The code around it does the reading, writing and acking. Keeping logic separate from I/O is one of the most useful habits in backend code.
