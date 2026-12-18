# Review Report — 2026-12-18-backtest-risk-adjusted-returns

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: origin/main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — BLOCKED

- Date: 2026-12-18
- Reviewer: Google Gemini (Antigravity) — fresh context: yes
- Reviewed: `866db68aeedfb48f6a817079b4eda3ca1dcc72ac..b24dc264990dbfbacd0425ffecab81c9d8fd3066` · working tree clean
- Files reviewed: 45 (ignored: 6)
- Scanners: builtin-secrets ran (0) · semgrep missing · osv-scanner missing · trivy missing · gitleaks missing · KEV data: fresh 2026-12-17
- Ceiling: no external SAST or dependency scanner installed; manual Pass B only; 0 outside-diff candidates not reviewed
- Actively exploited (KEV), anywhere in the repo: none

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | | internal/domain/service/backtest_service.go:86, internal/domain/service/backtest_service.go:136 | A registered Taiwan stock ETF with letters (e.g. `00631L`, `market = "taiwanStock"`) is replayed via spot script or trading-strategy backtest with lowercase `"symbol": "00631l"`; `NewBacktestDomain` uppercases the symbol to `"00631L"` so `KCandleQuery()` finds all candles and runs the replay, but `marketOf(replayContext, requestDto.Symbol)` passes raw `"00631l"` to case-sensitive `FindBySymbol`, misses the row, silently falls back to `MarketCrypto` (365 days/year), and overstates Sharpe/Sortino by `√(365/252)` (~20.3%) and compounds Calmar over 365 instead of 252 days (fix: pass `backtestDomain.Symbol()` / `tradingStrategyBacktestDomain.Symbol()`) | open |
| R1-2 | Important | | internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:53 | Given `initialCapital = 100` and three consecutive days of identical `+10%` returns (daily closes `110, 121, 133.1`) or three consecutive Taiwan-stock `-10%` limit-down days (`90, 81, 72.9`), every daily return is identically `0.1` (or `-0.1`), so the true sample standard deviation is `0` and Sharpe ratio must be `nil`; because `(0.1 + 0.1 + 0.1) / 3 = 0.10000000000000002 ≠ 0.1` in IEEE-754 float64, `standardDeviation` evaluates to `~1.70e-17` (failing `== 0`), and `SharpeRatio()` returns `~+1.12e+17` (365-day) or `~-9.34e+16` (252-day) instead of `nil` | open |
| R1-3 | Nit | | internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:132-136 | When `previousClosingEquity <= 0`, `dailyReturns()` unconditionally appends `0`; after wipeout to `0` trailing `0%` days dilute `mean`/`sd`/`dd`, and in an isolated-margin contract replay where a bar's traded `Close` drives `ValueAt(Close)` to `0` while `MarkLow` stays above liquidation and the next day rebounds to positive equity, the recovery day is silently recorded as `0%` | open |
| R1-4 | Nit | | internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:86 | `CalmarRatio()` checks `maximumDrawdown == 0` instead of `maximumDrawdown <= 0`; a direct caller passing a negative `maximumDrawdown` to `NewBacktestRiskAdjustedReturnDomain` receives a sign-inverted Calmar instead of `nil` (unreachable via `BacktestEquityCurveDomain`, which clamps drawdown `>= 0`) | open |
| R1-5 | Nit | | internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:102-108 | `ToDto()` calls `SharpeRatio()`, `SortinoRatio()`, and `CalmarRatio()`, each of which recomputes `dailyReturns()` from scratch (3× allocation, `time.Format`, and `decimal.Div` per segment; 9× on a split replay) | open |
| R1-6 | Pre-existing | | internal/domain/service/indicator_calculation_service.go:51 | `CalculateIndicator` passes raw `requestDto.Symbol` to case-sensitive `tradingSymbolRepository.FindBySymbol` before `NewIndicatorCalculationDomain` normalizes the symbol, so a lowercase registered Taiwan stock ETF misses its market lookup | recorded |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Spec gaps

Business rules a finding revealed that the PRD does not state. Add them to `PRD.md` as
scenarios.

- State how `dailyReturns()` treats days following a day whose closing equity is `<= 0` (e.g., whether post-wipeout days count as `0%` daily return, are omitted, or terminate the series, and what happens if a contract curve touches `0` on traded close without liquidation and later recovers).
- State explicitly that constant non-zero daily returns (all days having the same non-zero percentage return, zero variance) yield `SharpeRatio = null` (not a float64-rounding artifact).

---

## Round 2 — PASS

- Date: 2026-12-18
- Reviewer: Google Gemini (Antigravity) — fresh context: yes
- Reviewed: `b24dc264990dbfbacd0425ffecab81c9d8fd3066..43cb2f5341c7110896528f8e1efb78bf97b0328d` · working tree clean
- Files reviewed: 4 (ignored: 3)
- Scanners: builtin-secrets ran (0) · semgrep missing · osv-scanner missing · trivy missing · gitleaks missing · KEV data: fresh 2026-12-17
- Ceiling: no external SAST or dependency scanner installed; manual Pass B only; 0 outside-diff candidates not reviewed
- Actively exploited (KEV), anywhere in the repo: none

### Findings

None.

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| R1-1 | open | fixed | `internal/domain/service/backtest_service.go:86` and `internal/domain/service/backtest_service.go:136` now pass `backtestDomain.Symbol()` and `tradingStrategyBacktestDomain.Symbol()` (normalised via `NewTradingSymbolDomain`) to `marketOf`, covered by `TestSpotReplaysFindALowercaseSymbolsMarket` in `internal/domain/service/tests/backtest_risk_adjusted_return_test.go:182-215` (commit `cf68e2b`) |
| R1-2 | open | fixed | `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:79-85` checks directly whether any daily return differs from `dailyReturns[0]` before computing standard deviation, returning `nil` for identical non-zero daily returns (and `finiteOrNil` guards underflow/overflow); covered by `+10%` and Taiwan `-10%` limit-down cases in `internal/domain/models/domains/tests/backtest_risk_adjusted_return_domain_test.go:173-184` (commit `a8ad147`) |
| R1-3 | open | open | Unchanged (`internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:51-56`); Nit, non-blocking |
| R1-4 | open | fixed | `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:126` now checks `maximumDrawdown <= 0`, covered by `internal/domain/models/domains/tests/backtest_risk_adjusted_return_domain_test.go:185-190` (commit `a8ad147`) |
| R1-5 | open | fixed | `NewBacktestRiskAdjustedReturnDomain` (`internal/domain/models/domains/backtest_risk_adjusted_return_domain.go:35-61`) now computes `dailyReturns` once and stores it on the domain struct for `SharpeRatio()`, `SortinoRatio()`, and `CalmarRatio()` (commit `a8ad147`) |

### Spec gaps

None new (see Round 1).

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: PASS (round 2 of max 3)
- Open Important: none
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 1
