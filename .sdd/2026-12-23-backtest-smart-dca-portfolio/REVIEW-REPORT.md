# Review Report — Smart DCA & Portfolio Backtest

Rules: `.sdd/REVIEW.md` (last updated 2026-12-02)
Design: `ARCH.md`
Base branch: `main`

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — BLOCKED

- Date: 2026-12-23
- Reviewer: Gemini (review agent) — fresh context: yes
- Reviewed: `8bf16d424527f2cad63461abb9a9ab59dabd643f..f5b20fc85e47c1a6d457c9e7f8dbcaddfaca770e` · working tree clean
- Files reviewed: 109 (ignored: 5 — `.sdd/**`, `internal/domain/interface/mocks/**`, `go.sum`)
- Scanners: built-in secret check ran (0 candidates) · external SARIF scanners none installed · KEV data: 2026-12-23
- Ceiling: No external SAST or dependency scanners installed on host; security pass relied on `sec_scan.py` built-in secret scan plus manual review across all 109 reviewed files. 0 outside-diff candidates reported. Sensitive path note: `internal/config/application_config.go` (+3 lines adding Taiwan `DailyPriceLimitRate = 0.1`) was modified with no security issue.
- Actively exploited (KEV), anywhere in the repo: none reported (no dependency scanner installed)

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | | `internal/domain/models/domains/cash_flow_ledger_domain.go:70-80,94` | Ledger spans > 1 year with any zero-deposit candle earlier than 1 year before the last day (e.g. `2024-01-01` deposited `0` equity `0`, `2026-01-01` deposited `10000` equity `12000`; or `2024-01-01` deposited `0`, `2025-12-31` deposited `10000`, `2026-01-01` equity `100000`) → `0.0 * math.Exp(709.0 * years)` evaluates to `0.0 * +Inf = NaN`, poisoning `shortfallAt(maximumGrowthLogarithm)`. The `shortfallAt(maximumGrowthLogarithm) > 0` overflow/no-solution guard evaluates `NaN > 0` as `false`, and bisection converges to `upper ≈ 709.78 / maxYears`, returning a bogus finite rate (`~1.3e154`) instead of `nil`. Fix: skip non-positive deposits (`if !ledgerDomain.deposits[pointIndex].IsPositive() { continue }`). | open |
| R1-2 | Important | | `internal/domain/service/backtest_service.go:148,196` | Taiwan stock `0050` closes at `188` on `2025-06-17` and splits 1-for-4 opening at `47` on `2025-06-18T01:00:00Z` (09:00 CST). An intraday backtest (`1h`/`15m`/`5m`/`1m`) whose `readCutoff` equals `2025-06-18T01:00:00Z` (e.g. `1h` with `endTime = 2025-06-18T01:30:00Z`) queries `open_time <= readCutoff` (`k_candle_repository.go:180`), returning the `2025-06-18T01:00:00Z` candle. `PriceAdjustmentDomain.Adjusted(kCandles)` runs *before* `SelectInputCandles` drops `>= readCutoff` candles, dividing every pre-split candle in the replayed stretch by 4 (`188 → 47`) against a candle outside the replayed stretch — distorting reported fill/average prices, units, and absolute-price script thresholds on a stretch that does not contain the split. Fix: trim candles with `!kCandle.OpenTime.Before(readCutoff)` before calling `Adjusted`. | open |
| R1-3 | Important | | `internal/domain/service/contract_backtest_service.go:53-76,301-305` | Submitting a portfolio request omitting top-level `symbol` (valid portfolio shape per `ARCH.md` §5.2) to `POST /contract-backtests` or `POST /trading-strategies/:id/contract-backtests` calls `readTradingRules(ctx, requestDto.Symbol)` *before* `NewContractBacktestDomain` runs `NewContractReplayExecutionDomain`. `NewTradingSymbolDomain("")` rejects the request with `400 {"message": "backtest validation failed: 交易標的不得為空"}` (no `field`) instead of `field: "portfolio.symbols"` with the spot-only refusal (`"只有現貨回測支援..."`). Fix: run `NewContractReplayExecutionDomain(requestDto.Execution, requestDto.Portfolio)` before `readTradingRules` in both validate methods. | open |
| R1-4 | Nit | | `internal/domain/service/backtest_portfolio_service.go:86` (`sweep_progress_sink.go:23-26`, `backtest_runner.go:178-181`) | A 2-symbol portfolio where symbol 0 has 1000 bars and symbol 1 has 100 bars sets `writtenBarCount = 1000` after symbol 0. During symbol 1, `sweepProgressSink` reports `completedBarCount` in `101..199`, so `completedBarCount - writtenBarCount` is negative (`< progressWriteEveryBars`), suppressing all intermediate DB progress updates for symbol 1 until its final bar (`200 == 200`). | open |
| R1-5 | Nit | | `internal/domain/models/domains/backtest_sleeve_domain.go:59-65` | If two sleeves have distinct but subnormal/ultra-tiny daily returns (e.g. `1e-200`, `2e-200`) whose squared deviations underflow to `0.0`, `covariance / math.Sqrt(variance * otherVariance)` evaluates to `0.0 / 0.0 = NaN`, which `max(-1, min(1, NaN))` propagates as `NaN` and breaks JSON marshaling of the backtest result. Guarding `variance == 0 || otherVariance == 0 || math.IsNaN(correlation)` (returning `nil`) prevents non-finite floats from reaching JSON. | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| — | — | — | Round 1 (no earlier findings) |

### Spec gaps

