# Review Report — 2026-12-25-conventional-code

Rules: `.sdd/REVIEW.md`
Design: `.sdd/2026-12-25-conventional-code/DESIGN.md`
Base branch: `main`

Rounds are appended in order, by another model than the author. Never edit a past round.

---

## Before the first round — breaking the guards on purpose

Recorded by the author at the end of wave 0, on `020757f`. Each break was made in a scratch clone and thrown away.

| Break | What answered |
|---|---|
| `KCandleRequest` moved to `internal/kcandle`, its handler answers without `Keep` | `TestAMalformedBodyIsAnsweredWithTheSameTypeNames` fails and shows `kcandle.KCandleRequest` where `models.KCandleRequest` was |
| Sign-in guard taken off `POST /strategy-scripts` | `TestEveryRouteKeepsItsGuardsInOrder`, `TestEveryRouteButTheDeliberatelyOpenOnesRequiresSignIn` and `TestEveryGuardedRouteRefusesAMissingSignIn` fail |
| `BacktestRunResult` moved to `internal/backtest` and left out of the list of checked entities | `TestEverythingStoredAsJsonNamesItsKeys` fails: "an entity with a JSON column is not checked", 11 columns found, 7 checked |
| `KCandleRequest` moved to another file with one line of `ToWriteDto` changed | `declarationdiff` prints `changed method KCandleRequest.ToWriteDto (… -> …)`, `1 differ, of 10361 names`, and exits 1 |
| `KCandleRequest` given a `[]money.Decimal` field, `money` being an import alias of `shopspring/decimal` | `TestNoRequestOrAssistantArgumentReadsAnAmountAsAPlainDecimal` fails |

---

## Wave 0 — independent review

