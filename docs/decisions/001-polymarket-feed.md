# 001: Polymarket market data feed

- **Date:** 2026-12-15
- **Status:** Proposed

## Context

We need live order book updates from Polymarket. These notes come from the official docs as read on the date above. Nothing here has been checked against the live feed yet.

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
- Newer (V2) markets have `clobTokenIds: null` and use `positionIds` instead.
- The docs only show by example that the first ID is YES and the second is NO. Check this against each market's outcomes.

## Gap detection

A gap means we missed a message, so our copy of the book is wrong.

- Polymarket is replacing `hash` with `epoch` and `seq`. `hash` becomes `""` on 2026-12-29.
- `seq` goes up by 1 per level change. There is one counter per market, shared by both tokens.
- `epoch` identifies the server process. A new `epoch` means the counter restarted.
- They appear on `book` messages and on each `price_changes[]` entry.
- The snapshot sent on subscribe may have neither.
- Resync by unsubscribing and subscribing again (or reconnecting), then waiting for a new `book`.

Source: <https://docs.polymarket.com/nex/market-feed-sequencing.md>

## Open questions

1. Does the production `/ws/market` endpoint send `epoch`/`seq`? The docs only show a sandbox URL for them. **Check this by printing raw messages in the next checkpoint.**
2. The changelog also lists a `/beta/ws/market` endpoint ("v2") with a 24-hour connection limit. The docs don't say which one new clients should use. We start with `/ws/market` and reconnect on any close.
3. `BookEvent` has `Seq` but no `Epoch`. `Seq` alone can't tell a counter restart from a gap. We need to decide where `epoch` lives before writing the rebuild logic in `internal/book`.

## Sources

- <https://docs.polymarket.com/api-reference/wss/market.md>
- <https://docs.polymarket.com/market-data/realtime-data.md>
- <https://docs.polymarket.com/market-data/discover-markets.md>
- <https://docs.polymarket.com/changelog/predictions.md>
