<!-- Title (one line, Conventional Commit style, English):
feat(backtest): add buy-and-hold benchmark metrics to backtest report cards
-->

## Risk: Medium

- More than 300 changed lines outside Ignore paths — 558 changed lines (+556 / −2 across 12 files, of which +415 / −0 are tests)
- Owners required: none found
- Contract audit note: `CONTRACT.md` records 20/20 conformance by shadow audit (12/20 by automated Jev script, which flagged `AC-11` at 0.35 confidence and 7 clauses as unclear on the code side; rechecked directly against `backtest_buy_and_hold_domain.go:61-71` and passing tests confirming no exit cost is deducted on the benchmark path). Accepted deviation from ARCH: `BacktestPositionTermsDomain.BuyAndHold` passes the spot replay's slippage (matching the PRD).

## Summary

Every backtest report card (spot strategy script, spot trading strategy, contract strategy script, and contract trading strategy — across whole, in-sample, and validation segments) now includes a buy-and-hold benchmark: **buy-and-hold total return rate** (`buyAndHoldTotalReturnRate`), **buy-and-hold maximum drawdown** (`buyAndHoldMaximumDrawdown`), and **excess return** (`excessReturn`, in the same ratio unit as `totalReturnRate`). The benchmark stakes the full initial capital long at the segment's first fill moment (first close for close fills, second open for next-open fills), holds to the end valued at each bar's close, pays the replay's entry cost and slippage without pre-deducting exit cost, ignores sizing and trading mode, and runs 1× long on contracts without funding fees, liquidation, or quantity limits. No new request parameters are required, and previously stored report cards omit the three keys rather than backfilling them as zero.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Buy-and-hold benchmark domain & DTO (`internal/domain/models/domains/backtest_buy_and_hold_domain.go`, `internal/domain/models/dto/`) | Added `BacktestBuyAndHoldDomain` and `BacktestBuyAndHoldBenchmarkDto` (`*float64` with `omitempty`), embedded in `BacktestSummaryDto` and `ContractBacktestSummaryDto` | +103 / −0 |
| Position terms & simulations (`backtest_position_terms_domain.go`, `contract_position_terms_domain.go`, `backtest_simulation_domain.go`, `contract_backtest_simulation_domain.go`) | Added `BuyAndHold(initialCapital)` factory on spot and contract position terms; recorded benchmark `FillAt` beside `account.Apply` and `Record` beside `equityCurve.Record` in both simulation walks | +30 / −1 |
| Domain & service tests (`internal/domain/models/domains/tests/`, `internal/domain/service/tests/`) | Added benchmark arithmetic, cost/slippage, first-fill-moment, split-segment, 1× contract, legacy JSON decoding, and four-replay service tests | +415 / −0 |
| Documentation & Postman collection (`README.md`, `postman/go-trading.postman_collection.json`) | Documented the three benchmark summary fields and added Postman assertions across whole, in-sample, and validation summaries | +8 / −1 |

## Testing

- `go vet ./... && go test -race ./...` on `2f00b7e`: 20/20 test packages passed (`go vet` clean, 0 failures)
- Spec conformance (`.sdd/2026-12-18-backtest-buy-and-hold-benchmark/CONTRACT.md`): 20/20 clauses conform by shadow audit (12/20 by automated Jev script; `AC-11` rechecked and verified green)
- Independent review (`.sdd/2026-12-18-backtest-buy-and-hold-benchmark/REVIEW-REPORT.md`): 1 round, reviewer Google Gemini (Antigravity); PASS in round 1; 0 Important found, 0 fixed, 0 dismissed by a human, 0 security findings

## How to revert

Revert the merge commit. No database schema migration or destructive data change is included (report cards are stored as JSONB and existing records omit the three optional benchmark keys).

## Where to look first

1. `internal/domain/models/domains/backtest_buy_and_hold_domain.go:39-91` (~53 lines) — Core benchmark logic: verify one-time positive-price fill with entry cost and slippage, bar-close valuation without exit cost, reuse of `BacktestEquityCurveDomain`, and decimal excess-return calculation.
2. `internal/domain/models/domains/backtest_simulation_domain.go:48-91` (~44 lines) — Verify `FillAt` sits directly beside `account.Apply` for both next-open (`candleIndex > 0`) and close fill timings, and `Record` runs on every bar including single-bar segments.
3. `internal/domain/models/domains/contract_backtest_simulation_domain.go:54-119` (~66 lines) — Verify the contract walk mirrors the spot first-fill-moment rule while keeping funding settlements, exit levels, and liquidation isolated from the benchmark.

## Known issues (not introduced here)

- Open Nit (`R1-1`, `internal/domain/models/domains/backtest_buy_and_hold_domain.go:66-67`): On high-price assets (e.g., BTC at `67432.15 → 50000`) when a spot strategy buys all-in at bar 0 and holds to the end, pre-rounded `unitCount` in `BacktestPositionDomain` vs `stake * close / entryPrice` in `BacktestBuyAndHoldDomain` can leave a `±1e-16` `ExcessReturn` residue instead of exact `0`.
