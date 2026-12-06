<!-- Title (one line, Conventional Commit style, English):
perf: isolate script slots, optimize symbol lists, and cache lookups
-->

## Risk: High

- **Sensitive paths modified** (High per `.sdd/REVIEW.md`):
  - `internal/infrastructure/script/**` — `indicator_script_compartment.go`, `indicator_script_compartment_slots.go`, `indicator_script_isolation.go`, `indicator_script_workload.go` (plus tests)
  - `internal/config/**` — `application_config.go` (plus tests)
  - `cmd/migrate/**` — `cmd/migrate/main.go`
  - `.env.example`
- **Changed lines > 800 outside Ignore paths** (High per `.sdd/REVIEW.md`) — `+1,998 / −399` (**2,397** lines across 62 non-ignored files, excluding `.sdd/**` and `internal/domain/interface/mocks/**`; includes >1,300 lines of new and updated unit tests).
- **Domain interface & runtime configuration changed** (Medium per `.sdd/REVIEW.md`) — `internal/domain/interface/i_contract_trading_symbol_repository.go` (`RegisterAll` added; mock regenerated via `go generate ./...`), new env vars `INDICATOR_SCRIPT_INTERACTIVE_RESERVED_COMPARTMENTS` (default `2`) and `CONTRACT_SYMBOL_CATALOGUE_CACHE_TTL_SECONDS` (default `300`).
- **Owners required:** none found — ⚠️ **Warning:** no `CODEOWNERS` file exists in this repository, so owner review on the Sensitive paths above is not enforced automatically.

## Summary

This change resolves four high-impact backend performance bottlenecks while preserving all existing API contracts and subprocess safety boundaries:

1. **Yaegi compartment slot anti-starvation (P0):** Reserves dedicated interactive slots (`INDICATOR_SCRIPT_INTERACTIVE_RESERVED_COMPARTMENTS`, default `2` out of `6` total) so backtests, symbol screening runs, and strategy bot rounds can occupy at most `capacity - reservedInteractive` (default `4`) slots and cannot starve interactive chart or MCP indicator calculations. Interactive requests can still burst up to full capacity when idle, strategy bots keep priority over queued calculations on shared slots, and already-canceled contexts abort before acquiring a slot or forking a worker.
2. **Registry-only trading symbol lists (P1):** Eliminates `SELECT DISTINCT symbol` full index scans across million-row `KCandles` / `KCandleContracts` tables on `GET /trading-symbols` and `GET /contract-trading-symbols`, and removes the duplicate `FindWatched` query by deriving watched order `(RegisteredAt ASC, Symbol ASC)` in memory from `FindAll`. Hand-created candles remain discoverable via idempotent `OnConflict DoNothing` auto-registration in `SaveKCandle` / `SaveKCandleContract` plus a one-time backfill of existing held symbols in `cmd/migrate`.
3. **Daily summary `singleflight` coalescing (P1):** Adds a type-safe generic `KCandleSummaryFlight[T]` shared across spot/contract series, indicator calculation (interactive and bot), and background summary services so concurrent requests hitting the same missing `(symbol, UTC day)` perform a single minute-candle read, merge, and `SaveSummarized` write, with per-waiter cancellation isolation and last-waiter immediate cancellation.
4. **Contract exchange catalogue & funding interval caching (P1):** Caches Binance Futures ~1 MB `exchangeInfo` (with an O(1) `bySymbol` index) and `fundingInfo` in memory with configurable TTL (`CONTRACT_SYMBOL_CATALOGUE_CACHE_TTL_SECONDS`, default `300s`) and `singleflight` miss coalescing, never caches errors, honors caller cancellation, and shares a single proxy instance between `ContractTradingSymbolService` and `SymbolScreeningMarketDataService`.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Script compartment slots (`internal/infrastructure/script/`) | `IndicatorScriptWorkload` enum, 3-queue elastic interactive reservation (`reservedInteractive` / `nonInteractiveCap`), pre-slot cancellation guard, and slot tests | +281 / −52 |
| Contract catalogue cache (`internal/infrastructure/marketdata/`) | `sync.RWMutex` TTL cache, O(1) `bySymbol` index, `singleflight` miss coalescing (no error caching) for `exchangeInfo` & `fundingInfo`, and proxy tests | +526 / −72 |
| Domain services, interfaces & summary flight (`internal/domain/`) | Registry-only `ListTradingSymbols` / `ListContractTradingSymbols`, `RegisterHeld*` backfill, write-time auto-registration, `IContractTradingSymbolRepository.RegisterAll`, generic `KCandleSummaryFlight[T]`, and service tests | +925 / −185 |
| Persistence & migration (`internal/infrastructure/persistence/`, `cmd/migrate/`) | `ContractTradingSymbolRepository.RegisterAll` (`OnConflict DoNothing`), `cmd/migrate` one-time held-symbol backfill, and storage tests | +93 / −8 |
| Config, DI wiring & outer-layer tests (`.env.example`, `internal/config/`, `cmd/server/`, `internal/application/`, `internal/controller/`, `internal/job/`) | New config fields & defaults, shared `CompartmentSlots`, shared summary flights, shared contract lookup proxy, and test fixture updates | +173 / −82 |

