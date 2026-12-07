<!-- Title (one line, Conventional Commit style, English):
perf(marketdata): share Binance live connections across crypto follows
-->

## Risk: High

- More than 800 changed lines (outside Ignore paths): 1,605 changed lines (+1,460 / −145) — `internal/infrastructure/marketdata/binance_live_*.go` (868 production lines) and `internal/infrastructure/marketdata/tests/binance_live_market_data_proxy_test.go` (670 test lines). This is the only rule that fired; the level comes from size alone.
- No Sensitive path, domain interface, entity, `go.mod` or configuration change. `cmd/`, `internal/config/`, `internal/domain/`, `internal/application/`, `internal/controller/` are untouched (verified with `git diff --quiet 4e260c9 HEAD -- …`).
- Owners required: none found (no CODEOWNERS file in the repository).
- No contract audit (`CONTRACT.md`) was produced for this feature; see Testing.
- **Base:** branched from `4e260c9` (merge of #124). Current `main` (`887ce97`, merge of #125) touches no `internal/infrastructure/marketdata` files, so no rebase is required and no conflict is expected.

## Summary

Crypto live charts (spot and USDⓈ-M perpetual) no longer open one Binance websocket per symbol. Many follows now share a few connections, and symbols are added and removed on the open connection with `SUBSCRIBE` / `UNSUBSCRIBE`, so a viewer opening or closing a coin never interrupts anyone else's chart (no `stalled` flash). A follow starts only after Binance acknowledges its subscription; a refused or unanswered subscription fails that one follow, and the existing retry/backoff takes over. Control messages are paced at 4 per second per connection (venue limit 5), connections are capped at 200 streams (venue limit 1024), and each connection is replaced before Binance's 24-hour cut-off without ending any follow. What viewers see is unchanged; "one symbol per crypto channel" stays the plan rule.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Live market data source (Binance) — proxy | `FollowKCandles` picks or dials a shared connection and hands back a subscriber channel once acknowledged; test-only options for rotation age, idle grace and per-connection cap; constructor is variadic so `cmd/server/dependencies.go` is unchanged | +99 / −64 |
| Live market data source — connection | New logical connection: stream registry with ref counts, pending replies, idle close (1 min), make-before-break rotation (23 h) | +485 / −0 |
| Live market data source — socket | New physical socket: ordered outbox, one paced writer, reader with its own context, generation number | +136 / −0 |
| Live market data source — subscription / subscriber | Per-stream state; per-follow channel that delivers forming candles non-blocking and closed candles blocking | +99 / −0 |
| Live market data source — wire | One decode for kline events and control replies (both refusal shapes); control request type; `"E"` declared so it cannot land in `"e"` | +49 / −3 |
| Tests | Scripted websocket venue; sharing, unsubscribe, ref count, refusal, no answer, pacing, cut, unreadable message, closed-vs-forming, rotation, failed rotation, idle close, symbol switch, full connection, dialing follow cancelled; existing normalisation tests kept | +592 / −78 |
| Docs (`.sdd/`, ignored for size) | New feature PRD / ARCH / review report; amended earlier live-follow ARCHs and the UL-MAP channel-capacity row | — |

## Testing

All run now on `13f7ed8` (outside the sandbox; loopback websockets are refused inside it):

- `go build ./... && go vet ./...` — clean; `gofmt -l ./cmd ./internal` — empty.
- `go test -race -count=3 ./internal/infrastructure/marketdata/tests/` — `ok` (26.1 s), no race reports.
- `go test $(go list ./... | grep -v '/internal/infrastructure/persistence/tests$') -count=1 -race` — 6,764 passed, 0 failed, 3 skipped. Persistence tests are excluded because they need a live database; this branch does not touch persistence.
- Spec conformance: not audited (`CONTRACT.md` was not produced). The PRD scenarios are mapped to tests in the ARCH's traceability table.
- Independent review: 1 round, reviewer Claude Opus 5.5 (Anthropic) in a fresh context; verdict PASS; 0 Important, 3 Nit (open, below); 0 security findings. The reviewer also ran `go test -race -count=10` on the marketdata tests: 10/10 green.

## How to revert

No schema, data, interface or configuration change: revert the merge commit. Every crypto follow then goes back to one websocket per symbol on the next (re)follow; nothing persisted depends on the new code.

## Where to look first

1. `internal/infrastructure/marketdata/binance_live_stream_connection.go:146-275` (~130 lines) — `subscribe` / `unsubscribe` / `remove`: a follow is returned only after the acknowledgement, waiter + subscriber ref counts keep a shared stream alive, and the `UNSUBSCRIBE` is queued in the same order the registry changed.
2. `internal/infrastructure/marketdata/binance_live_stream_connection.go:371-485` (~115 lines) — rotation: replacement subscribed before the swap, reconciliation of streams added or dropped during the answer window, old socket closed without ending any follow (see R1-1).
3. `internal/infrastructure/marketdata/binance_live_market_data_proxy.go:76-145` (~70 lines) — `FollowKCandles` / `connectionWithRoom`: validation before any dial, proxy → connection lock order, the single retry when a picked connection ends (see R1-3).

## Known issues (not introduced here)

Open review Nits, accepted as follow-ups (none blocks this PR):

- **R1-1 — rotation-swap closed-candle window** (`binance_live_stream_connection.go:317`, `:469-470`). At the swap a closed candle can be read on the replacement just before it becomes current and on the retired socket just after it went stale, so neither delivers it; likewise a stream acknowledged on the old socket during the answer window is re-subscribed on the replacement only after the swap. Once per 23 h per connection, at most one closed candle missed, the follow is not ended (no `stalled`); the scheduled ingestion round stores the candle anyway. Follow-up: accept both generations for a short overlap and de-duplicate by open time + closed.
- **R1-2 — ack timer starts at queue time** (`binance_live_stream_connection.go:177-189`). The 10 s acknowledgement timer starts when `SUBSCRIBE` is queued, but the queue drains at 4/s; when a connection carrying more than ~40 streams drops, the subscriptions beyond ~40 time out, waste a slot on `UNSUBSCRIBE`, report `stalled` again and back off, so recovery takes several rounds. Below the ARCH's 20–30 follows/replica revisit trigger. Follow-up: start the timer on write, or add jitter to the first retry.
- **R1-3 — soft per-connection cap** (`binance_live_market_data_proxy.go:130-134`). The stream count is read under the proxy mutex but the stream is added later outside it, so concurrent follows can overshoot 200 on one connection. Bounded by concurrency and far below the venue's 1,024. Follow-up: reserve the slot while holding the proxy mutex.
- Pre-existing findings: none recorded.