Business rules a finding revealed that the PRD does not state. Add them to `PRD.md` as
scenarios.

- None beyond the benign undocumented behaviors already recorded in `CONTRACT.md` Orphans (reverse splits, 255-char joined-symbol cap, and optional top-level `symbol` containment validation).

---

## Round 2 — PASS

- Date: 2026-12-23
- Reviewer: Gemini (round-2 review agent) — fresh context: yes
- Reviewed: `8bf16d424527f2cad63461abb9a9ab59dabd643f..bbd943176d7775a7c22e300fdbdb7f3961b7fee5` (full `main...HEAD` diff, including round-2 delta `f5b20fc85e47c1a6d457c9e7f8dbcaddfaca770e..bbd943176d7775a7c22e300fdbdb7f3961b7fee5`) · working tree clean (untracked `SECURITY-SCAN.json` excluded)
- Files reviewed: 112 full / 21 delta (ignored: 7 full / 5 delta — `.sdd/**`, `internal/domain/interface/mocks/**`, `go.sum`)
- Scanners: built-in secret check ran (0 candidates) · external SARIF scanners none installed · KEV data: 2026-12-23
- Ceiling: No external SAST or dependency scanners installed on host; security pass relied on `sec_scan.py` built-in secret scan across the full `main...HEAD` diff plus manual review of all 112 reviewed files (including the 8 new commits `8c5ec32..bbd9431`). 0 outside-diff candidates reported. Sensitive path note: `internal/config/application_config.go` (+3 lines adding Taiwan `DailyPriceLimitRate = 0.1`) remains the only sensitive-path change, with no security issue.
- Actively exploited (KEV), anywhere in the repo: none reported (no dependency scanner installed)

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R2-1 | Nit | | `internal/domain/models/domains/backtest_sleeve_domain.go:65-69` | Two sleeves with extreme synthetic returns where `covariance` stays finite while `variance * otherVariance` overflows `float64` to `+Inf` (e.g. both sleeves closing `1 → 1e100 → 1e100` give `covariance = variance = otherVariance = 5e199`, `variance * otherVariance = +Inf`; or sleeve A closing `1 → 1e160 → 1e160` paired with sleeve B `100 → 110 → 110` gives `covariance = 5e158`, `variance = +Inf`) → `covariance / math.Sqrt(variance * otherVariance)` evaluates to `0.0` (not `NaN`), returning `0.0` instead of `1.0` or `nil`. Not reachable from stored Postgres `numeric(38,18)` prices (max squared return `~1e76`, product `<= 1e152`). Computing `denominator := math.Sqrt(variance) * math.Sqrt(otherVariance)` and returning `nil` when `denominator == 0 || math.IsInf(denominator, 0) || math.IsNaN(correlation)` closes the gap. | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| R1-1 | open | fixed in round 2 | `internal/domain/models/domains/cash_flow_ledger_domain.go:72-75,99-102` skips non-positive deposits (`if !ledgerDomain.deposits[pointIndex].IsPositive() { continue }`) and checks `if isCovered := shortfallAt(maximumGrowthLogarithm) <= 0; !isCovered { return nil }`; verified with `cash_flow_ledger_domain_test.go:96-104` (both multi-year depositless failing scenarios return `nil`). |
| R1-2 | open | fixed in round 2 | `internal/domain/models/domains/backtest_domain.go:305-315` (`ReplayedCandles`), `trading_strategy_backtest_domain.go:67-71`, and `internal/domain/service/backtest_service.go:153,207` drop candles with `!kCandle.OpenTime.Before(readCutoff)` before calling `PriceAdjustmentDomain.Adjusted`; verified across script, trading strategy, and both portfolio paths in `backtest_split_adjustment_test.go:67-156`. |
| R1-3 | open | fixed in round 2 | `internal/domain/service/contract_backtest_service.go:58-62,77-81` runs `domains.NewContractReplayExecutionDomain(requestDto.Execution, requestDto.Portfolio)` before `readTradingRules` in both `ValidateContractBacktest` and `ValidateContractTradingStrategyBacktest`; verified for both `/contract-backtests` and `/trading-strategies/:id/contract-backtests` without top-level `symbol` in `backtest_execution_controller_test.go:137-151`. |
| R1-4 | open | fixed in round 2 | `internal/domain/service/backtest_runner.go:183-188` computes `barsSinceWrite := completedBarCount - backtestRunner.writtenBarCount` and skips DB writes only when `barsSinceWrite >= 0 && barsSinceWrite < progressWriteEveryBars && completedBarCount != totalBarCount`, so a shorter subsequent symbol resets progress writes immediately; verified in `backtest_portfolio_run_test.go:94-118`. |
| R1-5 | open | fixed in round 2 | `internal/domain/models/domains/backtest_sleeve_domain.go:66-69` guards `if math.IsNaN(correlation) { return nil }`, preventing `0.0/0.0` or `+Inf/+Inf` from reaching JSON marshaling; verified in `backtest_portfolio_result_domain_test.go:228-238`. |

### Spec gaps

Business rules a finding revealed that the PRD does not state. Add them to `PRD.md` as
scenarios.

- None. Both the run-list `executionMode` requirement and the symbol-less contract portfolio refusal were added to `PRD.md` and `ARCH.md` before round 2.

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: **PASS** (round 2 of max 3)
- Open Important: none (`R1-1`, `R1-2`, `R1-3` all fixed in round 2)
- Open Nit: `R2-1` (`R1-4`, `R1-5` fixed in round 2)
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 0
