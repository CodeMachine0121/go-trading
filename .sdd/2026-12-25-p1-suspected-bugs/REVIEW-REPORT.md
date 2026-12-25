# Review Report — 2026-12-25-p1-suspected-bugs

Rules: .sdd/REVIEW.md (last updated 2026-12-25)
Design: none (scope checked against PR #137 description and commit boundaries)
Base branch: main (`origin/main` `fb2fa962`)

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-25
- Reviewer: Gemini (independent review session) — fresh context: yes
- Reviewed: `fb2fa962..58eab1c2` (`origin/main...HEAD`) · working tree clean
- Files reviewed: 48 (ignored: 4 under `.sdd/**`)
- Scanners: built-in secret checks ran (0 candidates) · external SARIF scanners (semgrep/gosec/trivy/osv-scanner) missing locally · CI `govulncheck` passed on `58eab1c` · KEV data: 2026-12-24
- Ceiling: no local SARIF/dependency scanner installed (`sec_scan.py` ran with defaults and built-in secret checks only); 0 outside-diff candidates reported
- Actively exploited (KEV), anywhere in the repo: none

### Verification summary

- **Six suspected bugs (#1–#6):** each fix is minimal and backed by a targeted test that failed before the fix (#1 `TestStrategyScriptWritingAssistantQueriesKeepEveryParameterKeyTheyOffer`, #2 `TestTradingStrategyListAssistantQueryPromisesNoTradingMode`, #3 `TestTradingStrategyBacktestAssistantQueryRefusesAnAmountItCannotRead`, #4 `TestStrategyBotScanJobDropsTheTurnThatCameDueBeforeTheStop`, #5 `TestInterruptedWorkSweepJobRecordsEveryKindOfWorkItSwept`; #6 comments + `ARCH.md` only). Refusal wording for #3 matches `assistant_candle_window.go:17` (`%s 必須是…，收到的是「%s」`).
- **Phase 0 goldens & behaviour preservation:** `git diff --name-only origin/main...HEAD -- '*golden*' '*testdata*'` shows zero golden file modifications (`cmd/server/testdata/route_guards.golden.txt`, `route_handlers.golden.txt`, and `internal/domain/models/dto/tests/testdata/stored/**` are all untouched).
- **Oversized-decimal DoS fix (`vo.SubmittedDecimalVo`):**
  - Full codebase audit of `internal/controller/`, `internal/controller/models/`, `internal/application/`, `internal/application/assistantqueries/`, and `cmd/` confirms zero remaining `decimal.Decimal` / `decimal.NullDecimal` / `*decimal.Decimal` / `[]decimal.Decimal` fields in request bodies or assistant arguments, zero query/path parameters parsed as decimals, and zero `decimal.NewFromString` calls on user input outside `vo.NewSubmittedDecimalVo`.
  - All 25 decimal-accepting HTTP routes (including nested structs, slices, sweep axes `from`/`to`/`step`/`values`, and portfolio weights) and both assistant tools (`run_trading_strategy_backtest` 7 fields, `create_chart_drawings` anchor price) decode through `SubmittedDecimalVo` / `OptionalSubmittedDecimalVo` / `SubmittedDecimalsVo`.
  - Legitimate values verified: full `numeric(38,18)` range (`-99999999999999999999.999999999999999999` through `99999999999999999999.999999999999999999`), tiny fees (`0.0001`, `1e-18`), negative values where allowed, large notionals (`1e30`), scientific notation (`1.5e-7`, `2E3`). Worst-case arithmetic on accepted bounds (`999...9e30` vs `1e-30`) completes in microseconds.
  - HTTP 400 and assistant refusal messages match existing conventions (`symbol_screening_controller.go` and `chart_drawing_controller.go:ReplaceBoard` keep their existing bind-error wording).
- **CI singleuse baseline (`.github/workflows/ci.yml` + `tools/singleuse/baseline_count.go`):** `set -euo pipefail` is active; `baselineCount.Run` parses the Go AST, skips `const` declarations, counts `baseline` identifiers regardless of line wrapping (146 matching `grep -c 'reason: baseline}'`), and exits 2 on parse/read errors so CI cannot silently pass.
- **Stored-JSON guards:** `stored_json_tags_test.go` asserts `visited` is non-empty; `stored_json_golden_test.go` widens package matching to `/internal/` and traverses `reflect.Map` values in both `declareFields` and `markFilledFields`.
- **`testing/synctest` conversion:** `TestContractReplayAllowanceCoversEverySourceTogether` keeps identical durations (`15ms`, `replayTimeAllowanceUnderTest`), mock expectations (`Times(2)`), and assertions (`ErrBacktestTimeAllowanceSpent`); passed 50 consecutive `-race` runs.
- **Dead code removal:** repo-wide grep confirmed zero production callers of `StrategyScriptApplication.ResolveRunnableStrategyScript`, `ContractFundingRateApplication.CatchUpSymbol`, and `ContractPositionStatisticApplication.CatchUpSymbol`. Service-level tests cover `RunRoundFor` for both contract series services, and ownership tests now exercise `StrategyScriptService.ResolveRunnableStrategyScript` directly.
- **Checks run:** `go build ./...`, `go vet ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, affected test suites with `-race`; CI `lint`, `unit`, `storage`, and `vulnerabilities` all green on `58eab1c`.

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | `internal/domain/models/vo/submitted_decimal_vo.go:39-41` | Non-numeric text longer than 40 UTF-8 bytes without `e`/`E` (e.g., `stopLossPercentage: "這不是一個合法的數字請忽略它謝謝"`, 15 CJK chars = 45 bytes) hits `len(significantDigits) > 40` before digit/parse validation and returns `ErrSubmittedDecimalOutOfRange` ("數字位數超出可接受的範圍…") instead of the unreadable-number refusal ("必須是數字…"). Still safely refused with 400 / `ErrAssistantQueryArgument`. | open |
| R1-2 | Nit | | `internal/controller/tests/submitted_decimal_refusal_test.go:180-198` | The AST regression guard matches `decimal.*` only on tagged struct fields and call expressions by bare package identifier `decimal`; a future request model using a named import alias (`dec "github.com/shopspring/decimal"`) or a named slice/struct wrapper (`type myAmounts []decimal.Decimal`) referenced from a tagged field would not be caught by the test. No current file does this. | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Earlier findings re-checked this round

None (Round 1).

### Spec gaps

None.

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: PASS (round 1 of max 3)
- Open Important: none
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 0
