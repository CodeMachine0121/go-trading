<!-- Title (one line, Conventional Commit style, English):
feat(backtest): add Sharpe, Sortino, and Calmar ratios to backtest report cards
-->

## Risk: High

- Touches a Sensitive path (`internal/config/**`) — `internal/config/application_config.go`, `internal/config/tests/ingestion_config_test.go`
- More than 800 changed lines outside Ignore paths (also exceeds the 300-line Medium threshold) — 1,147 changed lines (+1,094 / −53 across 45 files, of which +820 / −31 are tests)
- Configuration change (Medium rule, subsumed by High) — `internal/config/application_config.go`
- Owners required: none found
- Warning: `internal/config/application_config.go` and `internal/config/tests/ingestion_config_test.go` match a Sensitive path (`internal/config/**`) with no `CODEOWNERS` file in the repository, so the hosting platform will not automatically require a dedicated owner's approval.

## Summary

Every backtest report card (spot script, spot trading strategy, contract script, and contract trading strategy — across the whole stretch, in-sample segment, and validation segment) now reports three risk-adjusted return ratios: **Sharpe ratio**, **Sortino ratio**, and **Calmar ratio**, computed from the complete, unsampled per-candle equity curve. Daily returns are measured from UTC day-end closing equity (with day 1 measured from initial capital and non-trading days omitted), while maximum drawdown continues to track per-candle peaks and troughs. Annualisation follows the symbol's market (252 trading days for Taiwan stocks; 365 days for crypto, unregistered spot symbols, and all contract replays), and any undefined or non-finite ratio is returned as `null` rather than `0` or infinity. No new request parameters are required, and previously stored backtest runs are not recalculated (their three new fields decode as `null`).

## Changes

| Area | What changed | Lines |
|---|---|---|
| Risk-adjusted return & equity curve domain (`internal/domain/models/`) | Added `BacktestRiskAdjustedReturnDomain` and `BacktestRiskAdjustedReturnDto`; exposed `RiskAdjustedReturnDto` on `BacktestEquityCurveDomain`; embedded ratios in spot and contract summary DTOs; added `TradingDaysPerYear` to `MarketRulesVo` and `MarketDomain` (365 fallback); threaded market/annualisation days through spot and contract replay domains | +220 / −9 |
| Backtest service (`internal/domain/service/backtest_service.go`) | Injected `ITradingSymbolRepository` and `MarketCatalogDomain` into `BacktestService`; looked up each spot replay's market using the normalised symbol before reading candles | +42 / −12 |
| Market config & server wiring (`internal/config/`, `cmd/server/`) | Configured Taiwan stock `TradingDaysPerYear: 252` and wired the symbol repository and market catalog into `BacktestService` | +3 / −0 |
| Tests (domain, entity, service, config, application, controller, job) | Added domain ratio matrix, split-segment, contract replay, lowercase Taiwan-symbol market lookup, and stored-result backward-compatibility tests; updated existing `NewBacktestService` test call sites | +820 / −31 |
| Documentation & Postman collection (`README.md`, `postman/`) | Documented `sharpeRatio`, `sortinoRatio`, and `calmarRatio` on report cards | +9 / −1 |

## Testing

- `go test ./... -race` (with `cmd/server` run outside the loopback-restricted sandbox via `go test ./cmd/server -race`) on `0057a1b` (code head `43cb2f5`): 20/20 test packages passed (`internal/infrastructure/persistence/tests` storage cases skip when `TEST_POSTGRES_DSN` is unset, as in local runs)
- `go vet ./...`, `go build ./...`, `gofmt -l ./cmd ./internal` on `0057a1b`: all clean (exit 0, no formatting diffs)
- Spec conformance (`.sdd/2026-12-18-backtest-risk-adjusted-returns/CONTRACT.md`): 33/33 clauses conform (21/21 acceptance scenarios, 8/8 business rules, 4/4 NFRs; 0 violations, 0 gaps)
- Independent review (`.sdd/2026-12-18-backtest-risk-adjusted-returns/REVIEW-REPORT.md`): 2 rounds, reviewer Google Gemini (Antigravity); PASS in round 2; 2 Important found in round 1 (`R1-1`, `R1-2`), 2 fixed, 0 dismissed by a human, 0 security findings

## How to revert

No database schema change or data migration is included (report cards are stored as JSON and older records decode missing ratio fields as `null`). Reverting the merge commit is safe and requires no manual cleanup.

## Where to look first

1. `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:24-140` (~117 lines) — Core ratio arithmetic and round-1 `Important` fix (`R1-2`): verify UTC daily-close extraction, the direct identical-return check in `SharpeRatio()`, the losing-day check in `SortinoRatio()`, and the non-positive drawdown and `finiteOrNil` guards in `CalmarRatio()`.
2. `internal/domain/service/backtest_service.go:86-140` (~55 lines) — Round-1 `Important` fix (`R1-1`): confirm both `RunBacktest` and `RunTradingStrategyBacktest` look up the market via the normalised domain symbol (`backtestDomain.Symbol()` / `tradingStrategyBacktestDomain.Symbol()`) before reading candles and route lookup errors through `allowance.RefusalFor`.
3. `internal/config/application_config.go:755-761` (~7 lines) — Sensitive path (`internal/config/**`): confirm `TradingDaysPerYear: 252` for Taiwan stocks is the only configuration change and all other markets fall back to `365`.

## Known issues (not introduced here)

- Pre-existing (`R1-6`): `internal/domain/service/indicator_calculation_service.go:51` — `CalculateIndicator` passes raw `requestDto.Symbol` to case-sensitive `FindBySymbol` before symbol normalisation.
- Open Nit (`R1-3`): `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:51-56` — days after closing equity reaches `<= 0` append a `0%` daily return (noted in `REVIEW-REPORT.md` Spec gaps).
