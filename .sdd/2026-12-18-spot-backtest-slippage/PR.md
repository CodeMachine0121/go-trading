<!-- Title (one line, Conventional Commit style, English):
feat(backtest): apply optional slippage to spot replay fills
-->

## Risk: Medium

- Changed lines exceed 300 outside Ignore paths (628 changed lines across 26 files: +591 / −37)
- Public interface changed (optional `slippagePercentage` field added to spot replay HTTP requests and built-in assistant query schema) — `internal/controller/models/backtest_request.go`, `internal/controller/models/trading_strategy_backtest_request.go`, `internal/application/assistantqueries/trading_strategy_backtest_assistant_query.go`
- Owners required: none found

## Summary

Traders and the built-in assistant can now specify an optional `slippagePercentage` (0–100) when running a spot replay—whether from a strategy script, a trading strategy, or the assistant query. When provided, every spot fill shifts unfavorably against the trader (entries fill higher; signal, stop-loss, and take-profit exits fill lower), stop-loss/take-profit levels are measured from the slipped entry price, exit transaction costs apply to the slipped exit notional, and open-position / equity-curve valuations remain unslipped. Leaving `slippagePercentage` blank preserves prior replay numbers verbatim, and contract replays reuse the exact same `BacktestSlippageDomain` validation and arithmetic with no behavioral change on single-error or valid requests.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Domain models (`internal/domain/models/domains/`) | Moved `BacktestSlippageDomain` validation into `BacktestDomain`, carried slippage on `BacktestPositionTermsDomain` / `BacktestPositionDomain`, added `ClosedBySignalAt` and wired `BacktestAccountDomain.Apply`, inherited slippage in `ContractPositionTermsDomain`, and updated `PositionPlanDomain` signature | +44 / −25 |
| Domain DTOs (`internal/domain/models/dto/`) | Added `SlippagePercentage` to spot backtest request DTOs and forwarded it in `ToBacktestRequestDto` for trading strategy and contract replays | +7 / −0 |
| HTTP request models & tests (`internal/controller/`) | Accepted `slippagePercentage` on both spot replay endpoints and added refusal tests for negative and >100% slippage | +34 / −0 |
| Built-in assistant query (`internal/application/assistantqueries/`) | Exposed optional `slippagePercentage` in `run_trading_strategy_backtest` arguments, schema, and description, with replay tests | +60 / −2 |
| Domain tests (`internal/domain/models/domains/tests/`) | Added `backtest_slippage_simulation_test.go` covering signal/nextOpen/exit fills, costs, valuation, boundaries, and trading-strategy parity; updated existing constructor signatures with assertions untouched | +295 / −7 |
| Docs & Postman (`README.md`, `postman/`) | Documented `slippagePercentage` and added spot slippage and negative-slippage refusal Postman requests | +151 / −3 |

## Testing

- `go test ./... -count=1` on `5fb3393`: 19/19 test packages passed (note: `internal/infrastructure/persistence/tests` self-skips PostgreSQL storage tests when `TEST_POSTGRES_DSN` is unset; CI runs them against PostgreSQL 17)
- `go vet ./...` on `5fb3393`: passed (0 diagnostics)
- Spec conformance: 32/33 clauses conform, 0 violations (`CONTRACT.md`; AC-24 marked partial only because the static auditor read the unchanged pre-existing position-plan test as not claiming the clause)
- Independent review: 1 round, reviewer Gemini 4 Neon (High) / Google Antigravity (`REVIEW-REPORT.md`); 0 Important found, 0 fixed, 0 dismissed

## How to revert

No schema or data migration is included (`BacktestRun` stores requests as JSON and older runs default `SlippagePercentage` to zero), so reverting the merge commit is safe.

## Where to look first

1. `internal/domain/models/domains/backtest_position_domain.go:74-110` & `internal/domain/models/domains/backtest_account_domain.go:61-68` (~40 lines) — Confirm every spot exit path (intraday stop-loss, gapped stop-loss, take-profit, signal close) slips the fill downward while leaving touch detection and `ValueAt` unslipped.
2. `internal/domain/models/domains/backtest_domain.go:103-118` & `internal/domain/models/domains/contract_backtest_domain.go:54-66` (~25 lines) — Verify moving slippage validation into `BacktestDomain` keeps contract validation messages identical and check the multi-error refusal-order shift (slippage now validated before leverage, margin rate, and trading mode).
3. `postman/go-trading.postman_collection.json:13684-13830` (~145 lines) — Double-check the hand-derived spot slippage assertions (`121.2`, `99`, `-2220`, `9900`) and negative-slippage refusal test against a running server.

## Known issues (not introduced here)

- Pre-existing: `internal/domain/models/domains/backtest_position_domain.go:134-138` — Closing a spot position at `exitPrice = 0` (reachable with 100% stop-loss or 100% slippage) when `stake / entryPrice` rounds up at the 16th decimal place yields `ValueAt(0) = -0.0000000000000001`, leaving `availableCash` slightly negative instead of `0`.
- Open Nit: `internal/application/assistantqueries/trading_strategy_backtest_assistant_query.go:50` — `decimalOrZero(arguments.SlippagePercentage)` silently treats an unparsable string (e.g. `"0.05%"`) as `0` instead of returning an argument error (same pre-existing pattern as lines 46–49).
