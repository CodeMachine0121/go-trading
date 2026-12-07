<!-- Title:
perf(live-follow): keep idle SSE streams alive and take storage off the live path
-->

## Risk: High

- **More than 800 changed lines** — 810 changed lines outside Ignore paths (+747 / −63). 442 of them are tests
  (`internal/controller/tests/k_candle_follow_controller_test.go`, `internal/domain/service/tests/k_candle_follow_relay_test.go`,
  `internal/domain/service/tests/k_candle_follow_service_test.go`, `internal/infrastructure/marketdata/tests/taiwan_stock_live_candle_test.go`);
  production code is 368 lines. This is the only rule that fired.
- Not fired: no Sensitive path (`internal/config/**`, `cmd/**` untouched), no entity schema, no domain interface
  (no mock regeneration), no `go.mod` change, no configuration change.
- Owners required: none found (no code-owners file in the repository).
- No review or contract override. Note: there is no `CONTRACT.md` for this feature — conformance was not audited
  (this is a performance change; behaviour is covered by the existing and new tests listed below).

## Summary

Live K-candle streams stay open through quiet markets: after 25 seconds without an update the server sends an
SSE comment `: ping`, so Cloudflare's ~100 s idle cut-off no longer drops viewers of a closed market, an illiquid
pair, or a symbol with no live place. Each live update is encoded to JSON once and the same bytes go to every
viewer. A slow database can no longer delay a chart: candles reach viewers first, and closed candles and
rostered snapshots are stored by a background worker (bounded, coalesced per symbol-minute, trimmed at most once
a minute, drained for up to 5 s on shutdown); the 1-minute scheduled round remains the fallback store. A Fugle
answer containing only the new minute at a rollover no longer crashes the process.

**Compatibility and merge order**
- Backward compatible with `go-trading-frontend` and `go-trading-mcp`: the event format, headers and statuses are
  unchanged, and both clients ignore `: ping` comment lines (the frontend's `readEvents` only collects `data:`
  lines; MCP's `peekLiveUpdates` only reads lines with the `data:` prefix).
- **Merge this PR before the Squad 5 frontend PR** (`perf/s5-live-chart-hotpath`), whose reconnect backoff resets on
  the `: ping` keep-alive.
- The Binance combined stream (multiplexing many crypto symbols on one websocket) is **not** in this PR; it follows
  as a separate PR (`perf/s5-binance-combined-stream`) after this one is merged.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Live follow — SSE stream (`KCandleFollowController`) | 25 s `: ping` keep-alive written only from the handler goroutine; test option `WithHeartbeatInterval`; writes pre-encoded update bytes | +58 / −7 |
| Live follow — update shape (`KCandleFollowUpdateDto`) | `EncodedJson []byte` (`json:"-"`), filled once per broadcast | +3 / −0 |
| Live follow — one market's viewers (`kCandleFollowSymbol`) | Encodes each update once, outside the lock | +9 / −0 |
| Live follow — storage worker (`kCandleFollowPersistence`, new) | Bounded closed-candle queue (256), snapshot coalescing by `(symbol, openTime)` written in the order seen, trim at most once a minute, 5 s per write, bounded drain on stop | +209 / −0 |
| Live follow — service (`KCandleFollowService`) | Fan out to viewers first, then enqueue storage; `Stop()` drains the worker after ending channels | +32 / −47 |
| Taiwan stock live source (`FugleIntradayLiveMarketDataProxy`) | Guard against a single-candle rollover response | +2 / −1 |
| Tests | Controller, service, relay and Fugle tests | +434 / −8 |
| Design docs (`.sdd/`) | New ARCH and review report; amendments to live-follow, contract live-follow, multi-replica docs, PRD NFRs and UL-MAP | (ignored path) |

## Testing

Run now on `f388b2e`:
- `go generate ./...` — `internal/domain/interface/mocks` unchanged
- `gofmt -l ./cmd ./internal` — empty
- `go build ./...` and `go vet ./...` — pass
- `go test ./internal/infrastructure/script/tests/ -count=1` — ok
- `go test $(go list ./... | grep -v '/internal/infrastructure/persistence/tests$') -count=1 -race` — 6748 passed, 0 failed, 3 skipped
- `internal/infrastructure/persistence/tests` (real PostgreSQL) not run locally; covered by `CI/storage`.
- Spec conformance: not audited (no `CONTRACT.md`).
- Independent review: 2 rounds, reviewer Claude Opus 5.5 (Anthropic), fresh context; 1 Important found (snapshot write
  order could let an off-duty replica's relay skip a closed minute), 1 fixed, 0 dismissed; 1 Nit, fixed by the same
  change. Security pass: 0 findings; no SAST/dependency scanner configured.

## How to revert

No schema, data, interface or configuration change: revert the merge commit. Frontend and MCP keep working either
way (they never depended on the keep-alive).

## Where to look first

1. `internal/domain/service/k_candle_follow_persistence.go:91-132` (~40 lines) — snapshot coalescing keeps write
   order equal to observation order (the round-1 fix), a pending closed sighting is never replaced by a forming one,
   and `stop()` waits at most the grace period.
2. `internal/domain/service/k_candle_follow_service.go:325-353, 398-426` (~55 lines) — `report()` sends to viewers
   before enqueueing storage; `Stop()` ends every channel (so no `report()` can still run) before draining the worker.
3. `internal/controller/k_candle_follow_controller.go:92-161` (~70 lines) — ping and event writes share one goroutine,
   the ticker resets after each event, and a write error ends the stream.

## Known issues (not introduced here)

- Live storage is best-effort under a long database stall (queue full or shutdown grace exceeded): those closed
  candles are logged and stored by the scheduled round instead — documented in the ARCH and PRD NFRs.
- Review spec gap: "an off-duty replica's viewers receive every minute's close even when the on-duty replica's storage
  falls behind" is now tested (`TestSnapshotsAreWrittenInTheOrderTheyWereSeenSoARelayMissesNoClose`) but not yet a PRD
  scenario.
- Known unrelated flake under `-race` load: `internal/application/tests/symbol_screening_edges_application_test.go:548`.
