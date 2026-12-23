<!-- Title (one line, Conventional Commit style, English):
feat(backtest): add smart DCA accumulation, cash-flow returns, split adjustment and portfolio backtests
-->

## Risk: High

- Touches a Sensitive path (`internal/config/**`) — `internal/config/application_config.go`, `internal/config/tests/ingestion_config_test.go`
- More than 800 changed lines outside Ignore paths (+5,969 / −107 = 6,076 changed lines across 112 files)
- Changes an entity schema (`internal/domain/models/entities/**`) — `internal/domain/models/entities/backtest_run.go` (widens `symbol` column from `varchar(64)` to `varchar(255)` for comma-joined portfolio symbols)
- Owners required: none found (no `CODEOWNERS` file in repository)
- Warning: sensitive path `internal/config/**` has no `CODEOWNERS` rule, so the hosting platform will not automatically require an owner review.
- Override: owner requested PR prep on round-2 review `PASS`; automated Jev flags in `CONTRACT.md` (`AC-39`, `BR-4`, `BR-10` violation; `AC-18` gap; `AC-6`, `NFR-2` mis-asserted) were all verified conforming on manual shadow audit (54/54 clauses conforming, pending human confirmation).

## Summary

Signed-in quant strategy developers can now submit spot script and trading-strategy backtests in `dcaAccumulation` mode with monthly or weekly recurring deposits, configurable order sizing (`fixedAmount` or `halfRemainingBudget`), optional scale-in control, and optional forced deployment of any unspent period budget in the last N trading days. Completed DCA reports exclude deposits from performance via time-weighted return (TWR) and annualised money-weighted return (XIRR), expose full deposit/order ledgers and complete-month statistics with monthly win rate, and always include a first-day DCA baseline comparison (strategy vs. baseline average cost, cost reduction percentage, and excess shares).

