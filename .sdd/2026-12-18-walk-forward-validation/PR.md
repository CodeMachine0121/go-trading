<!-- Title (one line, Conventional Commit style, English):
feat(backtest): add walk-forward validation over parameter sweeps
-->

## Risk: High

- More than 800 changed lines outside Ignore paths (+2,795 / −149 = 2,944 changed lines across 59 files)
- Changes entity schemas (`internal/domain/models/entities/**`) — `internal/domain/models/entities/backtest_run.go` (adds nullable `combined_validation_return_rate` and `walk_forward_efficiency` columns), `internal/domain/models/entities/backtest_run_result.go` (adds nullable `walk_forward_validation_result` JSONB column)
- Sensitive paths touched: none
- Owners required: none found (no `CODEOWNERS` file in repository)
- Override: owner explicitly accepted the `NFR-1b` candle re-read debt (deferred per `ARCH.md` §6) and requested PR prep on round-2 review `PASS`; automated `CONTRACT.md` flags on `AC-18` (`violation`) and `AC-8` (`mis-asserted`) were verified conforming on manual re-check in `CONTRACT.md` (pending human confirmation).

## Summary

Users can now attach an optional `walkForwardValidation` (`tuningStretchDays`, `validationStretchDays`, and `selectionMetric`: `totalReturnRate` default, `maximumDrawdown`, or `winRate`) alongside `parameterSweep` on all four backtest submit endpoints—spot script, contract script, spot trading strategy, and contract trading strategy. The requested date range is split into consecutive whole-UTC-day rolling windows (dropping any trailing remainder shorter than one validation stretch), capped at 24 windows and bounded by the existing parameter sweep trial cap (`windows × cells_per_window`) and sweep time allowance.

Each window sweeps its tuning stretch, picks the best eligible cell (ignoring failed cells, zero-open cells, and null win-rate cells when selecting by win rate, breaking ties in matrix order), and replays only that choice over the following validation stretch from initial capital with no carried position while preserving pre-stretch warm-up history. Results are stored as a single background backtest run containing per-window rows, compounded combined validation return rate, and annualised walk-forward efficiency (reported as `null` when no window counts, the tuning mean is not above zero, or a figure overflows `float64`), while existing single backtests and plain parameter sweeps keep their current behavior and response shape.

## Changes

| Area | What changed | Lines |
|---|---|---|
| `internal/domain/models/vo` & `domains` | Add `WalkForwardSelectionMetricVo`, `WalkForwardWindowVo`, `BacktestSummaryFiguresVo`, `WalkForwardValidationDomain` (UTC-day window cutting, 24-window and trial caps, stretch sweep builders, compounded/annualised summary with finite guards), `WalkForwardTuningDomain`, `ErrWalkForwardValidationInvalid`, and walk-forward run listing in `BacktestRunDomain` | +1,040 / −21 |
| `internal/domain/models/dto` | Add walk-forward input, request, description, window, and result DTOs; add `BacktestRunRequestDto.WithinStretch`; extend `BacktestRunDto`, `BacktestRunResultDto`, and `BacktestRunSummaryDto` | +215 / −0 |
| `internal/domain/models/entities` | Add nullable `CombinedValidationReturnRate` and `WalkForwardEfficiency` columns on `BacktestRun`, and nullable `WalkForwardValidationResult` JSONB column on `BacktestRunResult` | +12 / −6 |
| `internal/domain/service` | Add `BacktestWalkForwardValidationService` (`ValidateWalkForwardValidation`, sequential `RunWalkForwardValidation`), `windowProgressSink`, and walk-forward runner dispatch in `BacktestRunService` and `backtestRunner` | +791 / −41 |
| `internal/application` | Accept optional `*dto.WalkForwardValidationDto` and validate before queueing on all four `Submit*` methods across `BacktestApplication` and `TradingStrategyBacktestApplication` | +362 / −57 |
| `internal/controller` | Bind `walkForwardValidation` on all four backtest submit request models, map `ErrWalkForwardValidationInvalid` to HTTP 400, and add controller tests | +195 / −12 |
| `internal/infrastructure/persistence` | Persist `combined_validation_return_rate` and `walk_forward_efficiency` in `BacktestRunRepository.UpdateIfRunning` and add repository round-trip tests | +77 / −9 |
| `cmd/server`, `internal/job/tests` & `postman` | Wire `BacktestWalkForwardValidationService` in `cmd/server/dependencies.go`, update job test constructors, and add Postman walk-forward examples | +103 / −3 |