*(Excludes `.sdd/**` and generated `internal/domain/interface/mocks/**` per `.sdd/REVIEW.md` Ignore paths.)*

## Testing

- `gofmt -l ./cmd ./internal` on `ab6a269`: clean (no unformatted files)
- `go vet ./...` & `go build ./...` on `ab6a269`: PASS
- `go test ./... -count=1 -race` on `ab6a269`: **20/20** test packages PASS (15 packages verified sandboxed, 5 loopback `httptest` packages verified with loopback enabled: `cmd/server`, `internal/infrastructure/assistant/tests`, `internal/infrastructure/exchange/tests`, `internal/infrastructure/marketdata/tests`, `internal/infrastructure/messaging/tests`; PostgreSQL-backed storage tests skip when `TEST_POSTGRES_DSN` is unset and run in CI).
- Mock parity: `go generate ./...` verified in sync (`mock_i_contract_trading_symbol_repository.go`).
- Independent review (`s4-review`): **PASS** in round 1 — **0 Important, 0 Security, 1 Nit** (noted below).
- Updated specs: `.sdd/2026-09-25-strategy-script-concurrency-cap/{PRD,ARCH}.md`, `.sdd/2026-09-02-trading-symbol-registry/ARCH.md`, `.sdd/2026-09-22-contract-k-candle-ingestion/ARCH.md`, `.sdd/2026-10-18-coarse-chart-series-summaries/ARCH.md`, `.sdd/2026-10-19-admin-symbol-screening/ARCH.md`, `.sdd/2026-10-21-indicator-calculation-reads-summaries/ARCH.md`.

## How to revert

- **Runtime switches (no redeploy needed):**
  - Set `INDICATOR_SCRIPT_INTERACTIVE_RESERVED_COMPARTMENTS=0` to disable interactive slot reservation and return to a fully shared compartment pool.
  - Set `CONTRACT_SYMBOL_CATALOGUE_CACHE_TTL_SECONDS=0` to disable in-memory caching for contract `exchangeInfo` and `fundingInfo`.
- **Full rollback:** Reverting the merge commit is completely safe. There are no schema migrations or destructive data changes; any unwatched symbol rows added by `cmd/migrate` or manual candle writes remain valid and backward-compatible with prior releases.

## Where to look first

1. `internal/infrastructure/script/indicator_script_compartment_slots.go:25-144` (~120 lines, Sensitive path) — Check both pool invariants (`activeInteractive + activeNonInteractive <= capacity` and `activeNonInteractive <= nonInteractiveCap`), cancel-race slot handoff (`lines 86-95`), and wakeup ordering preserving bot priority on shared slots while protecting interactive headroom.
2. `internal/domain/service/k_candle_summary_flight.go:35-95` (~61 lines) — Check map/lock lifecycle, result publication before `close(call.done)`, partial waiter cancellation isolation (`context.WithoutCancel`), and last-waiter immediate key eviction + `cancelWork()`.
3. `internal/infrastructure/marketdata/binance_contract_symbol_lookup_proxy.go:183-310` (~128 lines) — Check that `RWMutex` is never held across HTTP I/O, errors are never cached, cached `bySymbol` maps are read-only after publish, and caller cancellation aborts immediately without canceling concurrent siblings.

## Known issues (not introduced here)

- **Open Nit** (`internal/domain/service/k_candle_summary_flight.go:63-75`): the spawned goroutine in `KCandleSummaryFlight.do` has no panic-recovery cleanup (`defer recover()`); if `work` ever panicked due to a future bug, Gin's request-goroutine recovery middleware would not intercept it. Low risk because `work` invokes trusted repository/domain logic only.
