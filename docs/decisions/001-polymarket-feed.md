# 001: Polymarket market data feed

- **Date:** 2026-12-15
- **Status:** Proposed

## Context

We need live order book updates from Polymarket. These notes come from the official docs as read on the date above. Items under "Seen on the live feed" were checked against the real feed the same day; the rest comes from the docs only.

## Decision

- Connect to `wss://ws-subscriptions-clob.polymarket.com/ws/market`. No auth is documented for this channel.
- Find token IDs with the Gamma REST API.
- Parse `epoch` and `seq` when present, and tolerate messages without them.
- Do not use `hash` to detect missed messages.
- Reconnect (next checkpoint) must rebuild every book from a fresh snapshot.

## Protocol

**Subscribe** (text frame after connecting):

```json
{"assets_ids": ["<token id>"], "type": "market"}
```

**Heartbeat:** send the text `PING` every 10 seconds; the server answers `PONG`.

**Messages** (each has an `event_type`):

| Type | What it means | Fields we care about |
| --- | --- | --- |
| `book` | Full snapshot of one token's book | `asset_id`, `market`, `bids[]`, `asks[]` (`price`, `size`), `timestamp` |
| `price_change` | Some price levels changed | `market`, `timestamp`, `price_changes[]` (`asset_id`, `price`, `size`, `side`) |
| `last_trade_price` | A trade happened | ignored for now |
| `tick_size_change` | Minimum price step changed | ignored for now |

Things that are easy to get wrong:

- `price`, `size` and `timestamp` arrive as **strings**. `timestamp` is Unix milliseconds.
- In `price_change`, `size` is the **new total** at that price, not the amount added or removed. `"0"` removes the level.
- `side` is `BUY` or `SELL`. We map `BUY` to `bid` and `SELL` to `ask`.

## Finding token IDs

`GET https://gamma-api.polymarket.com/markets/keyset?closed=false&limit=20`

- `clobTokenIds` is a **JSON array encoded inside a string**, so it has to be decoded twice.
- The docs say newer (V2) markets have `clobTokenIds: null` and use `positionIds`. Some live markets fill in both, with different values. We have only tested a `clobTokenIds` value on the feed.
- The docs only show by example that the first ID is YES and the second is NO. Check this against each market's outcomes.

## Seen on the live feed

Tested with one token from "AI bubble burst in 2026?".

- The first snapshot is a JSON **array**; later messages are single objects.
- That snapshot had no `epoch`/`seq`. `price_change` entries had both.
- Subscribing to the Yes token also delivers the mirrored No changes, with the same `seq`.
- `PONG` is plain text, not JSON.
- Our rebuilt best bid and ask matched the feed's `best_bid`/`best_ask` in all 121 updates checked (one liquid market, 3 minutes), with no sequence gaps.
- Subscribing to a closed market returns `[]` and then only `PONG`s. The connection stays up.

## Gap detection

A gap means we missed a message, so our copy of the book is wrong.

- Polymarket is replacing `hash` with `epoch` and `seq`. `hash` becomes `""` on 2026-12-29.
- `seq` goes up by 1 per level change. There is one counter per market, shared by both tokens.
- `epoch` identifies the server process. A new `epoch` means the counter restarted.
- They appear on `book` messages and on each `price_changes[]` entry.
- The snapshot sent on subscribe may have neither.
- Resync by unsubscribing and subscribing again (or reconnecting), then waiting for a new `book`.

Source: <https://docs.polymarket.com/nex/market-feed-sequencing.md>

## How we handle it in code

- `internal/book` holds one book per token and returns "out of sync" on a gap or a new `epoch`.
- On that error the ingestor drops the connection and reconnects, so every book is rebuilt. Resubscribing only the affected token would be gentler; we can do that if reconnects turn out to be frequent.

## Open questions

1. The changelog also lists a `/beta/ws/market` endpoint ("v2") with a 24-hour connection limit. The docs don't say which one new clients should use. We start with `/ws/market`. Reconnecting on close is the next checkpoint.
2. For V2 markets, which ID does the feed accept: `clobTokenIds` or `positionIds`?
3. Some markets name outcomes after teams, not Yes/No. The normalizer needs a mapping to `BookEvent.Outcome`.
4. In one 3-minute run the feed sent nothing for 30 seconds, not even `PONG`, and we reconnected. The cause is unknown; a later 3-minute run had no such gap. Count reconnects during the 24-hour run.

## Sources

- <https://docs.polymarket.com/api-reference/wss/market.md>
- <https://docs.polymarket.com/market-data/realtime-data.md>
- <https://docs.polymarket.com/market-data/discover-markets.md>
- <https://docs.polymarket.com/changelog/predictions.md>
