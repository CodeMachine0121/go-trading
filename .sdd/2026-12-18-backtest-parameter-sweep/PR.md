<!-- Title (one line, Conventional Commit style, English):
feat(backtest): add one- and two-axis parameter sweeps to background backtest runs
-->

## Risk: High

- Touches a Sensitive path (`internal/config/**`) — `internal/config/application_config.go`, `internal/config/tests/backtest_run_config_test.go`
- More than 800 changed lines outside Ignore paths (+3,472 / −83 = 3,555 changed lines across 61 files)
- Changes an entity schema (`internal/domain/models/entities/**`) — `internal/domain/models/entities/backtest_run_result.go` (adds nullable `parameter_sweep_result` JSONB column)
- Owners required: none found (no `CODEOWNERS` file in repository)
- Warning: sensitive path `internal/config/**` has no `CODEOWNERS` rule, so the hosting platform will not automatically require an owner review.

## Summary

Users can now attach an optional 1- or 2-axis `parameterSweep` (defined either by a decimal `from`/`to`/`step` range or an explicit non-duplicate `values` list) to all four backtest submit endpoints—spot script, contract script, spot trading strategy, and contract trading strategy. Sweepable fields cover declared strategy script parameters (scoped to a named signal source on trading strategies), stop-loss/take-profit percentages, entry/exit cost percentages, plus leverage and slippage on contract backtests.

Every sweep is validated at submission against real cell combinations and the configurable cell cap (default 100), queued as a single background backtest run that occupies one per-user slot, and bounded by a dedicated sweep time allowance (default 120 minutes). Cells replay sequentially through the unchanged single-backtest services and return a summary matrix (including in-sample/validation summaries when configured, or a per-cell `failureReason` when a cell errors), while single backtests without `parameterSweep` keep their existing behavior and response shape.

## Changes

| Area | What changed | Lines |
|---|---|---|
| `internal/domain/models/vo` & `domains` | Add `ParameterSweepFieldVo`, `ParameterSweepAxisDomain` (field table and exact decimal expansion), `ParameterSweepDomain` (1–2 axes, cell cap, `Cells`, `AxisValueCells`), `ErrParameterSweepInvalid`, and sweep listing on `BacktestRunDomain` | +977 / −3 |
| `internal/domain/models/dto` | Add sweep input, request, description, result, cell, and summary DTOs; extend `BacktestRunRequestDto`, `BacktestRunDto`, and spot/contract result DTOs with `ToParameterSweepCellDto` | +328 / −4 |
| `internal/domain/models/entities` | Add nullable `ParameterSweepResult` JSONB column to `BacktestRunResult` | +5 / −2 |
| `internal/domain/service` | Add `BacktestParameterSweepService` (`ValidateSweep`, sequential `RunSweep`) and `sweepProgressSink`; add single-rule-read batch validators to `ContractBacktestService`; dispatch sweep runs in `BacktestRunService` and `backtestRunner` | +922 / −3 |
| `internal/application` | Accept optional `*dto.ParameterSweepDto` and run `ValidateSweep` before queueing on all four `Submit*` methods across `BacktestApplication` and `TradingStrategyBacktestApplication` | +451 / −47 |
| `internal/controller` | Bind `parameterSweep` on the four backtest submit request models, map `ErrParameterSweepInvalid` to HTTP 400, and add controller tests | +263 / −12 |
| `internal/config` & `cmd/server` | Add `BACKTEST_PARAMETER_SWEEP_MAXIMUM_CELL_COUNT` (default 100) and `BACKTEST_PARAMETER_SWEEP_TIME_ALLOWANCE_MINUTES` (default 120) to `BacktestRunConfig` and wire `BacktestParameterSweepService` | +43 / −8 |
| `internal/infrastructure/persistence/tests`, `internal/job/tests` & `postman` | Add sweep result repository round-trip test, update job test wiring, and add Postman parameter sweep examples | +483 / −4 |

## Testing

- `go test ./... -race` on `0478e85`: 20/20 test packages passed (`TEST_POSTGRES_DSN` unset, so PostgreSQL persistence integration tests skipped per `Makefile`).
- Spec conformance (`.sdd/2026-12-18-backtest-parameter-sweep/CONTRACT.md`): audited 53 clauses (initial 41/53 conforming); all actionable findings (`BR-10`, `NFR-3`, `AC-24`, `AC-27`, `AC-28`/`NFR-1`, `AC-36`/`BR-8`, `NFR-2`/`AC-29`, and `RunSweep` cap re-check) were resolved in subsequent commits, and round-1/2 edge cases were recorded in `PRD.md`.
- Independent review (`.sdd/2026-12-18-backtest-parameter-sweep/REVIEW-REPORT.md`): 3 rounds (final verdict `PASS`), reviewer Gemini 4 Neon (Antigravity); 3 Important found (`R1-1`, `R1-2`, `R2-1`), 3 fixed, 0 dismissed by a human; 0 security findings (ceiling: built-in secret scan ran with 0 hits; no external SAST or dependency scanner installed on PATH).

## How to revert

The schema change is additive and backward-compatible: `BacktestRunResult` adds one nullable `parameter_sweep_result` JSONB column via GORM AutoMigrate. Roll back by reverting the merge commit first (older code ignores the extra column); only drop `parameter_sweep_result` afterward if stored sweep matrices are no longer needed. If any sweep runs are still `queued` in the database during rollback, cancel or drain them before deploying the reverted binary so older workers do not ignore `parameterSweep` and replay the base request as a single backtest.

## Where to look first

1. `internal/domain/service/backtest_parameter_sweep_service.go:34-116` (~83 lines) — Fixes for `R1-1`, `R1-2`, and `R2-1`: verify `ValidateSweep` judges only real cells (`AxisValueCells()` plus all `Cells()` within the cap), reads contract trading rules once per sweep, and wraps only `ErrBacktestValidation` so storage/context failures stay HTTP 502.
2. `internal/domain/models/domains/parameter_sweep_domain.go:107-123` (~17 lines) — Fix for `R2-1`: verify `AxisValueCells()` pairs each axis value with every other axis's first swept value rather than the submitted base value, preventing false refusals on valid 2-axis contract sweeps.
3. `internal/config/application_config.go:270-277,461-467` (~14 lines) — Sensitive path (`internal/config/**`): verify the two new `BacktestRunConfig` environment variables fall back to `100` cells and `120` minutes via `positiveIntWithDefault` without altering existing config defaults.

## Known issues (not introduced here)

- Open Nit `R1-3` (`internal/domain/service/sweep_progress_sink.go:23-26`, interacting with `internal/domain/service/backtest_runner.go:154-158`): when sweeping a script `lookbackCount` parameter in descending order, a later cell's smaller `totalBarCount` can make `completedBarCount - writtenBarCount` negative, delaying intermediate progress DB updates until a later cell or completion.
