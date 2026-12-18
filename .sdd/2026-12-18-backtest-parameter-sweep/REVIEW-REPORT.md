# Review Report — backtest-parameter-sweep

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: origin/main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — BLOCKED

- Date: 2026-12-18
- Reviewer: Gemini 4 Neon (Antigravity) — fresh context: yes
- Reviewed: `866db68aeedfb48f6a817079b4eda3ca1dcc72ac..9b1f3c636c8af6c38261617ba9b2a5f025e344af` · working tree clean
- Files reviewed: 60 (ignored: 6)
- Scanners: builtin secret scan ran (0) · semgrep missing · osv-scanner missing · trivy missing · gitleaks missing · KEV data: fresh 2026-12-17
- Ceiling: no external SAST or dependency scanner installed on PATH; 0 outside-diff candidates not reviewed
- Actively exploited (KEV), anywhere in the repo: none (no dependency scanner installed)

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | | internal/domain/service/backtest_parameter_sweep_service.go:51-70 (also internal/domain/models/domains/parameter_sweep_domain.go:108-117) | Contract backtest (`POST /contract-backtests` or `POST /trading-strategies/:id/contract-backtests`) with `positionSizingMode: "percentage"`, `positionSizingValue: "90"`, base `leverage: "1"`, base `entryCostPercentage: "0.05"`, sweeping axis 1 `leverage: ["1", "20"]` × axis 2 `entryCostPercentage: ["0.05", "1"]`: `ValidateSweep` only validates `AxisValueRequests()` (each axis value paired with the base value of the other axis), where `1×0.05%`, `20×0.05%=1%`, and `1×1%=1%` all allow ≥ 90% stake, so the sweep is accepted (HTTP 202) and queued; when `RunSweep` executes cell `(20, 1)`, `ContractPositionTermsDomain.NeverOpensAnything()` evaluates `20×1%=20%` (max stake `83.33% < 90%`) and fails the cell at runtime with a validation `failureReason` instead of refusing the invalid sweep at submit time | open |
| R1-2 | Important | | internal/domain/service/backtest_parameter_sweep_service.go:66-69 | During a contract sweep submit (`POST /contract-backtests` or `POST /trading-strategies/:id/contract-backtests`), if `ValidateContractBacktest` / `ValidateContractTradingStrategyBacktest` fails with a database or context error inside `readTradingRules` (`FindBySymbol` returning a non-`ErrBacktestValidation` error), `ValidateSweep` unconditionally wraps it with `domains.ErrParameterSweepInvalid`; `BacktestController.respondWithError` (`internal/controller/backtest_controller.go:96`) and `TradingStrategyBacktestController.respondWithError` (`internal/controller/trading_strategy_backtest_controller.go:122`) then return HTTP 400 Bad Request (`"<axis> 的 <value> 不合法——<db error>"`) instead of HTTP 502 Bad Gateway | open |
| R1-3 | Nit | | internal/domain/service/sweep_progress_sink.go:23-26 (interacting with internal/domain/service/backtest_runner.go:154-158) | Sweeping a `lookbackCount` strategy script parameter with descending values (e.g., `["500", "100", "10"]` over a 100-bar stretch): cell 0 reports `totalBarCount = 600` and sets `backtestRunner.writtenBarCount = 600` (33%); cell 1 has `totalBarCount = 200` and reports `(201..400, 600)`, so `completedBarCount - writtenBarCount` is negative (`< progressWriteEveryBars`) and `completedBarCount != totalBarCount`, skipping every progress DB write in cell 1 and leaving progress frozen at 33% until the final bar of cell 2 | open |
| R1-4 | Nit | | internal/domain/models/dto/parameter_sweep_summary_dto.go:27-44 | Unmarshaling JSON `null` directly into a value `ParameterSweepSummaryDto` (as emitted by `MarshalJSON` for an empty `ParameterSweepSummaryDto{}`) leaves `keys` nil without error and assigns a non-nil zero-valued `&BacktestSummaryDto{}` to `Spot` instead of leaving both `Spot` and `Contract` nil (not hit via `ParameterSweepCellDto` today because its fields are `*ParameterSweepSummaryDto` pointers) | open |
| R1-5 | Nit | | internal/domain/service/backtest_parameter_sweep_service.go:75-85 | `RunSweep` passes `maximumCellCount = 0` to `NewParameterSweepDomain` without stating on its exported doc comment that callers must call `ValidateSweep` first; a future direct caller (such as walk-forward validation) invoking `RunSweep` directly would bypass the 100-cell cap | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| — | — | — | First review round |

### Spec gaps

Business rules a finding revealed that the PRD does not state. Add them to `PRD.md` as
scenarios.

- A 2-axis contract parameter sweep varying both `leverage` and `entryCostPercentage` under percentage position sizing must reject at submit time if any combined `(leverage, entryCostPercentage)` cell violates the contract affordability rule (`NeverOpensAnything`), not only when each axis value is tested against the base request.

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: BLOCKED (round 1 of max 3)
- Open Important: R1-1, R1-2
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 0