## Testing

- `go vet ./... && go test -race ./...` on `e5b62c1`: 19/19 test packages passed (`TEST_POSTGRES_DSN` unset in this run, so PostgreSQL persistence integration tests skipped per `Makefile`; full suite with Postgres 17 also passed during implementation per `CONTRACT.md`).
- Spec conformance (`.sdd/2026-12-18-walk-forward-validation/CONTRACT.md`): 35/48 clauses marked conforming by automated audit (`AC-18` and `AC-8` verified conforming on manual re-check; `NFR-1b` candle re-read gap accepted as deferred debt).
- Independent review (`.sdd/2026-12-18-walk-forward-validation/REVIEW-REPORT.md`): 2 rounds (final verdict `PASS`), reviewer Google Gemini (Antigravity); 2 Important found (`R1-1`, `R1-2`), 2 fixed (`49fd26d`, `e5b62c1`), 0 dismissed by a human; 0 security findings (ceiling: built-in secret checks ran with 0 hits; no external SARIF or dependency scanner installed).

## How to revert

The schema changes are additive and backward-compatible via GORM AutoMigrate: `BacktestRuns` gains two nullable `double precision` columns (`combined_validation_return_rate`, `walk_forward_efficiency`) and `BacktestRunResults` gains one nullable `walk_forward_validation_result` JSONB column. Drain or cancel any `queued`/`running` walk-forward validation runs before deploying the rollback so older workers do not ignore `walkForwardValidation` and replay the full period as a plain parameter sweep, then revert the merge commit; older code ignores the three extra columns, which can be dropped later if stored walk-forward results are no longer needed.

## Where to look first

1. `internal/domain/models/domains/walk_forward_validation_domain.go:152-230` (~79 lines) — Fixes for `R1-1` and `R1-2`: verify `TuningSweepRequest` and `ValidationSweepRequest` pass `EndTime.Add(time.Nanosecond)` to `WithinStretch` so every bar in each window replays with zero gap and zero overlap while DTO timestamps stay inclusive, and verify `ToResultDto` guards non-finite `combinedValidationReturnRate`, `tuningAnnualisedSum`, and `walkForwardEfficiency` as `nil`.
2. `internal/domain/service/backtest_walk_forward_validation_service.go:52-100` (~49 lines) — Core execution loop (`RunWalkForwardValidation`): verify sequential tuning/validation sweeps through `BacktestParameterSweepService.RunSweep`, skipping validation when no cell is selectable, per-window progress updates, and clean cancellation/timeout handling via `ReplayAllowanceDomain.RefusalFor`.
3. `internal/domain/service/backtest_runner.go:67-82` & `internal/domain/service/window_progress_sink.go:1-14` (~30 lines) — Runner dispatch and progress scaling: verify walk-forward runs branch ahead of plain sweeps, save the two summary figures and `WalkForwardValidationResult` atomically, and scale window progress so every completed window lands in storage.

## Known issues (not introduced here)

- Open Nit `R1-3` (`internal/domain/service/backtest_walk_forward_validation_service.go:46`, accepted deliberate deviation): `ValidateWalkForwardValidation` reads `clockProxy.Now()` separately from `BacktestRunService.Submit`, so a future-ended request sitting on the 24-window or trial-cap boundary and crossing UTC midnight between the two calls can shift by one day.
- Accepted behavior on `1d` interval with `validationStretchDays: 1`: a 1-day validation stretch contains a single daily candle, which hits the existing 2-candle replay minimum; each such window records its per-window failure reason while the run completes.
- Deferred performance debt (`NFR-1b`, `ARCH.md` §6): inherited from parameter sweeps, each tuning and validation replay reads its own candles and venue rules rather than sharing cached market data across cells.
