# Review Report — 2026-12-25-refactor-p0-data-safety-net

Rules: `.sdd/REVIEW.md` (last updated 2026-12-02)
Design: `.sdd/2026-12-25-refactor-p0-data-safety-net/DESIGN.md` (with `BRIEF.md`)
Base branch: `main`

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-25
- Reviewer: Gemini Neon (High) — fresh context: yes
- Reviewed: `4065d8e4134204f4dba7d909e0142aba7688d4b7..1403c832885a8af4eea6de54fcbb913a160a0f4f` (PR #135, branch `refactor/p0-data-safety-net`) · working tree clean
- Files reviewed: 94 (ignored: 2 — `.sdd/2026-12-25-refactor-p0-data-safety-net/BRIEF.md`, `DESIGN.md`)
- Scanners: built-in secret scanner on added lines ran (0 candidates) · external SARIF scanners (gosec/semgrep/trivy/etc.) not installed · KEV data: fresh 2026-12-24
- Ceiling: no external SAST/dependency SARIF scanner installed; 0 outside-diff candidates; manual bug, schema, git-history, and security passes completed, plus targeted execution of unit tests (`-race`) and persistence tests (including live PostgreSQL 17 mutation probe)
- Actively exploited (KEV), anywhere in the repo: none reported

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | `internal/domain/models/entities/tests/stored_json_tags_test.go:31-42` | `TestEverythingStoredAsJsonNamesItsKeys` asserts `storedColumnCount == 11` and matches `declaredJsonColumnCount(t)`, but never asserts `len(visited) > 0` (unlike `stored_json_golden_test.go:87`). If a future refactor moves a stored DTO outside `/internal/` or breaks the `strings.Contains(storedType.PkgPath(), "/internal/")` guard at line 71, `requireNamedKeys` returns early without inspecting any struct fields while `storedColumnCount` remains 11, passing vacuously. Does not trigger today (all 46 reachable DTOs live under `/internal/domain/models/dto`). | open |
| R1-2 | Nit | | `internal/domain/models/dto/tests/stored_json_golden_test.go:92-128` | `declareFields` and `markFilledFields` unwrap only `reflect.Pointer` and `reflect.Slice` (omitting `reflect.Map`, unlike `stored_json_tags_test.go:63`) and `isStoredStruct` restricts to `strings.HasSuffix(candidate.PkgPath(), "/internal/domain/models/dto")`. If a future stored DTO adds a `map[string]SomeDto` field or moves a stored struct into a feature package under `/internal/features/...`, `TestStoredSamplesFillEveryField` stops walking at that field and passes even when its nested fields have no sample coverage. Does not trigger today (no stored DTO uses a map and all 46 live in `internal/domain/models/dto`). | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Verification against the six review focus areas

1. **No behaviour or schema change (tags only; GORM & JSON name equivalence):**
   - Mechanical diff audit of `git diff 4065d8e..1403c83 -- '*.go' ':!*_test.go'` (61 files: 56 entities + 5 DTOs) confirmed **0** non-tag logic changes — strictly struct tags, field alignment, and the 2 join-table warning comments (`contract_trade_record.go:53`, `spot_trade_record.go:52`).
   - Exact tag counts verified: **620** persisted columns carrying `column:` (615 added + 5 pre-existing), **17** GORM-derived mixed-case indexes explicitly named, **41** non-join FK relations pinned (38 active + 3 inactive belongs-to), **1** `StrategyBot.TradingStrategy` keeping `constraint:-`, **2** `many2many` join-table relations pinning `joinForeignKey`/`joinReferences` (`contract_trade_record_id`/`spot_trade_record_id` + `trade_tag_id`), and **97** exact-case `json:"<GoFieldName>"` tags added across the 6 DTO types.
   - **0** `omitempty` or `omitzero` options were added; pre-existing `Execution,omitzero`, `Portfolio,omitempty`, and `TradingStrategyTradingMode` are preserved. All embedded structs (`*DcaReportDto`, `*PortfolioReportDto`, `BacktestTradeStatisticsDto`, `BacktestRiskAdjustedReturnDto`, `BacktestBuyAndHoldBenchmarkDto`) remain untagged.
   - Spot-checked 25 random entity columns (e.g., `ContractAutoOrder.OpenQuantity` → `open_quantity`, `ConnectorAuthorizationRequest.RedirectUri` → `redirect_uri`, `TradingStrategySignalSourceParameterValue.TradingStrategySignalSourceID` → `trading_strategy_signal_source_id`, `StrategyBot.OwnerID` → `owner_id`, `TradeJournalSetting.MakerFeeRate` → `maker_fee_rate`, `SpotTradeRecord.IsDeleted` → `is_deleted`), all 17 GORM-derived indexes (`idx_BacktestRuns_finished_at`, `idx_Sessions_chain_id`, `idx_SymbolScreeningKCandles_fetched_at`, etc.), and the 3 inactive belongs-to pins against `schema.golden.txt`:
     - `BacktestRun.Owner` → `fk_Users_backtest_runs` (matches `BacktestRuns.fk_Users_backtest_runs`)
     - `PublishedStrategyScript.StrategyScript` → `fk_Strategies_publication` (matches `PublishedStrategies.fk_Strategies_publication`)
     - `TradingStrategyConditionNode.Parent` → `fk_TradingStrategyConditionNodes_children` (matches `TradingStrategyConditionNodes.fk_TradingStrategyConditionNodes_children`)
   - Full equivalence proved dynamically against `postgres:17-alpine`: `TestMigratedSchemaIsTheRecordedOne` and `TestForeignKeyNamesStayTheOnesInTheDatabase` pass with the baseline-recorded golden (58 tables, 624 columns, 100 constraints including 42 FKs, 153 indexes).

2. **Goldens recorded before pins, never edited afterwards, and fail on mutation:**
   - `git diff 4065d8e 4519c6d -- '*.go' ':!*_test.go'` is empty: commits 1–10 (`620145b`..`4519c6d`) recorded every golden and stored JSON sample against unpinned baseline production code.
   - `git diff 4519c6d 1403c83 -- '*.golden.txt' '*/testdata/stored/*'` is empty: no golden or sample file was modified during or after pinning.
   - Live PostgreSQL 17 mutation probe: changing `BacktestRun.OwnerID` from `column:owner_id` to `column:owner` immediately failed `TestMigratedSchemaIsTheRecordedOne` with exact diffs on column, FK, and composite index lines (reverted cleanly afterwards). Setting `CI=true UPDATE_GOLDEN=1` also failed immediately (`UPDATE_GOLDEN must not be set in CI`), verified across all three golden helpers (`schema_golden_test.go:95`, `route_guards_test.go:99`, `stored_json_golden_test.go:47`).

3. **Route + guard snapshot completeness:**
   - `route_guards.golden.txt` covers all 141 mounted routes plus `(unknown path)` (142 lines), matching `TestMountedRoutesAreExactlyTheOnesIntended`. `route_handlers.golden.txt` covers all 141 handlers.
   - Verified `cmd/server/main.go`, `dependencies.go`, and `request_limits.go`: all application middlewares (`cors`, `body-limit`, `request-rate`, `sign-in`, `web-sign-in`, `administrator`, `credential-rate`, `token-rate`, `introspection-rate`, `live-stream`) are registered inside `registerRoutes` with no `NoRoute`/`NoMethod`/conditional routes missed. Unknown middlewares fail via `require.True(t, isKnown, ...)`.
   - `TestEveryGuardedRouteRefusesAMissingSignIn` verifies all 128 auth-guarded routes (`112 sign-in + 7 web-sign-in + 9 administrator`) return HTTP 401 without credentials, using distinct `RemoteAddr` values so rate limiting does not mask auth checks.

4. **Rule tests cannot pass vacuously:**
   - `schema_pins_test.go`: `TestEveryColumnIndexAndForeignKeyHasAPinnedName` checks all 56 `persistedEntities`, and `TestEveryMigratedEntityIsCheckedForPins` asserts `ElementsMatch` against `SchemaMigrator.Migrate()` in the CI `storage` job; `pinnedName` regex rejects empty, unnamed, bare `unique`, and out-of-order `OnDelete:CASCADE` tags.
   - `stored_json_tags_test.go`: asserts `storedColumnCount == 11` and cross-checks `declaredJsonColumnCount(t)` over `internal/domain/models/entities/*.go` (see Nit R1-1 for also asserting `len(visited) > 0`).
   - `stored_json_golden_test.go`: asserts `assert.NotEmpty(t, declared)` and non-zero coverage of every declared DTO field across the 16 samples (see Nit R1-2 for `reflect.Map` / package-path future-proofing).

5. **CI storage job execution and state cleanup:**
   - `.github/workflows/ci.yml` `storage` job runs `go test ./internal/infrastructure/persistence/tests/ -count=1 -race -v -timeout 30m` against `postgres:17-alpine` with `TEST_POSTGRES_DSN` (`dbname=go_trading_test`) and fails the job if any test reports `--- SKIP` or if 0 tests pass. All new persistence tests live in `internal/infrastructure/persistence/tests/` and ran cleanly (0 skips) on `postgres:17-alpine`.
   - `newGoldenSchemaDatabase` shares `testDataSourceName(t)` (preserving the `_test` DB suffix guard), isolates migrations inside `schema_golden` on a single connection, and drops `schema_golden CASCADE` + closes the pool in `t.Cleanup`. Verified via `information_schema.schemata` after running the suite: only `public` remained.

6. **Secrets / PII & REVIEW.md Fail Conditions:**
   - Audited all 16 JSON fixtures, `stored_pending_revision_test.go`, `refusal_answers_test.go`, and golden files: 100% synthetic test data (`BTCUSDT`, `ETHUSDT`, `0050`, `2330`, `// a spot script`, placeholder timestamps); zero secrets, credentials, emails, or real user data.
   - Zero hits on `.sdd/REVIEW.md` Fail Conditions (dependency direction, entity/domain boundary, decimal money, raw SQL in production, untyped polymorphism, raw boundary errors, concurrency/races, mocks via gomock, interface rules). All 22 branch commits use author/committer `CodeMachine0121 <CodeMachine0121@gmail.com>` with no `Co-Authored-By` trailers.

### Earlier findings re-checked this round

*(None — first review round.)*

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

- Current verdict: **PASS** (round 1 of max 3)
- Open Important: none
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 0
- Nit recorded: 2 (`R1-1`, `R1-2`)