Spot backtests now infer and retroactively adjust stock splits once at candle-read time for markets with a daily price limit (such as Taiwan stocks' 10% limit) while leaving markets without a price limit (crypto) unadjusted, preventing split-induced distortions across signals, fills, equity curves, and buy-and-hold benchmarks. Spot backtests also support weighted multi-symbol portfolios (1–10 symbols from one market, weight sum within `1.0 ± 0.001`) executed sequentially inside a single background run with combined equity curve, total trade count, risk-adjusted ratios, per-symbol breakdowns, and an N×N daily-return correlation matrix; every backtest run row now includes `executionMode`, while single-position reports stay unchanged and contract backtests refuse DCA and portfolio settings at submission.

## Changes

| Area | What changed | Lines |
|---|---|---|
| `internal/domain/models/vo` & `domains` | Add DCA plan, deposit interval/calendar, account, simulation, cash-flow ledger (TWR/XIRR), DCA performance, price split adjustment, portfolio validation/sleeves/merged result, contract execution refusal, and execution-mode normalization on `BacktestRunDomain` | +3,515 / −13 |
| `internal/domain/models/dto` | Add execution, recurring deposit, order sizing, DCA report/deposit/order/baseline/monthly stat, and portfolio request/report DTOs; add `symbol` (`omitempty`) on `ClosedTradeDto`, `executionMode` on `BacktestRunDto`, and backward-compatibility decoding tests | +268 / −8 |
| `internal/domain/models/entities` | Widen `BacktestRun.Symbol` from `size:64` to `size:255` to store comma-joined portfolio symbols | +5 / −4 |
| `internal/domain/service` | Add `BacktestPortfolioService`; apply `PriceAdjustmentDomain` after `ReplayedCandles` cutoff trimming in `BacktestService`; add sleeve replay methods and portfolio runner dispatch; refuse contract DCA/portfolio before reading venue rules in `ContractBacktestService`; add split, portfolio, and single-position golden tests | +1,225 / −18 |
| `internal/application` | Validate portfolio requests before queueing in `BacktestApplication` and `TradingStrategyBacktestApplication`, and update application test wiring | +83 / −48 |
| `internal/controller` | Bind `executionMode`, `allowScaleIn`, `recurringDeposit`, `orderSizing`, and `portfolio` on the four backtest submit request models; pass portfolios through spot controllers; add execution/portfolio refusal and run-list JSON tests | +398 / −7 |
| `internal/config` & `cmd/server` | Set Taiwan stock `DailyPriceLimitRate` to `0.1` in `marketRules` and wire `BacktestPortfolioService` in `cmd/server/dependencies.go` | +14 / −1 |
| `internal/infrastructure/persistence/tests`, `internal/job/tests`, `README.md` & `postman` | Update persistence/job test wiring, document Smart DCA and portfolio backtests in `README.md`, and add Postman examples | +461 / −8 |

## Testing

- `go build ./... && go vet ./... && go test ./... -race` on `0041d77`: 20/20 test packages passed (`TEST_POSTGRES_DSN` unset, so PostgreSQL persistence integration tests skipped per `Makefile`).
- End-to-end acceptance tests: none for this feature (no `AC-PLAN.md`).
- Spec conformance (`.sdd/2026-12-23-backtest-smart-dca-portfolio/CONTRACT.md`): 54/54 clauses conforming on manual shadow audit (34/54 conforming in automated Jev-routed matrix; all Jev disagreements/violations manually verified conforming in round 2; 3 benign undocumented orphans, 0 out-of-scope violations).
- Independent review (`.sdd/2026-12-23-backtest-smart-dca-portfolio/REVIEW-REPORT.md`): 2 rounds (final verdict `PASS`), reviewer Gemini (fresh context); 3 Important found (`R1-1`, `R1-2`, `R1-3`), 3 fixed in round 2, 0 dismissed by a human; 0 security findings (ceiling: built-in secret check ran with 0 hits; no external SAST or dependency scanners installed on host).

## How to revert

The only schema change is widening `BacktestRun.Symbol` from `varchar(64)` to `varchar(255)` via GORM AutoMigrate; `executionMode` is derived from stored request JSON with no new column, and all new request/result JSON fields are additive (`omitempty`). Drain or cancel any `queued`/`running` DCA accumulation or portfolio runs before deploying the rollback so older workers do not ignore `execution`/`portfolio` fields and replay them as single-position runs, then revert the merge commit; leave `backtest_runs.symbol` at `varchar(255)` if any portfolio runs with joined symbols longer than 64 characters have been persisted.

## Where to look first

1. `internal/domain/models/domains/cash_flow_ledger_domain.go:59-118` (~60 lines) — Fix for `R1-1` (`MoneyWeightedReturn`): verify non-positive deposits are skipped so multi-year depositless candles cannot evaluate `0.0 * +Inf = NaN`, and that the `shortfallAt(maximumGrowthLogarithm) <= 0` guard returns `nil` for unsolvable or overflowing rates.
2. `internal/domain/service/backtest_service.go:147-159,201-213` (~26 lines) — Fix for `R1-2` and core split-adjustment boundary: verify `ReplayedCandles` drops any candle at or after `readCutoff` before `PriceAdjustmentDomain.Adjusted` scales prices, so splits outside the replayed stretch never distort pre-split candles while in-stretch splits adjust once for signals, fills, equity curve, and buy-and-hold.
3. `internal/domain/service/contract_backtest_service.go:55-88` & `internal/config/application_config.go:764-769` (~40 lines) — Fix for `R1-3` and Sensitive path (`internal/config/**`): verify both contract validation entry points run `NewContractReplayExecutionDomain` before `readTradingRules` (refusing symbol-less contract portfolios with `field: "portfolio.symbols"`), and verify `marketRules` adds only Taiwan's `DailyPriceLimitRate` (`0.1`) without altering other defaults.

## Known issues (not introduced here)

- Open Nit `R2-1` (`internal/domain/models/domains/backtest_sleeve_domain.go:65-69`): for extreme synthetic returns where `covariance` stays finite while `variance * otherVariance` overflows `float64` to `+Inf`, Pearson correlation returns `0.0` instead of `1.0` or `nil`; unreachable from stored Postgres `numeric(38,18)` prices (max squared return `~1e76`, product `<= 1e152`).
- Documented product/design constraints (`PRD.md` §7, `ARCH.md` §8): cash dividends are out of scope and not restored; splits are inferred from overnight jumps beyond a market's daily price limit rather than fetched from corporate-action feeds; exchange holidays are unknown, so a backtest starting after a holiday on the 1st treats that month as partial.
