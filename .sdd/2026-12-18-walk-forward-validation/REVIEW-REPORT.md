# Review Report — walk-forward-validation

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — BLOCKED

- Date: 2026-12-22
- Reviewer: Google Gemini (Antigravity) — fresh context: yes
- Reviewed: `93ba0071484d35bb5d661c0493e00de5cb1f4213..9bb8ef5ac48241407653cc60dc2e0d04884faac0` · working tree clean
- Files reviewed: 59 (ignored: 6)
- Scanners: built-in secret checks ran (0) · external SARIF/dependency scanners missing · KEV data: 2026-12-22
- Ceiling: no external SARIF or dependency scanner installed; security review relied on built-in secret checks plus manual pass; 0 outside-diff candidates
- Actively exploited (KEV), anywhere in the repo: none

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | | internal/domain/models/domains/walk_forward_validation_domain.go:157,175 | `TuningSweepRequest` and `ValidationSweepRequest` pass `window.TuningEndTime` (`...23:59:59.999999999Z`) and `window.ValidationEndTime` (`...23:59:59.999999999Z`) directly to `WithinStretch`. Because `BacktestDomain` (`internal/domain/models/domains/backtest_domain.go:138,299`) and `ContractBacktestDomain` (`internal/domain/models/domains/contract_backtest_domain.go:109`) compute `readCutoff := interval.BucketStart(endTime)` and exclude buckets with `OpenTime >= readCutoff`, every window silently drops its final bucket (an entire day on `1d`, `20:00–24:00` on `4h`, `23:00–24:00` on `1h`): (1) on `1d` with `tuningStretchDays: 20, validationStretchDays: 2` over 31 days (accepted at submit), every validation stretch (`2025-01-21T00:00:00Z`..`2025-01-22T23:59:59.999999999Z`) yields `readCutoff = 2025-01-22T00:00:00Z` (1 candle < 2) and fails with not-enough-candles (and `validationStretchDays: 1` fails with 0 candles); (2) on `1d` with `tuningStretchDays: 180, validationStretchDays: 30` (2025-01-01..2025-12-31), Window 1 tuning drops `2025-06-29` (179 bars) and Window 1 validation drops `2025-07-29` (29 bars) while Window 2 validation starts `2025-07-30`, leaving a 1-day unvalidated gap between every adjacent window while still annualising by 180 and 30 days. Passing the exclusive boundary (`window.TuningEndTime.Add(time.Nanosecond)` / `window.ValidationEndTime.Add(time.Nanosecond)`) to `WithinStretch` keeps the inclusive DTO timestamps intact while making `readCutoff` equal the next UTC midnight so every bar inside each window is replayed once with zero overlap and zero gap. | open |
| R1-2 | Important | | internal/domain/models/domains/walk_forward_validation_domain.go:185-219 | `ToResultDto` computes `annualised` via `math.Pow(math.Max(1+returnRate, 0), 365/stretchDays) - 1` without checking for `+Inf` or `NaN`. Given a leveraged contract walk-forward validation with `tuningStretchDays: 1, validationStretchDays: 1` where a window's validation stretch returns `+700%` (`returnRate = 7.0`, e.g., a 7% move at 100x leverage), `math.Pow(8.0, 365)` overflows `float64` to `+Inf` so `WalkForwardEfficiency` becomes `+Inf` (or `NaN` if both tuning and validation overflow). When `backtestRunner.end` (`internal/domain/service/backtest_runner.go:236-244`) attempts to save `BacktestRunResult`, GORM's `serializer:json` fails with `json: unsupported value: +Inf`/`NaN`, rolling back the transaction while `end` only logs the error and exits — leaving the run permanently stuck in `running` until swept by a replica restart. Similarly, if `tuningAnnualisedSum` overflows to `+Inf` while `validationAnnualisedSum` is finite, `validationAnnualisedSum / +Inf` wrongly reports efficiency `0` instead of `nil` ("無法計算"). Guard non-finite annualised sums / efficiency (return `nil` efficiency) and non-finite `compounded` before storing. | open |
| R1-3 | Nit | | internal/domain/service/backtest_walk_forward_validation_service.go:46 | `ValidateWalkForwardValidation` calls `clockProxy.Now()` separately from `BacktestRunService.Submit` (`internal/domain/service/backtest_run_service.go:93`). For a request whose `EndTime` is in the future (or zero) and sits on the 24-window or trial-cap boundary, crossing UTC midnight between the two calls lets validation pass on day D (e.g., 24 windows) while `SubmittedAt` lands on day D+1 (25 windows), causing `ToDto` to omit `walkForwardValidation` and `RunWalkForwardValidation` to fail when claimed. Passing one `submittedAt` timestamp from the application into both calls avoids the mismatch. | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Verification

- `go vet ./... && go test -race ./...` passed on `9bb8ef5` (19/19 test packages passed).

### Earlier findings re-checked this round

None (round 1).

### Spec gaps

- When annualising a very short stretch with a high return overflows IEEE 754 `float64` (`+Inf` / `NaN`), `WalkForwardEfficiency` should be treated as non-computable (`無法計算`) rather than failing JSON persistence.

---

## Round 2 — PASS

- Date: 2026-12-22
- Reviewer: Google Gemini (Antigravity) — fresh context: yes
- Reviewed: `9bb8ef5ac48241407653cc60dc2e0d04884faac0..e5b62c19ea08296728edb73de0634556cedfa95b` · working tree clean
- Files reviewed: 3 (ignored: 2)
- Scanners: built-in secret checks ran (0) · external SARIF/dependency scanners missing · KEV data: 2026-12-22
- Ceiling: no external SARIF or dependency scanner installed; security review relied on built-in secret checks plus manual pass; 0 outside-diff candidates
- Actively exploited (KEV), anywhere in the repo: none

### Findings

None.

### Verification

- `go vet ./... && go test -race ./...` passed on `e5b62c1` (19/19 test packages passed).

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| R1-1 | open | fixed in round 2 | `49fd26d`: `TuningSweepRequest` (`internal/domain/models/domains/walk_forward_validation_domain.go:157-158`) and `ValidationSweepRequest` (`internal/domain/models/domains/walk_forward_validation_domain.go:176-177`) pass `EndTime.Add(time.Nanosecond)` (next UTC midnight) to `WithinStretch`, keeping inclusive DTO timestamps while aligning `readCutoff` so every bar in each stretch replays once across `1d`/`4h`/`1h` with no gap or overlap (`TestWalkForwardValidationReplaysEveryBarOfEachStretch`). |
| R1-2 | open | fixed in round 2 | `e5b62c1`: `ToResultDto` (`internal/domain/models/domains/walk_forward_validation_domain.go:190-192,218-226`) checks `isFinite` on `combinedValidationReturnRate`, `tuningAnnualisedSum`, and `walkForwardEfficiency`, reporting non-finite figures as `nil` instead of failing JSON persistence or returning `0` on `+Inf` denominator (`TestWalkForwardValidationAddsUpTheWindows`). |
| R1-3 | open | open | Accepted by owner as a deliberate deviation (Nit; non-blocking). |

### Spec gaps

None new this round (the R1-2 overflow-to-`nil` rule from round 1 is implemented in `e5b62c1`).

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
- Pre-existing recorded: 0