- **Verdict:** **PASS**
- **Range reviewed:** `1bd2f2f..4866fd7` (18 commits, 97 files changed, +4,674 / -184)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-25
- **PR #138 CI (run `51738843283`, head `4866fd7`):**
  - `CI/lint`: PASS (1m14s; `singleuse` baseline 146 on `main` / 146 here, mocks in sync, script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS (3m4s)
  - `CI/storage`: PASS (4m38s; 483 storage tests ran, 0 skipped; 19 acceptance tests ran, 0 skipped)
  - `CI/vulnerabilities`: PASS (29s)
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit against `DESIGN.md` Wave 0 + `/review` (integration/bug + security passes) against `.sdd/REVIEW.md`. Local runs verified `wiretypename`, `vo/tests`, `controller/tests`, `entities/tests`, `assistantqueries/tests`, `marketdata/tests` (venue pin test), `script/tests` (script pin test), `cmd/server` (controller pin test), `tools/declarationdiff`, `go vet -tags acceptance ./test/acceptance/`, and `go run ./tools/singleuse`. Storage and acceptance execution relied on PR #138 CI (`51738843283`) and static reasoning because Docker is unavailable locally; `go-trading-mcp` `backendanswers -check` (which requires Docker) was not run locally. Security scan (`sec_scan.py`) ran built-in secret checks with KEV data fresh `2026-12-25` (0 KEV hits, 0 outside-diff candidates, 1 added-line candidate `S-1` at `test/acceptance/journey_test.go:24` verified as test fixture `"made-up-Passw0rd"`); no external SARIF scanners were installed locally.

### Contract audit (`DESIGN.md` Wave 0)

| Clause | Requirement | Shadow Audit (Test / Code) | Jev Audit (Status / Route / Test / Code) | Notes |
|---|---|---|---|---|
| W0-1 | Controller wire type name pins (all 66 `XxxRequest`, `[]` + wrong kind per own-type field, exact bytes) | `asserts-oracle` / `produces-oracle` (conforms) | `unclear` / `escalate` / `asserts-oracle 0.65` / `unclear 0.13` | `cmd/server/wire_type_names_test.go` + `wire_type_names.golden.txt` cover all 59 body-reading routes (58 binds) and assert all 66 `XxxRequest` structs reached. Jev low-confidence on meta-test code ref; re-read confirmed complete. |
| W0-2 | Assistant argument wire type name pins (all tools taking arguments, exact bytes) | `asserts-oracle` / `produces-oracle` (conforms) | `gap` / `escalate` / `asserts-oracle 0.80` / `not-implemented 0.29` | `internal/application/assistantqueries/tests/argument_type_names_test.go` exercises all 13 JSON-decoding queries/appliers and asserts all 18 `*AssistantArgument(s)` types appear verbatim. Jev only received 1 of 13 query files; all 13 verified via diff `4295339`. |
| W0-3 | Script wire type name pins (6 VO types across assignment, map literal, operation, call, conversion, exact bytes) | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `escalate` / `asserts-oracle 0.64` / `produces-oracle 0.36` | `indicator_script_type_names_test.go` tests 8 misuse shapes across all 6 script VO types + 5 extra cases; all script executions run through `newFailedIndicatorScriptResponse` (`indicator_script_response.go:63`). |
| W0-4 | Venue answer decode pins (every decode naming our type that reaches an answer) | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `recheck` / `asserts-oracle 0.75` / `produces-oracle 0.75` | `venue_answer_type_names_test.go` pins all 11 leaking decode sites in `marketdata`. Verified `exchange` and `messaging` proxies swallow decode errors and never leak Go type names; `binance_live_stream_socket.go` only logs. |
| W0-5 | `internal/utilities/wiretypename` (`Keep` + `KeepInScript`, stateless, preserves error chain) | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `recheck` / `asserts-oracle 0.87` / `produces-oracle 0.73` | Stateless stdlib-only package; preserves `Unwrap()` chain, handles `[]`, `*`, `map`, `*Vo` -> `vo`, non-Vo -> `label`, leaves stdlib/3p untouched; `KeepInScript` matches exact given types with word boundary and no dot/ident prefix. |
| W0-6 | Adopt `wiretypename` across controllers (48), assistant (13), script worker, venues (9 files); pins untouched | `asserts-oracle` / `produces-oracle` (conforms) | — (verified via git history) | All 4 pin commits (`2e965e6`..`d7f42ab`) precede `af3915d` and were never modified afterwards. Zero raw `bindError.Error()`, `%T`, `%#v`, or `%+v` leaks remain in production code. |
| W0-7 | Behaviour fix `556e422` (Nit R1-1: non-numeric >40-byte mantissa refused as `can't convert … to decimal` without parsing) | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `recheck` / `asserts-oracle 0.92` / `produces-oracle 0.63` | Minimal 6-line fix in `submitted_decimal_vo.go:41-44`; all 4 fail-first cases in `submitted_decimal_vo_test.go:72-94`; all limits preserved. See Nit N-1 for `mantissa` vs `text` wording edge case. |
| W0-8 | Plain-decimal guard by type across all of `internal` (Nit R1-2) | `asserts-oracle` / `produces-oracle` (conforms) | `violation` / `escalate` / `asserts-oracle 0.68` / `diverges 0.19` | `plain_decimal_guard_test.go` uses `go/types` across all of `internal/` (skipping `infrastructure`), requires `>= 84` submitted types, walks aliases, defined types, wrappers, generics, slices/arrays/maps/pointers, cycles, and manual `decimal` text-parsing calls. Cannot pass vacuously. Jev low-confidence (0.19) on meta-test code; re-read confirmed sound. |
| W0-9 | Stored-JSON column check across all of `internal` (11 columns) | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `escalate` / `asserts-oracle 0.85` / `produces-oracle 0.08` | `stored_json_tags_test.go:54` walks `filepath.Join("..", "..", "..", "..")` (`internal/`), asserts `storedColumnCount == 11`, equality with `declaredJsonColumnCount`, and non-empty `visited`. Cannot pass vacuously. |
| W0-10 | `tools/declarationdiff` (compare top-level decls across commits, ignore file/whitespace/own qualifiers, `-rename`, `-ignore-comments`) | `asserts-oracle` / `produces-oracle` (conforms) | `violation` / `escalate` / `asserts-oracle 0.96` / `diverges 0.20` | Reads commits via `git archive`, handles grouped specs, `iota`, generic receivers, import aliases, shadowing locals, generated files; 18 tests pass; `4866fd7..4866fd7` yields `0 differ, of 10361 names`. Jev missed `source_tree.go`/`main.go` (0.20 confidence); re-read confirmed sound (see Nit N-4). |
| W0-11 | `test/acceptance` black-box HTTP suite against built binaries | `asserts-oracle` / `produces-oracle` (conforms) | `unclear` / `escalate` / `asserts-oracle 0.13` / `unclear 0.24` | `//go:build acceptance`, zero `internal/` imports, builds & runs `cmd/migrate` (twice) and `cmd/server`, per-test DBs (`_test` suffix enforced, dropped on cleanup), all 23 external `*_URL` env vars faked via `httptest` + proxy trap + unexpected-request failure, 18 feature journeys with exact status+body goldens, `SIGTERM` cleanup, zero real secrets. |
| W0-12 | CI acceptance step in `storage` job + `storage-packages.sh` exclusion | `asserts-oracle` / `produces-oracle` (conforms) | `partial` / `escalate` / `no-test 1.00` / `produces-oracle 0.63` | `.github/workflows/ci.yml:253-270` runs `go test -tags acceptance ./test/acceptance/ -count=1 -v -timeout 10m` with `pipefail` and fails on `^--- SKIP` or 0 passes; `.github/scripts/storage-packages.sh` excludes `:!test/acceptance`. Confirmed live in CI run `51738843283` (19 ran, 0 skipped). |
| W0-13 | Phase 0 goldens unchanged, no existing expected value edited, section 3.6 recorded | `asserts-oracle` / `produces-oracle` (conforms) | — (verified via git diff) | Zero Phase 0 goldens modified; zero existing expected values edited; `cmd`+`internal` test count grew from 3,160 to 3,170; all 5 section 3.6 guard breaks recorded above. |

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security issues found.

- **Sensitive paths touched:** `internal/infrastructure/script/indicator_script_response.go` (stateless regex rewrite over 6 compile-time types via `regexp.QuoteMeta`, no sandbox or secret impact) and `.github/workflows/ci.yml` (adds read-only acceptance test step to `storage` job, no new permissions or secrets).
- **Secrets:** None. All credentials in `test/acceptance/` are synthetic test placeholders (`made-up-*`, base64 `"0123456789abcdef0123456789abcdef"`).

#### Nit

1. **`internal/domain/models/vo/submitted_decimal_vo.go:42-44`** — Error message formats `mantissa` instead of full `text`, and ignores non-numeric exponents/duplicate signs after >40-byte mantissas.
   - *Scenario:* Calling `NewSubmittedDecimalVo(strings.Repeat("a", 41) + "end")` splits on `'e'` at index 41 and returns `can't convert aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa to decimal` (truncating `"end"`), mismatching the outer `UnmarshalJSON` wrapper `error decoding string '…end': …` and differing from `shopspring/decimal`'s full-input message. Similarly, `strings.Repeat("9", 41) + "eabc"` or `"+++" + strings.Repeat("9", 41)` passes `strings.TrimLeft(mantissa, "+-.0123456789") == ""` and returns `ErrSubmittedDecimalOutOfRange` instead of an unreadable-text error.

2. **`test/acceptance/service_test.go:79-85` and `117-125`** — Server output is not logged when `Stop` fails inside `t.Cleanup`.
   - *Scenario:* If `cmd/server` exits non-zero on `SIGTERM` or hangs past `serviceStopLimit`, `require.NoError(t, s.endError)` / `require.Fail` inside `Stop` calls `t.FailNow()`, terminating the cleanup function before `if t.Failed() { t.Logf("the service said:\n%s", started.output.String()) }` runs and hiding the server logs needed to diagnose the failure. Deferring the log-on-failure check before `started.Stop(t)` avoids this.

3. **`test/acceptance/service_test.go:57-60`** — Ephemeral port close-then-rebind TOCTOU under `t.Parallel()`.
   - *Scenario:* All 18 journey tests run in parallel; between `listener.Close()` and `cmd/server` binding `SERVER_PORT`, another parallel test's `net.Listen("tcp", "127.0.0.1:0")` or `httptest.NewServer` can be assigned the same port by the kernel, causing `cmd/server` startup to flake with `bind: address already in use`.

4. **`tools/declarationdiff/source_file.go:16-22`** — Non-deterministic map iteration in `spellingVo.Renamed`.
   - *Scenario:* Invoking `declarationdiff` with chained renames (`-rename A=B -rename B=C`) iterates `s.renames` in Go's randomized map order, rewriting `A` to `C` on some runs and `B` on others, causing inconsistent exit codes on the same commits. Sorting keys (and compiling regexes once) makes it deterministic and avoids recompiling per token.

5. **`.github/workflows/ci.yml:260`** — Skip check `^--- SKIP` matches only top-level tests.
   - *Scenario:* If an acceptance test later introduces a `t.Run(...)` subtest that calls `t.Skip`, Go prints `    --- SKIP: TestX/sub` (leading spaces), which `grep -aq '^--- SKIP' acceptance.log` would miss (unlike the script memory-cap step on line 125 which checks `^    --- SKIP\|^--- SKIP`). Today all 19 acceptance tests are top-level, so no skip can currently slip past.

#### Pre-existing

None noted in this diff.

### Next

Wave 0 **PASS** (0 Important, 5 Nit, CI green on `4866fd7`). Ready to proceed to Wave 1a (Nits may be folded in or left as-is).

## Wave 1a — implementer

- **Nits of wave 0:** `8d07c94`, `a703544`, `cf05566`, `70aae44`, `741827b`, in the order the review lists them.
- **Cuts:** `3c2abc9..76693fd`, 31 commits. One commit per row of the design's table, in its order, plus
  three, and one of documents after them:

| Extra commit | Why |
|---|---|
| `21bf5cc` `test(screening)` | An old race, not from this wave. A run signals its ending before it withdraws the unfinished candidates; the test could end in between. Seen once (`0a59227`, green when run again); 450 further runs of the test alone did not show it. The test now waits for the runner |
| `430a2b2` `test(pending-message)` | The test the design asks for before row 24, green on the code before the cut |
| `8a5f004` `refactor(contract-k-candle)` | The write attempts and the interruption reason belong with row 26, and were missed there |
| the commit of this section | Documents only: this section, and the authentication code that left `middlewares/` listed as Sensitive |

### No import cycles left

`featuregraph` loads the whole module with `go/types`, resolves every use of a name in production code, looks up the feature
of both ends in `FEATURE-MAP.csv` and prints every use that does not point to a lower level. `overrides.txt` adds what the map
lacks: the files this wave created, the three of section 1.1, and the clock and transaction interfaces, which every feature
may use. It gives no other mapped file another owner. Both columns use the same map.

| | Before (`f4d5873`) | After (`76693fd`) |
|---|---|---|
| Uses resolved | 80,222 | 80,674 |
| Upward or same level | 218 places, 42 pairs | 43 places, 13 pairs |
| Unexported names used across features | 188 places, 31 pairs | **0** |
| Files without an owner | 0 | 0 |

Every remaining pair is a consumer-side interface of the design, and each signature uses only the consumer's own types:

| Consumer → provider | Calls |
|---|---|
| `strategyscript` → `strategybot`, `tradingstrategy`, `symbolscreening` | `ReadReferencesToStrategyScript`, `ReadNamesUsingStrategyScript` (twice) |
| `tradingstrategy` → `strategybot` | `ReadReferencesTo` |
| `strategybot` → `tradejournal` | `OfferJournalLink` |
| `autoorder` → `strategybot` | `UpdateAutoOrderPosition`, `DisableAutoOrderByOwner` |
| `tradingsymbol` → `kcandle`, `contractkcandle` | `FindDistinctSymbols` |
| `replica` → `kcandle`, `contractkcandle`, `backtest`, `symbolscreening`, `assistant` | `FailInterrupted…` |

With those behind interfaces, every reference between features goes to a strictly lower level, so no cycle is possible. They
still name the provider's service or repository today; each becomes a small interface when its consumer moves.

Run it again (the tool stands beside the map, outside this repository):

```bash
cd works/2026-12-25-conventional-refactor/featuregraph && go build -o /tmp/featuregraph .
cd <this repository>
/tmp/featuregraph -root . -map <works>/FEATURE-MAP.csv -overrides <works>/featuregraph/overrides.txt [-private] [-v] [-pair "a>b"]
```

### Behaviour

- No golden, `testdata`, `go.mod`, route or Postman file changed. `tools/singleuse/exceptions.go` is unchanged (146).
- Tests: 3,197 → 3,203 top-level functions. None is gone; three were renamed with the code they follow.
- Edited tests change the call or the set-up. **One expectation moved:** the three `HaltReason` values left the outcome of a
  pending message with the field, and are pinned as the same pairs in
  `TestARefusedMessageHaltsTheBotForTheReasonItsOwnerCanFix`; the dispatch test still checks the stored value.
- **U1, the schema:** a new database, and one migrated by `d97d9bc` and then by this branch, give a byte-identical
  `pg_dump` schema. Deleting a user still deletes the four things only that user owned; that test is also green on `d97d9bc`.
- **Row 24:** only the halt is one transaction, as before. Forgetting the signal belongs to an expired message, which never
  halts a bot, so it stays a call of its own; the design's sentence reads as if both happened together.

### Checks on `76693fd`

- CI run `51813250456`: `lint`, `unit`, `storage` (with the acceptance suite) and `vulnerabilities` pass.
- Local, on PostgreSQL 17: the storage tests with `-race` and the acceptance suite pass; `make mock` leaves nothing to commit;
  `golangci-lint` reports 0 issues.

### For the reviewer

- Sensitive: `user`, `connectorauthorization`, `requestadmission` (`b0da076..1ced285`), auto orders (`180a72f`), the trading key
  (`ae6540a`, `5d3ad0b`).
- `telegramdelivery` calls its interface `IBotTokenSealProxy`: two `ISecretSealProxy` cannot stand in today's one package.
- New in `utilities`: `nullabledecimal`, one stateless conversion that two entities shared and neither owns.

---

## Wave 1a — independent review

- **Verdict:** **PASS**
- **Range reviewed:** `f4d5873..3c6d75c` (37 commits: 5 wave-0 nit fixes `8d07c94..741827b`, 31 wave 1a commits `3c2abc9..76693fd`, 1 docs commit `3c6d75c`; 194 files changed outside generated mocks, +1,648 / -895)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51814023775`, head `3c6d75c`):**
  - `CI/lint`: PASS (1m11s; `singleuse` baseline 146/146, mocks in sync, script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS (3m12s)
  - `CI/storage`: PASS (3m33s; 485 storage tests ran with 0 skips — including `TestMigratedSchemaIsTheRecordedOne`, `TestForeignKeyNamesStayTheOnesInTheDatabase`, `TestEveryColumnIndexAndForeignKeyHasAPinnedName`, `TestDeletingAUserDeletesWhatOnlyThatUserOwned`, and `TestARefusedMessageHaltsItsBotWhollyOrNotAtAll`; 19 acceptance tests ran with 0 skips)
  - `CI/vulnerabilities`: PASS (34s)
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit against `DESIGN.md` Wave 1a (one clause per cut row) + `/review` (integration/bug + security passes) against `.sdd/REVIEW.md`. Local runs verified `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse`, `cmd/server`, `internal/controller/...`, `internal/application/...`, `internal/domain/models/domains/tests/...`, `internal/domain/models/vo/tests/...`, `internal/domain/service/...`, `internal/job/...`, `internal/infrastructure/security/tests/...`, `internal/utilities/nullabledecimal/...`, `tools/declarationdiff/...`, and an independent rebuild + run of `featuregraph`. Storage and acceptance execution relied on PR #138 CI (`51814023775`) and static inspection because PostgreSQL is not running locally; the U1 upgraded-from-`d97d9bc` `pg_dump` check was verified statically via pinned GORM constraint names + CI idempotency (`TestMigratedSchemaIsTheRecordedOne` runs `Migrate()` twice). Security scan (`sec_scan.py --base f4d5873`) ran built-in secret checks with KEV data fresh `2026-12-25` (0 candidates, 0 KEV hits, 0 outside-diff candidates); no external SARIF scanners were installed locally.

### Lead decisions recorded and respected

1. **DESIGN.md row 24 wording corrected** (applied in this docs commit): halting a bot (find locked, check, update) stays inside the open transaction; forgetting a sent signal belongs to expired messages only (which never halt a bot) and never shared a transaction with halting.
2. **`internal/utilities/nullabledecimal` accepted**: one stateless `decimal.NullDecimal` → `*decimal.Decimal` conversion shared by `ContractAutoOrder` and `StrategyBotRunRecord`.
3. **`IBotTokenSealProxy` accepted as a temporary name**: avoids colliding with `ISecretSealProxy` in the single unmoved `internal/domain/interface` package until `telegramdelivery` moves in Wave 4.
4. **`.sdd/REVIEW.md` Sensitive paths additions accepted**: `bearer_authorization_domain.go`, `requester_authorization_domain.go`, and `connector_tokens_domain.go` are listed alongside the authentication and connector-authorization sensitive rows.

### Wave-0 nit fixes (`8d07c94..741827b`) and extra commits (`21bf5cc`, `430a2b2`, `8a5f004`)

| Commit | Summary | Verification |
|---|---|---|
| `8d07c94` | `SubmittedDecimalVo` full-text & exponent/sign/dot checks | Correct. Handles non-numeric exponents, multiple `.`, duplicate/trailing signs, and reports full `text` matching `shopspring/decimal` wording; `TestSubmittedDecimalSaysWhyLongTextIsNoNumber` pins 8 cases against short-input parity. |
| `a703544` | Acceptance test logs server output via `defer` before `Stop` | Correct. `defer` runs even when `Stop` calls `require.NoError`/`require.Fail`, and `Stop` waits on `<-s.ended` on both normal stop and kill-on-timeout before returning. |
| `cf05566` | Acceptance test allocates deterministic non-ephemeral ports (`20001..32767`) via `atomic.Int32` | Correct. Below Linux (`32768`) and macOS (`49152`) ephemeral ranges; eliminates parallel close-then-rebind TOCTOU with `httptest.NewServer` / `:0` binds. |
| `70aae44` | `declarationdiff` single-pass deterministic rename regex | Correct. Sorted escaped keys joined in `\b(?:...)\b` with `ReplaceAllStringFunc`; chained `A=B, B=C` test added and passes. |
| `741827b` | CI acceptance skip check `^ *--- SKIP` | Correct. Catches both top-level and indented Go subtest skips. |
| `21bf5cc` | `symbol_screening_fixture_test.go` calls `StopRunner()` in `endingOf` | Correct. Waits for runner teardown (including `CancelUnfinished` after writing the run ending) before returning, eliminating the pre-existing race. |
| `430a2b2` | Storage test `TestARefusedMessageHaltsItsBotWhollyOrNotAtAll` | Correct. Added before B6 (`dbc9b87`), injects a GORM update failure on `StrategyBotWatchedSymbol`, proves atomic rollback leaves bot `running` / `HaltNone` / original `NextRunAt` and message `sending`. Ran and passed in CI (`51814023775`). |
| `8a5f004` | Contract history sync constants separated from spot (`contract_k_candle_history_sync_runner.go`) | Correct. Exact constant parity (`1`, `3`, `2 * time.Second`, `"interrupted by restart"`); eliminates remaining unexported cross-feature uses from `k_candle_history_sync_runner.go`. |

### Contract audit (`DESIGN.md` Wave 1a — one clause per cut row)

| Row | Cut / Commit | Requirement | Shadow Audit (Test / Code) | Jev Audit / Verification Notes |
|---:|---|---|---|---|
| 1 | M5 (`3c2abc9`) | `market` owns `KCandleInterval = time.Minute` | `asserts-oracle` / `produces-oracle` | Constant moved verbatim from `k_candle_domain.go` to `aggregation_interval_domain.go`; value unchanged. |
| 2 | M1 (`8a0ffb1`) | `strategyscript` words its own market-data-kind refusals | `asserts-oracle` / `produces-oracle` | Jev (`W1a-M1-M4`): `conforms` / `escalate` (`asserts-oracle 0.75`, `produces-oracle 0.40`). `refusal_texts_test.go` expected texts and sentinels byte-identical. |
| 3 | M2 (`f648918`) | `tradingstrategy` words its own market-data-kind refusal | `asserts-oracle` / `produces-oracle` | Covered in `W1a-M1-M4` above. `TradingStrategyMarketDataKindDomain.Retaining` wraps `MarketDataKindDomain.Retaining` with `ErrTradingStrategyValidation`; wording byte-identical. |
| 4 | M3 (`9ed64b5`) | `strategybot` words its own market-data-kind refusals | `asserts-oracle` / `produces-oracle` | Covered in `W1a-M1-M4` above. `StrategyBotMarketDataKindDomain.Retaining` and `RequireFollowing` preserve exact text and `ErrStrategyBotValidation`. |
| 5 | M4 (`b743216`) | `strategybot` decides bot leverage; `SpotOnlyReplayDomain` drops backtest ref | `asserts-oracle` / `produces-oracle` | Covered in `W1a-M1-M4` above. `SpotOnlyReplayDomain` has zero backtest references; `wrapped_refusal_text_test.go` and `refusal_texts_test.go` expected values untouched. |
| 6 | K1 (`e20b50d`) | `backtest` checks order-flow reach; `ErrBacktestValidation` leaves candle query | `asserts-oracle` / `produces-oracle` | `BacktestDomain.requireOrderFlowReach` calls `NewOrderFlowReachDomain` with identical start/cutoff and wraps with `ErrBacktestValidation`. |
| 7 | K2 (`0a59227`) | `contractkcandle` builds its own series from query | `asserts-oracle` / `produces-oracle` | `KCandleSeriesQueryDomain.ContractSeriesOf` removed; `KCandleContractService` calls `NewKCandleContractSeriesDomain` with identical symbol, interval, and candles. |
| 8 | K3 (`33e9c77`) | `chartdrawing` builds anchor from candle; candle DTOs drop conversion | `asserts-oracle` / `produces-oracle` | `ChartDrawingService.AddAssistantDrawings` maps the same 5 OHLC+OpenTime fields directly. |
| 9 | K4 (`49433dd`) | `indicator` counts candles by open times | `asserts-oracle` / `produces-oracle` | `CountingOpenTimes([]time.Time)` replaces `CountingKCandleContracts`; `k_candle_contract_summarized_series_reader.go` extracts identical `OpenTime` slice. |
| 10 | O1 (`0900945`) | `contractorderflow` takes `OrderFlowReachDomain` instead of script parameters | `asserts-oracle` / `produces-oracle` | Callers compute `alignment.DeclaredOrderFlowReach(parameters)`; `AttachFootprints` returns bars unchanged when `reach.NeedsNothing()` (`end.IsZero()`). |
| 11 | P1 (`0854899`) | `position` refuses missing trading rules without backtest; `backtest` wraps sentinel | `asserts-oracle` / `produces-oracle` | Jev (`W1a-P1`): `conforms` / `escalate` (`asserts-oracle 0.48`, `produces-oracle 0.84`). `ErrContractTradingRulesMissing` wrapped in `NewReplayContractTradingRulesDomain`; `refusal_texts_test.go` byte-identical. |
| 12 | P2 (`76bbf02`) | `backtest` builds buy-and-hold itself | `asserts-oracle` / `produces-oracle` | `NewBacktestBuyAndHoldDomain` exported; all 4 replay/simulation callers pass identical capital, `TransactionCosts()`, and `Slippage()`. |
| 13 | P3 (`6338ecf`) | `indicator` turns its values into a signal | `asserts-oracle` / `produces-oracle` | `NewSignalDomain(vo.SignalVo)` drops `IndicatorValueVo` map lookup; `indicator_calculation_domain.go` and `backtest_service.go` read `indicatorValues[vo.SignalIndicatorKey].Signal`. |
| 14 | S1 (`db60364`) | `backtest` resolves signal sources of a strategy | `asserts-oracle` / `produces-oracle` | `BacktestSignalSourceService.ResolveSignalSources` extracted verbatim from `StrategyScriptService`; wired in `cmd/server/dependencies.go` and all callers. |
| 15 | S2 (`128267e`) | `strategyscript` declares the two script failures it recognises | `asserts-oracle` / `produces-oracle` | `ErrIndicatorScriptFailed` and `ErrIndicatorParameterNotDeclared` moved verbatim to `strategy_script_errors.go` with identical error strings. |
| 16 | U1 (`b0da076`) | `user` drops relations to other features; FKs/schema/cascades unchanged | `asserts-oracle` / `produces-oracle` | Jev (`W1a-U1`): `conforms` / `recheck` (`asserts-oracle 0.88`, `produces-oracle 0.60`). `Owner User` added on `TelegramDelivery`, `BinanceTradingKey`, `ConnectorAuthorizationCode` with exact original constraint names and `OnDelete:CASCADE`; `User` drops 4 fields; CI (`51814023775`) passed `TestMigratedSchemaIsTheRecordedOne`, `TestForeignKeyNamesStayTheOnesInTheDatabase`, `TestEveryColumnIndexAndForeignKeyHasAPinnedName`, and `TestDeletingAUserDeletesWhatOnlyThatUserOwned` (all 4 subtests). |
| 17 | U2, U3 (`7ea2201`) | `connectorauthorization` converts tokens and claims itself | `asserts-oracle` / `produces-oracle` | Jev (`W1a-U2-U4`): `partial` / `escalate` (`no-test 0.89`, `produces-oracle 0.91` — Jev only received fixture setup lines; actual renewal/introspection assertions in `connector_authorization_application_test.go` and `connector_authorization_controller_test.go` verified green). `ConnectorTokensDomain.ToDto()` and inline `IntrospectAccessToken` DTO fields identical. |
| 18 | U4 (`e749036`) | `connectorauthorization` renews connector session; `user` keeps `RotateSession` without connector sentinel | `asserts-oracle` / `produces-oracle` | Covered in `W1a-U2-U4` above. Empty-token/client guard returns `ErrConnectorTokenRequestInvalid` in `ConnectorAuthorizationService`; `UserService.RotateSession` preserves reuse-detection chain teardown, channel check, audience check, and expiry rules identically. |
| 19 | U5 (`1ced285`) | `requestadmission` reads token user via `IAccessTokenReader` and own bearer parser | `asserts-oracle` / `produces-oracle` | Jev (`W1a-U5`): `partial` / `escalate` (`no-test 0.39`, `produces-oracle 0.25` — fixture lines passed; full assertions in `request_rate_limit_middleware_test.go` and `request_admission_application_test.go` verified green). `BearerAuthorizationDomain` and `RequesterAuthorizationDomain` use `strings.Cut` + `strings.EqualFold("bearer")` + `strings.TrimSpace`, verified edge-case identical to previous `HasPrefix(ToLower, "bearer ")`. |
| 20 | B2 (`116851e`) | `pendingmessage` names own delivery failures; `strategybot` maps to halt reasons, stored values unchanged | `asserts-oracle` / `produces-oracle` | Jev (`W1a-B2-B6`): `violation` / `escalate` (`mis-asserted 0.23`, `diverges 0.28` — caused by oracle phrasing claiming message abandon shared the DB transaction; re-read confirmed exact pre-cut transaction boundary preserved). See exact relocation check below. |
| 21 | B3 (`180a72f`) | `autoorder` takes only bot facts it uses (`AutoOrderBotVo`) | `asserts-oracle` / `produces-oracle` | Jev (`W1a-B3`): `partial` / `escalate` (`no-test 0.80`, `produces-oracle 0.79` — fixture lines passed; `contract_auto_order_execution_application_test.go` assertions verified green). `StrategyBot.ToAutoOrderBotVo` maps all 9 fields identically; `prepare`, `actOnEntry`, `refuseToSend`, `recordStep`, `settle` transactions and real-money execution logic untouched. |
| 22 | B4 (`ae6540a`) | `tradingkey` refuses market without naming bot; `strategybot` wraps | `asserts-oracle` / `produces-oracle` | Jev (`W1a-B4-seal`): `conforms` / `escalate` (`asserts-oracle 0.39`, `produces-oracle 0.39`). `StrategyBotAutoOrderDomain.RequireEnableable` wraps `ErrBinanceTradingKeyWithout{Spot,Contract}Trading` with `ErrStrategyBotAutoOrderMarketNotCovered`; `refusal_texts_test.go` byte-identical. |
| 23 | B5 (`66b581c`) | `tradejournal` reads round into link itself | `asserts-oracle` / `produces-oracle` | `TradeJournalLinkService.ownedRound` maps all 15 `JournalLinkRoundDto` fields identically; `StrategyBotRunRecord.ToJournalLinkRoundDto` removed. |
| 24 | B6 (`dbc9b87`) | `pendingmessage` halts bot through one atomic call; forget signal separate (Lead Decision 1) | `asserts-oracle` / `produces-oracle` | `StrategyBotService.HaltForRefusedMessage` runs `FindOneLocked` + `IsRunning` check + `UpdateRunState` inside `transactionRepository.Atomically`, matching pre-cut code line for line; `ForgetSentSignal` stays on expired-message path behind `ISentSignalForgetter`. `TestARefusedMessageHaltsItsBotWhollyOrNotAtAll` passed in CI. |
| 25 | seal (`5d3ad0b`) | `domainerror.ErrSecretSealUnavailable` shared; `telegramdelivery` gets own seal proxy interface | `asserts-oracle` / `produces-oracle` | Covered in `W1a-B4-seal` above. Sentinel wording byte-identical; `IBotTokenSealProxy` accepted per Lead Decision 3; HTTP 503 mapping in `telegram_delivery_controller.go` and `BinanceTradingKeyService` wrapping preserved. |
| 26–28 | X (`57cb0ce`, `20428f5`, `8a5f004`, `76693fd`) | 55 unexported cross-feature uses eliminated (plain numbers, field getters, exported readers) | `asserts-oracle` / `produces-oracle` | Independent `featuregraph` run confirmed **0** unexported cross-feature uses (`0 places in 0 pairs, of 80674 resolved uses`), and `nullabledecimal` accepted per Lead Decision 2. |

### Independent verification of key invariants

1. **Expectation relocation (`116851e`) — exact pair comparison:**
   - Removed from `internal/domain/models/domains/tests/pending_message_domain_test.go`:
     - `DeliveryFailureCredentialRejected` → `AbandonReason: PendingMessageAbandonedCredentialRejected`, removed `HaltReason: StrategyBotHaltCredentialRejected`
     - `DeliveryFailureDestinationNotFound` → `AbandonReason: PendingMessageAbandonedDestinationNotFound`, removed `HaltReason: StrategyBotHaltDestinationNotFound`
     - `ErrTelegramDeliveryNotConfigured` → `AbandonReason: PendingMessageAbandonedDeliveryNotConfigured`, removed `HaltReason: StrategyBotHaltDeliveryNotConfigured`
   - Relocated verbatim to `internal/domain/models/domains/tests/strategy_bot_run_state_domain_test.go` (`TestARefusedMessageHaltsTheBotForTheReasonItsOwnerCanFix`):
     - `PendingMessageAbandonedCredentialRejected` → `StrategyBotHaltCredentialRejected` (`"credentialRejected"`)
     - `PendingMessageAbandonedDestinationNotFound` → `StrategyBotHaltDestinationNotFound` (`"destinationNotFound"`)
     - `PendingMessageAbandonedDeliveryNotConfigured` → `StrategyBotHaltDeliveryNotConfigured` (`"deliveryNotConfigured"`)
   - All three `AbandonReason` values remain pinned in `pending_message_domain_test.go`, and the end-to-end stored halt reasons remain pinned in `pending_message_dispatch_application_test.go` and `refused_message_halt_test.go`. Confirmed pure relocation, not an edit.
2. **Test and golden integrity:** Zero golden files, `testdata/`, `go.mod`, `go.sum`, `postman/`, or `tools/singleuse/exceptions.go` (still 146) modified. Full `func Test` diff across `f4d5873..3c6d75c`: 0 removed, 3 renamed to follow moved code, 6 added (3,197 → 3,203 total; 3,170 → 3,176 in `cmd`+`internal`). No other expected value was edited across any modified `*_test.go` file.
3. **`featuregraph` and consumer-side interface types:** Rebuilt `/Users/james/workspace/SideProjects/go-trading-platform/works/2026-12-25-conventional-refactor/featuregraph` and ran against `3c6d75c`:
   - Upward / same-level uses: **43 places in 13 pairs** of 80,674 resolved uses — every single pair is one of the 13 consumer-side interface pairs in the design, and every method signature (`ReadReferencesToStrategyScript`, `ReadNamesUsingStrategyScript`, `ReadReferencesTo`, `OfferJournalLink`, `UpdateAutoOrderPosition`, `DisableAutoOrderByOwner`, `FindDistinctSymbols`, `FailInterrupted*`) plus all 4 new Wave 1a consumer interfaces (`IAccessTokenReader`, `IAutoOrderBotReader`, `IStrategyBotHalter`, `ISentSignalForgetter`) uses only consumer-owned or stdlib types.
   - Unexported cross-feature uses (`-private`): **0 places in 0 pairs** of 80,674 resolved uses.
   - Audited `overrides.txt`: contains only newly created Wave 1a files, section 1.1 `submitteddecimal` VOs, and `IClockProxy`/`ITransactionRepository`; no mapped file was reassigned.
4. **Commit hygiene:** All 37 commits in `f4d5873..3c6d75c` have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, zero `Co-Authored-By`, and follow English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths reviewed:** `internal/controller/middlewares/` (`authentication_middleware.go`, `request_rate_limit_middleware.go`), `bearer_authorization_domain.go`, `requester_authorization_domain.go`, `connector_tokens_domain.go`, `user_service.go`, `connector_authorization_service.go`, `connector_authorization_application.go`, `binance_trading_key_service.go`, `contract_auto_order_service.go`, `contract_auto_order_run.go`, `aes_secret_seal_proxy.go`, `.github/workflows/ci.yml`. Authentication, token parsing, session rotation & reuse-detection chain teardown, rate-limit requester isolation, secret sealing fail-closed behaviour, and real-money auto-order transactions are unchanged.
- **Secrets:** None (`sec_scan.py`: 0 candidates, 0 KEV hits).

#### Nit

1. **`internal/domain/models/domains/strategy_bot_run_state_domain.go:101-105`** — `HaltForRefusedMessage` does not guard an unmapped `PendingMessageAbandonReasonVo`.
   - *Scenario:* Calling `NewStrategyBotRunStateDomain(runningBot).HaltForRefusedMessage(vo.PendingMessageAbandonedExpired, now)` (or an unrecognized `PendingMessageAbandonReasonVo`) hits a missing key in `strategyBotHaltReasonsByRefusal`, passes `""` (`vo.StrategyBotHaltNone`) to `Halt`, and stops the bot with an empty `HaltReason`. Not reachable from `PendingMessageService` today because `AfterAttempt` only returns `PendingMessageAttemptRefused` with the three mapped refusal reasons.
2. **`internal/application/tests/telegram_delivery_application_test.go:35,46` and `internal/controller/tests/telegram_delivery_controller_test.go:29,37`** — Telegram delivery tests still construct `mocks.NewMockISecretSealProxy` rather than `mocks.NewMockIBotTokenSealProxy`.
   - *Scenario:* `TelegramDeliveryService` now depends on `domaininterface.IBotTokenSealProxy`, so structural typing lets `MockISecretSealProxy` satisfy it while the newly generated `MockIBotTokenSealProxy` goes unused; if either interface changes before Wave 4, these tests would fail against the wrong mock. (Temporary until Wave 4 moves `telegramdelivery` and restores the name `ISecretSealProxy` in its own package.)

#### Pre-existing

None noted in this diff.

### Next

Wave 1a **PASS** (0 Important, 2 Nit, CI green on `3c6d75c`). Ready to proceed to Wave 1b.

---

## Wave 1b — implementer

Range `ab86b93..1d5af19`, 17 commits. Only `cmd/server` changes shape; everything stays on the old types.

| Design row | Commit | Message |
|---|---|---|
| extra | `ab86b93` | `fix(strategy-bot): refuse to halt a bot for a reason that halts none` |
| extra | `0bd30cc` | `test(telegram-delivery): stand in for its own seal proxy` |
| 1 | `5059dd9` | `test(server): pin which objects routes and jobs share` |
| extra | `ca2ba16` | `test(acceptance): pin how an unreadable setting ends the start` |
| 2 | `fe1853a` | `refactor(server): return a refusal to start instead of ending the program` |
| 3 | `e84f8ff` | `refactor(server): build repositories and proxies once` |
| 4–12 | `a32acbc` | `refactor(server): register users and request admission in their own functions` |
| 4–12 | `bcede70` | `refactor(server): register connector access, Telegram delivery and trading keys in their own functions` |
| 4–12 | `fb78971` | `refactor(server): register market data in functions of its own` |
| 4–12 | `30cbdb2` | `refactor(server): register charts, summaries and live follow in functions of their own` |
| 4–12 | `7963cf5` | `refactor(server): register strategy scripts and indicators in functions of their own` |
| 4–12 | `b984c1c` | `refactor(server): register trading strategies and backtests in functions of their own` |
| 4–12 | `e4095be` | `refactor(server): register strategy bots, auto orders and queued messages in functions of their own` |
| 4–12 | `ad22896` | `refactor(server): register symbol screening and the trade journal in functions of their own` |
| 4–12 | `54c7b84` | `refactor(server): register the assistant and the replica's own work in functions of their own` |
| 13 | `4344bf7` | `refactor(server): assemble the jobs from what the features return` |
| 14 | `1d5af19` | `docs(rules): put the features on the levels they really have` |

Extra commits:

- `ab86b93` and `0bd30cc` answer the two nits of the wave 1a review. The first is a fix with a test that failed before it.
- `ca2ba16` pins the printed text and the exit code of a refused start, green on the code before `fe1853a`.

### Shape

- `registerRoutes` is one statement per feature, in the order of the levels in section 1.2, and returns `(registeredFeatures, error)`.
- One `<feature>_registration.go` per feature: `<feature>Deps` in, `register`, `<feature>Feature` out. `register` is a method because
  `tools/singleuse` refuses a function that is called once.
- `foundation` (settings, clock, markets, repositories, proxies) is embedded in every `Deps`. What a feature needs of
  **another feature** is a field of its own.
- `upward_services.go` builds the five services that a lower feature asks something of a higher one through.

### Behaviour

- Every method, path, guard and handler of the 141 route lines was compared as text, old root against new: equal, except that
  `POST /users/me/password` names the sign-in guard `authenticationMiddleware.Handle` inside the feature that builds it.
- Every setting the old root read is still read.
- Route, guard and handler goldens, wave 0 pins, `testdata/`, `postman/`, `go.mod` and `go.sum`: unchanged. No expected value edited.
- Tests: 3,203 → 3,206, none removed. `TestInvalidTrustedProxiesStopStartup` changed how it looks: it reads the returned error instead of
  starting a child process, and `TestAServiceWithAnUnreadableProxyRangeRefusesToStart` holds the exit from outside.
- The sharing test bites: a second contract flight, a second identity memory and, on the final code, a second order flow each made it fail.

### Checks

Build, vet (also with the tags), lint, `singleuse`, all tests with `-race`: green before each commit. The storage suite (485 tests, 0 skipped)
and the acceptance suite ran before each commit from `bcede70` on; the acceptance suite also ran on `a32acbc`. `make mock` leaves nothing to
commit. The `singleuse` baseline went from 146 to 142.

### For the reviewer

1. `foundation` lets a feature reach every repository and proxy, so its `Deps` does not yet list which ones it uses. They show as
   `deps.stored.…` and `deps.outside.…`; the move of each feature turns them into fields.
2. `trading_symbol_registration.go` adds no route. One controller answers both the lists of trading symbols and the watchlists, and it needs the
   ingestion services, so it sits with `watchlist` (level 5). The move of `tradingsymbol` has to split it.
3. Objects that existed twice and now exist once: the system clock, six proxies and the journal link service. None of them remembers
   anything of its own.
4. If the server cannot find its own binary **and** the proxy ranges are unreadable, it now names the binary first. Both still end the start.
5. The rules tree names `tools/testshards`, which does not exist. Left as it is.

---

## Wave 1b — independent review

- **Verdict:** **FAIL** (`BLOCKED` — 1 open `Important` finding)
- **Range reviewed:** `ed69094..cb06128` (18 commits: 2 wave-1a nit fixes `ab86b93`, `0bd30cc`; 15 wave-1b commits `5059dd9..1d5af19`; 1 docs commit `cb06128`; 55 files changed, +2,745 / -1,412)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51821465758`, head `cb06128`):**
  - `CI/lint`: PASS (1m36s; `singleuse` baseline 146 on `main` → 142 here, mocks in sync, script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS (3m7s)
  - `CI/storage`: PASS (3m42s; 485 top-level storage tests ran with 0 skips; 20 top-level acceptance tests ran with 0 skips, including `TestAServiceWithAnUnreadableProxyRangeRefusesToStart`)
  - `CI/vulnerabilities`: PASS (38s)
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit against `DESIGN.md` Wave 1b + `/review` (integration/bug + security passes) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse`, `go test -count=1 -race ./cmd/server/...`, `internal/domain/models/domains/tests/...`, `internal/domain/service/tests/...`, `internal/application/tests/...`, and `internal/controller/tests/...`, plus an automated 1-to-1 AST/text comparison of all 141 route registrations, configuration field reads, and constructor calls between `ed69094:cmd/server/dependencies.go` and `cb06128:cmd/server/*.go`. Storage and acceptance execution relied on PR #138 CI (`51821465758`) and static inspection because PostgreSQL is not running locally. Security scan (`sec_scan.py --base ed69094`) ran built-in secret checks with KEV data fresh `2026-12-25` (0 candidates, 0 KEV hits, 0 outside-diff candidates); no external SARIF scanners were installed locally.

### Lead decisions recorded and applied

1. **`foundation` embedded in `<feature>Deps` accepted temporarily:** Every `<feature>Deps` embedding `foundation` (`deps.stored.*`, `deps.outside.*`) is accepted for Wave 1b; each feature's move (Waves 2–15) must replace it with explicit fields and transition to `Register(router, Deps)`.
2. **Trading symbol list routes stay with `watchlist` for now:** `trading_symbol_registration.go` adds no routes; `/trading-symbols` and `/contract-trading-symbols` stay registered in `watchlist_registration.go` until `tradingsymbol`'s move (Wave 5) splits the shared controller.
3. **Startup refusal order change (`os.Executable()` vs `TRUSTED_PROXY_CIDRS`) marked `Important` (must restore):** Restoring the old check order (`TRUSTED_PROXY_CIDRS` before `os.Executable()`) is cheap (~10 lines across `cmd/server/dependencies.go` and `cmd/server/proxies.go`, zero new helpers or architectural trade-offs), so the behaviour change is graded `Important` below.
4. **Non-existent `tools/testshards` in `.claude/rules/architecture/go-package-by-feature.md`:** Left as-is in Wave 1b; fixed in Wave 35.

### Contract audit (`DESIGN.md` Wave 1b + Wave 1a nit fixes)

| Clause | Commit(s) | Requirement | Shadow Audit (Test / Code) | Jev Audit (Status / Route / Test / Code) & Notes |
|---|---|---|---|---|
| W1b-1 | `5059dd9` | Pin shared singletons between routes and jobs (both summary flights, order flow memory, venue pacers, contract symbol lookup, user identity memory, ingestion & follow use cases, etc.) | `asserts-oracle` / `produces-oracle` (conforms) | `unclear` / `escalate` / `asserts-oracle 0.88` / `unclear 0.51`. `TestRoutesAndBackgroundJobsShareWhatMustExistOnce` (`cmd/server/shared_objects_test.go:129-201`) walks all 25 singleton types across `gin.Engine` and `mountedProgram` and asserts exact pointer equality and counts (6 `*rate.Limiter` pacers, 1 each for the rest). Passed locally with `-race`. |
| W1b-2 | `ca2ba16`, `fe1853a` | Convert both `log.Fatal` helpers to returned errors printed by `main`, keeping error text, exit code, and failure order; acceptance test pins refused start | `asserts-oracle` / `diverges` (violation — order swap) | `conforms` / `escalate` / `asserts-oracle 0.44` / `produces-oracle 0.21`. Individual error texts (`invalid TRUSTED_PROXY_CIDRS: ...`, `failed to locate the server binary for script compartments: ...`) and exit code `1` match, and `TestInvalidTrustedProxiesStopStartup` + `TestAServiceWithAnUnreadableProxyRangeRefusesToStart` (`test/acceptance/refused_start_test.go`) cover the same (and strictly stronger) facts as the old child-process test. However, `e84f8ff` + `a32acbc` swapped the check order (`os.Executable()` now runs before `SetTrustedProxies`); see **Important #1**. |
| W1b-3 | `e84f8ff` | Build repositories and proxies once (`newRepositories`, `newProxies`, shared stateless clock) preserving config reads, error paths, and shutdown hooks | `asserts-oracle` / `produces-oracle` (conforms) | — (verified statically + via `shared_objects_test.go`). All 43 repositories, 6 venue pacers, 3 script workloads sharing one `IndicatorScriptCompartmentSlots`, and all proxies verified 1-to-1 against `ed69094:cmd/server/dependencies.go`; all deduplicated proxies/services verified stateless. |
| W1b-4 | `a32acbc..54c7b84` | One `<feature>_registration.go` per feature (`<feature>Deps` in, small struct out), called bottom-up in `registerRoutes`; all 141 routes keep path, method, middleware order, and handler; CORS → limits → routes preserved | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `escalate` / `asserts-oracle 0.73` / `produces-oracle 0.37`. All 25 feature registrars (+ 2 vocabulary-only features `market`, `position`) present; `registerRoutes` is one statement per feature in level order (with `replica` last until Wave 15); all 141 routes, guards, and handlers verified byte-identical to `ed69094`. |
| W1b-5 | `4344bf7` | `backgroundJobsFor` takes one assembled `registeredFeatures` struct, preserving all 1/17/18 jobs and `serve.go` shutdown order | `asserts-oracle` / `produces-oracle` (conforms) | `mis-asserted` / `escalate` / `shallow 0.45` / `produces-oracle 0.87`. Rechecked: `dependencies_test.go` passes zero `registeredFeatures{}` to test job counts per switch, while `shared_objects_test.go` + `mounted_program_test.go` pass the real `registeredFeatures` and verify pointer sharing across every job; `background_jobs.go` and `main.go` match `ed69094` line-for-line. |
| W1b-6 | `1d5af19` | Architecture rules updated with section 1.2 feature levels, `utilities/` tree, and Wave 1b registration state | `no-test` / `produces-oracle` (docs) | Verified `.claude/rules/architecture/go-package-by-feature.md` levels match `DESIGN.md` §1.2 (`chartdrawing` and `watchlist` on level 5), `utilities/{wiretypename,nullabledecimal}` listed, migration status and `README.md` updated. |
| W1b-7a | `ab86b93` | Wave 1a Nit 1 fix: `HaltForRefusedMessage` refuses unmapped `PendingMessageAbandonReasonVo` and leaves bot running | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `accept` / `asserts-oracle 0.92` / `produces-oracle 0.97`. Adds `ErrStrategyBotHaltReasonUnknown`, checks map membership in `StrategyBotRunStateDomain.HaltForRefusedMessage`, returns error without calling `UpdateRunState`, backed by `TestHaltForRefusedMessageLeavesTheBotRunningForAReasonThatHaltsNothing` (3 cases). |
| W1b-7b | `0bd30cc` | Wave 1a Nit 2 fix: Telegram delivery tests use `MockIBotTokenSealProxy` | `asserts-oracle` / `produces-oracle` (conforms) | Updated `telegram_delivery_application_test.go`, `telegram_delivery_controller_test.go`, and `pending_message_dispatch_application_test.go` to `MockIBotTokenSealProxy`; all expectations and assertions untouched. |
| W1b-8 | `ed69094..cb06128` | Goldens, pins, `testdata/`, `postman/`, `go.mod`/`go.sum` untouched; no expected value edited; test count non-decreasing; `singleuse` ≤ 146; commit hygiene | `asserts-oracle` / `produces-oracle` (conforms) | 0 golden/`testdata`/`postman`/`go.mod`/`go.sum`/mock files modified; 0 expected values edited; top-level tests grew 3,203 → 3,206 (+2 in `cmd`+`internal`, +1 in `test/acceptance`, 0 removed); `singleuse` baseline shrank 146 → 142; all 18 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with 0 `Co-Authored-By`. |

### Independent verification of key invariants

1. **Routes, guards, and handlers (all 141):** Automated extraction of all `engine.(GET|POST|PUT|DELETE)` calls across `ed69094:cmd/server/dependencies.go` vs `cb06128:cmd/server/*.go` confirmed 141 before / 141 after with zero lost, doubled, or altered routes (the only textual diff is `POST /users/me/password` naming `authenticationMiddleware.Handle` directly inside `user_registration.go:81` instead of its `requiresSignIn` alias — identical handler). `route_guards.golden.txt`, `route_handlers.golden.txt`, and `wire_type_names.golden.txt` are untouched and pass locally with `-race`.
2. **Configuration & constructor parity:** Every `applicationConfig.*` field read in `ed69094:cmd/server/dependencies.go` is still read with identical wiring. All deduplicated objects (`SystemClockProxy`, `MarketCatalogDomain`, `TradeJournalLinkService`, `RandomRefreshTokenProxy`, `RandomOpaqueIdentifierProxy`, `BinanceTradingKeyVerificationProxy`, `BinanceContractMarketDataProxy`, `BinanceContractFundingRateProxy`, `BinanceContractMaintenanceMarginTierProxy`, and all 43 GORM repositories) were inspected and confirmed immutable/stateless with thread-safe `http.Client` instances.
3. **Registrars & rules compliance:** Zero controllers under `internal/controller/` construct use cases, services, repositories, or DB connections. All 25 feature registrars follow `<feature>Deps.register(...)` with no upward/same-level dependencies outside `upward_services.go` (and `replica_registration.go` registered last until Wave 15). `tools/singleuse/exceptions.go` shrank by 4 (`146 → 142`).
4. **Security middleware (Pass B):** `sec_scan.py --base ed69094` reported 0 candidates and 0 KEV hits. No `.sdd/REVIEW.md` Sensitive paths were modified. Manual audit confirmed global middleware order (`CorsMiddleware` → `RequestBodyLimitMiddleware` → `RequestRateLimitMiddleware`) and `SetTrustedProxies`/`RemoteIPHeaders` run before every route; all 128 sign-in-guarded routes, browser-only (`requiresWebSignIn`) routes (connector approval, Binance trading keys, board replace, auto-order enable/disable), admin-only (`requiresAdministrator`) routes (all 9 symbol-screening routes), and per-route rate/live-stream limiters remain attached in the exact same order; all three script compartment workloads (`Interactive`, `BackgroundBatch`, `StrategyBot`) remain isolated over one shared `IndicatorScriptCompartmentSlots`; `main.go:22-24` still checks `IndicatorScriptWorkerCommand` first.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

1. **`cmd/server/dependencies.go:38-49` and `cmd/server/proxies.go:80-86`** — Startup checks the server binary path (`os.Executable()`) before trusted proxy ranges (`TRUSTED_PROXY_CIDRS`), changing failure behaviour when both fail. (`.sdd/REVIEW.md` Fail condition: *A refactor that changes behaviour*.)
   - *Scenario:* Given a startup state where both `os.Executable()` fails (for example, an unlinked/inaccessible executable path on Linux `/proc/self/exe`) **and** `TRUSTED_PROXY_CIDRS` is unreadable (e.g. `"not-a-range"`), the pre-Wave-1b server failed in `guardRequests` printing `invalid TRUSTED_PROXY_CIDRS: invalid IP address: not-a-range` (exit 1), whereas the Wave 1b server calls `newProxies` first (`dependencies.go:38`) and fails at `proxies.go:83` printing `failed to locate the server binary for script compartments: ...` (exit 1).
   - *Why `Important` (cheap to restore):* `requestAdmissionDeps.register(engine)` depends only on `applicationConfig.RequestLimit`, `systemClock`, and `accessTokenProxy` — none of which needs `os.Executable()` or any other proxy. Constructing `accessTokenProxy` beside `systemClock` in `registerRoutes`, running `CorsMiddleware` and `requestAdmissionDeps.register(engine)` before `newProxies(applicationConfig, systemClock, accessTokenProxy)`, and passing `accessTokenProxy` into `newProxies` restores the exact original check order in ~10 lines across `cmd/server/dependencies.go` and `cmd/server/proxies.go`, adds no new helpers or `singleuse` entries, keeps `shared_objects_test.go` passing (still one `*security.CachingAccessTokenProxy`), and avoids allocating ~20 external proxies when `TRUSTED_PROXY_CIDRS` is invalid.

#### Nit

None.

#### Pre-existing

None noted in this diff (non-existent `tools/testshards` in `.claude/rules/architecture/go-package-by-feature.md` is tracked under Lead Decision 4 for Wave 35).

### Next

Wave 1b **FAIL** (`BLOCKED` — 1 open `Important` finding, 0 Nit, CI green on `cb06128`). Fix **Important #1** in the author's session (restore `TRUSTED_PROXY_CIDRS` validation before `os.Executable()`), commit and push, then run Wave 1b independent review round 2 on the follow-up commit(s) (`cb06128..<new HEAD>`).

## Wave 1b — fix round 1

- **Date:** 2026-12-26
- **Fixes:** Important #1 of the independent review above. Ready for review round 2 on `b3b7c4c..7c8bae1`.

| Commit | What |
|---|---|
| `c00aa5a` | `test(server)`: `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` (`test/acceptance/refused_start_test.go`) |
| `7c8bae1` | `fix(server)`: `registerRoutes` builds the access token proxy beside the clock, installs CORS and the request guards, and only then calls `newProxies`, which now receives the access token proxy |

**How both failures happen at once.** On Linux a program whose whole path is longer than 4096 bytes cannot read
`/proc/self/exe` (`file name too long`), so `os.Executable()` really fails. The test puts the built server in such a
folder and starts it by a shorter relative path; no seam was added to the production code. Two cases, both exit 1:

| `TRUSTED_PROXY_CIDRS` | Reason printed | `origin/main` | `c00aa5a` | `7c8bae1` |
|---|---|---|---|---|
| `10.42.0.0/16` | `failed to locate the server binary for script compartments: …` | pass | pass | pass |
| `not-a-range` | `invalid TRUSTED_PROXY_CIDRS: invalid IP address: not-a-range` | pass | **fail** (named the missing binary) | pass |

The first case proves that the binary really cannot be found, so the second cannot pass by accident. The test skips on
macOS, which does not lose the path this way; CI runs it on Linux and fails on a skip.

**Unchanged:** route and guard goldens, every expected value, one shared `CachingAccessTokenProxy`, and the middleware
order (CORS → body limit → rate limit → routes).

**Checks.** On each of the two commits: `go build`, `go vet` (also with the `acceptance` and `livecheck` tags),
`golangci-lint run` (0 issues), `go run ./tools/singleuse` (`exceptions.go` untouched) and `go test ./... -race`. As
intended, `c00aa5a` is red only in the second case above, which needs the `acceptance` tag. The whole acceptance suite
ran in a Linux container on `7c8bae1`: 21 top-level tests passed, 0 skipped. The storage tests were left to CI.

---

## Wave 1b — review round 2

- **Verdict:** **PASS** (round 2 of max 3)
- **Range reviewed:** `b3b7c4c..1909ac1` (3 commits: `c00aa5a` test, `7c8bae1` fix, `1909ac1` docs; 3 reviewable files changed + 1 ignored `.sdd/` file, working tree clean)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51823761399`, head `1909ac1`):**
  - `CI/lint`: PASS (`singleuse` baseline 146 on `main` → 142 here, `go run ./tools/singleuse` clean, script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (485 storage tests ran with 0 skips; 21 acceptance tests ran with 0 skips, including `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` and both subtests: `readable_proxy_ranges:_the_missing_binary_is_the_reason` `0.02s` and `unreadable_proxy_ranges_too:_the_ranges_are_the_reason,_because_they_are_checked_first` `0.02s`, guarded by `grep -aq '^ *--- SKIP' acceptance.log`)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Independent Pass A (integration/bug) and Pass B (security) review of `b3b7c4c..1909ac1` against `.sdd/REVIEW.md` and Wave 1b Round 1 Important #1. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse` (`-count-baseline` = 142), and `go test -count=1 -race ./cmd/server/...` for all route, guard, golden, wire-type-name, request-admission, background-job, and shared-object tests (`TestMountedRoutesAreExactlyTheOnesIntended`, `TestEveryRouteKeepsItsGuardsInOrder`, `TestEveryRouteReachesItsOwnHandler`, `TestEveryGuardedRouteRefusesAMissingSignIn`, `TestRoutesAndBackgroundJobsShareWhatMustExistOnce`, `TestAMalformedBodyIsAnsweredWithTheSameTypeNames`, `TestInvalidTrustedProxiesStopStartup`, and all admission tests passed; the two loopback TCP socket tests in `cmd/server` rely on CI `unit` due to sandbox socket restrictions). Linux acceptance execution relied on PR #138 CI (`51823761399`) and static verification. Security scan (`sec_scan.py --base b3b7c4c`) ran built-in secret checks with KEV data fresh `2026-12-25` (0 candidates, 0 KEV hits, 0 outside-diff candidates); no external SARIF scanners were installed locally.

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|---|---|---|---|
| Wave 1b R1 Important #1 | open | **fixed** | `cmd/server/dependencies.go:46-68` and `cmd/server/proxies.go:76-105` now build `accessTokens` beside `systemClock`, install `CorsMiddleware` and `requestAdmissionDeps.register(engine)` (`SetTrustedProxies`) first, and only then call `newProxies(applicationConfig, systemClock, accessTokens)` (`os.Executable()`). Pinned end-to-end on Linux by `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` (`test/acceptance/refused_start_test.go:38-92`), passed in CI run `51823761399`. |

### Verification summary

1. **Acceptance test (`c00aa5a`, `test/acceptance/refused_start_test.go:38-92`):**
   - Constructs two nested 2,211-byte directory chains (`11 × 201` bytes) via `os.MkdirAll` + `os.OpenRoot` inside `t.TempDir()`, yielding an absolute executable path >4,428 bytes (>4,096-byte Linux `PATH_MAX`) while launching via a ~2,219-byte relative path (`"./"+deepFolders+"server"`) from `workingFolder`, so `execve` succeeds and Linux `readlink("/proc/self/exe")` inside `os.Executable()` genuinely fails with `ENAMETOOLONG` without any production seam. `workingRoot.Close()` runs via `t.Cleanup` LIFO before `t.TempDir()` cleanup, and `databaseEnvironment` returns a fresh slice (`test/acceptance/main_test.go:101-106`).
   - Case 1 (`TRUSTED_PROXY_CIDRS=10.42.0.0/16`) passes `SetTrustedProxies` and asserts exit 1 with `failed to locate the server binary for script compartments: .+`, proving `os.Executable()` genuinely fails.
   - Case 2 (`TRUSTED_PROXY_CIDRS=not-a-range`) fails on `c00aa5a` (where `newProxies` ran first and printed the missing-binary error) and passes on `7c8bae1` (printing `invalid TRUSTED_PROXY_CIDRS: invalid IP address: not-a-range` with exit 1), matching `origin/main`.
   - Verified live in CI run `51823761399` (`ubuntu-latest`): top-level test and both subtests executed and passed (`acceptance tests that ran: 21`, 0 skips).
2. **Behaviour & wiring parity (`7c8bae1`, `cmd/server/dependencies.go`, `cmd/server/proxies.go`):**
   - Exact `origin/main` startup order restored: `systemClock` → `CachingAccessTokenProxy` (`30s`, `10000`) → `CorsMiddleware` → `requestAdmissionDeps.register` (`SetTrustedProxies`, `RemoteIPHeaders`, `RequestBodyLimitMiddleware`, `RequestRateLimitMiddleware`) → `newProxies` (`os.Executable()`, script compartments) → `/health` → all 25 feature registrations.
   - All 141 routes, guards, and handlers (`route_guards.golden.txt`, `route_handlers.golden.txt`, `wire_type_names.golden.txt`) pass unchanged.
   - Exactly one `*security.CachingAccessTokenProxy` is shared across `requestAdmissionDeps`, `userDeps` (`deps.outside.accessToken`), and `connectorAuthorizationDeps` (`deps.outside.accessToken`), pinned by `TestRoutesAndBackgroundJobsShareWhatMustExistOnce/verified_access_tokens`.
   - Script compartments keep exact workload wiring over one shared `*script.IndicatorScriptCompartmentSlots`: `interactiveScripts` (`indicator_registration.go`), `backgroundBatchScripts` (`backtest_registration.go`, `symbol_screening_registration.go`), and `strategyBotScripts` (`strategy_bot_registration.go`).
3. **Invariants & commit hygiene:**
   - Zero existing expected values, goldens, or mocks edited; only new acceptance test added.
   - `tools/singleuse/exceptions.go` untouched (baseline remains 142 vs 146 on `main`).
   - All 3 commits (`c00aa5a`, `7c8bae1`, `1909ac1`) authored and committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with zero `Co-Authored-By`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None.

- **Sensitive paths touched:** None.
- **Secrets / security:** None (`sec_scan.py --base b3b7c4c`: 0 candidates, 0 KEV hits; `TRUSTED_PROXY_CIDRS` fail-closed check now runs before proxy construction and before every route; acceptance test confines all writes to `os.OpenRoot` inside `t.TempDir()` with no real secrets).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 1b **PASS** (0 Important, 0 Nit, CI green on `1909ac1`). Ready to proceed to Wave 2.

---

## Wave 2 — implementer

- **Date:** 2026-12-26
- **Range:** `0bae8c8..42daa37`, 8 commits. The commit of this section comes after them and changes documents only.

| Commit | Message |
|---|---|
| `0bae8c8` | `test(server): refuse an import that goes up` |
| `a62ce84` | `test(k-candle): check a backfill's edge beside the other backfill tests` |
| `11b3513` | `refactor(market): free the name of the package to come` |
| `e52cca3` | `refactor(market): move it to its feature folder` |
| `51a3bb1` | `test(server): require that the import check found a feature` |
| `d22927d` | `refactor(market): gather it into role files` |
| `e61bfef` | `refactor(submitted-decimal): move the checked numbers to a utility` |
| `42daa37` | `refactor(submitted-decimal): gather it into one file` |

`market` has no route and never asks for the time, so steps c and d of section 4.2 do not exist here. It has no `Deps` either: `foundation` only
changed the type of its `markets` field.

### declarationdiff

| Commit | Prints | Why |
|---|---|---|
| `11b3513` rename | 6 changed | Seven locals and parameters named `market` would hide the package. `cmd/server` and `cmd/migrate` build to the same SHA-256 before and after (section 3.4) |
| `e52cca3` move | 7 of 10,528 names | Six are test helpers added a second time (below), one is `agreedExceptions`, whose two `MarketDomain` entries got the new path |
| market, gather | **0 differ** | |
| `e61bfef` move | 2 changed | The two tests of the plain-decimal guard spell the type in their source text and in a failure message |
| submitted decimal, gather | **0 differ** | |

`declarationdiff` does not see which package a name is taken from. So the hunks of `e52cca3` were also compared with `market.`, `vo.` and `domains.`
taken out, mocks left out: apart from import blocks and `exceptions.go`, every one is equal on both sides.

### Checks

- Before each commit that touches production code, and on `42daa37`: build, vet (also with the tags), lint, `singleuse`, all tests with `-race`,
  storage (485 passed, 0 skipped) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- Tests in `cmd` and `internal`: 3,179 → 3,182. None is gone; three are new.
- `singleuse` baseline: 142 → 142.
- Goldens, `testdata/`, `postman/`, `go.mod`, `.github/` and `test/`: no change. No expected value edited.
- `.github/workflows/ci.yml` names no moved path. The table of Sensitive paths in `.sdd/REVIEW.md` names none either; only its opening note changed.

### For the reviewer

1. **Import check** (`cmd/server/import_levels_test.go`): it fails on an import that goes up or sideways, on an old layer, on a folder without a
   level and on finding no feature. A test in the package of the code is held to the same levels; one in `<feature>_test` is not, because section
   4.2 lets those use higher features.
2. **Copied test helpers:** tests of `position`, `backtest`, `kcandle` and others use five functions and one variable of the market tests. A test of
   `market` cannot take them from `internal/testsupport`, which would import `market` again. So `domains/tests/markets_test.go` holds a copy for the tests
   that have not moved.
3. **One case changed its place:** "the oldest bucket of a coarse interval starts where a backfill did" builds a backfill and a series, which are above
   `market`. It is a test of its own beside the backfill tests, with the same steps and expected values.
4. `market.MarketVo` and the like repeat the package name. Names wait for wave 28.

### Pattern for the next moves

1. List `old new` paths and let a tool report first: which local names hide the new package, and which unexported names would cross the border.
2. Free the names in a commit of its own that builds the same binary.
3. Move one file to one file, rewrite the uses, run `make mock`; then gather. Run `declarationdiff` on each commit by itself.

The two tools stand outside this repository, in `works/2026-12-25-conventional-refactor/featuremove` (`main.go` moves, `join.py` gathers).
