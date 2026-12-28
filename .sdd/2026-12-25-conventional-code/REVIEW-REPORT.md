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
| `11b3513` rename | 7 changed | Seven locals and parameters named `market` would hide the package. `cmd/server` and `cmd/migrate` build to the same SHA-256 before and after (section 3.4) |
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

---

## Wave 2 — independent review

- **Verdict:** **PASS**
- **Range reviewed:** `973b5b9..220b14e` (10 commits: 8 code/test commits `0bae8c8..42daa37` + 2 docs commits `c0ae178`, `220b14e`; 289 files changed outside ignored mocks and `.sdd/`, +2,280 / -1,911; working tree clean)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51838834985`, head `220b14e`):**
  - `CI/lint`: PASS (`singleuse` baseline 142/142, mocks in sync, script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (485 storage tests ran with 0 skips, including `TestMigratedSchemaIsTheRecordedOne` and `TestForeignKeyNamesStayTheOnesInTheDatabase`; 21 acceptance tests ran with 0 skips)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit against `DESIGN.md` Wave 2 (§1.1, §1.2, §3.4, §4.1, §4.2, §5) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse` (baseline = 142), `go run ./tools/declarationdiff` on all five refactor commits (`11b3513`, `e52cca3`, `d22927d`, `e61bfef`, `42daa37`), independent SHA-256 rebuilds of `cmd/server` and `cmd/migrate` at `11b3513^` vs `11b3513`, qualifier-stripped hunk purity checks on `e52cca3` and `e61bfef`, `go test -list . ./cmd/... ./internal/...` at `973b5b9` vs `220b14e`, and `-race` tests on `internal/market`, `internal/utilities/submitteddecimal`, `internal/controller/tests`, `internal/domain/models/{domains,vo,entities}/tests`, `internal/application/assistantqueries/tests`, `internal/infrastructure/script/tests` (pin tests), and `cmd/server` (all non-loopback-socket tests: import levels, routes, guards, handlers, wire type names, shared objects, refused start). Loopback-socket tests (`serve_test.go`, `marketdata/tests`), storage tests, and acceptance tests relied on PR #138 CI (`51838834985`) due to sandbox socket/DB restrictions. Security scan (`sec_scan.py --base 973b5b9`) ran built-in secret checks with KEV data fresh `2026-12-25` (0 candidates, 0 KEV hits, 0 outside-diff candidates); no external SARIF scanners were installed locally.

### Contract audit (`DESIGN.md` Wave 2)

| Clause | Commit(s) | Requirement | Shadow Audit (Test / Code) | Jev Audit (Status / Route / Test / Code) & Notes |
|---|---|---|---|---|
| W2-1 | `0bae8c8`, `51a3bb1` | Import-level test in `cmd/server` checks every feature & shared folder under `internal/` against §1.2 levels; fails on upward/same-level, old-layer/infra/outer, unknown folder, and finding 0 features; exempts external `<feature>_test` per §4.2 | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `escalate` (`asserts-oracle 0.60`, `produces-oracle 0.48`, agree). All 27 features and levels in `cmd/server/import_levels_test.go:22-33` match `DESIGN.md` §1.2 and `.claude/rules/architecture/go-package-by-feature.md` 1-for-1. `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` asserts `NotEmpty(check.Features())`, paired with 15 `fstest.MapFS` cases in `TestTheImportLevelCheckFindsWhatMayNotBe`. External `*_test` exemption matches §4.2 for Waves 2–15 (see Nit #1 for hardening before Wave 17). |
| W2-2 | `11b3513`, `e52cca3`, `d22927d`, `e61bfef`, `42daa37` | Move commits are pure 1-to-1 renames; shadowing-name cleanup builds byte-identical `cmd/server` & `cmd/migrate` (§3.4); gather commits yield `0 differ` in `declarationdiff` | `asserts-oracle` / `produces-oracle` (conforms) | Verified independently via `git show --name-status -M -C`, `declarationdiff` (7 / 7 / 0 / 2 / 0 — matches implementer verbatim), qualifier-stripped hunk diff (0 logic diffs), and SHA-256 binary rebuilds at `11b3513^` vs `11b3513` (both identical, hashes below). |
| W2-3 | `a62ce84`, `e52cca3`, `d22927d` | `market` moves completely into `internal/market/` role files per `FEATURE-MAP.csv`; backfill-edge test depending on `kcandle` relocated with identical steps/assertions; temporary helper copy identical to originals and recorded for removal | `asserts-oracle` / `produces-oracle` (conforms) | `gap` / `escalate` (`asserts-oracle 0.55`, `not-implemented 0.25`, disagree — Jev only saw test helpers, not the moved `internal/market/*.go` production files). Re-read confirmed: all 13 production + 3 test files moved 1-to-1 and gathered into 9 role files matching `FEATURE-MAP.csv` (`data_kind_{domain,vo}.go`, `domain{,_test}.go`, `interval_{domain,domain_test,vo}.go`, `symbol_domain.go`, `vo.go`); zero `market` files left in old layers; `TestTheOldestBucketOfACoarseIntervalStartsWhereABackfillDid` (`a62ce84`) preserves every line and assertion verbatim; all 6 helpers in `domains/tests/markets_test.go` are identical to originals and recorded in `REVIEW-REPORT.md:545` (see Nit #2). |
| W2-4 | `e61bfef`, `42daa37` | `SubmittedDecimalVo`, `OptionalSubmittedDecimalVo`, `SubmittedDecimalsVo` (+ tests) move to `internal/utilities/submitteddecimal/vo.go` & `vo_test.go`; plain-decimal guard and wire type pins stay green | `asserts-oracle` / `produces-oracle` (conforms) | `conforms` / `escalate` (`asserts-oracle 0.95`, `produces-oracle 0.48`, agree). 4 files moved 1-to-1 (`R089`–`R099`) and gathered into `vo.go` + `vo_test.go` (`0 differ` in `declarationdiff`). `plain_decimal_guard_test.go` only updated the failure message and synthetic import; `TestAMalformedBodyIsAnsweredWithTheSameTypeNames` proves wire errors still report `vo.SubmittedDecimal*`. |
| W2-5 | `973b5b9..220b14e` | No behaviour change: goldens, wave-0 pins, `testdata/`, `postman/`, `go.mod`/`go.sum`, `.github/`, `test/` untouched; no expected value edited; test count non-decreasing; `singleuse` ≤ 142; docs/rules updated; commit hygiene | `asserts-oracle` / `produces-oracle` (conforms) | Zero goldens, pins, `testdata/`, `postman/`, `go.mod`, `go.sum`, `.github/`, or `test/` modified; 0 expected values edited; top-level tests in `cmd`+`internal` grew `3,179 → 3,182` (+3 new, 0 removed); `singleuse` baseline `142 → 142` with both `MarketDomain` entries moved to `internal/market` in `e52cca3`; `.claude/rules/{README,architecture/go-package-by-feature,testing/go-package-by-feature}.md`, `CLAUDE.md`, `README.md`, and `.sdd/REVIEW.md` updated accurately; all 10 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with zero `Co-Authored-By` and English Conventional Commits. |

### Independent verification of key invariants

1. **`declarationdiff` re-run (confirmed exact match with implementer's report):**
   - `11b3513^..11b3513`: `7 differ, of 10528 names` (`NewChartDrawingPlaceDomain`, `NewSpotTradeMarketDomain`, `KCandleIngestionDomain.{BackfillWindow,HistoryChunks,HistoryWindow,ScheduledWindow}`, `KCandleIngestionService.backfillWindowOf`).
   - `e52cca3^..e52cca3`: `7 differ, of 10528 names` (the 6 copied market test helpers in `internal/market/{market_domain_test,aggregation_interval_domain_test}.go` + `agreedExceptions` in `tools/singleuse/exceptions.go`).
   - `d22927d^..d22927d`: `0 differ, of 10529 names`.
   - `e61bfef^..e61bfef`: `2 differ, of 10529 names` (`TestNoRequestOrAssistantArgumentReadsAnAmountAsAPlainDecimal`, `TestThePlainDecimalSearchSeesThroughEveryDisguise` in `plain_decimal_guard_test.go`).
   - `42daa37^..42daa37`: `0 differ, of 10529 names`.
2. **Same-binary proof (`11b3513^` vs `11b3513`, `-trimpath -buildvcs=false -ldflags="-s -w -buildid="`):**
   - `cmd/server`: `cf04fd29510c34337e8e84c08bcf17c59be110d4e81ae5cea9ba88c79f8cb19b` (before) == `cf04fd29510c34337e8e84c08bcf17c59be110d4e81ae5cea9ba88c79f8cb19b` (after).
   - `cmd/migrate`: `37d756b40c97e476dbb964a2e55d8804997cd9df6f6395836fac3ec298f31335` (before) == `37d756b40c97e476dbb964a2e55d8804997cd9df6f6395836fac3ec298f31335` (after).
3. **Move purity & dependency isolation:**
   - Qualifier-stripped hunk comparison of `e52cca3` (stripping `market.`, `domains.`, `vo.`) and `e61bfef` (stripping `submitteddecimal.`, `vo.`) found **0** non-import logic differences outside `markets_test.go`, `plain_decimal_guard_test.go`, `exceptions.go`, mocks, and docs.
   - `go list` confirmed `internal/market` imports only `[errors fmt github.com/shopspring/decimal strings time]` and `internal/utilities/submitteddecimal` imports only `[errors fmt github.com/shopspring/decimal regexp strconv strings]` — zero old layers, zero infrastructure, zero Gin/GORM.
4. **Test inventory (`973b5b9` vs `220b14e`, `go test -list . ./cmd/... ./internal/...`):**
   - `3,179 → 3,182` (+3: `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower`, `TestTheImportLevelCheckFindsWhatMayNotBe`, `TestTheOldestBucketOfACoarseIntervalStartsWhereABackfillDid`; 0 removed).
5. **Temporary helper copy (`internal/domain/models/domains/tests/markets_test.go`):**
   - Programmatic comparison verified all 6 declarations (`taipeiLocation`, `taiwanStockRules`, `marketCatalog`, `taiwanStockMarket`, `cryptoMarket`, `mustParseTime`) are identical (modulo `market.` qualifiers) to `internal/market/domain_test.go:12-43` and `internal/market/interval_domain_test.go:12-19`.

### Pattern review for Waves 3–15 (scaling over 13 more move waves)

The Wave 2 move sequence (shadowing check → same-binary rename → 1-to-1 move + `declarationdiff` → gather + `declarationdiff`) worked cleanly for `market` and `submitteddecimal`, but five concrete gaps will bite over the next 13 waves if left unaddressed:

1. **`featuremove/main.go:82-87` cannot move external `<feature>_test` files:** It unconditionally rewrites every moved file's package clause to `nameOf(here)` and sets `external = false` (`&& !fileMoves`). Starting in Wave 3+ (48 test files across Waves 3–15 per `DESIGN.md` §4.2), any test file that uses a same/higher-level feature will fail with an import cycle or `import_levels_test.go` failure unless `featuremove` adds an opt-in mode (e.g. `-external`) that preserves `package <feature>_test` and qualifies references to the moved feature's own exported declarations.
2. **`featuremove/join.py:5-17` is regex-based and fragile on real feature files:** Its header regexes (`^package (\w+)`, `import (".*?")`) fail on files with package doc comments, build tags, or single aliased imports (`import alias "pkg"`), treat comments inside `import (...)` as import lines, and concatenate multiple `//go:generate mockgen ...` directives into `repository.go` instead of consolidating them into one `-source=repository.go -destination=repository_mock.go -mock_names=...` directive. Replacing `join.py` with a small `go/ast`-based joiner (and explicit `//go:generate` handling for `repository.go`) will prevent broken files across Waves 3–15.
3. **Same-binary proof does not cover `*_test.go` renames:** `cmd/server` and `cmd/migrate` do not compile `*_test.go` files. In Wave 2 all 7 renamed locals/params were in production code, so `11b3513`'s SHA-256 proof covered 100% of the commit. In later waves (`user`, `position`, `backtest`, etc., where dozens of locals share the feature name), test-file renames should either live in a separate commit or be verified explicitly alongside `declarationdiff` so the production same-binary claim stays exact. Note also that `featuremove/main.go:123` ignores shadowing by an existing `*types.PkgName` (safe only while no file imports an unrelated package with the same short name as the moving feature).
4. **Copied test helpers will multiply starting in Wave 6 if kept in `domains/tests/`:** Six or more other features still in `internal/domain/models/domains/tests/` (`kcandle`, `contractorderflow`, `indicator`, `backtest`, etc.) call `taiwanStockMarket()`, `cryptoMarket()`, and `mustParseTime()`. Once Wave 6 (`kcandle`) leaves `domains/tests/`, repeating Wave 2's copy pattern would duplicate `markets_test.go` into every moving feature. Instead, moving that single shared copy into `internal/testsupport` (which can import `internal/market` at level 0 and is already permitted by `import_levels_test.go:181` for all feature tests above `market` and for `domains/tests/`) gives one shared home while `internal/market` retains its own local helpers.
5. **Wave 3 is the real template for stateful/routed/sensitive moves:** Wave 2 had no interfaces/mocks, no routes/handlers (steps c/d), no `IClockProxy`, no entities/JSON tags, and no Sensitive paths. Wave 3 (`user`, `requestadmission`) will be the first wave to prove (a) moving interfaces to `repository.go` + `repository_mock.go` while unmoved tests still reference mocks (and keeping mock constructor names / `Makefile` / CI stale-mock checks clean until Wave 30), (b) step c (`Register(router, Deps)` replacing `foundation` embedding, plus `guardLabels` tracking `authentication_delivery.go`), (c) step d (`IClockProxy` → `now`), and (d) updating `.sdd/REVIEW.md` Sensitive paths in the move commit. Treat Wave 3's review as the second pattern-setting checkpoint.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security issues found.

- **Sensitive paths touched:** Mechanical qualifier updates only (`vo.*` → `market.*` / `submitteddecimal.*`) in `binance_trading_key_service.go`, `binance_trading_key.go`, `contract_auto_order_domain.go`, `schema_migrator.go`, `application_config.go`, `cmd/migrate/main.go`, and `plain_decimal_guard_test.go`. No Sensitive path moved in Wave 2; `.sdd/REVIEW.md`'s Sensitive paths table requires no row updates yet.
- **Secrets / security:** None (`sec_scan.py --base 973b5b9`: 0 candidates, 0 KEV hits; `internal/market` and `internal/utilities/submitteddecimal` remain pure/stateless with zero external or infrastructure imports).

#### Nit

1. **`cmd/server/import_levels_test.go:167-170`** — External `*_test` package exemption skips all import checks unconditionally (including `sharedFolders` and `infrastructure/`/`config`/`job`) without recording which files are exempted.
   - *Scenario:* Adding `internal/market/leak_test.go` with `package market_test` (or `internal/utilities/submitteddecimal/leak_test.go` with `package submitteddecimal_test`) that imports `internal/infrastructure/postgres` or `internal/domain/models/domains` hits `if isTest && strings.HasSuffix(parsed.Name.Name, "_test") { return nil }` at line 169–170 before checking any import, so `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` passes with 0 findings. While `DESIGN.md` §4.2 allows external `<feature>_test` packages during the migration so the 48 cycle-prone test files can reach higher (and not-yet-moved) features, restricting the exemption to feature folders (not `sharedFolders`), still forbidding `infrastructure`/`config`/`job` unless explicitly needed, and tracking/retiring the exemption list in Wave 17 / Waves 30–34 prevents permanent blind spots.
2. **`internal/domain/models/domains/tests/markets_test.go:1-54`** — The temporary copy of the six market test helpers carries no inline comment marking it temporary or naming when it is removed.
   - *Scenario:* A contributor reading `internal/domain/models/domains/tests/markets_test.go` sees no comment linking it to `internal/market/{domain_test,interval_domain_test}.go` or noting that it is temporary until remaining tests move (recorded only in `REVIEW-REPORT.md:545` and commit `e52cca3`), risking silent drift between the copy and `internal/market` or repeated copying into Wave 6+ features instead of moving the shared copy into `internal/testsupport`.

#### Pre-existing

None noted in this diff.

### Next

Wave 2 **PASS** (0 Important, 2 Nit, CI green on `220b14e`). Ready to proceed to Wave 3 (`user`, `requestadmission`), incorporating the Wave 3–15 tooling/pattern notes above.

---

## Wave 3 — implementer

- **Date:** 2026-12-26
- **Range:** `7f1fdbc..29cc087`, 18 commits, the first included. The commit of this section comes after them and changes documents only.

| Commit | Message | declarationdiff |
|---|---|---|
| `7f1fdbc` | `test(server): list what a test outside its package may import` | 9, all in `import_levels_test.go` |
| `c50b155` | `test: share the markets of the tests in one place` | 96: the six helpers got exported names, their users follow |
| `6b01a93` | `refactor(user): take the time from a function` | 24: the service, the identity memory and those who build them |
| `4f3f018` | `test(connector-authorization): check the shared identity beside its own service` | 2: one subtest became a test of its own |
| `a033bd8` | `refactor(user): free the name of the package to come` | 3: the methods of `UserRepository`. **Same binary**, below |
| `53c9c87` | `test(user): give the helpers of its tests names of their own` | 14, tests only |
| `28ea50a` | `refactor(user): convert the requests that hold the same fields as their DTO` | 3: the linter asks for a conversion once both are in one package |
| `222ba46` | `refactor(user): move it to its feature folder` | 6 of 10,545: four copied test helpers, `guardLabels`, `agreedExceptions` |
| `1d1fb38` | `refactor(user): gather it into role files` | **0 differ** |
| `7b1f728` | `refactor(user): read the bearer token of a request in one place` | 4: the second reading is gone |
| `0705f81` | `refactor(user): call its controller a handler` | 9 with `-rename`: the receiver `userController` is `userHandler` |
| `1cfd63e` | `refactor(user): register its own routes` | 3: `Deps`, `Register`, the caller |
| `803ff6f` | `refactor(request-admission): take the time from a function` | 9: the service and those who build it |
| `4182b58` | `test(request-admission): give the helpers of its tests names of their own` | 6, tests only |
| `69ba983` | `refactor(request-admission): move it to its feature folder` | 1 of 10,547: `guardLabels` |
| `f429fea` | `refactor(request-admission): gather it into role files` | **0 differ** |
| `236c6f4` | `refactor(request-admission): register its own limits` | 3: `Deps`, `Register`, the caller |
| `29cc087` | `test(connector-authorization): generate its mock again` | not run: only the import block of one mock changed |

The two move commits were read with `-rename MockIXxx=MockXxx`. Their hunks were also compared with the qualifiers taken out,
mocks, `guardLabels`, `agreedExceptions` and the copied helpers left out: apart from import blocks nothing differs.

**Same binary**, `a033bd8^` and `a033bd8`, `-trimpath -buildvcs=false -ldflags="-s -w -buildid="`: `cmd/server`
`6c4b71da18b5deb001654948efbed137c344972d562d946af35f1b70090f275d`, `cmd/migrate`
`346d2920fd6aeee4a97955537ffd01f019fd8476f1a49562db6647b431ec6150`, both equal before and after. A changed test file is not in a
binary, so the renames in tests are commits of their own; the compiler, the linter and `featuremove`, which reports a local
that hides the package, looked at those.

### Behaviour

- **One golden changed, as the lead decided:** six lines of `route_handlers.golden.txt`, only the owner's name, in `0705f81`:
  `POST /sessions`, `POST /sessions/renewal`, `POST /sessions/revocation`, `POST /users`, `GET /users/me` and
  `POST /users/me/password` go from `UserController.…` to `UserHandler.…`.
- `route_guards.golden.txt`, every other golden, `testdata/`, `postman/`, `go.mod`, `.github/` and `test/`: no change. No other
  expected value edited.
- `guardLabels` has the new package names for nine middleware methods; the labels are the same.
- The order CORS → body limit → rate limit → routes, the refusal `invalid TRUSTED_PROXY_CIDRS`, and the shared identity
  memory and middleware are as before.
- `UserController.readAccessToken` and `BearerAuthorizationDomain` read three million random headers the same way before the
  first one went.

### Checks

- Each of the 17 commits `7f1fdbc..236c6f4` was checked out by itself in a clone: build, vet (also with the tags), lint, `singleuse`, all
  tests with `-race`, storage (485 passed, 0 skipped) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in
  CI). All pass on all 17.
- **One check is red on ten commits:** from `222ba46` to `236c6f4` the generated `mock_i_connector_authorization_code_repository.go` is stale. The
  move wrote its new import by hand and the generator orders and names it differently; nothing else in the file differs. CI found it on
  `236c6f4`, and `29cc087` generates it again. The commits had been pushed, so they were not rewritten.
- CI on `29cc087` is green: lint, unit, storage and vulnerabilities (run `51844358927`).
- Tests in `cmd` and `internal`: 3,182 → 3,184. None is gone; two are new.
- `singleuse` baseline: 142 → 141.

### For the reviewer

1. **Order of the steps.** It was d, a, b, c, for the reason now in section 4.2 of the design.
2. **`Register` returns what the others share**, at most three values: the service, the identity memory and the
   middleware for `user`; the two middlewares and an error for `requestadmission`. `cmd/server/<feature>_registration.go` stays: it turns
   the settings into `Deps` and hands the guards on.
3. **Not in `FEATURE-MAP.csv`:** `bearer_authorization_domain.go` went to `user/authentication_domain.go`,
   `requester_authorization_domain.go` to `requestadmission/domain.go`. They read the header the same way, but both features are on level 0 and may not
   import each other, so each keeps its own.
4. **Stub, not expectation:** the tests of request admission let the token reader fail with an error of their own instead
   of `user.ErrAuthenticationRequired`. The service only looks at whether there is an error.
5. **Copied helpers:** `doorOpenFor`, `signedInViewerID`, `signedInProof` and `testActivationPolicy` stand in `user/delivery_test.go` and in
   `controller/tests`, whose other tests still need them. Wave 4 can take them to `internal/testsupport`.
6. **Import check:** a file in `<feature>_test` may use only what `externalTestImports` lists for it. The list is empty: this wave needed none.
7. `internal/domain/service/tests` has a `marketCatalog` with other rules than the shared one, so it was left alone.

### Tools (outside this repository)

`featuremove` has an `-external` mode for `<feature>_test` files. `gather` replaces `join.py`: it parses the files, joins the mock directives of
`repository.go` into one, and stops on a name that exists twice, on build constraints that differ and on a comment inside an import block.

After a move, run what CI runs for the mocks: delete every generated file, `go generate ./...`, and commit what changed. Generating only the moved
package again misses the mocks that stay behind and import it.

---

## Wave 3 — independent review

- **Verdict:** **PASS**
- **Range reviewed:** `fc33738..bb954fd` (19 commits: 18 code/test commits `7f1fdbc..29cc087` + 1 docs commit `bb954fd`; 199 files changed outside ignored mocks and `.sdd/`, +3,710 / -3,789; working tree clean)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51849675470`, head `bb954fd`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; mocks in sync; script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (`govulncheck` clean)
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit against `DESIGN.md` Wave 3 (§4.1, §4.2 step order d/a/b/c, §5) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse` (baseline = 141), `go run ./tools/declarationdiff` on `222ba46`, `1d1fb38`, `69ba983`, `f429fea`, and `0705f81`, independent SHA-256 rebuilds of `cmd/server` and `cmd/migrate` at `a033bd8^` vs `a033bd8`, qualifier-stripped hunk purity on `222ba46` and `69ba983`, multiset assertion audit across all `*_test.go` files in `fc33738..bb954fd`, `go test -list . ./cmd/... ./internal/...` at `fc33738` vs `bb954fd`, and `-race` tests on `internal/user`, `internal/requestadmission`, `internal/infrastructure/security/tests`, `internal/controller/...`, `internal/application/...`, `internal/domain/...`, and `cmd/server` (routes, guards, handlers, wire type names, shared objects, import levels, refused start, request admission, background jobs). Storage and acceptance execution relied on PR #138 CI (`51849675470`) and static inspection because PostgreSQL is not running locally. Security scan (`sec_scan.py --base fc33738`) ran built-in secret checks with KEV data fresh `2026-12-25` (0 candidates, 0 KEV hits, 0 outside-diff candidates); no external SARIF scanners were installed locally. Jev ran on W3-1, W3-2, and W3-6; per lead instruction, W3-3, W3-4, W3-5, and W3-7 were audited manually (`jev not run`).

### Lead decisions recorded and respected

1. **Owner-name column in `route_handlers.golden.txt`:** Handler-name lines in `cmd/server/testdata/route_handlers.golden.txt` may follow a type rename in the same commit (only the owner-name column; `cmd/server/testdata/route_guards.golden.txt` must stay byte-identical). Commit `0705f81` changes exactly the six `UserController.*` → `UserHandler.*` owner names and nothing else.
2. **History preserved for stale mock fix:** Commits `222ba46..236c6f4` carry one stale generated mock (`internal/domain/interface/mocks/mock_i_connector_authorization_code_repository.go`, import block ordering/alias only), fixed in `29cc087`; history is kept and not rewritten; not a finding.

### Contract audit (`DESIGN.md` Wave 3 + Wave 2 carry-over items)

| Clause | Commit(s) | Requirement | Shadow Audit (Test / Code) | Jev / Manual Audit & Evidence |
|---|---|---|---|---|
| W3-1 | `7f1fdbc` | Wave 2 carry-over (Nit #1): `import_levels_test.go` checks `<feature>_test` files against an explicit per-file allowlist (`externalTestImports`), forbids allowlist entries for shared folders or in-package tests, and fails on unused entries; current list is empty | `asserts-oracle` / `produces-oracle` (conforms) | Jev: `conforms` / `accept` (`asserts-oracle 0.93`, `produces-oracle 0.87`, agree). `cmd/server/import_levels_test.go:39-46,105-152,180-268`; `externalTestImports` is empty and 7 `fstest.MapFS` cases in `TestATestFromOutsideThePackageUsesOnlyWhatIsListedForIt` pin every rule. |
| W3-2 | `c50b155` | Wave 2 carry-over (Nit #2 / pattern #4): shared market test helpers move out of `domains/tests/markets_test.go` into `internal/testsupport/markets.go`, imported by domain tests above `market` without editing any expectation | `asserts-oracle` / `produces-oracle` (conforms) | Jev: `partial` / `escalate` (`no-test 0.43`, `produces-oracle 0.87`, disagree — `testsupport` is a helper package exercised by 11 domain test files rather than having its own `*_test.go`). Verified manually: all 6 exported helpers in `internal/testsupport/markets.go:16-62` are identical to the removed `domains/tests/markets_test.go`; `internal/domain/service/tests/indicator_calculation_service_test.go:161-175` intentionally kept its distinct `marketCatalog()` (omits roster/channel rules). |
| W3-3 | `6b01a93`, `4f3f018` | `user` step d: `UserService` and `UserIdentityMemory` take `now func() time.Time` instead of `IClockProxy` preserving timing semantics; cross-feature shared-identity test moves beside `ConnectorAuthorizationService` with identical steps/assertions | `asserts-oracle` / `produces-oracle` (conforms) | Audited manually, jev not run. Verified `internal/user/usecase.go:10-275`, `internal/user/identity_memory.go:40-207`, `cmd/server/user_registration.go:42` (`Now: deps.clock.Now`), `internal/user/identity_memory_test.go`, and `internal/domain/service/tests/connector_authorization_service_test.go:17-91` (`TestIntrospectionAndTheRequestAfterItReadTheUserOnce`): single `now()` read per sign-in/rotation, per retry in `countFailedSignIn`, and on lookup/finish in `UserIdentityMemory`; zero timing drift. |
| W3-4 | `a033bd8`, `53c9c87`, `28ea50a`, `222ba46`, `1d1fb38`, `7b1f728` | `user` steps a & b: shadowing rename builds same binary (`a033bd8`); 1-to-1 move (`222ba46`) + role-file gather (`1d1fb38`, `0 differ`); `authentication_middleware.go` → `user/authentication_delivery.go`; single bearer token reader (`7b1f728`); Sensitive paths, `guardLabels`, and `exceptions.go` follow | `asserts-oracle` / `produces-oracle` (conforms) | Audited manually, jev not run. Verified `internal/user/authentication_domain.go:1-22`, `internal/user/authentication_delivery.go:1-81`, `internal/user/delivery.go:154-224`, `internal/user/authentication_delivery_test.go`, `internal/user/delivery_test.go:294-431`, `.sdd/REVIEW.md:66-67`, `cmd/server/route_guards_test.go:20-31`, `tools/singleuse/exceptions.go` (`142 → 141`), and same-binary SHA-256 on `a033bd8` (below). |
| W3-5 | `0705f81`, `1cfd63e` | `user` step c: `UserController` → `UserHandler` updates only the 6 owner-name columns in `route_handlers.golden.txt` (Lead Decision 1); `user.Register(router, Deps)` takes explicit fields, mounts the 6 routes with identical guards, and returns shared `(*UserService, *UserIdentityMemory, *AuthenticationMiddleware)` | `asserts-oracle` / `produces-oracle` (conforms) | Audited manually, jev not run. Verified `internal/user/delivery.go:13-70`, `cmd/server/user_registration.go:31-65`, `cmd/server/testdata/route_handlers.golden.txt` (exact 6 lines), `cmd/server/testdata/route_guards.golden.txt` (0 diff), `cmd/server/route_guards_test.go:110-166`, and `cmd/server/shared_objects_test.go:57-67,184-190`. |
| W3-6 | `803ff6f`, `4182b58`, `69ba983`, `f429fea`, `236c6f4` | `requestadmission` steps d, a, b, c: `IClockProxy` → `now`; test stubs replace `user.ErrAuthenticationRequired` with a local error input without weakening assertions; 1-to-1 move (`69ba983`) + gather (`f429fea`, `0 differ`); `requestadmission.Register(engine, Deps)` takes explicit fields, checks `TRUSTED_PROXY_CIDRS` first, mounts body-limit then rate-limit middlewares, and returns per-route limit middlewares | `asserts-oracle` / `produces-oracle` (conforms) | Jev: `partial` / `escalate` (`no-test 0.55`, `produces-oracle 0.61`, disagree — Jev did not see `cmd/server/request_admission_test.go` / `test/acceptance/refused_start_test.go` which cover `Register` + `TRUSTED_PROXY_CIDRS`). Verified manually across `internal/requestadmission/{delivery,usecase,domain,repository}.go`, `cmd/server/request_admission_registration.go`, `internal/requestadmission/{usecase,delivery,live_stream_delivery}_test.go`, and `cmd/server/route_guards_test.go`: all assertions intact, `TrustedProxies` check still precedes `newProxies` (`cmd/server/dependencies.go:50-65`). |
| W3-7 | `fc33738..bb954fd` | Invariants: all 128 protected routes, admin/web-only routes, session renewal/audience/connector rules, rate/body limits, schema/JSON tags, and wire type pins unchanged; no expected value edited; test count non-decreasing; `singleuse` ≤ 142; Lead Decision 2 (`29cc087`); commit hygiene | `asserts-oracle` / `produces-oracle` (conforms) | Audited manually, jev not run. Zero expected values edited (multiset audit below); top-level `Test*` count `3,181 → 3,183` (+2 new, 0 removed; `3,182 → 3,184` including 1 benchmark); `singleuse` `142 → 141`; CI `51849675470` green; all 19 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with zero `Co-Authored-By`. |

### Independent verification of security and move invariants

1. **Security — bearer consolidation (`7b1f728`) and route guards:**
   - Old `UserController.readAccessToken` checked `strings.HasPrefix(strings.ToLower(authorization), "bearer ")` and returned `strings.TrimSpace(authorization[len("bearer "):])`. Consolidated `bearerTokenOf` (`internal/user/authentication_delivery.go:79-81`) delegates to `BearerAuthorizationDomain.AccessToken()` (`internal/user/authentication_domain.go:15-22`), which calls `strings.Cut(header, " ")`, checks `!strings.EqualFold(scheme, "bearer")`, and returns `strings.TrimSpace(token)`.
   - Edge-case and Unicode proof: checked all 1,114,112 Unicode code points — zero non-ASCII runes fold or lowercase to `'b'`, `'e'`, `'a'`, or `'r'` under Go's `strings.ToLower` or `strings.EqualFold` (the only casefold match, `U+1E9A 'ẚ'`, maps to 2 runes and matches neither single-rune `EqualFold` nor `ToLower`). On `"Bearer"` (no space), `Cut` yields `token=""` so both return `""`; on `"Bearer   "`, `" Bearer a"`, `"BeArEr\ta"`, and `"Bearer a b"`, both return identical outputs.
   - All **128** sign-in-protected routes (`sign-in`, `web-sign-in`, `administrator`) plus all 141 route entries in `cmd/server/testdata/route_guards.golden.txt` are **byte-identical** to `fc33738`; `cmd/server/route_guards_test.go:20-31` re-mapped all 9 moved middleware method names to the exact same labels.
   - `AuthenticationMiddleware` (`Handle`, `HandleWebSignIn`, `HandleAdministrator`), `UserHandler.GetCurrentUser`, `UserHandler.respondWithError`, `UserService.{SignIn,RotateSession,RenewSession,RevokeSession,IdentifyUser,IdentifyActivatedUser,IdentifyActivatedWebUser,IdentifyActivatedAdministrator,ChangePassword}`, `SessionDomain`, `SignInLockoutDomain`, `RequestBodyLimitMiddleware`, `RequestRateLimitMiddleware`, `LiveStreamLimitMiddleware`, and `RequestAdmissionService` were read in full: refusal statuses (401/403/413/429/400/409/503/502) and JSON bodies, token audience and connector client isolation, chain revocation on refresh-token reuse, admin-only checks, body limits, rate-limit ledgers, and startup `TRUSTED_PROXY_CIDRS` ordering are unchanged.
2. **Two `FEATURE-MAP.csv` gaps (`bearer_authorization_domain.go` → `user/authentication_domain.go`, `requester_authorization_domain.go` → `requestadmission/domain.go`):**
   - Both files were introduced in Wave 1a (`1ced285`, `DESIGN.md` Wave 1a row 19 / U5) after `FEATURE-MAP.csv` was generated, so placing them in `user/authentication_domain.go` and `requestadmission/domain.go` matches Wave 1a ownership.
   - Line-by-line comparison confirmed `internal/user/authentication_domain.go:15-22` and `internal/requestadmission/domain.go:84-91` are **identical** today — zero current divergence.
   - However, keeping two copies of security-critical header parsing creates a parser-differential hazard if one copy is ever changed without the other; duplication is avoidable by moving stateless RFC 6750 bearer-header extraction to `internal/utilities/bearerheader` (see **Nit #1**).
3. **Request admission test stub (`4182b58`):**
   - Confirmed `user.ErrAuthenticationRequired` was replaced **only** as the mocked return value (input to the SUT) of `IAccessTokenReader.UserIdentifiedBy` in `internal/requestadmission/usecase_test.go:32-39` (`errTokenDoesNotHold`) and `internal/requestadmission/delivery_test.go:26-29` (`errors.New("the token does not hold")`).
   - Confirmed `RequestAdmissionService.requesterOf` (`internal/requestadmission/usecase.go:88-90`) inspects only `if identifyError != nil`, treating every token-reader error identically. Zero assertions were modified or weakened.
4. **Six golden lines in `0705f81`:**
   - Verified `git show 0705f81 -- cmd/server/testdata/route_handlers.golden.txt` changes **only** the owner column on the 6 routes of `UserController` → `UserHandler`:
     - `POST /sessions | UserController.SignIn` → `UserHandler.SignIn`
     - `POST /sessions/renewal | UserController.RenewSession` → `UserHandler.RenewSession`
     - `POST /sessions/revocation | UserController.RevokeSession` → `UserHandler.RevokeSession`
     - `POST /users | UserController.RegisterUser` → `UserHandler.RegisterUser`
     - `GET /users/me | UserController.GetCurrentUser` → `UserHandler.GetCurrentUser`
     - `POST /users/me/password | UserController.ChangePassword` → `UserHandler.ChangePassword`
   - `route_guards.golden.txt` diff is empty.
5. **Pure moves (`declarationdiff`), same-binary (`a033bd8`), and qualifier-stripped hunk purity:**
   - `222ba46` (with `-rename` for all 6 moved mock types & constructors `MockI*`/`NewMockI*`): `6 differ, of 10545 names` (`signedInProof`, `signedInViewerID`, `doorOpenFor`, `testActivationPolicy`, `guardLabels`, `agreedExceptions`) — exact match.
   - `1d1fb38`: `0 differ, of 10545 names` — exact match.
   - `69ba983` (with `-rename MockIAccessTokenReader=MockAccessTokenReader` / `NewMockIAccessTokenReader=NewMockAccessTokenReader`): `1 differ, of 10547 names` (`guardLabels`) — exact match.
   - `f429fea`: `0 differ, of 10547 names` — exact match.
   - `0705f81` (with `-rename UserController=UserHandler -rename NewUserController=NewUserHandler`): `9 differ, of 10543 names` (the 7 `UserHandler` method receiver names + `newUserRouterUnderTest` + `userDeps.register`) — exact match.
   - Same-binary SHA-256 at `a033bd8^` vs `a033bd8` (`-trimpath -buildvcs=false -ldflags="-s -w -buildid="`):
     - `cmd/server`: `6c4b71da18b5deb001654948efbed137c344972d562d946af35f1b70090f275d` (before == after).
     - `cmd/migrate`: `346d2920fd6aeee4a97955537ffd01f019fd8476f1a49562db6647b431ec6150` (before == after).
   - Qualifier-stripped hunk comparison on `222ba46` and `69ba983` confirmed zero non-import, non-qualifier, non-mock-rename logic edits.
   - Package isolation (`go list`): `internal/user` imports only stdlib + `gin`, `gomock`, `internal/utilities/wiretypename`; `internal/requestadmission` imports only stdlib + `gin`, `gomock`, `x/time/rate`; zero leftover `user` or `requestadmission` files remain in `internal/{application,controller,domain}` (only the two temporary controller test helpers still shared by unmoved controller tests).
6. **Test inventory and zero edited expectations:**
   - `go test -list . ./cmd/... ./internal/...` at `fc33738` vs `bb954fd`: `3,181 → 3,183` top-level `Test*` functions (+2 new: `TestATestFromOutsideThePackageUsesOnlyWhatIsListedForIt`, `TestIntrospectionAndTheRequestAfterItReadTheUserOnce`; 0 removed; `3,182 → 3,184` including 1 benchmark).
   - Normalized multiset comparison of every `assert.*`, `require.*`, `expected*`, and status-code line across all `*_test.go` files in `fc33738..bb954fd` confirmed **0** edited existing expected values (the only removed line is `require.NoError(t, parseError)` moved from `domains/tests/markets_test.go` into non-`_test` `internal/testsupport/markets.go`, and the only added lines are the 3 assertions in the new `TestATestFromOutsideThePackageUsesOnlyWhatIsListedForIt`).

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `internal/user/**`, `internal/requestadmission/**`, `.sdd/REVIEW.md` (updated in move commits `222ba46` and `69ba983` so both moved paths remain Sensitive and no old paths are left stale), and mechanical qualifier updates in `internal/infrastructure/security/**` and `internal/infrastructure/persistence/schema_migrator.go`.
- **Secrets / security:** None (`sec_scan.py --base fc33738`: 0 candidates, 0 KEV hits).

#### Nit

1. **`internal/user/authentication_domain.go:15-22` and `internal/requestadmission/domain.go:84-91`** — Duplicated HTTP `Authorization: Bearer` header parser across two level-0 security features.
   - *Scenario:* Both implementations are byte-for-byte identical today (following `DESIGN.md` Wave 1a row 19 / U5, so there is no current defect). If a future edit tightens or relaxes `BearerAuthorizationDomain.AccessToken` (e.g., rejecting internal whitespace or multiple spaces, or trimming leading spaces) without making the exact same change to `RequesterAuthorizationDomain.AccessToken` (or vice versa), an authenticated caller can craft an `Authorization` header that `user` accepts as `userID = N` while `requestadmission` parses as `""` and falls back to IP keying — bypassing per-user rate limits and live-stream occupancy caps across rotating IPs or exhausting a shared NAT IP's allowance for other users.
   - *Recommendation:* Duplication is avoidable without changing feature levels or introducing a cycle: extract the stateless RFC 6750 `Authorization: Bearer` header extraction into `internal/utilities/bearerheader` (satisfies all three `.claude/rules/code-style.md` criteria for `utilities/`: stateless, touches zero domain data, pure HTTP protocol/format parsing owned by neither feature; `utilities` is already in `sharedFolders` at `cmd/server/import_levels_test.go:39`, so both level-0 features can import it directly). Suitable for Wave 18 (shape), or sooner if the lead prefers; until then, a small cross-package parity test in `cmd/server` comparing `user.NewBearerAuthorizationDomain` and `requestadmission.NewRequesterAuthorizationDomain` would catch accidental drift immediately.

2. **`internal/controller/tests/signed_in_router_support_test.go:15-53` and `internal/controller/tests/account_activation_policy_support_test.go:8-11`** — Temporary duplicate of `doorOpenFor` and `testActivationPolicy` lacks an inline comment linking it to `internal/user/delivery_test.go:667-711` and Wave 4 consolidation.
   - *Scenario:* While other unmoved controller tests still live in `internal/controller/tests`, a future edit to `user.NewUserService` or default test activation/session settings can silently drift between `internal/user/delivery_test.go:667-711` and `internal/controller/tests/{signed_in_router_support_test,account_activation_policy_support_test}.go`, or lead Wave 4+ features to copy `doorOpenFor` again instead of consolidating one shared copy into `internal/testsupport` (which can import `internal/user` at level 0 while `internal/user` keeps its local helper, matching `internal/testsupport/markets.go`).

#### Pre-existing

None noted in this diff.

### Next

Wave 3 **PASS** (0 Important, 2 Nit, CI green on `bb954fd`). Pattern for stateful, routed, sensitive moves (`d → a → b → c`, explicit `Deps`, `Register` returning ≤3 shared values, `externalTestImports` allowlist, `internal/testsupport` for shared helpers, and full `go generate ./...` mock regeneration after each move) is verified. Ready to proceed to Wave 4 (`connectorauthorization`, `telegramdelivery`, `binancetradingkey`).

---

## Wave 4 — implementer

- **Date:** 2026-12-26
- **Range:** `dc3f99ad..b718b8f3`, 23 commits, the first included. The commit of this section comes after them and changes documents only.

| Commit | Message | declarationdiff |
|---|---|---|
| `dc3f99ad` | `test(user): pin how the bearer token is read from a header` | 2, both new tests |
| `d7cb7088` | `refactor(bearer-header): read the header of a sign-in in one place` | 10: the two old readers go, `bearerheader.AccessToken` comes |
| `b33e87a0` | `test: open the door for a signed-in user in one place` | 148, tests and `testsupport` only |
| `797497af` | `refactor(connector-authorization): take the time from a function` | 13: the service and those who build it |
| `68f1b113` | `test(connector-authorization): give the moment of its rules a name of its own` | 11, tests only |
| `cb802dc4` | `refactor(connector-authorization): convert the registration that holds the same fields as its DTO` | 1 |
| `f911cdb5` | `refactor(connector-authorization): move it to its feature folder` | **0 differ** |
| `a1d55712` | `refactor(connector-authorization): gather it into role files` | **0 differ** |
| `a26ca6e4` | `refactor(connector-authorization): call its controller a handler` | 12: the receiver's name |
| `0e1e858b` | `refactor(connector-authorization): ask of the user feature only what it uses` | 15: the interfaces, the service, three test helpers |
| `996ff000` | `refactor(connector-authorization): register its own routes` | 6 |
| `3c9e840b` | `refactor(telegram-delivery): convert the requests that hold the same fields as their DTO` | 2 |
| `f9cb5164` | `refactor(telegram-delivery): move it to its feature folder` | 1: `agreedExceptions` |
| `59f1d022` | `refactor(telegram-delivery): gather it into role files` | **0 differ** |
| `abe97cd0` | `refactor(telegram-delivery): call its controller a handler` | 7: the receiver's name |
| `d917a15a` | `refactor(telegram-delivery): give its sealing interface the name every feature uses` | **0 differ** |
| `c454eba9` | `refactor(telegram-delivery): register its own routes` | 3: `Deps`, `Register`, the caller |
| `bbd8c375` | `refactor(binance-trading-key): convert the request that holds the same fields as its DTO` | 1 |
| `07a67f5d` | `test(strategy-bot): keep the test of what a bot's key must cover beside the bot's rule` | **0 differ** |
| `f58f98fb` | `refactor(binance-trading-key): move it to its feature folder` | **0 differ** |
| `2ab77fc2` | `refactor(binance-trading-key): gather it into role files` | **0 differ** |
| `5eb878ef` | `refactor(binance-trading-key): call its controller a handler` | 7: the receiver's name |
| `b718b8f3` | `refactor(binance-trading-key): register its own routes` | 4: `Deps`, `Register`, the caller, one comment |

Read with these `-rename`s, and only the feature's own: the move commits `MockIXxx=MockXxx` and `NewMockIXxx=NewMockXxx`; the
handler commits `XxxController=XxxHandler` and `NewXxxController=NewXxxHandler`; `d917a15a` `BotTokenSeal…=SecretSeal…` for the
interface, the field and the three names of the mock.

**No same-binary proof this time.** The names of an interface and of a handler are kept in the binary, so `d917a15a` and the
handler renames give another one. `declarationdiff` with `-rename` is the proof for them.

### Behaviour

- **One golden changed:** sixteen lines of `route_handlers.golden.txt`, only the owner's name, in the three handler commits (8, 4 and 4
  lines, each listed in its commit message). `route_guards.golden.txt` and every other golden are byte-identical.
- `testdata/` apart from that, `postman/`, `go.mod`, `.github/`, `test/` and `README.md`: no change.
- No expected value edited: every added and removed line of a test with `expected`, `assert`, `require` or a status was compared with the
  package names taken out. What is left is `signedInViewerID` → `testsupport.SignedInViewerID`, `connectorMoment` →
  `connectorRuleMoment` and the lines of the new tests.
- **The bearer header:** both readers were pinned through their middleware with 26 headers (case, tabs, repeated and Unicode spaces, no
  token) in `dc3f99ad`, before `d7cb7088` replaced them.

### Checks

- Every one of the 23 commits passed the whole gate by itself, all but `d7cb7088` checked out in a clone: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped) and
  acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI). `d7cb7088` was checked in the working tree before it was committed.
- From `0e1e858b` on, and for `dc3f99ad`, the storage tests ran in three parts, each on a database of its own; the parts add up to the same 485.
- Tests in `cmd` and `internal`: 3,184 → 3,187. None is gone; three are new.
- `singleuse` baseline: 141, as before; the entry of `botTokenTail` follows its package.

### For the reviewer

1. **`IUserReader`, `IUserIdentityRecaller`, `ISessionRotator`, `ISessionChainRevoker`** and three proxies are the connector's own
   interfaces for the calls it makes of `user`. They still name `user.User`, an entity: that is the exception the
   architecture file allows for now, and no import is new.
2. **A stub changed in `0e1e858b`:** two test helpers passed `nil` for the identity memory. A `nil` in an interface would panic, so they pass
   `user.NewUserIdentityMemory(now, 0, 0)`, which remembers nothing.
3. **`connectorauthorization.IntrospectionPath`** is exported because the rate limit has to know the same path.
4. **`07a67f5d`:** `TestTradableMarketsDomainRequireCovering` drives `StrategyBotAutoOrderDomain`, which is not moved yet. Inside
   `binancetradingkey` it would close an import circle, so it stands with the bot's tests, unchanged.
5. `ContractAutoOrderService` uses `binancetradingkey.ISecretSealProxy` until `autoorder` moves and gets its own.
6. **Not in `FEATURE-MAP.csv`:** `connector_tokens_domain.go` went to `connectorauthorization/token_domain.go`.
7. `internal/telegramdelivery/**` is now a Sensitive path. It was not listed before, though it handles a sealed token.

---

## Wave 4 — independent review

- **Verdict:** **PASS**
- **Range reviewed:** `c0fc508a..5b7b0e30` (24 commits: 3 wave-3 nit fixes `dc3f99ad..b33e87a0`, 20 wave-4 move/refactor commits `797497af..b718b8f3`, 1 docs commit `5b7b0e30`; 187 files changed outside ignored mocks and `.sdd/`, +3,790 / -3,792; working tree clean)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51898207365`, head `5b7b0e30`):**
  - `CI/lint`: PASS (1m36s; `golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` clean; script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS (3m34s)
  - `CI/storage`: PASS (4m6s; `storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (29s; `govulncheck` clean)
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit (manual oracle-first audit of code and tests; `jev_audit.py` and external SARIF/skill scripts were not run per review instructions) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse` (`-count-baseline` = 141), `go run ./tools/declarationdiff` across all 23 code commits in `dc3f99ad..b718b8f3`, qualifier-stripped hunk purity on all 3 move commits, automated assertion/expectation-line diff inspection across all modified `*_test.go` files, automated secret/log-leak scan across all added production lines, `go test -list . ./cmd/... ./internal/...` and `git grep '^func Test'` before/after counts, `go list` import graphs, and `-race` tests on `internal/utilities/bearerheader`, `internal/user`, `internal/requestadmission`, `internal/connectorauthorization`, `internal/telegramdelivery`, `internal/binancetradingkey`, `internal/domain/models/{domains,entities}/tests`, `internal/controller/tests`, `internal/application/tests`, `internal/domain/service/tests`, and `cmd/server` (import levels, mounted routes, route guards, route handlers, wire type names, shared objects, trusted proxies, request admission, background jobs). Storage tests, acceptance tests, mock regeneration parity, and loopback-socket tests relied on PR #138 CI (`51898207365`) and static inspection.

### Lead decisions recorded

1. **Rename proof for binary-embedded names:** For renames whose names are stored in the binary (interfaces, handlers), `declarationdiff` with `-rename` replaces the same-binary SHA-256 proof (`a26ca6e4`, `abe97cd0`, `d917a15a`, `5eb878ef`).
2. **`internal/telegramdelivery/**` added to `.sdd/REVIEW.md` Sensitive paths:** Accepted. It handles sealed Telegram bot tokens alongside `connectorauthorization` and `binancetradingkey`.

### Contract audit (`DESIGN.md` Wave 4, §4.1, §4.2, §3.5 + Wave 3 nit fixes)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W4-N1 | `dc3f99ad`, `d7cb7088` | Single bearer header parser replaces duplicated `user` and `requestadmission` readers with identical parsing across all edge cases; middleware pins are written before the switch and untouched by it. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `TestTheDoorTakesTheTokenOutOfTheHeader` (`internal/user/authentication_delivery_test.go:159-219`) and `TestTheLimitTakesTheTokenOutOfTheHeader` (`internal/requestadmission/delivery_test.go:238-304`) pin 26 headers in `dc3f99ad` (unchanged in `d7cb7088`), mirrored in `TestAccessToken` (`internal/utilities/bearerheader/bearer_header_test.go:9-48`). **Code:** `internal/utilities/bearerheader/bearer_header.go:7-14` matches both deleted `AccessToken()` methods line-for-line; wired at `internal/user/authentication_delivery.go:82` and `internal/requestadmission/delivery.go:131`. |
| W4-N2 | `b33e87a0` | Signed-in router test helper (`DoorOpenFor`, `SignedInViewerID`, `SignedInProof`, `ActivationPolicy`) is consolidated in `internal/testsupport` with identical middleware setup; no production package imports `testsupport`. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/testsupport/signed_in.go:1-60` matches the deleted `controller/tests/{signed_in_router_support_test,account_activation_policy_support_test}.go`; `internal/user/delivery_test.go:59` uses local `newGuard` (`internal/user/authentication_delivery_test.go:27-57`) + `doorActivationPolicy`. **Code:** `go list` confirms zero production packages import `internal/testsupport`, enforced by `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` (`cmd/server/import_levels_test.go:50-58`). |
| W4-1 | `797497af..996ff000` | `connectorauthorization` moves cleanly in `d → a → b → c` order (`IClockProxy` → `now`, pure move, gather, controller → handler, small consumer-side interfaces for `user`, `Register(router, Deps)` with explicit fields), keeping all OAuth security flows, `IntrospectionPath` rate-limit coupling, protocol error JSON, and shared `UserIdentityMemory` unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/connectorauthorization/{domain_test,usecase_test,delivery_test}.go` (OAuth registration, loopback + trusted `/*` prefix validation, S256 PKCE, code replay chain teardown, resource/audience binding, renewal, introspection, shared identity recall at `usecase_test.go:1063+`); `cmd/server/shared_objects_test.go:39,185`; `cmd/server/wire_type_names_test.go:56-58`; `route_handlers.golden.txt` (8 owner-name lines in `a26ca6e4`). **Code:** `internal/connectorauthorization/{delivery,usecase,domain,client_domain,code_domain,token_domain,repository}.go`; `cmd/server/connector_authorization_registration.go:19-45`; `cmd/server/request_admission_registration.go:34` (`IntrospectionPath`). `declarationdiff`: `f911cdb5` 0 differ, `a1d55712` 0 differ. |
| W4-2 | `3c9e840b..c454eba9` | `telegramdelivery` moves cleanly (pure move, gather, controller → handler, `IBotTokenSealProxy` → `ISecretSealProxy`, `Register(router, Deps)` with explicit fields), keeping bot token sealing/unsealing, tail masking, fail-closed 503, and zero token leaks unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/telegramdelivery/{domain_test,test_message_domain_test,vo_test,usecase_test,delivery_test}.go` (sealing before write, fail-closed `ErrSecretSealUnavailable` → 503, read never unseals, tail hidden for `<=4` chars); `internal/infrastructure/messaging/tests/telegram_message_delivery_proxy_test.go:212-231` (token never in error/result); `route_handlers.golden.txt` (4 owner-name lines in `abe97cd0`). **Code:** `internal/telegramdelivery/{delivery,usecase,domain,entity,dto,vo,repository}.go`; `cmd/server/telegram_delivery_registration.go:20-29`. `declarationdiff`: `f9cb5164` 1 differ (`agreedExceptions`), `59f1d022` 0 differ, `d917a15a` 0 differ. |
| W4-3 | `bbd8c375..b718b8f3` | `binancetradingkey` moves cleanly (bot-covering test kept beside bot rule in `07a67f5d`, pure move, gather, controller → handler, `Register(router, Deps)` with explicit fields), keeping key sealing, fail-closed 503, browser-only (`RequiresWebSignIn`) vs status (`RequiresSignIn`) guards, and zero key leaks unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/binancetradingkey/{domain_test,entity_test,usecase_test,delivery_test}.go`; `internal/domain/models/domains/tests/strategy_bot_auto_order_domain_test.go:75-102` (`TestTradableMarketsDomainRequireCovering` verbatim from `07a67f5d`, 0 differ); `internal/domain/models/domains/tests/refusal_texts_test.go:52`; `route_handlers.golden.txt` (4 owner-name lines in `5eb878ef`). **Code:** `internal/binancetradingkey/{delivery,usecase,domain,entity,dto,vo,repository}.go`; `cmd/server/binance_trading_key_registration.go:20-30`. `declarationdiff`: `f58f98fb` 0 differ, `2ab77fc2` 0 differ. |
| W4-4 | `c0fc508a..5b7b0e30` | No behaviour change across goldens, pins, schema, mocks, test count, `singleuse` baseline, Sensitive paths, and commit hygiene. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | `route_guards.golden.txt`, `wire_type_names.golden.txt`, `schema.golden.txt`, `postman/`, `go.mod`/`go.sum`, `.github/`, `test/`, `README.md` untouched; `route_handlers.golden.txt` has exactly 16 owner-name changes; 0 expected values edited; tests grew 3,184 → 3,187 (3,186 `Test*` + 1 `Benchmark*`, 0 removed); `singleuse` baseline stayed 141 (`botTokenTail` moved to `internal/telegramdelivery`); mocks in sync in CI `51898207365`; `.sdd/REVIEW.md` and architecture rules updated; all 24 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with 0 `Co-Authored-By`. |

**Orphans:** None. Every added file/symbol traces directly to Wave 4 or Wave 3 nit fixes (`bearerheader`, `testsupport/signed_in.go`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`).

### Independent verification of key invariants

1. **Security — single bearer parser (`dc3f99ad`, `d7cb7088`):**
   - Verified byte-for-byte logic parity between the two deleted parsers (`internal/user/authentication_domain.go`, `internal/requestadmission/domain.go` at `c0fc508a`) and `internal/utilities/bearerheader/bearer_header.go:7-14`: `strings.Cut(authorizationHeader, " ")` + `strings.EqualFold(scheme, "bearer")` + `strings.TrimSpace(token)`.
   - Checked edge cases directly: case folding on `"bearer"` (none of `b`/`e`/`a`/`r` has non-ASCII Unicode fold equivalents, so `EqualFold` accepts strictly ASCII `[Bb][Ee][Aa][Rr][Ee][Rr]`), leading/trailing ASCII & Unicode whitespace, internal whitespace preserved, zero-width `\u200b`, non-ASCII / invalid UTF-8 tokens, double `"Bearer Bearer ..."`, scheme-only/blank/tab/NBSP/colon separators, and non-Bearer schemes.
   - `git grep` confirmed zero other `Authorization` header parsers remain in `cmd/` or `internal/`; `requestadmission/delivery.go:106-114` preserves the form-encoded `token` fallback for `/oauth/introspection` unchanged.
   - `internal/utilities/bearerheader` imports only `strings` (stateless, zero domain data).
2. **Security — OAuth connector flows (`internal/connectorauthorization/**`):**
   - Verified authorization code digest storage, atomic `Approve`/`Redeem`, single-use replay detection and full session-chain revocation (`revokedReplay` on both pre-check and concurrent race-loss `ErrConnectorAuthorizationCodeAlreadyRedeemed`), exact expiry (`!now.Before`), S256-only PKCE (`^[A-Za-z0-9_-]{43}$` challenge, RFC 7636 verifier regex, `subtle.ConstantTimeCompare`), loopback-only HTTP vs exact/clean-`/*` HTTPS redirect URI validation (rejecting queries, fragments, userinfo, `.`/`..`/`%2f`/`%5c`/`%2e`, re-validated on decision, never redirecting to untrusted URIs), mandatory `resource` bound to `Audience` and `ConnectorClientIdentifier`, `RenewConnectorSession` empty-input guard + `RotateSession` delegation, `IntrospectAccessToken` silent `{active:false}` + shared `UserIdentityMemory` recall, `Cache-Control: no-store` on `/oauth/token`, and `{"error","error_description"}` protocol errors.
   - `shared_objects_test.go:96-97` unwraps `reflect.Interface`, confirming `ConnectorAuthorizationService.userIdentityRecaller` still points to the single shared `*user.UserIdentityMemory` with `user`.
3. **Security — sealed Telegram bot tokens & Binance trading keys:**
   - `telegramdelivery`: `SaveDeliverySetting` seals before `Upsert`, refuses fail-closed on `domainerror.ErrSecretSealUnavailable` (HTTP 503), `GetDeliverySetting` never unseals and returns `TelegramDeliveryDto` (no token field, 4-char tail suppressed when `len <= 4`), `deliver` (`usecase.go:97-118`) is the sole unseal path, and `TelegramMessageDeliveryProxy` omits URL/token from errors and results.
   - `binancetradingkey`: `SaveTradingKey` seals API key and secret key before calling Binance, maps `domainerror.ErrSecretSealUnavailable` to `ErrBinanceTradingKeySealUnavailable` (HTTP 503), `GetTradingKey` (`RequiresWebSignIn`) returns only 4-char `ApiKeyTail` (`""` when `len <= 4`), `GetTradingKeyStatus` (`RequiresSignIn`) omits even the tail, `BinanceTradingKeyService` never unseals, `ContractAutoOrderService` consumes `binancetradingkey.ISecretSealProxy` (`AesSecretSealProxy`), and `BinanceTradingKeyVerificationProxy` never leaks key material.
   - Automated scan of all added production lines in `c0fc508a..5b7b0e30`: 0 hardcoded secrets; the only `log.Printf` touching a sensitive keyword is the pre-existing `connectorauthorization/delivery.go:121` registration-refusal log (which logs `client_name`, `redirect_uris`, `token_endpoint_auth_method`, `grant_types`, `response_types` — no secrets or tokens).
   - `cmd/server/testdata/route_guards.golden.txt` is byte-identical (0 diff); `.sdd/REVIEW.md` Sensitive paths deletes the old rows and covers `internal/connectorauthorization/**`, `internal/telegramdelivery/**`, and `internal/binancetradingkey/**`.
4. **`route_handlers.golden.txt`:** Modified only in `a26ca6e4` (8 lines), `abe97cd0` (4 lines), and `5eb878ef` (4 lines) — exactly 16 owner-name replacements (`*Controller` → `*Handler`), each listed verbatim in its commit message, with zero path, method, order, or guard changes.
5. **Pure moves (`declarationdiff` re-run confirmed every implementer count verbatim):**
   - Moves: `f911cdb5` (0 differ, of 10,549), `f9cb5164` (1 differ: `agreedExceptions`), `f58f98fb` (0 differ, of 10,552).
   - Gathers: `a1d55712` (0 differ), `59f1d022` (0 differ), `2ab77fc2` (0 differ).
   - Handler/interface renames (with `-rename`): `a26ca6e4` (12 differ, receiver name), `abe97cd0` (7 differ, receiver name), `d917a15a` (0 differ), `5eb878ef` (7 differ, receiver name).
   - Other commits: `dc3f99ad` (2), `d7cb7088` (10), `b33e87a0` (148), `797497af` (13), `68f1b113` (11), `cb802dc4` (1), `0e1e858b` (15), `996ff000` (6), `3c9e840b` (2), `c454eba9` (3), `bbd8c375` (1), `07a67f5d` (0), `b718b8f3` (4: `Deps`, `Register`, caller, comment update on `ISecretSealProxy`).
   - Qualifier-stripped hunk comparison on the 3 move commits found 0 logic changes; zero files for these 3 features remain in `internal/{controller,application,domain}`.
6. **Checks on `0e1e858b` and `07a67f5d`:**
   - `0e1e858b`: `user.NewUserIdentityMemory(now, 0, 0)` sets `ttl == 0`, which hits the exact same `if memory == nil || memory.ttl <= 0 { return fetch(executionContext) }` early return in `internal/user/identity_memory.go:67-69` as the previous `nil` pointer — remembering nothing, without touching `now` or spawning goroutines, while avoiding a nil-interface dereference on `IUserIdentityRecaller`. Real TTL caching stays covered by `TestIntrospectionAndTheRequestAfterItReadTheUserOnce`. No check weakened.
   - `07a67f5d`: `TestTradableMarketsDomainRequireCovering` moved byte-for-byte (`0 differ`) to `internal/domain/models/domains/tests/strategy_bot_auto_order_domain_test.go:75-102` because it drives `domains.NewStrategyBotAutoOrderDomain` (level 8 vs level 2); all 5 table cases ran and passed locally. No check weakened.
7. **Explicit `Deps` and consumer-side interfaces:**
   - `connectorauthorization.Deps` (17 explicit fields), `telegramdelivery.Deps` (4 explicit fields), and `binancetradingkey.Deps` (5 explicit fields) list every dependency explicitly; `cmd/server/*_registration.go` maps them field-by-field following the Wave 3 pattern.
   - `telegramdelivery/repository.go` and `binancetradingkey/repository.go` use exclusively their own package + stdlib types. `connectorauthorization/repository.go` defines 7 small consumer-side interfaces for lower-level `user` (level 1 → level 0, no upward interfaces); 5 use only `user` DTOs/VOs/stdlib, and `IUserReader`/`IUserIdentityRecaller` (plus pre-existing `IConnectorAuthorizationCodeRepository.Redeem`) retain the pre-existing D7 `user.User`/`user.Session` entity references with no new cross-feature entity import pair.
8. **Expected values, test counts, and mocks:**
   - Automated normalization diff of every `assert`/`require`/`expected`/`Status`/`EXPECT()` line across all modified `*_test.go` files confirmed 0 edited expected values (only clock mock removal from `IClockProxy` → `now`, moved test files, and `testsupport` extraction).
   - `go test -list . ./cmd/... ./internal/...`: 3,187 entries (3,186 `Test*` + 1 `Benchmark*`; `git grep '^func Test'` grew 3,185 → 3,188 with 0 removed and 3 added: `TestAccessToken`, `TestTheDoorTakesTheTokenOutOfTheHeader`, `TestTheLimitTakesTheTokenOutOfTheHeader`).
   - Mocks regenerated cleanly across all packages (verified by CI `51898207365` `mocks match the interfaces they are generated from`).

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `internal/user/**`, `internal/requestadmission/**`, `internal/connectorauthorization/**`, `internal/telegramdelivery/**`, `internal/binancetradingkey/**`, `internal/infrastructure/exchange/**` (mechanical qualifier updates), `internal/infrastructure/persistence/schema_migrator.go` (mechanical qualifier updates), `.sdd/REVIEW.md`. All security boundaries verified intact above.
- **Secrets / security:** None.

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 4 **PASS** (0 Important, 0 Nit, CI green on `5b7b0e30`). Ready to proceed to Wave 5 (`tradingsymbol`).

---

## Wave 5 — implementer

- **Date:** 2026-12-26
- **Range:** `7f6a4a67..d3bafb3f`, 9 commits, the first included.

| Commit | Message | declarationdiff |
|---|---|---|
| `7f6a4a67` | `refactor(watchlist): leave the lists of trading symbols to the trading symbol feature` | 74: the split, and those who build either half |
| `932800bf` | `refactor(trading-symbol): take the time from a function` | 31: the two services and those who build them |
| `8a0b2e42` | `refactor(trading-symbol): ask of the candles only which symbols they hold` | 20: two interfaces, the two services, tests |
| `252c61be` | `test(trading-symbol): give the helpers of its tests names of their own` | 20, tests only |
| `233f4d5c` | `refactor(trading-symbol): move it to its feature folder` | **0 differ** |
| `23c2a1c3` | `refactor(trading-symbol): gather it into role files` | **0 differ** |
| `c2d482f7` | `refactor(trading-symbol): call its controllers handlers` | 3: the receiver's name; **0 differ** when it is renamed too |
| `1899ca4e` | `refactor(trading-symbol): register its own routes` | 11: `Deps`, `Feature`, `Register`, the callers |
| `d3bafb3f` | `test: keep the unregistered trading symbols of the tests in one place` | 34, tests and `testsupport` only |

Read with these `-rename`s: the move commit `MockIXxx=MockXxx`, `NewMockIXxx=NewMockXxx` and `MockIXxxMockRecorder=MockXxxMockRecorder`; the
handler commit `XxxController=XxxHandler` and `NewXxxController=NewXxxHandler`.

### Behaviour

- **The split (`7f6a4a67`):** the two controllers that both listed trading symbols and changed a watchlist are four now. The routes that
  list belong to `tradingsymbol`; `POST` and `DELETE` of the two watchlists stay in the old layers until `watchlist` moves.
- **One golden changed:** `route_handlers.golden.txt`, only the owner's name: 4 lines in the split, 2 in the handler commit.
  `route_guards.golden.txt` and every other golden are byte-identical.

### For the reviewer

1. **`IKCandleSymbolLister` and `IContractKCandleSymbolLister`** are the two interfaces that point up. They use no type of the candles.
2. **`tradingsymbol.Feature`** is a struct with four fields rather than four results: the most a function may return is three.
3. **`internal/testsupport/tradingsymboltest`** is a folder of its own: the tests inside `tradingsymbol` import `testsupport`, so that
   one may not import `tradingsymbol`.
4. `TestTradingSymbolApplicationAddToWatchlist` is now `TestWatchlistApplicationAddToWatchlist`. Its body asks the same.

## Wave 6 — implementer

- **Date:** 2026-12-26
- **Range:** `bc7413c3..04aba324`, 9 commits, the first included. The commit of these two sections comes after them and changes
  documents only.

| Commit | Message | declarationdiff |
|---|---|---|
| `bc7413c3` | `refactor(k-candle): take the time and the wait from functions` | 44: the two services, the runner, those who build them |
| `3f5df35f` | `refactor(k-candle): ask of the trading symbols only what it uses` | 27: two interfaces, the two services, those who build them |
| `6b5441ab` | `test(k-candle): part its tests from the ones of the contracts and the indicators` | 58, tests and `testsupport` only |
| `39961e31` | `refactor(k-candle): convert the request that holds the same fields as its DTO` | 1 |
| `fe7902c8` | `refactor(k-candle): move it to its feature folder` | 17: 16 added test helpers in `helpers_test.go`, and `agreedExceptions`; no production declaration |
| `60fb9e68` | `refactor(k-candle): gather it into role files` | **0 differ** |
| `c7974033` | `refactor(k-candle): call its controllers handlers` | 18: the receiver's and a variable's name, `agreedExceptions` |
| `b37757a6` | `refactor(k-candle): register its own routes` | 21: `Deps`, `Feature`, `Register`, the callers |
| `04aba324` | `test(k-candle): write a moment and a hand-written candle the same way everywhere` | 16, tests only |

Read with the same `-rename`s as wave 5.

### Behaviour

- **One ingestion:** `Register` builds one `KCandleIngestionService` and hands it to the routes, the background job, the watchlists and the
  sweep of interrupted work, as before. `shared_objects_test.go` passes; only the names of its types changed.
- **`sleep` beside `now`:** both come from the same clock as before. The wait between two attempts to write how a sync ended is still two seconds.
- **Names that leak:** `wire_type_names.golden.txt` is unchanged. A script still reads `vo.KCandleVo` and a refused body `models.KCandleRequest`.
- **One golden changed:** nine lines of `route_handlers.golden.txt`, only the owner's name.

### For the reviewer

1. **`ITradingSymbolReader` and `ITradingSymbolRegistrar`** replace the whole repository of trading symbols. `NewKCandleService` therefore
   takes the same object twice.
2. **`helpers_test.go`** copies what the tests of the contract candles set up too. Those tests stay until `contractkcandle` moves.
3. **Tests that stay:** `indicator_source_reach_domain_test.go` and `indicator_summary_flight_test.go` drive the indicator calculation, which
   stands above the candles. They go with `indicator`.
4. **A clock that must be read exactly twice** was a mock with `gomock.InOrder`. It is a function over two moments now, which fails on
   a third reading and asserts that both were taken.
5. `testsupport.NeverSleeps` keeps what the clock mock did for tests without a `Sleep` expectation: a wait fails the test.

## Waves 5 and 6 — checks

- Every one of the 18 commits passed the whole gate by itself, checked out in a clone: build, vet (also with the tags), lint, `singleuse`, all mocks
  deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped, in six parts on databases of
  their own) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- `postman/`, `go.mod`, `.github/`, `test/`, `README.md` and `testdata/` apart from `route_handlers.golden.txt`: no change.
- No expected value edited: the added and removed lines of tests with `expected`, `assert`, `require` or a mock's answer were compared with the package
  names taken out. What is left is renamed helpers and variables, the clock mocks that became functions, and the assertions of the clock in point 4.
- Tests in `cmd` and `internal`: 3,187 before and after. None is gone; one is renamed.
- `singleuse` baseline: 141, as before; six entries follow their package.
- **A stale line, not touched:** the architecture file lists `tools/testshards/`, and no such folder exists.

---

## Waves 5–6 — independent review

- **Verdict:**
  - **Wave 5 (`tradingsymbol`):** **PASS** (0 Important, 0 Nit)
  - **Wave 6 (`kcandle`):** **PASS** (0 Important, 0 Nit)
- **Range reviewed:** `3990ad7c..9b0fa25a` (19 commits total; working tree clean before report)
  - **Wave 5 (`tradingsymbol`):** `7f6a4a67..d3bafb3f` (9 commits, 224 files changed outside ignored mocks and `.sdd/`, +2,415 / -2,271)
  - **Wave 6 (`kcandle`):** `bc7413c3..04aba324` (9 commits, 291 files changed outside ignored mocks and `.sdd/`, +5,959 / -6,090)
  - **Docs:** `9b0fa25a` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +88)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51904393269`, head `9b0fa25a`):**
  - `CI/lint`: PASS (1m12s; `golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` clean; script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS (3m29s)
  - `CI/storage`: PASS (5m33s; `storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (33s)
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit (manual oracle-first audit of code and tests; `jev_audit.py` and external SARIF/skill scripts were not run per review instructions) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `go run ./tools/singleuse` (`-count-baseline` = 141), `go run ./tools/declarationdiff` across the move, gather, and handler commits of both waves, qualifier-stripped hunk purity on both move commits (`233f4d5c`, `fe7902c8`), automated assertion/expectation-line normalization diff across all modified `*_test.go` files in both ranges, automated policy/secret/log-leak scan across all added production lines, `go test -list . ./cmd/... ./internal/...` and `git grep '^func (Test|Benchmark)'` before/after counts, `go list` import graphs, and `-race` tests on `internal/tradingsymbol`, `internal/kcandle`, `internal/controller/tests`, `internal/application/tests`, `internal/domain/service/tests`, and `cmd/server` (all non-loopback tests including import levels, mounted routes, route guards, route handlers, wire type names, shared objects, trusted proxies, request admission, and background jobs). Storage tests, acceptance tests, mock regeneration parity, and loopback-socket tests (`cmd/server` slow-body stream test, `internal/infrastructure/marketdata/tests`) relied on PR #138 CI (`51904393269`) and static inspection.

### Lead decisions recorded

1. **Stale `tools/testshards/` line in `.claude/rules/architecture/go-package-by-feature.md`:** Removed in Wave 35; not a finding.
2. **Rename proof for binary-embedded names (per Wave 4 decision & `DESIGN.md`):** `declarationdiff` with `-rename` replaces same-binary SHA-256 for handler and interface renames whose names are stored in the binary (`c2d482f7`, `c7974033`).

### Contract audit — Wave 5 (`tradingsymbol`, `7f6a4a67..d3bafb3f`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W5-1 | `7f6a4a67` | Splitting trading-symbol listings from watchlist mutations keeps every path, HTTP method, sign-in guard, request binding (`wiretypename.Keep`), error mapping, catch-up side effect, and `cmd/migrate` default/held registration behaviour unchanged; `route_guards.golden.txt` is untouched and `route_handlers.golden.txt` changes only the 4 watchlist owner names. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/controller/tests/watchlist_controller_test.go`, `internal/application/tests/watchlist_application_test.go` (`TestWatchlistApplicationAddToWatchlist`, body equivalent to renamed `TestTradingSymbolApplicationAddToWatchlist`), `internal/controller/tests/contract_controllers_test.go`, `cmd/server/testdata/route_handlers.golden.txt` (exact 4 owner lines), `route_guards.golden.txt` (0 diff), `cmd/server/shared_objects_test.go:45,64`. **Code:** `internal/controller/watchlist_controller.go:1-71`, `internal/controller/contract_watchlist_controller.go:1-78`, `internal/application/watchlist_application.go:1-51`, `internal/application/contract_watchlist_application.go:1-104`, `cmd/server/watchlist_registration.go:22-41`, `cmd/migrate/main.go:60-108`. |
| W5-2 | `932800bf`, `8a0b2e42` | `TradingSymbolService` and `ContractTradingSymbolService` read time via `now func() time.Time` instead of `IClockProxy`, and query stored candle symbols through upward consumer-side interfaces (`IKCandleSymbolLister`, `IContractKCandleSymbolLister`) that reference no candle types. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/tradingsymbol/usecase_test.go`, `internal/tradingsymbol/contract_usecase_test.go` (every `Now()` mock replaced with equivalent fixed `now` closure; `FindDistinctSymbols` expectations preserved verbatim). **Code:** `internal/tradingsymbol/repository.go:61-73` (`FindDistinctSymbols(context.Context) ([]string, error)` uses only stdlib types), `internal/tradingsymbol/usecase.go:20-38,67,102,143,195`, `internal/tradingsymbol/contract_usecase.go:18-33,73,142,174`. |
| W5-3 | `252c61be`, `233f4d5c`, `23c2a1c3`, `c2d482f7` | Pure 1-to-1 move into `internal/tradingsymbol` with regenerated mocks (`repository_mock.go`), role-file gather with 0 declaration changes, and controller → handler rename changing only the 2 listing owner names in `route_handlers.golden.txt`; zero `tradingsymbol` files remain in old layers. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/tradingsymbol/{delivery,usecase,contract_usecase,contract_domain,live_roster_domain,live_roster_vo}_test.go`; `route_handlers.golden.txt` (exact 2 owner lines in `c2d482f7`). **Code:** `declarationdiff` `252c61be..233f4d5c` (with mock `-rename`s) = **0 differ** (of 10,572); `233f4d5c..23c2a1c3` = **0 differ**; `23c2a1c3..c2d482f7` (with handler `-rename`s) = **3 differ** (receiver/var names; **0 differ** when those are renamed too). `go list` confirms `internal/tradingsymbol` imports only `internal/market` + stdlib/`gin`/`decimal`/`gomock`. |
| W5-4 | `1899ca4e`, `d3bafb3f` | `tradingsymbol.Register(router, Deps) Feature` wires explicit dependencies, mounts both listing routes with `deps.RequiresSignIn`, returns a 4-field `Feature` struct (respecting the ≤3 return values limit), and shared unregistered-symbol test helper consolidates cleanly in `internal/testsupport/tradingsymboltest` without creating a package cycle. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `cmd/server/import_levels_test.go` (passes, `externalTestImports` empty), `cmd/server/route_guards_test.go`, `cmd/server/shared_objects_test.go`, `internal/testsupport/tradingsymboltest/unregistered_trading_symbols.go:1-22`. **Code:** `internal/tradingsymbol/delivery.go:12-56`, `cmd/server/trading_symbol_registration.go:15-27`, `cmd/server/assistant_registration.go:52`, `cmd/server/background_jobs.go:96`. |

### Contract audit — Wave 6 (`kcandle`, `bc7413c3..04aba324`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W6-1 | `bc7413c3` | `KCandleService` takes `now func() time.Time` and `KCandleIngestionService` takes `now func() time.Time` plus `sleep func(time.Duration)` (wired from the same clock, keeping the 2-second retry pause); replacing the `gomock.InOrder` 2-read clock mock and unset `Sleep` expectations checks at least as much as before. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/kcandle/ingestion_usecase_test.go` (`TestTheNextRoundRefillsWhatAFailedRoundMissed`: 2-element `moments` slice fails immediately on a 3rd call via `require.NotEmpty(t, moments)`, asserts both were consumed via `assert.Empty(t, moments)`, and passes `testsupport.NeverSleeps(t)` which calls `t.Errorf` on any wait; `internal/testsupport/never_sleeps.go:1-11`). **Code:** `internal/kcandle/usecase.go:22-43`, `internal/kcandle/ingestion_usecase.go:25-60`, `internal/kcandle/history_sync_runner.go:22,102,130`, `cmd/server/k_candle_registration.go:21-22`. |
| W6-2 | `3f5df35f`, `39961e31` | `kcandle` depends on `tradingsymbol` only through small capability interfaces (`ITradingSymbolReader`, `ITradingSymbolRegistrar`); `NewKCandleService` receives the single `tradingSymbol` repository for both roles; `KCandleHistorySyncRequest.ToSyncDto()` converts directly without changing fields. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/kcandle/{usecase,ingestion_usecase,delivery,history_sync_delivery}_test.go`. **Code:** `internal/kcandle/repository.go:82-93`, `internal/kcandle/usecase.go:22-61,100-105`, `internal/kcandle/ingestion_usecase.go:20,312,361`, `internal/kcandle/history_sync_delivery.go:21-23`, `cmd/server/k_candle_registration.go:19-20` (`TradingSymbols` and `TradingSymbolRegistrar` both wired to `deps.stored.tradingSymbol`). |
| W6-3 | `6b5441ab`, `fe7902c8`, `60fb9e68`, `c7974033`, `04aba324` | Contract-candle and indicator tests separate cleanly without editing expectations; pure 1-to-1 move into `internal/kcandle` changes zero production declarations; role-file gather has 0 declaration diffs; handler rename updates only the 9 owner names in `route_handlers.golden.txt` and 1 `singleuse` entry; wire type names (`models.KCandleRequest`, `vo.KCandleVo`) stay unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/kcandle/*_test.go`, `internal/domain/service/tests/{k_candle_contract_summarized_series,indicator_summary_flight}_test.go`, `internal/domain/models/domains/tests/k_candle_contract_summary_day_domain_test.go`, `cmd/server/testdata/route_handlers.golden.txt` (exact 9 owner lines in `c7974033`), `wire_type_names.golden.txt` (0 diff). **Code:** `declarationdiff` `39961e31..fe7902c8` (with mock `-rename`s) = **17 differ** (16 added helpers in `internal/kcandle/helpers_test.go` + `agreedExceptions` in `tools/singleuse/exceptions.go`; **0 production declarations**); `fe7902c8..60fb9e68` = **0 differ** (of 10,579); `60fb9e68..c7974033` = **18 differ** (handler receiver/var names + `agreedExceptions`). |
| W6-4 | `b37757a6`, `3990ad7c..9b0fa25a` | `kcandle.Register(router, Deps) Feature` wires explicit dependencies, mounts all 9 routes with `deps.RequiresSignIn`, shares a single `KCandleIngestionService` and `KCandleSummaryFlight[KCandleSummaryDay]` across routes, jobs, watchlists, indicators, summaries, bots, and interrupted-work sweep; venue proxies (Binance, Fugle), persistence, live follow, summary retention, test count, and mocks stay intact. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `cmd/server/shared_objects_test.go:161-172` (pins single `KCandleSummaryFlight`, `KCandleIngestionApplication`, `KCandleIngestionService`), `cmd/server/import_levels_test.go` (passes), `go test -list` 3,187 → 3,187 (0 removed), CI `51904393269` (485 storage + 21 acceptance + mocks in sync). **Code:** `internal/kcandle/delivery.go:16-86`, `cmd/server/k_candle_registration.go:15-34`, `cmd/server/{watchlist,indicator,k_candle_summary,replica,strategy_bot,assistant}_registration.go`, `cmd/server/background_jobs.go`. |

**Orphans:** None in either wave.

### Independent verification of key invariants

1. **Controller split (`7f6a4a67`) and route goldens:**
   - All 6 trading-symbol / watchlist routes keep exact path, HTTP method, `RequiresSignIn` guard, request binding (`wiretypename.Keep`), status-code mapping, catch-up ordering, and log messages:
     - `GET /trading-symbols` (`TradingSymbolController` → `TradingSymbolHandler` in `c2d482f7`)
     - `GET /contract-trading-symbols` (`ContractTradingSymbolController` → `ContractTradingSymbolHandler` in `c2d482f7`)
     - `POST /watchlist`, `DELETE /watchlist/:symbol` (`TradingSymbolController` → `WatchlistController` in `7f6a4a67`)
     - `POST /contract-watchlist`, `DELETE /contract-watchlist/:symbol` (`ContractTradingSymbolController` → `ContractWatchlistController` in `7f6a4a67`)
   - All 9 spot K-candle routes keep exact path, method, `RequiresSignIn` guard, status codes, and behaviour (`KCandleController` → `KCandleHandler` × 6, `KCandleBackfillController` → `KCandleBackfillHandler` × 1, `KCandleHistorySyncController` → `KCandleHistorySyncHandler` × 2 in `c7974033`).
   - `cmd/server/testdata/route_guards.golden.txt`, `wire_type_names.golden.txt`, and `internal/infrastructure/persistence/testdata/schema.golden.txt` are **byte-identical** (0 diff across `3990ad7c..9b0fa25a`).
   - `cmd/server/testdata/route_handlers.golden.txt` changes **exactly 15 lines** — 6 in Wave 5 (4 in `7f6a4a67` + 2 in `c2d482f7`) and 9 in Wave 6 (`c7974033`) — strictly the owner-name column.
2. **Pure moves (`declarationdiff` and hunk purity):**
   - Wave 5 move (`252c61be..233f4d5c` with mock `-rename`s): **0 differ, of 10,572 names**; gather (`233f4d5c..23c2a1c3`): **0 differ, of 10,572 names**; handler (`23c2a1c3..c2d482f7` with handler `-rename`s): **3 differ** (receiver/var names; **0 differ** with receiver renames).
   - Wave 6 move (`39961e31..fe7902c8` with mock `-rename`s): **17 differ, of 10,579 names** — exactly 16 test helpers in `internal/kcandle/helpers_test.go` + `agreedExceptions` in `tools/singleuse/exceptions.go` (6 moved entries), **0 production declarations**; gather (`fe7902c8..60fb9e68`): **0 differ, of 10,579 names**; handler (`60fb9e68..c7974033` with handler `-rename`s): **18 differ** (receiver/var names + `agreedExceptions`).
   - Qualifier-stripped hunk comparison on both move commits confirmed zero logic edits. Zero `tradingsymbol` or spot `kcandle` production files remain in `internal/{controller,application,domain}`.
   - `go list` and `cmd/server/import_levels_test.go` confirm `internal/tradingsymbol` (level 1) imports only `internal/market` (level 0), `internal/kcandle` (level 2) imports only `internal/market` (level 0), `internal/tradingsymbol` (level 1), `internal/utilities/submitteddecimal`, and `internal/utilities/wiretypename`, with `externalTestImports` empty and zero production imports of `internal/testsupport`.
3. **Mock clock conversion (`bc7413c3` and `932800bf`):**
   - In `TestTheNextRoundRefillsWhatAFailedRoundMissed`, the prior `gomock.InOrder(Now()->9:07:20, Now()->9:08:20)` with no `Sleep` expectation required exactly 2 ordered `Now()` calls and 0 `Sleep()` calls. The replacement slice-consuming closure returns the same two moments in order, fails immediately on a 3rd call (`require.NotEmpty(t, moments)`), asserts both readings were taken (`assert.Empty(t, moments)`), and wires `testsupport.NeverSleeps(t)` (which fails the test via `t.Errorf` on any sleep call). Verified strictly at least as strong as before.
   - All other Wave 5 and Wave 6 clock replacements were audited line-by-line; every former `AnyTimes()` fixed or moving clock became an equivalent `now` closure or `testsupport.MovingClock.Now`, and `betweenWriteAttempts = 2 * time.Second` in `internal/kcandle/history_sync_runner.go:22,130` stays wired to `deps.clock.Sleep`.
4. **Wiring and upward interfaces:**
   - `cmd/server/k_candle_registration.go:19-20` passes the single `deps.stored.tradingSymbol` instance to both `TradingSymbols` (`ITradingSymbolReader`) and `TradingSymbolRegistrar` (`ITradingSymbolRegistrar`), which `kcandle.Register` forwards to `NewKCandleService` (`internal/kcandle/delivery.go:55-56`), while `NewKCandleIngestionService` receives only `deps.TradingSymbols`. Clean capability split per `.claude/rules/naming.md` and correct singleton wiring.
   - `IKCandleSymbolLister` and `IContractKCandleSymbolLister` (`internal/tradingsymbol/repository.go:61-73`) expose only `FindDistinctSymbols(context.Context) ([]string, error)` — zero `kcandle` or `contractkcandle` types.
5. **Market data behaviour unchanged:**
   - Diffs in Binance proxies, Fugle proxies, market-routed proxies, persistence repositories (`k_candle*`, `trading_symbol*`, `contract_trading_symbol*`, `schema_migrator.go`), `k_candle_follow*`, `k_candle_summary*`, `internal/infrastructure/script/*`, and `internal/job/*` are strictly mechanical package/qualifier updates.
   - `KCandleSummaryFlight[KCandleSummaryDay]`, `KCandleIngestionService`, and `KCandleIngestionApplication` remain single shared instances across routes, jobs, watchlists, indicators, summaries, strategy bots, and interrupted-work sweep, pinned by `TestRoutesAndBackgroundJobsShareWhatMustExistOnce` (`cmd/server/shared_objects_test.go:161-172`).
   - Script wire-type-name pin (`vo.KCandleVo`) and HTTP wire-type-name pin (`models.KCandleRequest`) remain unchanged and green in CI (`51904393269`).
6. **Tests, expectations, mocks, `singleuse`, and commit hygiene:**
   - Normalized multiset comparison of every `assert.*`, `require.*`, `expected*`, status code, and `EXPECT()` line across all modified `*_test.go` files in Wave 5 (`3990ad7c..d3bafb3f`) and Wave 6 (`d3bafb3f..04aba324`) confirmed **0** edited expected values (only helper/variable renames, interface/package qualifiers, clock mock → function conversions, and the 2 new assertions for the two-moment clock).
   - `TestTradingSymbolApplicationAddToWatchlist` → `TestWatchlistApplicationAddToWatchlist` (`internal/application/tests/watchlist_application_test.go`) is the sole renamed test across both waves; diff confirmed identical subtests, setups, and assertions.
   - Test counts: `go test -list . ./cmd/... ./internal/...` = **3,187** before and after (`git grep '^func (Test|Benchmark)'` = **3,189** before and after, including 2 `livecheck`-tagged tests); 0 removed.
   - `singleuse` baseline: **141** before and after (6 entries moved to `internal/kcandle`, 1 updated from `KCandleController` to `KCandleHandler`).
   - Mocks regenerated cleanly across all packages (verified by CI `51904393269`).
   - All 19 commits in `3990ad7c..9b0fa25a` have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and follow English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Wave 5 (`tradingsymbol`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

#### Wave 6 (`kcandle`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

- **Sensitive paths touched:** Mechanical qualifier/constructor updates only in `cmd/migrate/main.go` (removed unused `nil` watchlist catch-up arguments after the split), `internal/domain/service/contract_auto_order_service.go`, `internal/infrastructure/persistence/schema_migrator.go`, and `internal/infrastructure/script/**`. No auth, authorization, secret-sealing, sandbox, or schema boundary changed.
- **Secrets / security:** None (automated scan of all added production lines found 0 hardcoded secrets, 0 raw SQL additions, 0 `any`/`interface{}` data polymorphism, 0 floating-point money fields, 0 sensitive log leaks; `KCandleVo` `float64` fields are pre-existing non-monetary script indicator values moved verbatim).

### Next

Wave 5 (`tradingsymbol`) **PASS** and Wave 6 (`kcandle`) **PASS** (0 Important, 0 Nit; CI green on `9b0fa25a`). Ready to proceed to Wave 7 (`contractmarketdata`, `contractkcandle`, `kcandlesummary`).

---

## Wave 7 — implementer

- **Date:** 2026-12-26
- **Range:** `7298bc19..46e7b3b6`, 17 commits, the first included.

| Commit | Message | declarationdiff |
|---|---|---|
| `7298bc19` | `refactor(contract-market-data): take the time from a function` | 30: the three services, those who build them, `testsupport.NeverReadsTime` |
| `fbc1e03a` | `refactor(contract-market-data): ask of the contracts only what it uses` | 7: one interface, the three services |
| `e9fb1716` | `refactor(contract-market-data): move it to its feature folder` | 3: added test helpers; no production declaration |
| `3ccc8dc8` | `refactor(contract-market-data): gather it into role files` | **0 differ** |
| `d22f6a01` | `refactor(contract-market-data): call its controllers handlers` | **0 differ** |
| `cbd50e42` | `refactor(contract-market-data): register its own routes` | 11: `Deps`, `Feature`, `Register`, the callers |
| `cf9c0796` | `refactor(contract-k-candle): take the time and the wait from functions` | 33: the two services, the runner, those who build them |
| `bc58c612` | `refactor(contract-k-candle): ask of the contracts only what it uses` | 9: two interfaces, the two services |
| `1eed3a4b` | `test(contract-k-candle): part its tests from the ones of the watchlist` | 27, tests only |
| `ae438d8a` | `refactor(contract-k-candle): move it to its feature folder` | 12: 11 added test helpers, and `agreedExceptions`; no production declaration |
| `e4e7f213` | `refactor(contract-k-candle): gather it into role files` | **0 differ** |
| `009a8a8a` | `refactor(contract-k-candle): call its controllers handlers` | **0 differ** |
| `8fe6f245` | `refactor(contract-k-candle): register its own routes` | 20: `Deps`, `Feature`, `Register`, the callers |
| `b5b16096` | `refactor(k-candle-summary): take the time from a function` | 7: the service and those who build it |
| `2dce406c` | `refactor(k-candle-summary): ask of the trading symbols only which are followed` | 5: two interfaces, the service |
| `e0c53d9f` | `refactor(k-candle-summary): move it to its feature folder` | 7: added test helpers; no production declaration |
| `46e7b3b6` | `refactor(k-candle-summary): gather it into role files` | **0 differ** |

Read with these `-rename`s: the move commits `MockIXxx=MockXxx`, `NewMockIXxx=NewMockXxx` and `MockIXxxMockRecorder=MockXxxMockRecorder`;
the handler commits `XxxController=XxxHandler`, `NewXxxController=NewXxxHandler` and the names of the receivers and variables.

### Behaviour

- **One of each:** the routes, the three jobs, the watchlist and the history sync use the same market data services as before; the chart
  series, the indicators and the summary round share one summary flight. `shared_objects_test.go` passes.
- **Names that leak:** `wire_type_names.golden.txt` is unchanged. A script still reads `vo.ContractKCandleVo`, `vo.PriceLineVo` and the
  footprint types, and a refused body still names `models.`.
- **Route order:** `/contract-k-candles/history` is still registered before `/:symbol/:openTime`.
- **One golden changed:** 12 lines of `route_handlers.golden.txt`, only the owner's name.

### For the reviewer

1. **`kcandlesummary` has no step c:** it has no route. `cmd/server/k_candle_summary_registration.go` builds it as before.
2. **`TestChangingTheContractWatchlistRefusesAVisitor` is new:** the test of refused visitors asked the candle routes and the watchlist
   routes in one table. Each feature has its own rows now; no row is gone.
3. **Copied test helpers:** `queryMaxResults`, `at`, `stretchOf` and the moments of a day are in `helpers_test.go` of each feature that needs
   them, because a test in one package cannot use those of another.
4. **`PositionStatistics` is a concrete service** in `contractkcandle.Deps`, as it was before the move. The level below may be used directly.

## Wave 8 — implementer

- **Date:** 2026-12-26
- **Range:** `0ef88ac0..9b8ed811`, 28 commits, the first included. The commit of these sections comes after them and changes documents only.

| Commit | Message | declarationdiff |
|---|---|---|
| `0ef88ac0` | `refactor(position): free the name of the package to come` | 23: a local name in each, no other change |
| `f10b3edc` | `test(position): keep the helpers of the backtest tests beside them` | 5, tests only |
| `465b48c0` | `refactor(position): move it to its feature folder` | 1: `agreedExceptions` |
| `9b82f2ff` | `refactor(position): gather it into role files` | **0 differ** |
| `16990f7d` | `refactor(contract-order-flow): take the time from a function` | 14: the service and those who build it |
| `272b0ed0` | `test(contract-order-flow): build the bars of its tests without a calculation` | 19, tests only |
| `9f099c2c` | `refactor(contract-order-flow): move it to its feature folder` | 1: `agreedExceptions` |
| `1df48a51` | `refactor(contract-order-flow): gather it into role files` | **0 differ** |
| `0fbf4ef0` | `test: keep the order flow nobody asks for in one place` | 14, tests and `testsupport` only |
| `ab074a61` | `refactor(live-follow): take the time from a function` | 37: the two services, the feed, the relay, those who build them |
| `e192e872` | `refactor(live-follow): ask of the symbols and candles only what it uses` | 13: three interfaces, the two services, the persistence |
| `6d7aeb1f` | `test(live-follow): read the time from functions, and part what two folders share` | 32, tests only |
| `ed94d278` | `refactor(live-follow): move it to its feature folder` | 2: `agreedExceptions`, and one of three copies of a test helper gone |
| `426bd891` | `refactor(live-follow): gather it into role files` | **0 differ** |
| `6ac4e968` | `refactor(live-follow): call its controller a handler` | **0 differ** |
| `a1644d3d` | `refactor(live-follow): register its own routes` | 10: `Deps`, `Feature`, `Register`, the callers |
| `57abcc0d` | `test(watchlist): let its tests stand on their own` | 8, tests only |
| `9f57b3bf` | `refactor(watchlist): move it to its feature folder` | **0 differ** |
| `78f343d9` | `refactor(watchlist): gather it into role files` | **0 differ** |
| `df69184b` | `refactor(watchlist): call its controllers handlers` | **0 differ** |
| `5e0b5583` | `refactor(watchlist): register its own routes` | 3: `Deps`, `Register`, the caller |
| `f0c215e5` | `test(chart-drawing): read the time from functions` | 3, tests only |
| `7a7d3c69` | `refactor(chart-drawing): move it to its feature folder` | **0 differ** |
| `3cbdd32e` | `refactor(chart-drawing): gather it into role files` | **0 differ** |
| `6de81a03` | `refactor(chart-drawing): call its controller a handler` | **0 differ** |
| `2dd5fcb3` | `refactor(chart-drawing): register its own routes` | 7: `Deps`, `Feature`, `Register`, the callers |
| `686a72fa` | `refactor(live-follow): name the option after the handler it adjusts` | 1: the comment of the renamed type |
| `9b8ed811` | `docs: say where the default trading symbols are listed now` | documents only |

Read with the same `-rename`s as wave 7, and `686a72fa` with `KCandleFollowControllerOption=KCandleFollowHandlerOption`.

### Behaviour

- **Order flow:** still one memory with one budget, shared by the indicators, the backtests and the bots. Its limits (31 days, 1,000 levels a
  bar, 2,000,000 a run) and what it says when it refuses are untouched.
- **Live streams:** still one line per symbol or roster channel, one relay for a replica off duty, and one queue that stores. The shutdown stops spot,
  then contracts. The limit on open streams still guards both routes, after the sign-in.
- **Watchlist:** adding still catches up at once: the candles, then for a contract the funding rates, the position statistics and the margin
  ladders, in that order. A failed catch-up is logged and does not fail the request.
- **Chart drawings:** saving a whole board still asks for a web sign-in; the other three routes ask for a sign-in. The assistant draws through the
  same object as the routes. The stored columns and JSON are pinned by tests that did not change.
- **One golden changed:** 10 lines of `route_handlers.golden.txt`, only the owner's name. `route_guards.golden.txt` is byte-identical.

### For the reviewer

1. **`position` and `contractorderflow` have no step c:** neither has a route. `position` has no service either, so nothing registers it.
2. **The tests of the footprints (`272b0ed0`)** made their bars through the indicator calculation, which stands above. They state the bars and their
   interval now; every expected value is the same. What the indicator adds, the reach of its bars, has the new test
   `TestTheOrderFlowReachOfBarsSpansTheDaysTheyTouch`.
3. **A counter that became atomic (`6d7aeb1f`):** one test of the contract stream counted the readings of its clock in a plain `int` inside
   a mock. Several goroutines read that clock, so the function that replaced the mock counts atomically.
4. **`IKCandleSaver`** is a new name for a consumer interface: live follow only saves closed candles.
5. **`internal/testsupport/contractorderflowtest`** replaces four equal copies of one helper, the way `tradingsymboltest` did.
6. **`watchlist` and `chartdrawing`** hold the concrete services of the levels below them, as they did before.
7. **A line of the README from wave 5** still named the old file of the default trading symbols. `9b8ed811` corrects it.

## Waves 7 and 8 — checks

- Every one of the 45 commits passed the whole gate by itself, checked out in a clone: build, vet (also with the tags), lint, `singleuse`, all mocks
  deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped, in six parts on databases of
  their own) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- `postman/`, `go.mod`, `.github/`, `test/` and `testdata/` apart from `route_handlers.golden.txt`: no change.
- No expected value edited: the added and removed lines of tests with `expected`, `assert`, `require` or a mock's answer were compared with the package
  names taken out. What is left is renamed helpers and variables, the clock mocks that became functions, and the two new tests.
- Tests in `cmd` and `internal`: 3,187 before, 3,189 after. None is gone.
- `singleuse` baseline: 141, as before; the entries follow their package.
- `.sdd/REVIEW.md`: none of the eight features is on a sensitive path, so its table does not change.

---

## Waves 7 and 8 — review

- **Verdict:**
  - **Wave 7 (`contractmarketdata`, `contractkcandle`, `kcandlesummary`):** **PASS** (0 Important, 0 Nit)
  - **Wave 8 (`position`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`):** **PASS** (0 Important, 0 Nit)
- **Range reviewed:** `03b4c85e..713882b9` (46 commits total; working tree clean before report)
  - **Wave 7:** `7298bc19..46e7b3b6` (17 commits, 249 files changed outside ignored mocks and `.sdd/`, +4,698 / -4,698)
  - **Wave 8:** `0ef88ac0..9b8ed811` (28 commits, 363 files changed outside ignored mocks and `.sdd/`, +6,673 / -6,908)
  - **Docs:** `713882b9` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +123)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51914942069`, head `713882b9`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` clean; script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped — including `TestContractMarketDataJourney`, `TestContractKCandleJourney`, `TestLiveFollowJourney`, `TestWatchlistJourney`, `TestChartDrawingJourney`)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit (manual oracle-first audit; no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse` (`-count-baseline` = 141), `tools/declarationdiff` across all 8 move commits, all 8 gather commits, all 5 handler-rename commits, and `686a72fa`, qualifier-stripped hunk purity on all 8 move commits, automated assertion/expectation-line normalization diff across all modified `*_test.go` files in both waves, automated policy/secret/SQL scan across all added production lines, `go test -list . ./cmd/... ./internal/...` and `git grep '^func (Test|Benchmark)'` before/after counts, `go list` import graphs, and `-race` tests on all 8 moved packages, `internal/testsupport/...`, `internal/config/tests`, `internal/controller/tests`, `internal/application/...`, `internal/domain/...`, `internal/job/tests`, `cmd/server` (import levels, route guards, route handlers, wire type names, shared objects, trusted proxies, request admission, background jobs), plus script type-name/signal tests in `internal/infrastructure/script/tests`. Storage tests, acceptance tests, full mock regeneration parity, and loopback-socket tests relied on PR #138 CI (`51914942069`) and static inspection.

### Lead decisions respected

1. **Rename proof for binary-embedded names:** `tools/declarationdiff` with `-rename` verifies handler and option renames (`d22f6a01`, `009a8a8a`, `6ac4e968`, `df69184b`, `6de81a03`, `686a72fa`).
2. **Owner-name column in `route_handlers.golden.txt`:** Only the owner-name column changes on handler rename commits (22 lines total across Waves 7 and 8); `route_guards.golden.txt` remains byte-identical.

### Contract audit — Wave 7 (`7298bc19..46e7b3b6`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W7-1 | `7298bc19..cbd50e42` | `contractmarketdata` moves in `d → a → b → c` order (`IClockProxy` → `now`, consumer interface `IContractTradingSymbolReader`, pure move, gather, controller → handler, `Register(router, Deps) Feature`), keeping funding rate, position statistics, and maintenance margin tier routes, guards, error mapping, and single shared services across routes, 3 jobs, watchlist, and history sync unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/contractmarketdata/*_test.go` (pass under `-race`); `internal/testsupport/never_reads_time.go:1-15`; `cmd/server/testdata/route_handlers.golden.txt` (exact 3 owner-name lines in `d22f6a01`); CI `TestContractMarketDataJourney`. **Code:** `internal/contractmarketdata/{delivery,repository}.go`, `cmd/server/{contract_market_data_registration,background_jobs}.go`. `declarationdiff`: move `e9fb1716` = 3 differ (added test helpers `queryMaxResults`, `at`, `figure`; 0 production decls); gather `3ccc8dc8` = **0 differ** (of 10,577); handlers `d22f6a01` = 0 logic diffs. |
| W7-2 | `cf9c0796..8fe6f245` | `contractkcandle` moves in `d → a → b → c` order (`now` + `sleep`, consumer interfaces `IContractTradingSymbolReader`/`IContractTradingSymbolRegistrar`, test split from watchlist preserving every visitor-refusal row, pure move, gather, handlers, `Register`), keeping `/contract-k-candles/history` before `/:symbol/:openTime`, concrete `PositionStatistics`, wire type names (`models.`, `vo.ContractKCandleVo`, `vo.PriceLineVo`, footprint VOs), and shared `ContractKCandleIngestionService` + `KCandleSummaryFlight` unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/contractkcandle/*_test.go` (pass under `-race`); `1eed3a4b` keeps all 6 contract-candle rows in `TestChangingContractMarketDataRefusesAVisitor` and moves the 2 contract-watchlist rows into `TestChangingTheContractWatchlistRefusesAVisitor`; `cmd/server/shared_objects_test.go:167-182`; `wire_type_names.golden.txt` (0 diff); `route_handlers.golden.txt` (exact 9 owner-name lines in `009a8a8a`); CI `TestContractKCandleJourney`. **Code:** `internal/contractkcandle/delivery.go:69-83`, `cmd/server/contract_k_candle_registration.go:17-37`. `declarationdiff`: move `ae438d8a` = 12 differ (11 test helpers + `agreedExceptions`; 0 production decls); gather `e4e7f213` = **0 differ** (of 10,585); handlers `009a8a8a` = 0 logic diffs. |
| W7-3 | `b5b16096..46e7b3b6` | `kcandlesummary` moves cleanly (`now`, consumer interfaces `IWatchedTradingSymbolLister`/`IWatchedContractTradingSymbolLister`, pure move, gather; no routes so no step c), sharing both spot and contract `KCandleSummaryFlight` instances via `cmd/server/k_candle_summary_registration.go`. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/kcandlesummary/usecase_test.go` (passes under `-race`); `cmd/server/shared_objects_test.go:165-168`. **Code:** `internal/kcandlesummary/{repository,usecase}.go`, `cmd/server/k_candle_summary_registration.go:22-33`. `declarationdiff`: move `e0c53d9f` = 7 differ (7 test helpers; 0 production decls); gather `46e7b3b6` = **0 differ** (of 10,586). |

### Contract audit — Wave 8 (`0ef88ac0..9b8ed811`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W8-1 | `0ef88ac0..9b82f2ff` | `position` frees its package name with pure local/parameter renames (`0ef88ac0`), keeps backtest helpers beside backtest tests (`f10b3edc`), moves 1-to-1 and gathers cleanly (no service/routes), keeping `shopspring/decimal` money calculations and `vo.SignalVo` script pins intact. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/position/*_test.go` (pass under `-race`), `internal/domain/service/tests/single_position_report_golden_test.go` (qualifier-only update), `internal/infrastructure/script/tests` (`TestExecuteReadsASignal` passes). **Code:** `0ef88ac0` audited line-by-line (pure `position` → `botPosition`/`openQuantity`/`contractPosition` renames across 7 files); `declarationdiff`: move `465b48c0` = 1 differ (`agreedExceptions`; 0 production decls); gather `9b82f2ff` = **0 differ** (of 10,588). |
| W8-2 | `16990f7d..0fbf4ef0` | `contractorderflow` moves cleanly (`now`, footprint tests decoupled from indicator calculation without editing any expected value + new `alignment.OrderFlowReach` test in `272b0ed0`, pure move, gather, shared `contractorderflowtest.NoOrderFlow` in `0fbf4ef0`), keeping one shared `ContractOrderFlowMemory` with budget and limits (31 days, 1,000 levels/bar, 2,000,000/run) unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `272b0ed0` verified in full (below); `internal/contractorderflow/domain_test.go` (passes under `-race`), `internal/testsupport/contractorderflowtest/no_order_flow.go:1-22`, `cmd/server/shared_objects_test.go:169-170`. **Code:** `internal/contractorderflow/{domain,memory,usecase,repository}.go`, `cmd/server/contract_order_flow_registration.go:18-28`. `declarationdiff`: move `9f099c2c` = 1 differ (`agreedExceptions`; 0 production decls); gather `1df48a51` = **0 differ** (of 10,590). |
| W8-3 | `ab074a61..a1644d3d`, `686a72fa` | `livefollow` moves in `d → a → b → c` order (`now`, consumer interfaces `IKCandleSaver`/`ITradingSymbolReader`/`IContractTradingSymbolReader`, atomic clock counter in `6d7aeb1f`, pure move, gather, handler + `KCandleFollowHandlerOption` rename, `Register`), keeping SSE heartbeat (25s default + `WithHeartbeatInterval`), `RequiresSignIn` → `LiveStream` guard order, shared spot/contract services, relay, storage queue, and shutdown order (spot then contract) unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `6d7aeb1f` verified in full (below); `internal/livefollow/*_test.go` (pass under `-race`); `cmd/server/shared_objects_test.go:183-186`; `route_handlers.golden.txt` (exact 2 owner-name lines in `6ac4e968`); CI `TestLiveFollowJourney`. **Code:** `internal/livefollow/delivery.go:46-218` (`Feature.Stop()` stops `Spot` then `Contract`), `cmd/server/{live_follow_registration,main,serve}.go`. `declarationdiff`: move `ed94d278` = 2 differ (`agreedExceptions` + removed duplicate `allowingSnapshots`; 0 production decls); gather `426bd891` = **0 differ** (of 10,592); `686a72fa` = 1 differ (comment on `KCandleFollowHandlerOption`). |
| W8-4 | `57abcc0d..5e0b5583`, `9b8ed811` | `watchlist` moves the 4 remaining `POST`/`DELETE` watchlist routes (`57abcc0d..5e0b5583`) and corrects the README default-symbols path (`9b8ed811`), keeping path, method, `RequiresSignIn` guard, `wiretypename.Keep`, error-to-status mapping, and sequential catch-up (candles → funding rates → position stats → margin ladders, failures logged without failing add) unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/watchlist/*_test.go` (pass under `-race`); `route_handlers.golden.txt` (exact 4 owner-name lines in `df69184b`); `route_guards.golden.txt` (0 diff); `wire_type_names.golden.txt` (0 diff); CI `TestWatchlistJourney`. **Code:** `internal/watchlist/{delivery,contract_delivery,usecase,contract_usecase}.go`, `cmd/server/watchlist_registration.go:22-34`, `README.md:1314`. `declarationdiff`: move `9f57b3bf` = **0 differ** (of 10,593); gather `78f343d9` = **0 differ** (of 10,593). |
| W8-5 | `f0c215e5..2dd5fcb3` | `chartdrawing` moves cleanly (`f0c215e5..2dd5fcb3`), keeping all 4 routes (`PUT` behind `RequiresWebSignIn`, other 3 behind `RequiresSignIn`), shared `ChartDrawingApplication` for the assistant, and stored columns/JSON unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/chartdrawing/*_test.go` (pass under `-race`); `route_handlers.golden.txt` (exact 4 owner-name lines in `6de81a03`); `route_guards.golden.txt` (0 diff); CI `TestChartDrawingJourney` + `TestEverythingStoredAsJsonNamesItsKeys`. **Code:** `internal/chartdrawing/delivery.go:37-50`, `cmd/server/{chart_drawing_registration,assistant_registration}.go`. `declarationdiff`: move `7a7d3c69` = **0 differ** (of 10,593); gather `3cbdd32e` = **0 differ** (of 10,593); handler `6de81a03` = **0 differ** (of 10,593). |

**Orphans:** None in either wave.

### Independent verification of key invariants

1. **Pure moves (`tools/declarationdiff` and hunk purity):**
   - All 8 gather commits (`3ccc8dc8`, `e4e7f213`, `46e7b3b6`, `9b82f2ff`, `1df48a51`, `426bd891`, `78f343d9`, `3cbdd32e`) produced **0 differ**.
   - All 8 move commits (`e9fb1716`, `ae438d8a`, `e0c53d9f`, `465b48c0`, `9f099c2c`, `ed94d278`, `9f57b3bf`, `7a7d3c69`, run with mock `-rename`s) produced **0 production declaration diffs** (only moved `agreedExceptions` entries, copied test helpers, and one deduplicated `allowingSnapshots`).
   - Qualifier-stripped hunk comparison on all 8 move commits confirmed **0** logic edits in production files.
   - All 5 handler-rename commits (`d22f6a01`, `009a8a8a`, `6ac4e968`, `df69184b`, `6de81a03`) and `686a72fa` changed only handler/option/receiver/local names and the `KCandleFollowHandlerOption` comment.
2. **Route goldens and protected files:**
   - `cmd/server/testdata/route_guards.golden.txt` is **byte-identical** to `03b4c85e` (0 diff).
   - `cmd/server/testdata/route_handlers.golden.txt` changes **exactly 22 lines** (12 in Wave 7: 3 in `d22f6a01`, 9 in `009a8a8a`; 10 in Wave 8: 2 in `6ac4e968`, 4 in `df69184b`, 4 in `6de81a03`), strictly in the owner-name column (`*Controller` → `*Handler`).
   - `wire_type_names.golden.txt`, `schema.golden.txt`, `single_position_*.golden.json`, `postman/`, `go.mod`, `go.sum`, `.github/`, and `test/` are untouched.
3. **Special checks on `272b0ed0` and `6d7aeb1f`, and zero edited expectations:**
   - **`272b0ed0`:** `orderFlowBarsHolding` + `held.reach` construct the exact same `ContractKCandleVo` bars and UTC reaches (`[first.Truncate(interval), last]` stepping by `interval`, reach `[start, start + len*interval)`) as the former `orderFlowAlignment` for every test case in `order_flow_footprint_test.go` (`1m`, `1h`, `1d`, midnight crossing, 1,000/bar, 2,000,000/run, 31-day boundary). Every expected value across all 11 existing tests is untouched, and the new `TestTheOrderFlowReachOfBarsSpansTheDaysTheyTouch` preserves `alignment.OrderFlowReach` coverage.
   - **`6d7aeb1f`:** `k_candle_contract_follow_controller_test.go` previously incremented a plain `int` inside a gomock `DoAndReturn` (implicitly serialized by gomock's controller mutex). Replacing `clockProxy.Now` with a plain closure exposed concurrent reads from viewer/feed goroutines, so `var readings atomic.Int64` + `readings.Add(1)` preserves the exact `+1m, +2m, ...` sequence without a data race (matching the other live-follow test beds). `followStartedAt` → `channelStartedAt` keeps the identical `2026-09-03T09:00:00Z` timestamp. Zero expected values changed.
   - **All `*_test.go` files across both waves:** Normalized multiset diff of every `assert.*`, `require.*`, `expected*`, status code, and `EXPECT()` line confirmed **0** edited expected values (only `clockProxy` mock removals, `position` → `botPosition`, `followStartedAt` → `channelStartedAt`, `errStorageUnreachable` → `errWatchlistStorageUnreachable`, deduplicated `allowingSnapshots`, and the assertions of the two new tests).
   - **Test counts:** `go test -list . ./cmd/... ./internal/...` grew `3,187 → 3,189`; `git grep '^func (Test|Benchmark)'` grew `3,189 → 3,190` (Wave 7: +`TestChangingTheContractWatchlistRefusesAVisitor`) `→ 3,191` (Wave 8: +`TestTheOrderFlowReachOfBarsSpansTheDaysTheyTouch`); **0** tests removed.
4. **Mocks, `singleuse`, import levels, dead code, and commit hygiene:**
   - Mocks regenerated and consistent (`CI/lint` `51914942069`: `mocks match the interfaces they are generated from` PASS; all 6 moved packages with interfaces have consolidated `//go:generate go tool mockgen` directives in `repository.go` and matching `repository_mock.go`).
   - `singleuse` baseline: **141** before and after (17 entries followed their packages: 5 in Wave 7, 12 in Wave 8; 0 new entries).
   - Dead code & import direction: zero files belonging to any of the 8 moved features remain in `internal/{application,controller,domain}`; `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm strict lower-level-only imports with `externalTestImports` empty.
   - All 46 commits (`03b4c85e..713882b9`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Wave 7 (`contractmarketdata`, `contractkcandle`, `kcandlesummary`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

#### Wave 8 (`position`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

- **Sensitive paths touched:** Mechanical package/qualifier updates only in `internal/config/**`, `internal/infrastructure/persistence/schema_migrator.go`, and `internal/infrastructure/script/**`. None of the eight moved features is on a Sensitive path, so `.sdd/REVIEW.md` stays unchanged.
- **Secrets / security:** None (automated scan of all added production lines found 0 hardcoded secrets, 0 raw SQL additions, 0 `any`/`interface{}` data polymorphism, 0 floating-point money fields; auth guards on `PUT /users/me/chart-drawings/:market/:symbol` (`RequiresWebSignIn`), live-stream occupancy limits after sign-in, and all other 141 route guards remain byte-identical).

### Next

Wave 7 (`contractmarketdata`, `contractkcandle`, `kcandlesummary`) **PASS** and Wave 8 (`position`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`) **PASS** (0 Important, 0 Nit; CI green on `713882b9`). Ready to proceed to Wave 9 (`strategyscript`, `indicator`).

---

## Wave 9 — implementer

- **Date:** 2026-12-26
- **Range:** `f66c14a2..b0e3d679`, 17 commits, the first included.

| Commit | Message | declarationdiff |
|---|---|---|
| `f66c14a2` | `refactor(strategy-script): take the time from a function` | 7: the services and those who build them |
| `d31f9375` | `refactor(strategy-script): ask of what uses scripts only what it needs` | 8: the small interfaces and their users |
| `19add16a` | `test: keep the auto order repository nobody uses in one place` | 14, tests and `testsupport` only |
| `55803e3e` | `test(strategy-script): part its tests from the ones of what stands above it` | 9, tests only |
| `ea50b139` | `refactor(strategy-script): convert the requests that hold the same fields as their DTOs` | 2: `ToWriteDto`, `ToValueDto` |
| `03e67027` | `refactor(strategy-script): move it to its feature folder` | 5: three added copies of test helpers, `agreedExceptions`, `externalTestImports` |
| `75b51cf5` | `refactor(strategy-script): gather it into role files` | 1: file names in `externalTestImports` |
| `ef782294` | `refactor(strategy-script): call its controllers handlers` | **0 differ** |
| `4dc5fce2` | `refactor(strategy-script): register its own routes` | 15: `Deps`, `Feature`, `Register`, the callers |
| `1d931963` | `refactor(indicator): take the time from a function` | 25: the services and those who build them |
| `1831ccf2` | `refactor(indicator): ask of the symbols only which market one trades on` | 11: `ITradingSymbolReader`, the service, those who build it |
| `76d03dbe` | `test: keep the stored candles and the owned scripts of several features in one place` | 30, tests and `testsupport` only |
| `5d625b8a` | `test(indicator): part its tests from the ones of what stands above it` | 22, tests only |
| `9e0842e5` | `refactor(indicator): move it to its feature folder` | 8: test helper copies, `agreedExceptions`, `externalTestImports` |
| `751bb4f4` | `refactor(indicator): gather it into role files` | **0 differ** |
| `054e452c` | `refactor(indicator): call its controller a handler` | 1: `agreedExceptions` |
| `b0e3d679` | `refactor(indicator): register its own routes` | 7: `Deps`, `Feature`, `Register`, the callers |

`9e0842e5` is read with `-rename MockITradingSymbolReader=MockTradingSymbolReader` and
`-rename NewMockITradingSymbolReader=NewMockTradingSymbolReader`; without them it shows 17. The handler commits are read with their own renames.

### Behaviour

- **The script compartment (`internal/infrastructure/script`, a sensitive path):** its eight production files changed only the package in front of a
  name. With imports and package names taken out, the removed and the added lines are the same. Limits, timeouts and texts are untouched.
- **Goldens:** 12 lines of `route_handlers.golden.txt`, only the owner's name (10 for the scripts and the marketplace, 2 for the indicators).

### For the reviewer

1. **`ea50b139` is not a move.** The linter asks for a struct conversion once a request and its DTO share a package, so two
   field-by-field copies became conversions first, by themselves.
2. **Lower features are held as concrete services,** as in the earlier waves. The feature map suggested `IStrategyScriptResolver`; there is none.
   Small interfaces exist only where a feature asks upwards, or used a whole repository for one question.
3. **Tests that need an old layer or a feature above** are in `<feature>_test` and listed in `externalTestImports`:
   three files of `strategyscript`, and one of `indicator`, which runs the real compartment.
4. **Tests that were split:** `TestAnUnreadableStoredUsageIsRefusedWhereverItIsUsed` is now `…RefusedForScreening` and `…RefusedAsASignalSource`.
   The rows about scripts in two tests shared by several controllers are now in `TestStrategyScriptRouterRefusesWordForWord`, with the same texts.
5. **New shared test helpers:** `testsupport/{autoordertest,kcandletest,contractkcandletest,strategyscripttest}` replace equal copies.

## Wave 10 — implementer

- **Date:** 2026-12-26
- **Range:** `96212fc7..65a6045c`, 9 commits, the first included. The commit of these sections comes after them and changes this document only.

| Commit | Message | declarationdiff |
|---|---|---|
| `96212fc7` | `refactor(trading-strategy): ask of the strategy bots only who follows a trading strategy` | 6: `IStrategyBotReferenceReader` and its users |
| `26c7d858` | `test(trading-strategy): part its tests from the ones of the bots and the replays` | 34, tests only |
| `bc4fae19` | `refactor(trading-strategy): move it to its feature folder` | 2: `agreedExceptions`, `externalTestImports` |
| `04225f3c` | `refactor(trading-strategy): gather it into role files` | 1: file names in `externalTestImports` |
| `37c17d59` | `refactor(trading-strategy): call its controller a handler` | **0 differ** |
| `025d7438` | `refactor(trading-strategy): register its own routes` | 13: `Deps`, `Feature`, `Register`, the callers |
| `8e8292c9` | `refactor(pending-message): take the time from a function` | 13: the service and those who build it |
| `f7ca0610` | `refactor(pending-message): move it to its feature folder` | 4: two added copies of test helpers, `agreedExceptions`, `externalTestImports` |
| `65a6045c` | `refactor(pending-message): gather it into role files` | **0 differ** |

### Behaviour

- **Trading strategies:** the same one service still serves the routes, the bots, the replays, the journal and the assistant.
- **Pending messages:** the queue reads the clock at the same moments as before: when it looks, when it claims, when it settles.
- **Goldens:** 5 lines of `route_handlers.golden.txt`, only the owner's name.

### For the reviewer

1. **`pendingmessage` has no step c:** it has no route.
2. **External tests:** `usecase_test.go` and `delivery_test.go` of `tradingstrategy`, and `usecase_test.go` of `pendingmessage`. They build the service
   of the strategy bots, which has not moved yet.
3. **A test that was split:** `TestMarketDataKindForTradingStrategiesAndBots` asked about scripts, trading strategies and bots at once. It is now
   `TestAScriptIsReplayableOnlyOverTheKindItEats`, `TestMarketDataKindOfARewrittenTradingStrategy`,
   `TestATradingStrategyOfAnUnknownKindIsRefused` and `TestABotFollowsATradingStrategyOfItsOwnKind`.
4. **The person in the application tests of `tradingstrategy`** has constants of that feature now, no longer the ones of the bot tests.

## Waves 9 and 10 — checks

- Every one of the 26 commits passed the whole gate by itself, checked out in a clone: build, vet (also with the tags), lint, `singleuse`, all mocks
  deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped) and acceptance (20 passed;
  the one that needs Linux skips on macOS and runs in CI).
- `route_guards.golden.txt` and `wire_type_names.golden.txt` are byte-identical. `route_handlers.golden.txt`: 17 lines, only the owner's name.
- `postman/`, `go.mod`, `go.sum`, `.github/` and `test/`: no change.
- No expected value edited: the added and removed lines of tests with `expected`, `assert`, `require` or a mock's answer were compared with the package
  names taken out. What is left is renamed helpers and variables, clock mocks that became functions, and the split tests above, whose
  texts are the same.
- Tests in `cmd` and `internal`: 3,189 before, 3,195 after. Two names are gone, both split as described.
- `singleuse` baseline: 141, as before; the entries follow their package.
- `.sdd/REVIEW.md`: neither wave moves a file on a sensitive path, so its table does not change.

---

## Waves 9 and 10 — review

- **Verdict:**
  - **Wave 9 (`strategyscript`, `indicator`):** **PASS** (0 Important, 0 Nit)
  - **Wave 10 (`tradingstrategy`, `pendingmessage`):** **PASS** (0 Important, 0 Nit)
- **Range reviewed:** `c8891068..dced743d` (27 commits total; working tree clean before report)
  - **Wave 9:** `f66c14a2..b0e3d679` (17 commits, 286 files changed outside ignored mocks and `.sdd/`, +8,356 / -8,499)
  - **Wave 10:** `96212fc7..65a6045c` (9 commits, 160 files changed outside ignored mocks and `.sdd/`, +2,620 / -2,640)
  - **Docs:** `dced743d` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +95)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51920369642`, head `dced743d`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped — including `TestStrategyScriptJourney`, `TestIndicatorJourney`, `TestTradingStrategyJourney`)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Static `/contract` conformance audit (manual oracle-first audit; no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse` (`-count-baseline` = 141), `tools/declarationdiff` across all 4 move commits, all 4 gather commits, and all 3 handler-rename commits (with `-rename` for mocks and handlers), qualifier-stripped hunk purity on all 4 move commits (`03e67027`, `9e0842e5`, `bc4fae19`, `f7ca0610`), import- and qualifier-stripped line equality on `internal/infrastructure/script/**`, full struct-field/tag inspection of `ea50b139`, full diff inspection of test-split commits `55803e3e`, `5d625b8a`, and `26c7d858`, automated assertion/expectation-line normalization diff across all modified `*_test.go` files in both waves, automated policy/secret/SQL/float-money scan across all added production lines, `go test -list . ./cmd/... ./internal/...` and `git grep '^func (Test|Benchmark)'` before/after counts, `go list` import graphs, and `-race` tests on `internal/strategyscript`, `internal/indicator`, `internal/tradingstrategy`, `internal/pendingmessage`, `internal/controller/tests`, `internal/application/...`, `internal/domain/...`, `internal/job/tests`, `cmd/server` (import levels, route guards, route handlers, wire type names, shared objects, trusted proxies, request admission, background jobs), plus targeted script compartment tests in `internal/infrastructure/script/tests`. Storage tests, acceptance tests, full script memory-cap proofs, and full mock regeneration parity relied on PR #138 CI (`51920369642`) and static inspection.

### Lead decisions respected

1. **Rename proof for binary-embedded names:** `tools/declarationdiff` with `-rename` verifies mock and handler renames (`03e67027`, `ef782294`, `9e0842e5`, `054e452c`, `bc4fae19`, `37c17d59`, `f7ca0610`).
2. **Owner-name column in `route_handlers.golden.txt`:** Only the owner-name column changes on handler rename commits (17 lines total across Waves 9 and 10); `route_guards.golden.txt` remains byte-identical.

### Contract audit — Wave 9 (`f66c14a2..b0e3d679`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W9-1 | `f66c14a2..4dc5fce2` | `strategyscript` moves cleanly (`IClockProxy` → `now`, upward interfaces `IStrategyBotReferenceReader`/`ITradingStrategyNameReader`/`ISymbolScreeningProfileNameReader` using only own/stdlib types, shared `autoordertest`, test split preserving every assertion, S1016 struct conversions in `ea50b139`, pure 1-to-1 move, gather, controller → handler, `Register(router, Deps) Feature`), keeping script CRUD, usage switch, marketplace publish/withdraw/browse/adopt, resolution, and single shared `StrategyScriptService` unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/strategyscript/*_test.go` (pass under `-race`); `55803e3e` & `ea50b139` verified in full (below); `route_handlers.golden.txt` (exact 10 owner-name lines in `ef782294`); CI `TestStrategyScriptJourney`. **Code:** `internal/strategyscript/{delivery,repository,parameter_delivery,parameter_dto}.go`, `cmd/server/{strategy_script_registration,upward_services}.go`. `declarationdiff`: move `03e67027` = 5 differ (3 test helpers, `agreedExceptions`, `externalTestImports`; 0 prod decls); gather `75b51cf5` = 1 differ (`externalTestImports` file names); handlers `ef782294` = 1 differ (local var `marketplaceController` → `marketplaceHandler`; 0 prod decls). |
| W9-2 | `1d931963..b0e3d679` | `indicator` moves cleanly (`now`, consumer interface `ITradingSymbolReader`, shared `kcandletest`/`contractkcandletest`/`strategyscripttest`, test split, pure 1-to-1 move, gather, handler rename, `Register(router, Deps) Feature`), keeping script proxy interfaces (`IIndicatorScriptProxy`, `IContractIndicatorScriptProxy`, `IReplayProgressSink`) in `indicator`, interactive script compartments apart from background work, shared summary flights and order flow, and the sensitive `internal/infrastructure/script` compartment logic untouched. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/indicator/*_test.go` (pass under `-race`); `route_handlers.golden.txt` (exact 2 owner-name lines in `054e452c`); `wire_type_names.golden.txt` (0 diff); `cmd/server/shared_objects_test.go:173-174`; CI `TestIndicatorJourney` + script memory-cap proofs. **Code:** `internal/indicator/{delivery,repository}.go`, `cmd/server/indicator_registration.go:22-41`. `declarationdiff`: move `9e0842e5` (with mock `-rename`s incl. `MockITradingSymbolReader` and `MockIReplayProgressSink`) = 8 differ (6 test helpers, `agreedExceptions`, `externalTestImports`; 0 prod decls); gather `751bb4f4` = **0 differ** (of 10,600); handler `054e452c` = 1 differ (`agreedExceptions`). |

### Contract audit — Wave 10 (`96212fc7..65a6045c`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W10-1 | `96212fc7..025d7438` | `tradingstrategy` moves cleanly (upward interface `IStrategyBotReferenceReader` using own `TradingStrategyReferencesDto`, test split preserving every subtest and refusal text, pure 1-to-1 move, gather, handler rename, `Register(router, Deps) Feature`), keeping CRUD routes, guards, error mapping, and the single shared `TradingStrategyService` across routes, bots, replays, journal, and assistant unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/tradingstrategy/*_test.go` (pass under `-race`); `26c7d858` verified in full (below); `route_handlers.golden.txt` (exact 5 owner-name lines in `37c17d59`); CI `TestTradingStrategyJourney`. **Code:** `internal/tradingstrategy/{delivery,repository}.go`, `cmd/server/{trading_strategy_registration,upward_services}.go`. `declarationdiff`: move `bc4fae19` = 2 differ (`agreedExceptions`, `externalTestImports`; 0 prod decls); gather `04225f3c` = 1 differ (`externalTestImports` file names); handler `37c17d59` = **0 differ** (of 10,604). |
| W10-2 | `8e8292c9..65a6045c` | `pendingmessage` moves cleanly (`now`, pure 1-to-1 move, gather; no routes so no step c), keeping enqueue, dispatch, periodic trim, claim/settle timestamps, concurrent delivery limit, bot halt/signal-forget interfaces, and single shared `PendingMessageService` unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/pendingmessage/*_test.go` (pass under `-race`); `cmd/server/shared_objects_test.go:195` (single `*pendingmessage.PendingMessageService`). **Code:** `internal/pendingmessage/{repository,usecase}.go`, `cmd/server/pending_message_registration.go:22-38`. `declarationdiff`: move `f7ca0610` = 4 differ (`isInsideTransaction` + `insideTransaction` test helpers, `agreedExceptions`, `externalTestImports`; 0 prod decls); gather `65a6045c` = **0 differ** (of 10,603). |

**Orphans:** None in either wave.

### Independent verification of key invariants

1. **Pure moves (`tools/declarationdiff` and hunk purity):**
   - All 4 move commits (`03e67027`, `9e0842e5`, `bc4fae19`, `f7ca0610`, run with mock `-rename`s) produced **0 production declaration diffs** (only moved `agreedExceptions` entries, `externalTestImports` entries, and copied test helpers).
   - Qualifier-stripped `git diff -M` hunk comparison across all 95 moved production files (`strategyscript` 42, `indicator` 16, `tradingstrategy` 25, `pendingmessage` 12) confirmed **0 non-pure production files**.
   - All 4 gather commits (`75b51cf5`, `751bb4f4`, `04225f3c`, `65a6045c`) produced **0 production declaration diffs** (`751bb4f4` and `65a6045c`: 0 differ; `75b51cf5` and `04225f3c`: 1 differ each, strictly file names in `externalTestImports`).
   - All 3 handler-rename commits (`ef782294`, `054e452c`, `37c17d59`, run with handler `-rename`s) changed only handler/receiver/local names and 1 `agreedExceptions` entry.
2. **Sensitive path `internal/infrastructure/script`:**
   - All 11 touched production files (`indicator_script_compartment.go`, `indicator_script_compartment_slots.go`, `indicator_script_request.go`, `indicator_script_response.go`, `indicator_script_runner.go`, `indicator_script_shape.go`, `indicator_value_wire.go`, `indicator_values_wire.go`, `strategy_script_parameter_reader.go`, `yaegi_contract_indicator_script_proxy.go`, `yaegi_indicator_script_proxy.go`) have **0 differences** once imports and package qualifiers are stripped.
   - All sandbox limits, timeouts, grace periods, compartment slot caps, refusal texts, and error texts are untouched.
   - All 7 touched test files in `internal/infrastructure/script/tests/` differ solely in imports, package qualifiers, and `mocks.NewMockIReplayProgressSink` → `indicator.NewMockReplayProgressSink`.
   - The other 2 Sensitive paths touched (`internal/domain/service/contract_auto_order_service.go`, `internal/infrastructure/persistence/schema_migrator.go`) contain mechanical package-qualifier updates only.
3. **Struct conversions in `ea50b139` (lint S1016):**
   - `StrategyScriptParameterRequest.ToWriteDto()` (`internal/strategyscript/parameter_delivery.go:3-12`) → `StrategyScriptParameterWriteDto` (`internal/strategyscript/parameter_dto.go:22-26`): exact 3 fields in identical order (`Name string`, `Kind string`, `DefaultValue float64`); request keeps its `json:"name"/"kind"/"defaultValue"` tags and the returned DTO keeps its `json:"Name"/"Kind"/"DefaultValue"` tags.
   - `StrategyScriptParameterValueRequest.ToValueDto()` (`internal/strategyscript/parameter_delivery.go:15-22`) → `StrategyScriptParameterValueDto` (`internal/strategyscript/parameter_dto.go:15-18`): exact 2 fields in identical order with identical tags (`Name string \`json:"name"\``, `Value float64 \`json:"value"\``).
   - Zero fields dropped, added, or reordered; runtime behaviour is identical to the previous field-by-field literals.
4. **Disappeared test names (`55803e3e` and `26c7d858`) and zero edited expectations:**
   - **`TestAnUnreadableStoredUsageIsRefusedWhereverItIsUsed` (`55803e3e`):** Both subtests are preserved verbatim as `TestAnUnreadableStoredUsageIsRefusedAsASignalSource` (`ErrTradingStrategyValidation`, `"用途不對"`, now in `internal/tradingstrategy/domain_test.go:392-401`) and `TestAnUnreadableStoredUsageIsRefusedForScreening` (`ErrSymbolScreeningValidation`, in `internal/domain/models/domains/tests/symbol_screening_profile_domain_test.go:136-143`). In addition, the 3 controller refusal rows moved out of `refusal_answers_test.go` and `shared_rule_refusal_status_test.go` are preserved word-for-word (status 400 + exact JSON bodies) in `TestStrategyScriptRouterRefusesWordForWord` and `TestTradingStrategyRouterRefusesAnotherKindOfMarketWordForWord`.
   - **`TestMarketDataKindForTradingStrategiesAndBots` (`26c7d858`):** All 6 subtests are preserved verbatim across `TestMarketDataKindOfARewrittenTradingStrategy` (3 rewrite subtests, `"行情種類建立後不得更換"`, `internal/tradingstrategy/domain_test.go:509-535`), `TestABotFollowsATradingStrategyOfItsOwnKind` (3 bot-following subtests, `"這台機器人吃的是 K 線，那份交易策略吃的是合約行情"` and `"這台機器人吃的是合約行情，那份交易策略吃的是 K 線"`, `internal/domain/models/domains/tests/contract_strategy_bot_domain_test.go:524-548`), and `TestAScriptIsReplayableOnlyOverTheKindItEats` (`RequireReplayableAs`, `ErrStrategyScriptMarketDataKindMismatch`, `"吃的是合約行情"`, `internal/strategyscript/domain_test.go:449-458`). The companion split of `TestUnrecognisedKindsAndBrokenSourcesAreRefused` keeps all 8 backtest subtests in `contract_trading_strategy_backtest_domain_test.go` and both trading-strategy subtests in `TestATradingStrategyOfAnUnknownKindIsRefused` (`internal/tradingstrategy/domain_test.go:537-554`).
   - **All `*_test.go` files across both waves:** Normalized multiset diff of every `assert.*`, `require.*`, `expected*`, status code, and `EXPECT()` line confirmed **0** edited expected values (only `clockProxy` mock removals, `tradingSymbolRepository` → `tradingSymbolReader`, `strategyBotOwnerID` → `tradingStrategyOwnerID`, `errBotStorageUnreachable` → `errBotLookupUnreachable`, `spotRefusesOrderFlow` inline constant expansion, helpers consolidated into `internal/testsupport/*`, and split test wrappers).
   - **Test counts:** `go test -list . ./cmd/... ./internal/...` grew `3,189 → 3,195`; `git grep '^func (Test|Benchmark)'` grew `3,191 → 3,194` (Wave 9: -1 split, +4) `→ 3,197` (Wave 10: -1 split, +4). Nothing lost.
5. **Route goldens and protected files:**
   - `cmd/server/testdata/route_guards.golden.txt` is **byte-identical** to `c8891068` (0 diff).
   - `cmd/server/testdata/route_handlers.golden.txt` changes **exactly 17 lines** (Wave 9: 10 in `ef782294`, 2 in `054e452c`; Wave 10: 5 in `37c17d59`), strictly in the owner-name column (`*Controller` → `*Handler`).
   - `wire_type_names.golden.txt`, `schema.golden.txt`, `postman/`, `go.mod`, `go.sum`, `.github/`, `test/`, and `.sdd/REVIEW.md` are untouched.
6. **Mocks, `singleuse`, `externalTestImports`, dead code, and commit hygiene:**
   - Mocks regenerated and in sync (`CI/lint` `51920369642`: `mocks match the interfaces they are generated from: success`; all 4 moved packages have `//go:generate go tool mockgen` in `repository.go` and matching `repository_mock.go`).
   - `singleuse` baseline: **141** before and after (`go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` = 141; 11 entries moved to their new packages: 5 `strategyscript`, 2 `indicator`, 3 `tradingstrategy`, 1 `pendingmessage`; 0 new entries).
   - `externalTestImports`: all 7 additions in `cmd/server/import_levels_test.go:44-62` are external `*_test` files and each is justified — `indicator/script_failure_delivery_test.go` exercises the real `infrastructure/script` compartment failure path; `strategyscript/authorship_domain_test.go` tests `domains.AssistantReadableReason` (unmoved `assistant`) and `indicator` errors (level 7); `strategyscript/{usecase,delivery}_test.go`, `tradingstrategy/{usecase,delivery}_test.go`, and `pendingmessage/usecase_test.go` wire higher-level `service.StrategyBotService` / `tradingstrategy.TradingStrategyService` / `service.SymbolScreeningProfileService` until those features move or switch to mocks in Waves 30–34. Enforced by `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower`.
   - Dead code & import direction: zero production files belonging to `strategyscript`, `indicator`, `tradingstrategy`, or `pendingmessage` remain in `internal/{application,controller,domain}` (remaining matching files belong to unmoved `assistant` and `backtest`, plus one 7-line `orderFlowPriceStepParameter` test helper used by backtest domain tests). `go list` confirms strict lower-level-only production imports for all 4 packages.
   - All 27 commits (`c8891068..dced743d`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Wave 9 (`strategyscript`, `indicator`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

#### Wave 10 (`tradingstrategy`, `pendingmessage`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

- **Sensitive paths touched:** Mechanical package/qualifier updates only in `internal/infrastructure/script/**` (11 production files verified 0-diff after stripping imports and qualifiers), `internal/domain/service/contract_auto_order_service.go`, and `internal/infrastructure/persistence/schema_migrator.go`. Neither wave moves a Sensitive path, so `.sdd/REVIEW.md` stays unchanged.
- **Secrets / security:** None (automated scan of all added production lines found 0 hardcoded secrets, 0 raw SQL additions, 0 floating-point money fields; auth guards on all 141 routes remain byte-identical; script sandbox isolation, compartment limits, timeouts, and foreign-script error attribution remain intact).

### Next

Wave 9 (`strategyscript`, `indicator`) **PASS** and Wave 10 (`tradingstrategy`, `pendingmessage`) **PASS** (0 Important, 0 Nit; CI green on `dced743d`). Ready to proceed to Wave 11 (`autoorder`).

---

## Wave 11 — implementer

- **Date:** 2026-12-26
- **Range:** `26b2f08c..522d0ca5`, 5 commits, the first included. The commit of these sections comes after them and changes this document only.

| Commit | Message | declarationdiff |
|---|---|---|
| `26b2f08c` | `refactor(auto-order): take the time from a function` | 16: the service and those who build it |
| `7879e072` | `refactor(auto-order): ask of the strategy bots only what it writes to them` | 8: two small interfaces, the service, those who build it |
| `c0666e6e` | `refactor(auto-order): declare the transaction it writes in` | 2: the added `ITransactionRepository`, and the mock in the tests |
| `9425e4d5` | `refactor(auto-order): move it to its feature folder` | 5: three copied test helpers, `agreedExceptions`, `externalTestImports`; no production declaration |
| `522d0ca5` | `refactor(auto-order): gather it into role files` | **0 differ** |

`9425e4d5` is read with `-rename MockIXxx=MockXxx`, `-rename NewMockIXxx=NewMockXxx` and `-rename MockIXxxMockRecorder=MockXxxMockRecorder` for
`AutoOrderBotReader`, `ContractAutoOrderRepository`, `ContractOrderProxy`, `StrategyBotPositionRecorder` and `StrategyBotAutoOrderDisabler`.

### Every production line that changed by more than a package qualifier or a rename

All of them are in the first three commits, in `contract_auto_order_service.go` (now `internal/autoorder/usecase.go`) and in its
registration. `ContractAutoOrderDomain`, the message, the entity, the DTOs, the VOs, `run.go` and `step_outcome.go` have none.

| Where | Before → after | Reason |
|---|---|---|
| Field, parameter and assignment | `clockProxy IClockProxy` → `now func() time.Time` | A feature may not import `domain/interface` |
| 13 calls: `ExecuteDueAutoOrders`, `execute` (2), `open`, `recordEntryPlaced`, `followEntry`, `actOnEntry`, `resolveEntry`, `protect`, `refuseToSend`, `fail`, `reschedule`, `settle` | `clockProxy.Now()` → `now()` | The same. Every call is at the same place, so the clock is read as often and at the same moments |
| Field, parameter and assignment | `strategyBotRepository IStrategyBotRepository` → `strategyBotPositionRecorder` and `strategyBotAutoOrderDisabler` | The whole repository belongs to a higher feature. The constructor has one parameter more |
| `recordStep` | `strategyBotRepository.UpdateAutoOrderPosition(` → `strategyBotPositionRecorder.UpdateAutoOrderPosition(` | The same method of the same object, same arguments, same transaction |
| `settle` | `strategyBotRepository.DisableAutoOrderByOwner(` → `strategyBotAutoOrderDisabler.DisableAutoOrderByOwner(` | The same |
| `cmd/server/auto_order_registration.go` | `deps.clock` → `deps.clock.Now`; `deps.stored.strategyBot` is given twice | Fills the two changes above; one repository stands behind both interfaces |
| New: `ITransactionRepository`, `IStrategyBotPositionRecorder`, `IStrategyBotAutoOrderDisabler` | Added in `repository.go`, method signatures and comments copied | Consumer-side interfaces. `ITransactionRepository` stays in `domain/interface` for those who have not moved |
| `//go:generate` lines of the interfaces | New source, destination and mock names | The mocks are beside the interfaces |

### Behaviour

- **Orders:** no amount, quantity, price, rounding, exchange call, retry, client order id, claim, transaction, order of side effects or text changed.
- **Goldens:** none changed. The feature has no route, so `route_handlers.golden.txt` is byte-identical too.

### For the reviewer

1. **No step c:** a job carries the orders out. `cmd/server/auto_order_registration.go` builds the service as before.
2. **Two files stay behind for `strategybot`,** as the feature map says: `contract_auto_order_intent_domain.go` and `strategy_bot_auto_order_domain.go`.
   So do the tests of the queueing round and of the history, which drive the strategy bots.
3. **The three test files** are in `autoorder_test` and listed in `externalTestImports`: they build the service of the strategy bots.
4. **Copied test helpers:** `insideTransaction` and `isInsideTransaction` in `helpers_test.go`; `assertFigure` stays with the bot tests that use it.
5. **`bot_vo.go`** is not in the feature map: `AutoOrderBotVo` is younger than the map.
6. **`.sdd/REVIEW.md`:** the row of the auto orders now names `internal/autoorder/**` only.

## Wave 11 — checks

- Every one of the 5 commits passed the whole gate by itself, checked out in a clone: build, vet (also with the tags), lint, `singleuse`, all mocks
  deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped, in six parts on databases of
  their own) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- `c0666e6e` and `9425e4d5` were red the first time, when both ran at once: the acceptance suites of the two clones reached each other's server
  (a new person was answered with 409), and one linter refused to start beside the other. Each was green when run alone, on the same commit.
- Golden lines changed: 0. `route_guards.golden.txt`, `route_handlers.golden.txt` and every other golden are byte-identical.
- `postman/`, `go.mod`, `go.sum`, `.github/`, `test/` and `testdata/`: no change.
- The changed lines of the 45 files of `9425e4d5` that are not mocks were compared with imports and package names taken out: the production files are equal
  on both sides, apart from the `//go:generate` lines.
- No expected value edited. In the tests, the clock mock became a function, the mocks have their new names, and the constructor gets one argument more.
- Tests in `cmd` and `internal`: 3,195 before, 3,195 after, with the same names.
- `singleuse` baseline: 141, as before; seven entries follow their package.

---

## Wave 11 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 1 Pre-existing)
- **Range reviewed:** `67c4df5c..3d324f45` (6 commits total; working tree clean before report)
  - **Wave 11 (`autoorder`):** `26b2f08c..522d0ca5` (5 commits, 66 files changed outside ignored mocks and `.sdd/`, +1,101 / -1,102)
  - **Docs:** `3d324f45` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +64)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51923990998`, head `3d324f45`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual line-by-line audit of every changed production line and every production file in `internal/autoorder/` (real-money path; no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md` and `DESIGN.md` Wave 11. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse` (`-count-baseline` = 141), `tools/declarationdiff` across all 5 code commits (with mock `-rename`s on `9425e4d5`), import- and qualifier-stripped line equality across all 45 production `.go` files touched in `9425e4d5`, full before/after diff of `contract_auto_order_service.go` → `internal/autoorder/usecase.go`, automated assertion/expectation-line normalization diff across all modified `*_test.go` files, automated policy/secret/SQL/float-money/`time.Now` scan across all added production lines, `go test -list . ./cmd/... ./internal/...` (3,195) and `git grep '^func (Test|Benchmark)'` exact name parity (3,197 before/after), `go list` import graph for `internal/autoorder`, and `-race` tests on `internal/autoorder`, `internal/infrastructure/exchange/tests`, `internal/domain/models/{domains,entities}/tests`, `internal/domain/service/tests`, `internal/application/tests`, `internal/job/tests`, and `cmd/server` (import levels, route guards, route handlers, wire type names, shared objects, trusted proxies, request admission, background jobs). Storage tests, acceptance tests, script memory-cap proofs, and full mock regeneration parity relied on PR #138 CI (`51923990998`) and static inspection.

### Lead decisions respected

1. **Rename proof for binary-embedded names:** `tools/declarationdiff` with mock `-rename`s verifies `9425e4d5` (0 production declaration diffs).
2. **Real-money scope isolation:** Wave 11 moves `autoorder` alone (`26b2f08c..522d0ca5`) in step order `d → a → b` (no step c: `autoorder` has no HTTP routes), with no unrelated changes in the range.

### Contract audit — Wave 11 (`autoorder`, `26b2f08c..522d0ca5`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W11-1 | `26b2f08c` | `ContractAutoOrderService` replaces `IClockProxy` with `now func() time.Time`; all 13 `clockProxy.Now()` call sites stay at the exact same locations and evaluation moments; registration injects `deps.clock.Now` (the same `SystemClockProxy`, not `time.Now`). | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/autoorder/usecase_test.go` passes `func() time.Time { return now }` capturing the exact mutable `now` variable used by the former `clockProxy.EXPECT().Now()` stub. **Code:** All 13 call sites audited line-by-line in `internal/autoorder/usecase.go` (lines 87, 131, 165, 313, 334, 346, 372, 403, 438, 456, 505, 540, 570); `cmd/server/auto_order_registration.go:35` passes `deps.clock.Now` (`systemClock` from `cmd/server/dependencies.go:50,77`); zero `time.Now()` calls added. |
| W11-2 | `7879e072` | `strategyBotRepository` splits into two consumer-side interfaces (`IStrategyBotPositionRecorder` and `IStrategyBotAutoOrderDisabler`) using only own/stdlib types, with identical method signatures, arguments, ambient transaction participation, and side-effect order; the same `*persistence.StrategyBotRepository` is wired to both. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/autoorder/usecase_test.go` wires the same `strategyBotRepository` mock to both constructor parameters; `isInsideTransaction` assertions preserved. **Code:** `internal/autoorder/repository.go:113-125` matches `internal/domain/interface/i_strategy_bot_repository.go:52-58` verbatim; `usecase.go:534-535` (`recordStep`) and `usecase.go:586-590` (`settle`) keep exact transaction context (`transactionContext`), arguments, claim-loss guard, and side-effect order (`SaveProgress` → `DisableAutoOrderByOwner` → `pendingMessageRepository.Enqueue`); `cmd/server/auto_order_registration.go:26-27` passes `deps.stored.strategyBot` twice; `*persistence.StrategyBotRepository` uses `database.within(executionContext)` in both methods (`strategy_bot_repository.go:356-408`). |
| W11-3 | `c0666e6e` | `autoorder` declares its own `ITransactionRepository` with identical `Atomically` signature and semantics; `deps.stored.transaction` (`*persistence.TransactionRepository`) remains injected with unchanged isolation and rollback on error. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/autoorder/usecase_test.go` switches to `autoorder.NewMockTransactionRepository` with identical `insideTransaction{}` context-marking `DoAndReturn`. **Code:** `internal/autoorder/repository.go:100-104` matches `internal/domain/interface/i_transaction_repository.go` byte-for-byte; `cmd/server/auto_order_registration.go:31` still passes `deps.stored.transaction` (`*persistence.TransactionRepository`, `transaction_repository.go:17-29`, joining ambient tx or running GORM `.Transaction` with rollback on error); `recordStep` and `settle` transaction boundaries untouched. |
| W11-4 | `9425e4d5`, `522d0ca5` | Pure 1-to-1 move into `internal/autoorder` and role-file gather produce 0 production declaration changes and identical production lines once imports/qualifiers are stripped; order sizing, pricing, tick rounding, leverage, exchange calls, retries, client order IDs, claims/locks, and texts are untouched. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/autoorder/{usecase,edges_usecase,limit_entry_usecase}_test.go`, `internal/infrastructure/exchange/tests/binance_contract_order_proxy_test.go`, and `cmd/server/import_levels_test.go` pass locally under `-race`; CI `51923990998` passed all 485 storage and 21 acceptance tests. **Code:** `declarationdiff` `c0666e6e..9425e4d5` (with mock `-rename`s) = 5 differ (3 test helpers, `agreedExceptions`, `externalTestImports`; **0 production decls**); `9425e4d5..522d0ca5` = **0 differ** (of 10,605); import/qualifier-stripped comparison across all 45 production `.go` files in `9425e4d5` = **0 diffs**. |
| W11-5 | `67c4df5c..3d324f45` | Goldens byte-identical, 0 expected values edited, 3,195 tests with identical names, mocks in sync, `singleuse` baseline stays 141, `.sdd/REVIEW.md` covers all moved sensitive files without dropping prior coverage. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** 0 changes to `*.golden*`, `testdata/`, `postman/`, `go.mod`, `go.sum`, `.github/`, `test/`; `go test -list` = **3,195** (`git grep '^func (Test|Benchmark)'` = 3,197 exact identical name set); 0 edited expected values; `singleuse` = **141** (7 moved, 0 added); CI `51923990998` mocks in sync. **Code:** `.sdd/REVIEW.md:67` replaces both old paths with `internal/autoorder/**`, covering all 4 previously covered files plus `domain.go`/`entity.go`/`repository.go` (see Pre-existing P-1 below). |

**Orphans:** None. Every file in `internal/autoorder/` matches `FEATURE-MAP.csv` plus Wave 1a B3's `bot_vo.go` (`AutoOrderBotVo`) and `helpers_test.go`. Zero `autoorder` production files remain in `internal/{application,controller,domain}` (only `strategybot`-owned `contract_auto_order_intent_domain.go` and `strategy_bot_auto_order_domain.go` remain for Wave 13).

### Independent verification of key invariants

1. **Clock replacement (`26b2f08c`) — all 13 call sites verified:**
   - Every single replacement in `internal/autoorder/usecase.go` was read in context: `ExecuteDueAutoOrders` (`:87`), `execute` (`:131`, `:165`), `open` (`:313`), `recordEntryPlaced` (`:334`), `followEntry` (`:346`), `actOnEntry` (`:372`), `resolveEntry` (`:403`), `protect` (`:438`, preserving short-circuit evaluation after `call.Failure == ContractOrderFailureUncertain`), `refuseToSend` (`:456`), `fail` (`:505`), `reschedule` (`:540`), and `settle` (`:570`).
   - `cmd/server/auto_order_registration.go:35` injects `deps.clock.Now`, backed by `systemClock := clock.NewSystemClockProxy()` (`cmd/server/dependencies.go:50,77`) — the exact same clock instance as before.
2. **Split bot-write interfaces (`7879e072`) and transaction repository (`c0666e6e`):**
   - `IStrategyBotPositionRecorder.UpdateAutoOrderPosition` and `IStrategyBotAutoOrderDisabler.DisableAutoOrderByOwner` (`internal/autoorder/repository.go:113-125`) match `IStrategyBotRepository` verbatim, use zero `strategybot` types, and receive the single `deps.stored.strategyBot` (`*persistence.StrategyBotRepository`) at `cmd/server/auto_order_registration.go:26-27`.
   - Neither `UpdateAutoOrderPosition` (`usecase.go:534-535` in `recordStep`) nor `DisableAutoOrderByOwner` (`usecase.go:586-590` in `settle`) moved inside or outside a transaction, and side-effect order is identical (`SaveProgress` → `!held` check → `UpdateAutoOrderPosition` in `recordStep`; `SaveProgress` → `!held` check → `DisableAutoOrderByOwner` → `pendingMessageRepository.Enqueue` in `settle`).
   - `autoorder.ITransactionRepository` (`internal/autoorder/repository.go:100-104`) is byte-identical to `domaininterface.ITransactionRepository` and remains wired to `deps.stored.transaction` (`*persistence.TransactionRepository`, `transaction_repository.go:17-29`), preserving ambient transaction joining, isolation, and rollback on error.
3. **Pure move (`9425e4d5`), gather (`522d0ca5`), and full real-money code read:**
   - `tools/declarationdiff` confirmed **0 production declaration changes** on `9425e4d5` (5 test/tool diffs: `assertFigure` kept in `contract_auto_order_queue_application_test.go`, `insideTransaction`/`isInsideTransaction` in `helpers_test.go`, 7 moved `agreedExceptions` entries, 3 `externalTestImports` entries) and **0 differ, of 10,605 names** on `522d0ca5`.
   - Import- and qualifier-stripped comparison of all 45 production `.go` files touched in `9425e4d5` (moved files plus `cmd/server/auto_order_registration.go`, `strategy_bot_service.go`, `binance_contract_order_proxy.go`, `contract_auto_order_repository.go`, `strategy_bot_repository.go`, `schema_migrator.go`, `contract_auto_order_execution_job.go`, entities, DTOs) confirmed **0 non-qualifier diffs** (apart from `//go:generate` directives).
   - Full line-by-line read of `internal/autoorder/{usecase,domain,repository,entity,run,step_outcome,dto,position_dto,vo,position_vo,bot_vo,contract_order_vo}.go` confirmed zero changes to order quantity, limit price or tick-size rounding (`Floor` for long, `Ceil` for short, `Round(0)` for SL/TP), leverage, exchange call sequences, retry windows (`5s`/`5m`/`2m`), client order IDs (`gt-ao-%d-{close,open,sl,tp}`), idempotency lookups, replica claim/lock guards (`Claim`, `SaveProgress`, `errContractAutoOrderClaimLost`, `executionTimeout - 1s` call deadline, `WithoutCancel` write deadline), or refusal/Telegram texts.
   - `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm `internal/autoorder` (level 7) imports only lower-level features (`market` 0, `tradingsymbol` 1, `binancetradingkey` 2, `position` 5, `pendingmessage` 6) and `utilities/nullabledecimal`, with zero old-layer or infrastructure imports.
4. **Goldens, tests, expectations, mocks, `singleuse`, and commit hygiene:**
   - Zero golden files (`route_guards.golden.txt`, `route_handlers.golden.txt`, `wire_type_names.golden.txt`, `schema.golden.txt`), `testdata/`, `postman/`, `go.mod`, `go.sum`, `.github/`, `test/`, or `README.md` touched across `67c4df5c..3d324f45`.
   - Automated assertion/expectation normalization diff across all modified `*_test.go` files confirmed **0 edited expected values** (only removal of the `clockProxy.EXPECT().Now()` line and retention of the byte-identical `assertFigure` helper in `contract_auto_order_queue_application_test.go`).
   - Test count: `go test -list . ./cmd/... ./internal/...` = **3,195**; `git grep '^func (Test|Benchmark)'` = **3,197 before and 3,197 after**, with the exact identical sorted list of test names.
   - Mocks in sync (consolidated `//go:generate go tool mockgen` in `internal/autoorder/repository.go` → `repository_mock.go`, old `domain/interface/mocks/mock_i_*` deleted, CI `51923990998` clean); `singleuse` baseline = **141** (7 moved, 0 added).
   - All 6 commits in `67c4df5c..3d324f45` have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and English Conventional Commits; `3d324f45` modifies only `REVIEW-REPORT.md`.
5. **Sensitive paths coverage (`.sdd/REVIEW.md:67`):**
   - Verified zero files previously matched by the two dropped entries (`internal/application/contract_auto_order_execution_application.go`, `internal/domain/service/contract_auto_order_*.go`) remain outside `internal/autoorder/**`. All 4 moved files are covered, and `internal/autoorder/**` additionally expands Sensitive coverage to `domain.go` (679 lines of pricing, rounding, SL/TP, and refusal rules), `entity.go`, `repository.go`, `dto.go`, and `vo.go`. `internal/infrastructure/exchange/**`, `internal/infrastructure/security/**`, and `internal/binancetradingkey/**` remain Sensitive. See Pre-existing P-1 below for adjacent files that were never listed prior to Wave 11.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `internal/autoorder/**`, `internal/infrastructure/exchange/binance_contract_order_proxy.go` (qualifier-only), `internal/infrastructure/persistence/schema_migrator.go` (qualifier-only), `.sdd/REVIEW.md`.
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism, or `time.Now()` across all added production lines).

#### Nit

None.

#### Pre-existing

1. **`.sdd/REVIEW.md:67`** — Real-money adjacent files outside `internal/autoorder/**` were never listed in `.sdd/REVIEW.md` Sensitive paths prior to Wave 11 and remain uncovered:
   - `internal/domain/models/domains/contract_auto_order_intent_domain.go:13-92` and `internal/domain/models/domains/strategy_bot_auto_order_domain.go:10-38` (moving to `internal/strategybot/auto_order_domain.go` in Wave 13), which compute `OpenQuantity`/`Leverage`/`TargetPosition` for real-money orders and gate enabling auto-order (`RequireEnableable`);
   - `internal/infrastructure/persistence/contract_auto_order_repository.go:79-133` (moving to `internal/infrastructure/postgres/contract_auto_order_repository.go` in Wave 16), which enforces the single-replica `Claim` and `SaveProgress` ownership checks preventing duplicate order execution across replicas;
   - `cmd/server/auto_order_registration.go:20-42` (folding into `cmd/server/dependencies.go` in Wave 17), which wires `ContractAutoOrderService` (`deps.clock.Now`, `deps.stored.strategyBot`, `deps.stored.transaction`, `deps.outside.contractOrder`, timeouts).
   - *Scenario:* A small future PR (≤300 lines) weakening an affordability/minimum-notional guard in `ContractAutoOrderIntentDomain.openQuantity`, dropping the `WHERE claimed_by = ?` ownership filter in `ContractAutoOrderRepository.SaveProgress`, or miswiring `auto_order_registration.go` would not match any Sensitive path in `.sdd/REVIEW.md` and would be classified `Low` risk by `/pr-prep` instead of `High`. (Not a regression of Wave 11 — none of these files matched the dropped `application`/`domain/service` rows either, matching all earlier moved Sensitive features; worth considering for `.sdd/REVIEW.md` in Waves 13/16/35.)

### Lead decision on the Pre-existing finding

The four files it names are Sensitive paths from now on, although no wave has moved them yet: `contract_auto_order_intent_domain.go`,
`strategy_bot_auto_order_domain.go`, `contract_auto_order_repository.go` and `cmd/server/auto_order_registration.go`. The table of `.sdd/REVIEW.md`
lists them with their places of today and after the move. The waves that move them (13, 16 and 17) delete the old path, as for every other row.

### Next

Wave 11 (`autoorder`) **PASS** (0 Important, 0 Nit, 1 Pre-existing; CI green on `3d324f45`). Ready to proceed to Wave 12 (`backtest`).

---

## Wave 12 — implementer

- **Date:** 2026-12-26
- **Range:** `b3dd4d2c..1266f748`, 13 commits, the first included. The commit of these sections comes after them and changes this document only.

| Commit | Message | declarationdiff |
|---|---|---|
| `b3dd4d2c` | `docs(review): count the auto order files outside its feature as sensitive` | documents only |
| `8a8ab707` | `refactor(backtest): take the time and the wait from functions` | 74: four services, the runner's `end`, their registration, and the tests that build them |
| `0cfdc8e2` | `refactor(backtest): declare the transaction its runs are written in` | 9: the added interface and its mock, and the tests that build the run service; the service's own type differs by its qualifier only |
| `8a15a5c7` | `refactor(backtest): ask of the symbols only how one is registered` | 40: three services, two added interfaces with their mocks, tests |
| `21f3119e` | `test(backtest): part its tests from the ones of what stands beside and above it` | 83: tests and `testsupport` only |
| `8c10ee45` | `refactor(backtest): keep the name of its folder free inside the calculations` | 3: a local `backtest` is now `backtestDomain` |
| `de87182f` | `refactor(backtest): move what its reports and requests carry into a folder of its own` | 1: `agreedExceptions` |
| `ee321c1a` | `refactor(backtest): move the calculations and the runs that keep their results` | **0 differ** with the renames below |
| `cb1f92f0` | `refactor(backtest): move the replays, the queue and the runner beside them` | 1: `agreedExceptions` |
| `0ac828d3` | `refactor(backtest): move what submits and reads them over HTTP` | 1: `agreedExceptions` |
| `ad51bacc` | `refactor(backtest): gather its files by role` | **0 differ** |
| `c9fe6ebc` | `refactor(backtest): call what answers over HTTP a handler` | 1 with the renames below: a test whose local `strategyBacktestController` follows |
| `1266f748` | `refactor(backtest): register its routes where it lives` | 17: `Deps`, `Feature`, `Register`, and the registrations in `cmd/server` that read the feature |

- `ee321c1a` is read with `-rename MockIXxx=MockXxx`, `-rename NewMockIXxx=NewMockXxx` and `-rename MockIXxxMockRecorder=MockXxxMockRecorder` for
  `BacktestRunRepository` and `BacktestRunResultRepository`.
- `c9fe6ebc` is read with `-rename XxxController=XxxHandler`, `-rename NewXxxController=NewXxxHandler` and the same for the lower-case name, for
  `Backtest`, `BacktestRun` and `TradingStrategyBacktest`.

### Every production line that changed by more than a package qualifier or a rename

| Where | Before → after | Reason |
|---|---|---|
| Fields, parameters and assignments of the spot, contract, walk-forward and run services | `clockProxy IClockProxy` → `now func() time.Time`; the run service also gets `sleep func(time.Duration)` | A feature may not import `domain/interface` |
| Every call in those services and in `backtestRunner.end` | `clockProxy.Now()` → `now()`; `clockProxy.Sleep(…)` → `sleep(…)` | The same. Every call is at the same place |
| Field, parameter and type of the run service | `domaininterface.ITransactionRepository` → the feature's own, method and comment copied | The original stays for those who have not moved |
| Fields, parameters and types of the spot, portfolio and contract services | `ITradingSymbolRepository` and `IContractTradingSymbolRepository` → `ITradingSymbolReader` and `IContractTradingSymbolReader` | They call `FindBySymbol` only. The same repositories stand behind both |
| `ToSleeve`, `NewContractBacktestDomain`, `NewTradingStrategyBacktestDomain` | local `backtest` → `backtestDomain` | The local would hide the package name |
| `cmd/server/backtest_registration.go` → `Register` in `delivery.go` | The same constructions with the same arguments, then the same seven routes behind the same guard | Step c. `foundation` became the named fields of `Deps` |
| `cmd/server`: assistant, screening, trade journal, replica, jobs, shutdown | `backtestFeature` → `backtest.Feature`, its fields exported; `signalSource` → `SignalSourceService` | The same objects |
| `//go:generate` lines of the interfaces | New source, destination and mock names | The mocks are beside the interfaces |

### Behaviour

- **Results:** no line of a simulation, fill, fee, rounding, metric or their texts changed, apart from the local renamed in the three functions above.
- **Goldens:** seven lines of `route_handlers.golden.txt`, in the owner-name column only, in `c9fe6ebc`. The two golden reports of the
  spot replays moved with their test, byte for byte.

### For the reviewer

1. **Four move commits, not the five of the design.** The design parts them into spot, contract, recurring deposit and portfolio, sweep and
   walk-forward, and runs. The compiler does not allow that: the spot replay uses the recurring deposits and the portfolio, and the contract
   replays, the walk-forward validation and the runs use unexported names of the spot replay. Exporting them only to part the commits would have been
   a change of its own. So they go by layer: data, calculations with the runs' model, services, HTTP.
2. **`stored_json_golden_test.go` and its samples stay in `domain/models/dto/tests`.** One walker checks the stored JSON of several features, and an old
   layer may import a moved feature.
3. **`externalTestImports` has no new entry:** every moved test is in package `backtest`.
4. **`21f3119e` turns three table cases into three tests** (an unknown sizing mode twice, a contract without a specification once), because their tables
   also hold cases of the strategy bots. Inputs, statuses and texts are the same.
5. **`signal_source_usecase.go`** is not in the feature map: the service is younger than the map.
6. **Left for their own waves:** the two repositories in `persistence` and the two jobs.

## Wave 12 — checks

- Every one of the 13 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped) and
  acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- Two commits were red the first time and were amended before anything was pushed: the parted tests left an unused constant, and the first move
  left one mock with an import line the generator writes differently.
- Golden lines changed: 7, listed above. `route_guards.golden.txt` is byte-identical. `test/` and `postman/`: no change.
- No expected value edited. Names of constants in the assertions changed, and three assertions on the length of the pauses replace the ones the
  clock mock made.
- Tests by name: none gone, three new. In `cmd` and `internal`: 3,195 before, 3,198 after.
- `singleuse` baseline: 141, as before; three entries follow their package.

---

## Wave 12 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `1681ddb2..b4a69bfb` (14 commits total; working tree clean before report)
  - **Wave 12 (`backtest` + Wave 11 lead decision):** `b3dd4d2c..1266f748` (13 commits, 288 files changed outside ignored mocks and `.sdd/`, +17,362 / -18,447)
  - **Docs:** `b4a69bfb` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +74)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51929540189`, head `b4a69bfb`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual line-by-line audit of every non-move production diff (`b3dd4d2c`, `8a8ab707`, `0cfdc8e2`, `8a15a5c7`, `8c10ee45`, `c9fe6ebc`, `1266f748`), full inspection of test-split commit `21f3119e`, and automated move-purity verification across `de87182f`, `ee321c1a`, `cb1f92f0`, `0ac828d3`, and `ad51bacc` (no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md` and `DESIGN.md` Wave 12. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse` (`-count-baseline` = 141), `tools/declarationdiff` across all 12 code commits (with mock `-rename`s on `ee321c1a` and handler `-rename`s on `c9fe6ebc`), full-file import- and qualifier-stripped production line equality across all 130 moved production files and 22 modified external production files in `8c10ee45..0ac828d3`, automated assertion/expectation-line normalization diff across all modified `*_test.go` files, automated policy/secret/SQL/float-money/`time.Now`/`time.Sleep` scan across all added non-move production lines, `go test -list . ./cmd/... ./internal/...` (3,198) and `git grep '^func (Test|Benchmark)'` exact name parity (3,197 → 3,200), `go list` import graph for `internal/backtest`, exhaustive listing of all 399 remaining files in `internal/{application,controller,domain}`, and `-race` tests on `internal/backtest`, `internal/controller/tests`, `internal/application/...`, `internal/domain/...`, `internal/job/tests`, and `cmd/server` guards (`TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower`, `TestEveryRouteButTheDeliberatelyOpenOnesRequiresSignIn`, `TestEveryRouteKeepsItsGuardsInOrder`, `TestEveryRouteReachesItsOwnHandler`, `TestAMalformedBodyIsAnsweredWithTheSameTypeNames`, `TestInvalidTrustedProxiesStopStartup`, plus shared-objects tests; loopback-binding `TestServerKeepsAStreamOpenPastTheReadTimeoutButDropsASlowBody`, storage tests, acceptance tests, script memory-cap proofs, and full mock regeneration parity relied on PR #138 CI `51929540189` and static inspection).

### Lead decisions respected

1. **Wave 11 Pre-existing finding (`b3dd4d2c`):** Recorded in `REVIEW-REPORT.md` under Wave 11 and applied to `.sdd/REVIEW.md:68-70` with all four real paths verified on disk (`internal/domain/models/domains/contract_auto_order_intent_domain.go`, `internal/domain/models/domains/strategy_bot_auto_order_domain.go`, `internal/infrastructure/persistence/contract_auto_order_repository.go`, `cmd/server/auto_order_registration.go`) and their post-move target paths (`internal/strategybot/auto_order_domain.go`, `internal/infrastructure/postgres/contract_auto_order_repository.go`, `cmd/server/dependencies.go`).
2. **Rename proof for binary-embedded names:** `tools/declarationdiff` with `-rename` verifies mock renames in `ee321c1a` (0 differ) and handler renames in `c9fe6ebc` (1 test local var).
3. **Owner-name column in `route_handlers.golden.txt`:** Only the owner-name column changes on `c9fe6ebc` (7 lines); `route_guards.golden.txt` remains byte-identical.
4. **Four move commits by layer instead of DESIGN's five by sub-area:** Accepted as sound — spot, contract, recurring-deposit, portfolio, walk-forward, and run calculations share unexported internals (`backtestUnitCapital`, `positionTerms`, `fillTiming`, `dcaPlan`, `openTimesOf`, `tradeStartIndex`, `depositCalendarOver`, `pacedBy`, `requireOrderFlowReach`), so moving by layer (`de87182f` data → `ee321c1a` domain/entities/run repositories → `cb1f92f0` services/runner → `0ac828d3` HTTP delivery) avoids artificially exporting internals purely to split commits.

### Contract audit — Wave 12 (`backtest`, `b3dd4d2c..1266f748`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W12-1 | `b3dd4d2c` | Wave 11 lead decision recorded in `REVIEW-REPORT.md`; all four auto-order adjacent files added to Sensitive paths of `.sdd/REVIEW.md` with their exact real paths today and after their moves. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Docs:** `REVIEW-REPORT.md` adds "Lead decision on the Pre-existing finding"; `.sdd/REVIEW.md:68-70` lists all four paths; `ls -la` confirmed all four files exist at those exact paths on disk. |
| W12-2 | `8a8ab707` | Step d replaces `IClockProxy` with `now func() time.Time` (and `sleep func(time.Duration)` on `BacktestRunService`) at the exact same call sites; registration injects `deps.clock.Now` and `deps.clock.Sleep` from the single `SystemClockProxy`. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/backtest/{run_delivery,run_usecase}_test.go` replace `clockProxy.EXPECT().Sleep(time.Second)` in all 3 wait tests with explicit `time.Second` pause assertions and default to `testsupport.NeverSleeps(t)` / `testsupport.NeverReadsTime(t)`. **Code:** All 20 `clockProxy.Now()` → `now()` call sites (`BacktestRunService` 7, `backtestRunner.end` 1, `BacktestService` 4, `BacktestWalkForwardValidationService` 1, `ContractBacktestService` 7) and 1 `clockProxy.Sleep(backtestRunWaitPoll)` → `sleep(backtestRunWaitPoll)` audited line-by-line; `cmd/server/backtest_registration.go` (later `internal/backtest/delivery.go`) receives `deps.clock.Now` and `deps.clock.Sleep` from `systemClock := clock.NewSystemClockProxy()` (`cmd/server/dependencies.go:51,62,81`); zero `time.Now()` or `time.Sleep()` added. |
| W12-3 | `0cfdc8e2`, `8a15a5c7` | `backtest` declares its own `ITransactionRepository`, `ITradingSymbolReader`, and `IContractTradingSymbolReader` with copied signatures; the same concrete persistence repositories are injected with identical transaction semantics. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `0cfdc8e2` assertion diff = `-0 / +0`; `8a15a5c7` assertion diff = strictly 15 mock field renames (`*TradingSymbolRepository` → `*TradingSymbolReader`). **Code:** `internal/backtest/repository.go:35-51` copies `Atomically` verbatim from `domaininterface.ITransactionRepository` and `FindBySymbol` verbatim from `tradingsymbol.{ITradingSymbolRepository,IContractTradingSymbolRepository}`; wired to `deps.stored.transaction` (`*persistence.TransactionRepository`), `deps.stored.tradingSymbol` (`*persistence.TradingSymbolRepository`), and `deps.stored.contractTradingSymbol` (`*persistence.ContractTradingSymbolRepository`) (`cmd/server/repositories.go:72,98,99`); transaction boundaries in `BacktestRunService` untouched. |
| W12-4 | `8c10ee45` | Local variable `backtest` renamed to `backtestDomain` in `BacktestReplayDomain.ToSleeve`, `NewContractBacktestDomain`, and `NewTradingStrategyBacktestDomain` so the `backtest` package name is not shadowed; nothing else changes and no shadowing alters meaning. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Code:** `declarationdiff 21f3119e 8c10ee45` reports exactly those 3 declarations (3 differ, of 10,619); full function reads of `ToSleeve`, `NewContractBacktestDomain`, and `NewTradingStrategyBacktestDomain` confirm zero existing `backtestDomain` identifiers in scope, every reference updated, and zero other edits. |
| W12-5 | `de87182f`, `ee321c1a`, `cb1f92f0`, `0ac828d3`, `ad51bacc` | Four-commit layer move and role-file gather produce 0 production declaration changes and identical production lines once imports and package qualifiers are stripped; simulation, fills, fees, rounding, metrics, and texts are untouched. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/backtest` passes under `-race` (`3.04s`); spot replay goldens (`single_position_close.golden.json`, `single_position_next_open_split.golden.json`) moved `R100` (byte-identical) into `internal/backtest/testdata/`; CI `51929540189` passed 485 storage + 21 acceptance tests. **Code:** `declarationdiff` = 1 (`agreedExceptions`) on `de87182f`, `cb1f92f0`, `0ac828d3`, **0 differ** on `ee321c1a` (with mock `-rename`s), and **0 differ** (of 10,619) on `ad51bacc`; full-file import- and qualifier-stripped comparison across `8c10ee45..0ac828d3` confirmed **0 non-identical** files among all 130 moved production files and all 22 modified external production files. |
| W12-6 | `21f3119e` | Three backtest cases split out of tables shared with strategy-bot cases preserve every input, status, sentinel, and text verbatim; no expected value edited anywhere; test count grows 3,195 → 3,198 with 0 tests removed. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** All 3 split tests (`TestABacktestSizedByAnUnknownModeAnswersWithTheStatusOfABacktest` in `delivery_test.go`, `TestReplayingAContractWithoutATradingSpecificationIsRefusedInWords` in `contract_delivery_test.go`, `TestABacktestSizedByAnUnknownModeIsRefusedAsABacktest` in `domain_test.go`) match the removed rows in `shared_rule_refusal_status_test.go`, `refusal_answers_test.go`, and `wrapped_refusal_text_test.go` byte-for-byte (input, status 400, sentinel, `BacktestFieldName` check, exact JSON/text); `go test -list . ./cmd/... ./internal/...` = **3,198** (`git grep '^func (Test|Benchmark)'` = 3,197 → 3,200, 0 gone, exact 3 added); 0 expected values edited across all commits. |
| W12-7 | `c9fe6ebc`, `1266f748`, `b4a69bfb` | Controllers renamed to handlers with only the 7 owner-name lines changing in `route_handlers.golden.txt`; `route_guards.golden.txt` byte-identical; `Register(router, Deps) Feature` preserves all wiring, routes, and guards; mocks in sync; `singleuse` = 141; no dead code left in old layers; `b4a69bfb` touches only `REVIEW-REPORT.md`. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `TestEveryRouteKeepsItsGuardsInOrder`, `TestEveryRouteReachesItsOwnHandler`, `TestAMalformedBodyIsAnsweredWithTheSameTypeNames`, `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` pass under `-race`; CI `51929540189` mocks in sync; `singleuse` = **141** (3 moved, 0 added). **Code:** `route_guards.golden.txt` 0 diff; `route_handlers.golden.txt` exact 7 owner-name lines in `c9fe6ebc`; `declarationdiff` on `c9fe6ebc` (with handler `-rename`s) = 1 local var in `submitted_decimal_refusal_test.go`; `internal/backtest/delivery.go:83-130` (`Register`) verified argument-by-argument against old `cmd/server/backtest_registration.go`; 0 stray backtest files in `internal/{application,controller,domain}` (only Wave 15 `assistantqueries`, shared `stored_json_golden_test.go`, Wave 16 `persistence` repositories, Wave 17 `job` runners remain); `b4a69bfb` modifies `REVIEW-REPORT.md` only. |

**Orphans:** None. Every file in `internal/backtest/` corresponds to `FEATURE-MAP.csv` plus Wave 1a S1's `signal_source_usecase.go` and the two byte-identical golden JSONs under `internal/backtest/testdata/`.

### Independent verification of key invariants

1. **Auto-order Sensitive paths (`b3dd4d2c`):**
   - Verified `.sdd/REVIEW.md:68-70` adds all four files with real paths present on disk and accurate target paths for Waves 13, 16, and 17, and `REVIEW-REPORT.md` records the lead decision under Wave 11.
2. **Clock and sleep replacement (`8a8ab707`):**
   - Audited all 20 `clockProxy.Now()` → `now()` call sites (`BacktestRunService`: `Submit`, `Get` x2, `Cancel`, `ClaimAndRun`, `FailInterruptedRuns`, `DeleteExpiredRuns`; `backtestRunner.end`: 1; `BacktestService`: `ValidateBacktest`, `ValidateTradingStrategyBacktest`, `replayScript`, `replayTradingStrategy`; `BacktestWalkForwardValidationService`: `ValidateWalkForwardValidation`; `ContractBacktestService`: `ValidateContractBacktest`, `ValidateContractTradingStrategyBacktest`, `ValidateContractBacktestBatch`, `ValidateContractTradingStrategyBacktestBatch`, `RunContractBacktest`, `RunContractBacktestOn`, `RunContractTradingStrategyBacktest`) and the 1 `clockProxy.Sleep(backtestRunWaitPoll)` → `sleep(backtestRunWaitPoll)` in `BacktestRunService.Get`.
   - Registration passes `deps.clock.Now` and `deps.clock.Sleep` backed by the single `systemClock := clock.NewSystemClockProxy()` (`cmd/server/dependencies.go:51,62,81`).
   - All 3 wait-polling tests (`TestGetBacktestRunEndpointWaitsUntilTheRunEnds`, `TestGetBacktestRunEndpointGivesUpWaitingAfterAMinuteAtMost`, `TestBacktestRunServiceAnswersAWaitingReadOnceWaitingIsStopped`) assert exact `time.Second` pauses and call counts equivalent to the former `clockProxy.EXPECT().Sleep(time.Second)` expectations.
3. **Consumer interfaces (`0cfdc8e2`, `8a15a5c7`) and local rename (`8c10ee45`):**
   - `backtest.ITransactionRepository`, `backtest.ITradingSymbolReader`, and `backtest.IContractTradingSymbolReader` (`internal/backtest/repository.go:35-51`) match the original signatures verbatim and stay wired to `*persistence.TransactionRepository`, `*persistence.TradingSymbolRepository`, and `*persistence.ContractTradingSymbolRepository` (`cmd/server/repositories.go:72,98,99`).
   - `8c10ee45` changes only local `backtest` → `backtestDomain` in `ToSleeve`, `NewContractBacktestDomain`, and `NewTradingStrategyBacktestDomain` with zero shadowing changes and zero other edits (`declarationdiff` = 3 differ).
4. **Move purity (`de87182f`, `ee321c1a`, `cb1f92f0`, `0ac828d3`) and gather (`ad51bacc`):**
   - `tools/declarationdiff` confirmed **0 production declaration changes** on all 4 move commits (1 `agreedExceptions` entry each on `de87182f`, `cb1f92f0`, `0ac828d3`; **0 differ** on `ee321c1a` with mock `-rename`s) and **0 differ, of 10,619 names** on `ad51bacc`.
   - Full-file comparison across `8c10ee45..0ac828d3` with package clauses, imports, `//go:generate` lines, and package qualifiers stripped confirmed **0 non-identical files** across all 130 moved production files and all 22 modified external production files (including `internal/infrastructure/persistence/schema_migrator.go`, the only Sensitive path touched in the wave).
   - `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm `internal/backtest` (level 8) imports only lower-level features (`market` 0, `user` 0, `tradingsymbol` 1, `kcandle` 2, `contractmarketdata` 3, `contractkcandle` 4, `contractorderflow` 5, `position` 5, `strategyscript` 6, `indicator` 7, `tradingstrategy` 7) and `utilities/{submitteddecimal,wiretypename}`, with **0** new entries in `externalTestImports` (every test lives in package `backtest`).
5. **Split tests (`21f3119e`), zero edited expectations, and test counts:**
   - All 3 split table cases match their removed rows verbatim:
     - `shared_rule_refusal_status_test.go` → `TestABacktestSizedByAnUnknownModeAnswersWithTheStatusOfABacktest` (`internal/backtest/delivery_test.go`): `"positionSizingMode":"martingale"`, HTTP 400, `{"message":"backtest validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一"}`.
     - `refusal_answers_test.go` → `TestReplayingAContractWithoutATradingSpecificationIsRefusedInWords` (`internal/backtest/contract_delivery_test.go`): unregistered `"BTCUSDT"`, `POST /contract-backtests`, HTTP 400, `{"message": "backtest validation failed: 這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——請先把它加入合約追蹤名單，等規格刷新之後再重演"}`.
     - `wrapped_refusal_text_test.go` → `TestABacktestSizedByAnUnknownModeIsRefusedAsABacktest` (`internal/backtest/domain_test.go`): `PositionSizingMode = "martingale"`, `ErrBacktestValidation`, exact message, and `BacktestFieldName` false check.
   - Automated assertion/expectation normalization diff confirmed **0 edited expected values** across all commits (0 diff on all 4 moves, `0cfdc8e2`, `c9fe6ebc`, `1266f748`; mock/constant renames with identical values and `indicatortest.SignalsSaying` extraction on `8a15a5c7` and `21f3119e`; 3 pause assertions on `8a8ab707`).
   - Test counts: `go test -list . ./cmd/... ./internal/...` = **3,198** (up from 3,195); `git grep '^func (Test|Benchmark)'` = **3,197 → 3,200** with **0 gone** and exactly those 3 new tests added.
6. **Goldens, mocks, `singleuse`, dead code, and commit hygiene:**
   - `route_guards.golden.txt`, `wire_type_names.golden.txt`, `schema.golden.txt`, `postman/`, `go.mod`, `go.sum`, `.github/`, and `test/` are untouched.
   - `route_handlers.golden.txt` changes exactly 7 lines in `c9fe6ebc`, strictly in the owner-name column (`BacktestRunController` → `BacktestRunHandler` x3, `BacktestController` → `BacktestHandler` x2, `TradingStrategyBacktestController` → `TradingStrategyBacktestHandler` x2).
   - Mocks regenerated into `internal/backtest/repository_mock.go` and verified in sync by CI (`51929540189`); `singleuse` baseline = **141** (3 entries moved to `internal/backtest`, 0 added).
   - Exhaustive check of all 399 remaining files in `internal/{application,controller,domain}` confirmed zero stray backtest production or test files (only Wave 15 `assistantqueries/trading_strategy_backtest_assistant_query.go` + test and shared `domain/models/dto/tests/stored_json_golden_test.go` + samples remain; persistence repositories and jobs stay for Waves 16 and 17).
   - All 14 commits in `1681ddb2..b4a69bfb` have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `.sdd/REVIEW.md` (`b3dd4d2c`, adds four real-money adjacent paths) and `internal/infrastructure/persistence/schema_migrator.go` (mechanical `entities.` → `backtest.` qualifier update only, 0 diff when stripped).
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism, `time.Now()`, or `time.Sleep()` across all added non-move production lines; all 7 backtest HTTP routes keep `RequiresSignIn` and unchanged error-status/non-probing 404 semantics).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 12 (`backtest`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `b4a69bfb`). Ready to proceed to Wave 13 (`strategybot`).

---

## Wave 13 — implementer

- **Date:** 2026-12-26
- **Range:** `46c852e3..ffdb7491`, 11 commits, the first included. The commit of these sections comes after them and changes this document only.

| Commit | Message | declarationdiff |
|---|---|---|
| `46c852e3` | `refactor(strategy-bot): take the time from a function` | 27: the service, the round application, their registration, and the tests that build them |
| `672f532c` | `refactor(strategy-bot): declare the transaction its rounds are written in` | 6: the added interface, and the tests that build the service; the service's own type differs by its qualifier only |
| `49988803` | `refactor(strategy-bot): ask of the contracts only how one is registered` | 5: the added interface, the service's type and constructor, `PlanRoundPosition` and `settle` |
| `901ac163` | `refactor(strategy-bot): ask for the journal link through an interface` | 5: the added interface, the round application's type and constructor, `composeRoundMessage`, one test fixture |
| `8b539be8` | `test(strategy-bot): part what its tests share from the tests that stay` | 7: tests only |
| `c65231ff` | `refactor(strategy-bot): move what a bot is and how it judges into a folder of its own` | 2: `agreedExceptions`, `externalTestImports` |
| `7fceae2b` | `refactor(strategy-bot): move what keeps, claims and plays the bots beside them` | 2 with the renames below: `agreedExceptions`, `externalTestImports` |
| `ed6a2821` | `refactor(strategy-bot): move what answers for them over HTTP` | **0 differ** |
| `cf3166be` | `refactor(strategy-bot): gather its files by role` | 1: `externalTestImports`, a test file's new name |
| `c1854a90` | `refactor(strategy-bot): call what answers over HTTP a handler` | **0 differ** with the renames below |
| `ffdb7491` | `refactor(strategy-bot): register its routes where it lives` | 8: `Deps`, `Feature`, `Register`, and the registrations in `cmd/server` that read the feature |

- `7fceae2b` is read with `-rename MockIXxx=MockXxx`, `-rename NewMockIXxx=NewMockXxx` and `-rename MockIXxxMockRecorder=MockXxxMockRecorder` for
  `StrategyBotRepository`, `StrategyBotRunRecordRepository` and `JournalLinkOfferer`.
- `c1854a90` is read with `-rename StrategyBotController=StrategyBotHandler`, `-rename NewStrategyBotController=NewStrategyBotHandler` and
  `-rename strategyBotController=strategyBotHandler`.

### Every production line that changed by more than a package qualifier or a rename

| Where | Before → after | Reason |
|---|---|---|
| Field, parameter and assignment of `StrategyBotService` and `StrategyBotRunApplication` | `clockProxy IClockProxy` → `now func() time.Time` | A feature may not import `domain/interface` |
| `StartStrategyBot`, `ClaimDueStrategyBots`, `ClaimStrategyBot`, `RequireCurrentMarket`, `RecordRound`, `readSignals` | `clockProxy.Now()` → `now()` | The same. Six calls, each at the same place |
| Field, parameter and type of the service | `domaininterface.ITransactionRepository` → the feature's own, method and comment copied | The original stays for those who have not moved |
| Field, parameter and assignment of the service; `PlanRoundPosition`, `settle` | `contractTradingSymbolRepository IContractTradingSymbolRepository` → `contractTradingSymbolReader IContractTradingSymbolReader` | It calls `FindBySymbol` only. The same repository stands behind it |
| Field, parameter and assignment of the round application; `composeRoundMessage` | `tradeJournalLinkService *service.TradeJournalLinkService` → `journalLinkOfferer IJournalLinkOfferer` | The journal is on level 9 and has not moved. The same service stands behind it, called once at the same place |
| `cmd/server/strategy_bot_registration.go` → `Register` in `delivery.go` | The same constructions with the same arguments, then the same eleven routes in the same order behind the same guards | Step c. `foundation` became the named fields of `Deps` |
| `cmd/server`: `dependencies.go`, `background_jobs.go` | `strategyBotFeature` → `strategybot.Feature`; `run` → `Rounds` | The same object: the scan and the run-now route still share it |
| `cmd/server`: `strategy_bot_registration.go`, `upward_services.go` | `clock` → `clock.Now` | The clock is a function now |
| `//go:generate` lines of the interfaces | New source, destination and mock names | The mocks are beside the interfaces |

### Behaviour

- **State machine, claims, transactions, order of side effects, enable and disable rules:** no line changed apart from the six reads of the time.
- **Guards:** switching auto orders on and off still needs a web sign-in (`RequiresWebSignIn`); the other nine routes need a sign-in.
- **Goldens:** eleven lines of `route_handlers.golden.txt`, in the owner-name column only, in `c1854a90`.
- **Type names in the answers to an unreadable body** still show `models.`, through `wiretypename`.

### For the reviewer

1. **Sensitive paths.** `.sdd/REVIEW.md` follows the two auto order files in each commit that moves them; both are now
   `internal/strategybot/auto_order_domain.go`. **For the lead to decide:** `EnableAutoOrder`, `DisableAutoOrder` and the queueing in `RecordRound` are
   in `usecase.go`, and the web sign-in guard is now in `delivery.go`. Neither was listed before and neither is now. `internal/strategybot/**`
   would cover them.
2. **The use case tests are in package `strategybot_test`,** the other tests in `strategybot`. The round tests build the real
   `TradeJournalLinkService`, which imports `strategybot`, so they cannot be inside; the others share constants with them. One new entry in `externalTestImports`:
   `round_usecase_test.go` with `domain/service`, until the journal moves. The entries of the lower features became shorter.
3. **`IJournalLinkOfferer` was in `domain/interface` for three commits,** because it names a DTO that had not moved yet. It moved with the service.
4. **One fixture changed what stands behind the link:** the HTTP tests get a mock nobody may call, where they had a real service nobody called.
5. **Not in the feature map:** `strategy_bot_market_data_kind_domain.go`, now in `domain.go`.
6. **Left for their own waves:** `TradeJournalLinkService` with its domain model and DTO (14), the two repositories (16), the scan job (17).

## Wave 13 — checks

- Every one of the 11 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped) and
  acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- Golden lines changed: 11, listed above. `route_guards.golden.txt` is byte-identical. `test/` and `postman/`: no change.
- No expected value edited. All assertions, mock expectations and texts of the tests were compared before and after, with package names and the renames
  taken out: what is left is the clock, two names of constants and `externalTestImports`.
- Tests by name: none gone, none new. In `cmd` and `internal`: 3,198 before and after.
- `singleuse` baseline: 141, as before; ten entries follow their package.


---

## Wave 13 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `2c985162..da93a4f5` (12 commits total; working tree clean before report)
  - **Wave 13 (`strategybot`):** `46c852e3..ffdb7491` (11 commits, 141 files changed outside ignored mocks and `.sdd/`, +7,314 / -7,774)
  - **Docs:** `da93a4f5` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +72)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51935544209`, head `da93a4f5`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `singleuse` baseline 146 on `main` → 141 here; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS with both proofs passing and 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped — including `TestStrategyBotJourney`)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual line-by-line audit of every changed production line and full line-by-line read of the bot production logic (`internal/strategybot/{usecase,round_usecase,delivery,auto_order_domain,domain,round_domain,repository,entity}.go`, `cmd/server/{upward_services,strategy_bot_registration,dependencies,repositories}.go`, and `internal/domain/service/trade_journal_link_service.go`; no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md` and `DESIGN.md` Wave 13. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse` (`-count-baseline` = 141), `tools/declarationdiff` across all 11 code commits (with mock `-rename`s on `7fceae2b` and handler `-rename`s on `c1854a90`), full-file import- and qualifier-stripped production line equality across all 44 moved production files and 21 modified external production files in `8b539be8..ed6a2821`, full production line multiset equality across the gather commit `cf3166be`, automated assertion/expectation-line normalization diff across all modified `*_test.go` files, automated policy/secret/SQL/float-money/`time.Now`/`time.Sleep` scan across all added production lines, `go test -list . ./cmd/... ./internal/...` (3,198) and `git grep '^func (Test|Benchmark)'` exact name parity (3,200 before/after), `go list` import graph for `internal/strategybot`, exhaustive check for stray bot files in `internal/{application,controller,domain}`, and `-race` tests on `internal/strategybot`, `internal/autoorder`, `internal/pendingmessage`, `internal/tradingstrategy`, `internal/strategyscript`, `internal/job/tests`, `internal/application/...`, `internal/controller/...`, `internal/domain/...`, and `cmd/server` guard tests (`TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower`, `TestEveryRoute*`, `TestAMalformedBodyIsAnsweredWithTheSameTypeNames`, `TestInvalidTrustedProxiesStopStartup`, shared-objects and background-jobs tests). Storage tests, acceptance tests, script memory-cap proofs, and full mock regeneration parity relied on PR #138 CI (`51935544209`) and static inspection.

### Lead decisions respected

1. **Sensitive paths (`internal/strategybot/**`):** The lead has already decided that the `strategybot` Sensitive path in `.sdd/REVIEW.md` will be broadened to `internal/strategybot/**` in Wave 14 (covering `usecase.go` and `delivery.go` alongside `auto_order_domain.go`). Missing `usecase.go`/`delivery.go` coverage is therefore not raised as a finding here; this review verified that the existing `auto_order_domain.go` path was updated accurately and no other sensitive path was left uncovered.
2. **Rename proof for binary-embedded names:** `tools/declarationdiff` with `-rename` verifies mock renames in `7fceae2b` (0 production decl diffs) and handler renames in `c1854a90` (0 differ).
3. **Owner-name column in `route_handlers.golden.txt`:** Only the owner-name column changes on `c1854a90` (11 lines); `route_guards.golden.txt` remains byte-identical.

### Contract audit — Wave 13 (`strategybot`, `46c852e3..ffdb7491`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W13-1 | `46c852e3` | Step d replaces `IClockProxy` with `now func() time.Time` across `StrategyBotService` and `StrategyBotRunApplication`; all six `clockProxy.Now()` call sites remain at the exact same places and evaluation moments; registration passes the same `SystemClockProxy.Now` function. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** All 12 modified test files replace `clockProxy` mocks with functions preserving identical timestamps; assertion multiset diff = 0. **Code:** All 6 call sites read line-by-line: `StartStrategyBot` (`usecase.go:322`), `ClaimDueStrategyBots` (`usecase.go:403`), `ClaimStrategyBot` (`usecase.go:430`), `RequireCurrentMarket` (`usecase.go:503`), `RecordRound` (`usecase.go:588`, inside `Atomically` after `FindOneLocked` + `NextRunAt == dueAt`), and `readSignals` (`round_usecase.go:379`); `cmd/server/upward_services.go:35` and `cmd/server/strategy_bot_registration.go:51` → `internal/strategybot/delivery.go:93` both inject `clock.Now` from the single `systemClock := clock.NewSystemClockProxy()` (`cmd/server/dependencies.go:51,81`); zero `time.Now()` calls added. |
| W13-2 | `672f532c`, `49988803`, `901ac163` | `strategybot` declares `ITransactionRepository`, `IContractTradingSymbolReader`, and upward `IJournalLinkOfferer` with copied signatures; the same concrete repositories and `*service.TradeJournalLinkService` stay injected; no call moves inside or outside any transaction or guard. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `901ac163` replaces an unused concrete `TradeJournalLinkService` in `strategy_bot_controller_test.go` with `MockJournalLinkOfferer` (strictly tighter — fails on any unexpected call); all other tests update mocks without editing expectations. **Code:** `internal/strategybot/repository.go:93-109` copies `OfferJournalLink`, `FindBySymbol`, and `Atomically` verbatim; wired to `base.stored.transaction` (`*persistence.TransactionRepository`), `base.stored.contractTradingSymbol` (`*persistence.ContractTradingSymbolRepository`), and `deps.above.tradeJournalLink` (`*service.TradeJournalLinkService`, `upward_services.go:29,34,44-49`, `strategy_bot_registration.go:33`); calls stay at `usecase.go:536` (`PlanRoundPosition`), `usecase.go:777` (`settle`), and `round_usecase.go:482` (`composeRoundMessage`). |
| W13-3 | `46c852e3..ffdb7491` | Bot state machine, `EnableAutoOrder`/`DisableAutoOrder` rules, auto-order queueing in `RecordRound`, claims, transactions, side-effect order, route guards (`RequiresWebSignIn` on auto-order toggles), and refusal/error texts remain unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/strategybot`, `internal/autoorder`, `internal/pendingmessage`, and `cmd/server` guard tests pass locally under `-race`; CI `51935544209` passed 485 storage + 21 acceptance tests (`TestStrategyBotJourney`). **Code:** Full line-by-line read of `usecase.go`, `round_usecase.go`, `delivery.go`, `auto_order_domain.go`, `domain.go`, `round_domain.go`, and `entity.go` confirmed every lock (`FindOneLocked`), `dueAt` token check, locked-row `AutoOrderEnabled && RunState == Running` check before `contractAutoOrderRepository.Enqueue`, `EnableAutoOrder`/`DisableAutoOrder` checks, `RequiresWebSignIn` guards (`delivery.go:121-122`), `wiretypename.Keep`, and refusal/error texts are untouched. |
| W13-4 | `c65231ff`, `7fceae2b`, `ed6a2821`, `cf3166be`, `c1854a90`, `ffdb7491` | Layer moves (`c65231ff`, `7fceae2b`, `ed6a2821`), role-file gather (`cf3166be`), handler rename (`c1854a90`), and `Register(router, Deps) Feature` (`ffdb7491`) produce 0 unintended production declaration changes and identical production lines once imports/qualifiers are stripped. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Code:** `tools/declarationdiff` = 2 (`agreedExceptions`, `externalTestImports`) on `c65231ff`, 2 (`agreedExceptions`, `externalTestImports`) on `7fceae2b` (with mock `-rename`s), **0 differ** on `ed6a2821`, 1 (`externalTestImports`) on `cf3166be`, **0 differ** on `c1854a90` (with handler `-rename`s), and 8 wiring decls on `ffdb7491` (verified argument-by-argument against `2c985162:cmd/server/strategy_bot_registration.go`). Import- and qualifier-stripped comparison across `8b539be8..ed6a2821`: **0 non-identical** across 44 moved + 21 external prod files; gather `cf3166be` prod line bag diff = **0 before, 0 after**. |
| W13-5 | `8b539be8..da93a4f5` | `route_guards.golden.txt` byte-identical; `route_handlers.golden.txt` changes only 11 owner-name lines in `c1854a90`; 0 expected values edited; 3,198 tests with identical names; mocks in sync; `singleuse` = 141; external `strategybot_test` + `externalTestImports` entry justified; `.sdd/REVIEW.md` updated cleanly; `da93a4f5` report only. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `route_guards.golden.txt` 0 diff; `route_handlers.golden.txt` exact 11 owner-name lines in `c1854a90`; assertion/expectation multiset diff across all `*_test.go` = **0 minus, 0 plus**; `go test -list` = **3,198** (`git grep '^func (Test|Benchmark)'` = **3,200** before/after, 0 removed, 0 added); `singleuse` = **141** (10 moved, 0 added); CI `51935544209` mocks in sync. **Code:** `round_usecase_test.go:299` is the sole old-layer import (`domain/service` for `service.NewTradeJournalLinkService`, removed in Wave 14); `.sdd/REVIEW.md:67` accurately updates to `internal/strategybot/auto_order_domain.go`; `da93a4f5` modifies `REVIEW-REPORT.md` only. |

**Orphans:** None. Every file in `internal/strategybot/` matches `FEATURE-MAP.csv` plus Wave 1a M3's `strategy_bot_market_data_kind_domain.go` (gathered into `domain.go`). Zero `strategybot` production or test files remain in `internal/{application,controller,domain}` (only Wave 14 `trade_journal_link_*` / `journal_link_round_dto`, Wave 16 persistence repositories, and Wave 17 scan job remain).

### Independent verification of key invariants

1. **Clock replacement (`46c852e3`) — all 6 call sites verified:**
   - `StrategyBotService.StartStrategyBot` (`internal/strategybot/usecase.go:322`): `runStateDomain.Start(strategyBotService.now())` — same position after `findOwnedBot`, `IsRunning()`, `CountRunningByOwner`, and `RequireStartable`.
   - `StrategyBotService.ClaimDueStrategyBots` (`internal/strategybot/usecase.go:403`): `now := strategyBotService.now()` — same position before `ClaimDue`.
   - `StrategyBotService.ClaimStrategyBot` (`internal/strategybot/usecase.go:430`): `now := strategyBotService.now()` — same position before `ClaimOne`.
   - `StrategyBotService.RequireCurrentMarket` (`internal/strategybot/usecase.go:503`): `RequireCurrentMarket(newestCandleOpenTime, hasNewestCandle, strategyBotService.now())`.
   - `StrategyBotService.RecordRound` (`internal/strategybot/usecase.go:588`): `ranAt := strategyBotService.now()` — same position inside `transactionRepository.Atomically`, after `FindOneLocked` and the `NextRunAt.UTC().Equal(dueAt.UTC())` token check.
   - `StrategyBotRunApplication.readSignals` (`internal/strategybot/round_usecase.go:379`): `endTime := strategyBotRunApplication.now()` — same position before `startTime := endTime.Add(-strategyBotObservationWindowLength)`.
   - Wiring passes `base.clock.Now` (`cmd/server/upward_services.go:35`) and `deps.clock.Now` (`cmd/server/strategy_bot_registration.go:51` → `internal/strategybot/delivery.go:88,91,93`), backed by the single `systemClock := clock.NewSystemClockProxy()` (`cmd/server/dependencies.go:51,81`).
2. **Consumer interfaces (`672f532c`, `49988803`, `901ac163`):**
   - `strategybot.ITransactionRepository` (`repository.go:105-109`), `strategybot.IContractTradingSymbolReader` (`repository.go:99-103`), and `strategybot.IJournalLinkOfferer` (`repository.go:93-97`) copy the original signatures verbatim.
   - The exact same concrete implementations remain wired: `*persistence.TransactionRepository` (`upward_services.go:34`), `*persistence.ContractTradingSymbolRepository` (`upward_services.go:29`), and `*service.TradeJournalLinkService` (`upward_services.go:44-49`, `strategy_bot_registration.go:33`, `delivery.go:92`).
   - No call moved: `contractTradingSymbolReader.FindBySymbol` remains in `PlanRoundPosition` (`usecase.go:536`) and `settle` (`usecase.go:777`); `journalLinkOfferer.OfferJournalLink` remains the final call of `composeRoundMessage` (`round_usecase.go:482`).
3. **Real-money bot logic & HTTP delivery read (`usecase.go`, `round_usecase.go`, `delivery.go`, `auto_order_domain.go`, `domain.go`, `round_domain.go`, `entity.go`):**
   - `EnableAutoOrder` (`usecase.go:356-380,971-982`, `auto_order_domain.go:25-39`): checks ownership (`findOwnedBot`), key configured and covering market (`RequireEnableable`), idempotent `IsEnabled()`, and atomic `EnableAutoOrder(ctx, id, ownerID, ConfiguredAt)` guarded against concurrent key changes.
   - `DisableAutoOrder` (`usecase.go:383-398,984-988`): emergency brake checking ownership only.
   - `RecordRound` (`usecase.go:569-679`): `Atomically` → `FindOneLocked` → `dueAt` token check → `UpdateRunState` → per-symbol `Append` → `pendingMessageRepository.Enqueue` (if `HasMessage`) → `contractAutoOrderRepository.Enqueue` (strictly on the **locked** row's `AutoOrderEnabled && RunState == Running` when `HasAutoOrderIntent`) → watched-symbol halt notice → bot halt notice → `ReleaseRoundClaim`.
   - `UpdateStrategyBot` (`usecase.go:118-221`), `DeleteStrategyBot` (`usecase.go:224-241`), and `HaltForRefusedMessage` (`usecase.go:829-855`) preserve all locks, auto-order-on/unsettled/position/outstanding-entry guards, and refusal/error texts verbatim.
   - `Register(router, Deps) Feature` (`delivery.go:80-125`) matches `2c985162:cmd/server/strategy_bot_registration.go` argument-by-argument, keeping all 11 routes in order with `RequiresSignIn` on 9 routes and `RequiresWebSignIn` on `POST`/`DELETE /strategy-bots/:id/auto-order`, and sharing the single `*StrategyBotRunApplication` (`Feature.Rounds`) between `POST /strategy-bots/:id/runs` and `StrategyBotScanJob` (`cmd/server/background_jobs.go:39`).
4. **Move/gather/rename purity (`c65231ff..ffdb7491`):**
   - `tools/declarationdiff` confirmed **0 production declaration diffs** on all three move commits (`c65231ff`: `agreedExceptions` + `externalTestImports`; `7fceae2b` with mock `-rename`s: `agreedExceptions` + `externalTestImports`; `ed6a2821`: 0 differ), the gather commit (`cf3166be`: `externalTestImports` file rename only), and the handler rename (`c1854a90` with handler `-rename`s: 0 differ).
   - Import- and qualifier-stripped comparison across `8b539be8..ed6a2821` confirmed **0 non-identical files** across all 44 moved production files and all 21 modified external production files (including `schema_migrator.go`, `binance_trading_key_repository.go`, `strategy_bot_repository.go`, and `strategy_bot_run_record_repository.go`).
   - Production line multiset comparison across `cf3166be` confirmed **0 lines lost, 0 lines added** across all production files in `internal/strategybot/`.
5. **Goldens, expectations, test counts, external tests, mocks, `singleuse`, and commit hygiene:**
   - `cmd/server/testdata/route_guards.golden.txt` and `cmd/server/route_guards_test.go` are **byte-identical** to `2c985162` (0 diff).
   - `cmd/server/testdata/route_handlers.golden.txt` changes **exactly 11 lines** in `c1854a90`, strictly in the owner-name column (`StrategyBotController.*` → `StrategyBotHandler.*`).
   - `wire_type_names.golden.txt`, `schema.golden.txt`, `testdata/`, `postman/`, `go.mod`, `go.sum`, `.github/`, `test/`, and `README.md` are untouched.
   - Normalized assertion/expectation multiset diff across all modified `*_test.go` files in `2c985162..ffdb7491` confirmed **0 edited expected values** (0 minus, 0 plus).
   - Test counts: `go test -list . ./cmd/... ./internal/...` = **3,198**; `git grep '^func (Test|Benchmark)'` = **3,200 before and 3,200 after** with **0 removed, 0 added**.
   - External tests: 9 use-case test files + `helpers_test.go` live in `package strategybot_test`; only `round_usecase_test.go` imports `domain/service` (line 299, `service.NewTradeJournalLinkService`, which imports `strategybot`), justifying the single new `externalTestImports` entry until Wave 14 moves `tradejournal`, while shrinking `externalTestImports` for `autoorder`, `pendingmessage`, `strategyscript`, and `tradingstrategy`. `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm `internal/strategybot` (level 8) imports only levels 0–7 and `utilities/*`.
   - Mocks in sync (consolidated `//go:generate` in `internal/strategybot/repository.go` → `repository_mock.go`, verified by CI `51935544209`); `singleuse` baseline = **141** (10 entries moved to `internal/strategybot`, 0 added).
   - All 12 commits in `2c985162..da93a4f5` have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and English Conventional Commits; `da93a4f5` touches `REVIEW-REPORT.md` only.
6. **Sensitive paths (`.sdd/REVIEW.md:67`):**
   - Verified `.sdd/REVIEW.md:67` accurately updates the two moved auto-order domain files to `internal/strategybot/auto_order_domain.go` and every path in the table exists on disk. With the lead's decision to expand to `internal/strategybot/**` in Wave 14, no other sensitive file moved or modified by Wave 13 is left uncovered (touched persistence files `schema_migrator.go`, `binance_trading_key_repository.go`, `strategy_bot_repository.go`, `strategy_bot_run_record_repository.go` had qualifier-only edits and stay for Wave 16).

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `internal/strategybot/auto_order_domain.go` (pure move/gather, 0 logic diffs), `internal/infrastructure/persistence/schema_migrator.go` (mechanical `entities.` → `strategybot.` qualifier update only, 0 diff when stripped), `internal/autoorder/*_test.go` (import/qualifier updates only), `.sdd/REVIEW.md`.
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism, `time.Now()`, or `time.Sleep()` across all added production lines; web-only `RequiresWebSignIn` guards on `POST`/`DELETE /strategy-bots/:id/auto-order`, non-probing `findOwnedBot` 404 semantics, and all 141 route guards remain unchanged).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Lead decision on the Sensitive path of the strategy bots

The whole feature is a Sensitive path from now on. `EnableAutoOrder`, `DisableAutoOrder` and the queueing of auto orders in `RecordRound` are in
`usecase.go`, and the web sign-in guard is in `delivery.go`; neither file was covered. In the table of `.sdd/REVIEW.md`, `internal/strategybot/**`
replaces `internal/strategybot/auto_order_domain.go`.

### Next

Wave 13 (`strategybot`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `51935544209`). Ready to proceed to Wave 14 (`tradejournal`, including broadening `.sdd/REVIEW.md` to `internal/strategybot/**` per lead decision).

## Wave 14 — implementer

- **Date:** 2026-12-26
- **Range:** `50e218af..387efdc8`, 11 commits, the first included.

| Commit | Message | declarationdiff |
|---|---|---|
| `50e218af` | `docs(review): count the whole strategy bot feature as sensitive` | **0 differ**: documents only |
| `e8898109` | `refactor(trade-journal): take the time from a function` | 29: the three services, their registration, and the tests that build them |
| `80a23868` | `refactor(trade-journal): ask of the symbols only how they are registered` | 10: the two added interfaces, the two services and the four methods that read a symbol |
| `956016aa` | `test(trade-journal): give the moment of the journal's first buy a name of its own` | 9: tests only |
| `4c77a526` | `refactor(trade-journal): move what a trade is and how it is judged into a folder of its own` | **0 differ** |
| `2c138dbb` | `refactor(trade-journal): move what keeps, reads and compares the trades beside them` | 2 with the renames below: `agreedExceptions`, `externalTestImports` |
| `3dd44bef` | `refactor(trade-journal): hand a review and a tag over as they were written` | 3: the three `ToWriteDto` in the table below |
| `fd7c8a80` | `refactor(trade-journal): move what answers for them over HTTP` | **0 differ** |
| `ad20f906` | `refactor(trade-journal): gather its files by role` | **0 differ** |
| `07ad8bdc` | `refactor(trade-journal): call what answers over HTTP a handler` | **0 differ** with the renames below |
| `387efdc8` | `refactor(trade-journal): register its routes where it lives` | 3: `Deps`, `Register`, and the registration that calls it |

- `2c138dbb` is read with `-rename MockIXxx=MockXxx`, `-rename NewMockIXxx=NewMockXxx` and `-rename MockIXxxMockRecorder=MockXxxMockRecorder` for
  `TradeTagRepository`, `SpotTradeRecordRepository`, `ContractTradeRecordRepository` and `TradeJournalSettingRepository`.
- `07ad8bdc` is read with `XxxController=XxxHandler`, its constructor and its variables, for `ContractTradeRecord`, `SpotTradeRecord` and `TradeJournalSetting`.

### Every production line that changed by more than a package qualifier or a rename

| Where | Before → after | Reason |
|---|---|---|
| Field, parameter and assignment of the contract journal, spot journal and journal setting services, and each read of the time in them | `clockProxy IClockProxy`, `clockProxy.Now()` → `now func() time.Time`, `now()` | A feature may not import `domain/interface`. Each read is at the same place |
| Field, parameter and assignment of the two journal services; `RecordTrade`, `PrepareJournalLink`, `contractSymbolsOf` | `ITradingSymbolRepository` → the feature's `ITradingSymbolReader` (`FindBySymbol`); `IContractTradingSymbolRepository` → `IContractTradingSymbolReader` (`FindBySymbol`, `FindBySymbols`) | They only read. The same repositories stand behind them |
| `ToWriteDto` of `ContractTradeReviewRequest`, `SpotTradeReviewRequest` and `TradeTagRequest` (`3dd44bef`) | `XxxDto{A: request.A, …}` → `XxxDto(request)` | Once both types are in one package the linter (S1016) refuses the long form. Same fields, same order, same types: the compiler refuses the conversion otherwise |
| `cmd/server/trade_journal_registration.go` → `Register` in `delivery.go` | The same constructions with the same arguments, then the same 36 routes in the same order behind the same guard | `foundation` became the named fields of `Deps` |
| `//go:generate` lines of the interfaces | New source, destination and mock names | The mocks are beside the interfaces |

### Behaviour

- **Guards:** all 36 routes still need a sign-in. **Goldens:** 36 lines of `route_handlers.golden.txt`, owner-name column only, in `07ad8bdc`.
- **Type names in the answers to an unreadable body** still show `models.`, through `wiretypename`.
- `ContractTradeRecord`, `SpotTradeRecord` and `TradeTag` keep their names: the join tables take their columns from them.

### For the reviewer

1. **`externalTestImports` keeps an entry for `strategybot/round_usecase_test.go`.** `domain/service` is gone from it, `tradejournal` took its place:
   the round tests build the real `TradeJournalLinkService`, which is on level 9, above `strategybot` on level 8. Only a mock of
   `IJournalLinkOfferer` would remove the entry, and that would change what the test proves.
2. **Sensitive path:** `schema_migrator.go` changed by qualifiers only.
3. **The review conversions (`3dd44bef`) are a commit of their own, before the move,** so that the move itself shows no difference.
4. **Left for wave 16:** the four journal repositories in `infrastructure/persistence`.

## Wave 15 — implementer

- **Date:** 2026-12-26
- **Range:** `06e31c05..7b57808b`, 26 commits, the first included: `symbolscreening`, then `assistant`, then `replica`.
  The commit of these sections comes after them and changes this document only.

| Commit | Message | declarationdiff |
|---|---|---|
| `06e31c05` | `refactor(symbol-screening): take the time and the wait from functions` | 20: the two services, the runner, their registration, and the tests that build them |
| `a2178c4e` | `refactor(symbol-screening): declare the transaction its runs are written in` | 6: the added interface and tests; the service differs by its qualifier only |
| `48e5fb03` | `test(symbol-screening): give the end of the judged days a name of its own` | 11: tests only |
| `27af13ec` | `refactor(symbol-screening): move what a screening judges by into a folder of its own` | **0 differ** |
| `aa43ef9f` | `refactor(symbol-screening): move what submits, runs and keeps a screening beside it` | 1 with the renames below: `externalTestImports` |
| `815fb453` | `refactor(symbol-screening): move what answers for it over HTTP` | **0 differ** |
| `bfb2db1c` | `refactor(symbol-screening): gather its files by role` | **0 differ** |
| `2431b2b7` | `refactor(symbol-screening): call what answers over HTTP a handler` | **0 differ** with the renames below |
| `63bb1318` | `refactor(symbol-screening): register its routes where it lives` | 11: `Deps`, `Feature`, `Register`, and `cmd/server` that reads the feature |
| `49ec815b` | `refactor(assistant): take the time from a function` | 18: the two services, their registration, and the tests that build them |
| `79ace864` | `test(assistant): give the revision a person answers over HTTP a name of its own` | 5: tests only |
| `5d72e801` | `refactor(server): import what speaks to Claude under the name of its provider` | **0 differ**: an import alias |
| `18ab953e` | `refactor(assistant): move what a conversation and a revision are into a folder of their own` | 1: `externalTestImports` |
| `6f67c5ab` | `test(assistant): part its tests from the ones of the screening` | 1: one test fixture |
| `a1091f32` | `refactor(assistant): move what answers, revises and asks for it beside them` | 2 with the renames below: `declaredArgumentTypes` (the folder a test reads), `agreedExceptions` |
| `ac2ff186` | `test(server): find the compiled decimal beside what reads a submitted one` | 1: one guard test, the folder it reads |
| `8cec1701` | `refactor(assistant): move what answers for it over HTTP` | 1: `agreedExceptions` |
| `95038fff` | `refactor(assistant): gather its files by role` | **0 differ** |
| `757f12cb` | `refactor(assistant): call what answers over HTTP a handler` | 1 with the renames below: `agreedExceptions` |
| `a3a1efab` | `refactor(assistant): register its routes where it lives` | 12: `Deps`, `Feature`, `Register`, `queriesOffered`, `cmd/server` that reads the feature, the two tests of the offered list, `agreedExceptions` |
| `489cfb78` | `refactor(replica): take the time from a function` | 21: the two services, their registration, and the tests that build them |
| `0f0573b5` | `refactor(replica): let every kind of interrupted work be failed under one name` | **0 differ** with the renames below |
| `f27c0660` | `refactor(replica): ask each kind of work to fail through one interface` | 4: the added interface; the type, the constructor and `failWorkOutside` of the application |
| `13a7f9db` | `refactor(replica): move how several replicas share the work into a folder of its own` | 2 with the renames below: `agreedExceptions`, `externalTestImports` |
| `99b4f676` | `refactor(replica): gather its files by role` | **0 differ** |
| `7b57808b` | `docs: say where a feature keeps its data and its interfaces` | **0 differ**: `README.md` only |

- The moves `aa43ef9f`, `a1091f32` and `13a7f9db` are read with `-rename MockIXxx=MockXxx` and `-rename NewMockIXxx=NewMockXxx` for the interfaces that moved in them.
- `2431b2b7` and `757f12cb` are read with `XxxController=XxxHandler`, its constructor and its variables, for `SymbolScreening`, `AssistantConversation` and
  `AssistantPendingRevision`.
- `0f0573b5` is read with `FailInterruptedAnswers`, `FailInterruptedHistorySyncs` and `FailInterruptedRuns` renamed to `FailInterruptedWork`.

### Every production line that changed by more than a package qualifier or a rename

| Where | Before → after | Reason |
|---|---|---|
| `SymbolScreeningMarketDataService`, `SymbolScreeningRunService`, `symbolScreeningRunner`: field, parameter, assignment and calls | `clockProxy` → `now func() time.Time`, and `sleep func(time.Duration)` where it waits | A feature may not import `domain/interface`. Each call is at the same place |
| `AssistantConversationService`, `AssistantRevisionService`, `JobLeadershipService`, `ReplicaPresenceService`: the same | `clockProxy` → `now func() time.Time` | The same |
| Type of a field and parameter of the screening run service | `domaininterface.ITransactionRepository` → the feature's own, method and comment copied | The same |
| `InterruptedWorkApplication`: five fields and parameters, `failWorkOutside` | Five concrete services → five `IInterruptedWorkFailer`; the three method names became `FailInterruptedWork` | `replica` is on level 0 and may not know them. The same five services, called in the same order, stopping at the first error with the same partial counts |
| `cmd/server/symbol_screening_registration.go` → `Register` | The same constructions, then the same 9 routes in the same order behind the same administrator guard | Step c |
| `cmd/server/assistant_registration.go` → `Register`; `assistantQueriesFor` → `Deps.queriesOffered` | The same constructions, the same 16 queries in the same order, the same 5 routes behind the same sign-in guard | Step c |
| `cmd/server`: `dependencies.go`, `main.go`, `background_jobs.go`, `replica_registration.go` | `symbolScreeningFeature`, `assistantFeature` → `symbolscreening.Feature`, `assistant.Feature`; `clock` → `clock.Now` | The same objects: jobs and routes still share them |
| `//go:generate` lines of the interfaces | New source, destination and mock names | The mocks are beside the interfaces |

### Behaviour

- **Assistant:** the prompt, the tool names and schemas, the token and round limits, the daily limit and every text are as they were.
  `claude_assistant_proxy.go`, which holds the prompt, changed by qualifiers only. The API key is read and handed over in `cmd/server/proxies.go`,
  where only the import alias `claude` changed.
- **Replica:** it holds the heartbeat, the duty lease and the clean-up of interrupted work. It has no route, no order and no logic that copies trades.
- **Goldens:** 9 lines in `2431b2b7` and 5 in `757f12cb`, owner-name column only.

### For the reviewer

1. **Please look at `failWorkOutside` first.** Five parameters now have the same type, so the compiler no longer notices two that are swapped in
   `cmd/server/replica_registration.go`. A swap would put a count under the wrong name in the log. Order: answers, history syncs, contract history syncs,
   backtest runs, screening runs. The application's own tests hold the order in which it calls them; nothing holds the order in the registration.
2. **`replica` has no `delivery.go` and no `Register`:** it has no routes. `cmd/server/replica_registration.go` builds it until wave 17.
3. **New entry in `externalTestImports`:** `replica/interrupted_work_usecase_test.go`. It builds the five real services, as before.
4. **Tests about the assistant's list of queries moved** from `cmd/server` to `internal/assistant/delivery_test.go`, with the list. What they
   expect did not change.
5. **`6f67c5ab`:** a script test gets a generated mock that is never called, instead of one it shared with the screening tests.
6. **`ac2ff186`:** the plain decimal guard reads the compiled type from `utilities/submitteddecimal`; `controller/models` is empty now.
7. **For the lead:** no file of the assistant is a Sensitive path in `.sdd/REVIEW.md`, although `internal/infrastructure/assistant/**` calls Claude with the
   API key. That was so before this wave.
8. **For wave 17:** nothing but one mock in `pendingmessage/usecase_test.go` still uses `domain/interface.ITransactionRepository`. The jobs still use the
   concrete `JobLeadershipApplication`; `IJobLeadershipReader` belongs there.
9. **Left for wave 16:** the repositories of all three features, and the folder of the Claude proxy.
10. **All 27 features have moved.** The migration status in the architecture rule and three sections of `README.md` say so.

## Waves 14 and 15 — checks

- Every one of the 37 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped) and
  acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- `fd7c8a80` was gated twice. The first time the linter refused to start, because another run of it was busy on the same machine; nothing was wrong in the code.
- Golden lines changed: 50 (36, 9 and 5), all in `route_handlers.golden.txt`, owner-name column only. `route_guards.golden.txt` is byte-identical.
  `test/` and `postman/`: no change.
- No expected value edited. All assertions, mock expectations and texts of the tests were compared before and after, with package names and the renames
  taken out: what is left is the clock, the names of two moments and one fixture, the one name for failing interrupted work, two folders that guards read,
  and `externalTestImports`.
- Tests by name: none gone, none new. In `cmd` and `internal`: 3,198 before and after.
- `singleuse` baseline: 141 → 140. `cmd/server.assistantQueriesFor` needs no exception any more; the others follow their package.

---

## Waves 14 and 15 — review

- **Verdict:**
  - **Wave 14 (`tradejournal`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 15 (`symbolscreening`, `assistant`, `replica`):** **PASS** (0 Important, 1 Nit, 0 Pre-existing)
- **Range reviewed:** `76a43bef..cf8036c7` (38 commits total; working tree clean before this report)
  - **Wave 14 (`tradejournal` + Wave 13 lead decision):** `50e218af..387efdc8` (11 commits, 139 files changed outside ignored mocks and `.sdd/`, +8,384 / -8,847)
  - **Wave 15 (`symbolscreening`, `assistant`, `replica`, `README.md`):** `06e31c05..7b57808b` (26 commits, 253 files changed outside ignored mocks and `.sdd/`, +8,549 / -9,282)
  - **Docs:** `cf8036c7` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +141)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-26
- **PR #138 CI (run `51946686910`, head `cf8036c7`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `the singleuse baseline did not grow` PASS — 146 on `main` → 140 here; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped — including `TestTradeJournalJourney`, `TestSymbolScreeningJourney`, and `TestAssistantJourney`)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual line-by-line audit of every non-move production diff across both waves (`50e218af`, `e8898109`, `80a23868`, `3dd44bef`, `387efdc8`, `06e31c05`, `a2178c4e`, `63bb1318`, `49ec815b`, `5d72e801`, `ac2ff186`, `a3a1efab`, `489cfb78`, `0f0573b5`, `f27c0660`, `7b57808b`), full visual comparison of `InterruptedWorkApplication` and `cmd/server/replica_registration.go` between `76a43bef` and `7b57808b`, full diff audit of `internal/infrastructure/assistant/**` and `internal/replica/**`, and automated purity/invariant checks (no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md` and `DESIGN.md` Waves 14 and 15. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse` (`-count-baseline` = 140), `tools/declarationdiff` across every move, gather, handler-rename, method-rename, and docs commit (with full mock/handler/method `-rename` flags), import- and qualifier-stripped production line equality across all Wave 14 and Wave 15 move and gather commits, programmatic owner-column verification of `route_handlers.golden.txt` and byte-identity of `route_guards.golden.txt`, automated assertion/expectation normalization diff across all modified `*_test.go` files, automated policy/secret/SQL/float-money/`time.Now`/`time.Sleep` scan across all non-move production commits, `go test -list . ./cmd/... ./internal/...` (3,198) and `git grep '^func (Test|Benchmark)'` exact name parity (3,200 before/after), `go list` import graphs for all 4 moved features, exhaustive listing of remaining files in `internal/{application,controller,domain}`, and `-race` tests on `internal/tradejournal`, `internal/symbolscreening`, `internal/assistant`, `internal/replica`, `internal/strategybot`, `internal/infrastructure/assistant/tests`, `internal/controller/...`, `internal/domain/...`, `internal/job/...`, and `cmd/server` guard/wiring tests. Storage tests, acceptance tests, script memory-cap proofs, and full mock regeneration parity relied on PR #138 CI (`51946686910`) and static inspection.

### Lead decisions respected

1. **Wave 13 Sensitive path (`50e218af`):** `.sdd/REVIEW.md:67` replaces `internal/strategybot/auto_order_domain.go` with `internal/strategybot/**` and `REVIEW-REPORT.md` records the decision under Wave 13.
2. **Assistant Sensitive path (deferred to Wave 16):** Per lead decision already made, `internal/infrastructure/assistant/**` becomes a Sensitive path in Wave 16 and is not flagged here.
3. **Rename proof for binary-embedded names:** `tools/declarationdiff` with `-rename` verifies mock renames (`2c138dbb`, `aa43ef9f`, `a1091f32`, `13a7f9db`), handler renames (`07ad8bdc`, `2431b2b7`, `757f12cb`), and the `FailInterruptedWork` method rename (`0f0573b5`).
4. **Owner-name column in `route_handlers.golden.txt`:** Only the owner-name column changes on handler rename commits (50 lines total: 36 in Wave 14, 9 + 5 in Wave 15); `route_guards.golden.txt` stays byte-identical.

### Contract audit — Wave 14 (`tradejournal`, `50e218af..387efdc8`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W14-1 | `50e218af` | Wave 13 lead decision recorded in `REVIEW-REPORT.md`; `.sdd/REVIEW.md` broadens `internal/strategybot/auto_order_domain.go` to `internal/strategybot/**`. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Docs:** `.sdd/REVIEW.md:67` updated verbatim; `REVIEW-REPORT.md` records lead rationale; `declarationdiff 76a43bef 50e218af` = **0 differ**. |
| W14-2 | `e8898109`, `80a23868` | Step d replaces `IClockProxy` with `now func() time.Time` across all 3 journal services (same call sites, wired to `deps.clock.Now`), and replaces `ITradingSymbolRepository` / `IContractTradingSymbolRepository` with consumer-side `ITradingSymbolReader` / `IContractTradingSymbolReader` backed by the same concrete repositories. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** Wave 14 assertion/expectation diff = **-0 / +0**; `internal/tradejournal` passes under `-race`. **Code:** All 13 `clockProxy.Now()` → `now()` call sites audited line-by-line (`ContractTradeJournalService` 6, `SpotTradeJournalService` 6, `TradeJournalSettingService` 1); `ITradingSymbolReader.FindBySymbol` and `IContractTradingSymbolReader.{FindBySymbol,FindBySymbols}` (`internal/tradejournal/repository.go`) match `tradingsymbol` signatures verbatim and remain wired to `deps.stored.tradingSymbol` / `deps.stored.contractTradingSymbol`. |
| W14-3 | `3dd44bef` | Three `ToWriteDto` struct literals (`ContractTradeReviewRequest`, `SpotTradeReviewRequest`, `TradeTagRequest`) become Go struct type conversions (lint S1016) with identical fields, types, and order; nothing dropped, added, or reordered, and request JSON tags stay intact. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Code:** Verified side-by-side: `ContractTradeReviewRequest` → `ContractTradeReviewWriteDto` (`WentWell string`, `WentWrong string`, `NextTime string`, `ExecutionScore int`, `MistakeTagIDs []uint`); `SpotTradeReviewRequest` → `SpotTradeReviewWriteDto` (same 5 fields); `TradeTagRequest` → `TradeTagWriteDto` (`Kind string`, `Name string`). Exact order and types; request structs retain all `json:` tags; `declarationdiff 2c138dbb 3dd44bef` = exact 3 methods. |
| W14-4 | `956016aa`, `4c77a526`, `2c138dbb`, `fd7c8a80`, `ad20f906`, `07ad8bdc`, `387efdc8` | Pure moves, gather, handler renames, and `Register(router, Deps)` produce 0 unintended production declaration changes; `ContractTradeRecord`, `SpotTradeRecord`, and `TradeTag` keep their names and GORM tags; all 36 routes stay behind `RequiresSignIn`; `strategybot/round_usecase_test.go` `externalTestImports` entry justified. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/tradejournal`, `internal/strategybot`, and `cmd/server` guard tests pass under `-race`; `route_guards.golden.txt` 0 diff; `route_handlers.golden.txt` exact 36 owner-name lines in `07ad8bdc`; CI `51946686910` passed 485 storage + 21 acceptance (`TestTradeJournalJourney`). **Code:** `declarationdiff` = **0 differ** on `4c77a526`, `fd7c8a80`, `ad20f906`; 2 (`agreedExceptions`, `externalTestImports`) on `2c138dbb` with mock `-rename`s; 1 test func local var on `07ad8bdc` with handler `-rename`s; 3 wiring decls on `387efdc8` (all 36 routes verified 1-to-1). Stripped prod comparison: 88/88 files 0 diffs (`956016aa..2c138dbb`), 7/7 files 0 diffs (`3dd44bef..fd7c8a80`), gather bag `-0/+0`. Entity names & `many2many` tags untouched (`contract_entity.go:12,54`, `spot_entity.go:12,53`, `tag_entity.go:7`). |

### Contract audit — Wave 15 (`symbolscreening`, `assistant`, `replica`, `06e31c05..7b57808b`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W15-1 | `06e31c05..63bb1318` | `symbolscreening` moves cleanly (`now` + `sleep`, own `ITransactionRepository`, constant rename `screeningPeriodEnd` → `lastFinishedDayEnd`, 3-layer pure move, gather, handler rename, `Register(router, Deps) Feature`), preserving all 9 routes behind `RequiresAdministrator` and the single `Feature.RunService` shared with replica cleanup and jobs. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/symbolscreening`, `cmd/server`, and `internal/job/tests` pass under `-race`; `route_handlers.golden.txt` exact 9 owner-name lines in `2431b2b7`; CI `51946686910` passed `TestSymbolScreeningJourney`. **Code:** All 11 `clockProxy.Now()` → `now()` and 1 `clockProxy.Sleep()` → `sleep()` sites audited; `symbolscreening.ITransactionRepository` copies `Atomically` verbatim; `declarationdiff` = 0 prod decl diffs on `27af13ec` (0), `aa43ef9f` (1: `externalTestImports`, with full mock `-rename`s), `815fb453` (0), `bfb2db1c` (0), `2431b2b7` (0, with handler `-rename`s); normalized prod line bag `48e5fb03..815fb453` = `-0/+0`, gather `bfb2db1c` = `-0/+0`; `Register` verified 1-to-1 with 9 `RequiresAdministrator` routes. |
| W15-2 | `49ec815b..a3a1efab` | `assistant` moves cleanly (`now`, test helper rename, `claude` import alias in `cmd/server/proxies.go`, test split `6f67c5ab`, 3-layer pure move, plain-decimal guard path `ac2ff186`, gather, handler rename, `Register(router, Deps) Feature` + `Deps.queriesOffered`), leaving Claude prompt, limits, texts, API key handling, all 16 offered capabilities, and all 5 `RequiresSignIn` routes unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/assistant`, `internal/infrastructure/assistant/tests`, `internal/controller/tests` (`plain_decimal_guard_test.go`), and `cmd/server` pass under `-race`; `route_handlers.golden.txt` exact 5 owner-name lines in `757f12cb`; `TestTheAssistantIsOfferedNothingItMustNotDo` & `TestEveryOfferedCapabilityIsUsable` preserved verbatim in `internal/assistant/delivery_test.go`; CI `51946686910` passed `TestAssistantJourney`. **Code:** `claude_assistant_proxy.go` changed strictly by `vo.` → `assistant.` qualifiers; `cmd/server/proxies.go` (`5d72e801`) changed strictly by `claude` alias with identical `applicationConfig.Assistant.ApiKey` handoff; `declarationdiff` = 0 prod decl diffs on `5d72e801` (0), `18ab953e` (1: `externalTestImports`), `a1091f32` (2: `declaredArgumentTypes` dir + `agreedExceptions`, with full mock `-rename`s), `8cec1701` (1: `agreedExceptions`), `95038fff` (0), `757f12cb` (1 test var + `agreedExceptions`); normalized prod line bags = `-0/+0` on all 3 moves and gather; all 16 queries in `Deps.queriesOffered` and 5 routes in `Register` verified 1-to-1. |
| W15-3 | `489cfb78..99b4f676` | `replica` moves cleanly (`now`, `FailInterruptedWork` unified method name across 5 providers, single `IInterruptedWorkFailer` interface, pure move, gather; no routes so no step c), preserving exact 5-provider argument/execution/partial-count order in `cmd/server/replica_registration.go` and `InterruptedWorkApplication`, with zero trade-copy logic. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/replica` and `internal/job/tests` pass under `-race`; `externalTestImports` entry for `replica/interrupted_work_usecase_test.go` justified (wires the 5 real higher-level services). **Code:** Visual audit of `cmd/server/replica_registration.go:34-39` and `internal/replica/interrupted_work_usecase.go:17-111` confirmed exact 1-to-1 match with `76a43bef` (details below); `declarationdiff` = 0 differ on `0f0573b5` (with method `-rename`s), 4 expected decls on `f27c0660`, 2 (`agreedExceptions`, `externalTestImports`) on `13a7f9db` (with full mock `-rename`s), 0 differ on `99b4f676`; normalized prod line bag `-0/+0` on move and gather; full read of `internal/replica/*.go` confirmed heartbeat/duty-lease/interrupted-work scope only. |
| W15-4 | `7b57808b`, `76a43bef..cf8036c7` | `route_guards.golden.txt` byte-identical; `route_handlers.golden.txt` changes only 50 owner-name lines; 0 expected values edited; 3,198 tests with identical names; mocks in sync; `singleuse` 141 → 140 verified; `README.md` accurately describes new layout; all 27 features moved; `cf8036c7` report only. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `route_guards.golden.txt` 0 diff; `route_handlers.golden.txt` exact 50/141 owner-column lines (0 non-owner diffs); `go test -list` = **3,198** (`git grep '^func (Test|Benchmark)'` = **3,200** exact name parity); Wave 15 assertion diff = strictly 3 `screeningPeriodEnd` → `lastFinishedDayEnd` lines; `singleuse` = **140** (analyzed below); CI `51946686910` mocks in sync. **Code:** `README.md` tree/entity/interface updates (`7b57808b`) and `.claude/rules/architecture/go-package-by-feature.md` match on-disk layout (see Nit N-1 for two neighboring stale lines in the Assistant section); `internal/{application,controller,domain}` contain zero stray feature production files; `cf8036c7` touches `REVIEW-REPORT.md` only. |

**Orphans:** None in either wave. Every production file in `internal/tradejournal/`, `internal/symbolscreening/`, `internal/assistant/`, and `internal/replica/` maps cleanly to `DESIGN.md` / `FEATURE-MAP.csv`. Zero feature production files remain in `internal/{application,controller,domain}` (only `cors_middleware.go`, 3 shared interfaces `i_background_job.go`/`i_clock_proxy.go`/`i_transaction_repository.go` + their mocks, cross-feature guard tests, and stored-JSON/refusal-text tests remain for Waves 16–17).

### Independent verification of key invariants

1. **Pure moves (`tools/declarationdiff` and stripped production line equality):**
   - **Wave 14:** `declarationdiff` showed **0 production declaration changes** on `4c77a526` (0 differ), `2c138dbb` (2: `agreedExceptions`, `externalTestImports` with mock `-rename`s), `fd7c8a80` (0 differ), `ad20f906` (0 differ), and `07ad8bdc` (1 test local var in `submitted_decimal_refusal_test.go` with handler + receiver `-rename`s). Stripped production line comparison confirmed **0 diffs** across all 88 production files in `956016aa..2c138dbb`, **0 diffs** across all 7 production files in `3dd44bef..fd7c8a80`, and **-0 / +0** prod line bag on gather `fd7c8a80..ad20f906`.
   - **Wave 15:** `declarationdiff` showed **0 production declaration changes** on `27af13ec` (0), `aa43ef9f` (1: `externalTestImports` with full mock `-rename`s), `815fb453` (0), `bfb2db1c` (0), `2431b2b7` (0 with handler `-rename`s), `5d72e801` (0), `18ab953e` (1: `externalTestImports`), `a1091f32` (2: `declaredArgumentTypes` dir path + `agreedExceptions` with full mock `-rename`s), `8cec1701` (1: `agreedExceptions`), `95038fff` (0), `757f12cb` (2: test helper var + `agreedExceptions` with handler `-rename`s), `0f0573b5` (0 with method `-rename`s), `13a7f9db` (2: `agreedExceptions`, `externalTestImports` with full mock `-rename`s), and `99b4f676` (0). Normalized import- and qualifier-stripped production line bags confirmed **-0 / +0** across all 5 Wave 15 move steps (`48e5fb03..815fb453`, `5d72e801..18ab953e`, `6f67c5ab..a1091f32`, `ac2ff186..8cec1701`, `f27c0660..13a7f9db`) and all 3 gather commits (`bfb2db1c`, `95038fff`, `99b4f676`).
   - Every non-move production line listed in the implementer reports (`e8898109`, `80a23868`, `3dd44bef`, `387efdc8`, `06e31c05`, `a2178c4e`, `63bb1318`, `49ec815b`, `5d72e801`, `a3a1efab`, `489cfb78`, `0f0573b5`, `f27c0660`) was inspected directly in `git show` with zero unreported changes found.
2. **`cmd/server/replica_registration.go` and `InterruptedWorkApplication` parameter order (checked by eye against `76a43bef`):**
   - `internal/replica/interrupted_work_usecase.go:17-33` (`NewInterruptedWorkApplication`) declares and assigns the five `IInterruptedWorkFailer` parameters in order:
     1. `answers` → `failWorkOutside` → `InterruptedWorkDto.Answers`
     2. `historySyncs` → `failWorkOutside` → `InterruptedWorkDto.HistorySyncs`
     3. `contractHistorySyncs` → `failWorkOutside` → `InterruptedWorkDto.ContractHistorySyncs`
     4. `backtestRuns` → `failWorkOutside` → `InterruptedWorkDto.BacktestRuns`
     5. `symbolScreeningRuns` → `failWorkOutside` → `InterruptedWorkDto.SymbolScreeningRuns`
   - `cmd/server/replica_registration.go:34-39` passes:
     1. `deps.assistants.ConversationService` (was `deps.assistants.conversationService` at `76a43bef:38`)
     2. `deps.candles.IngestionService` (was `deps.candles.IngestionService` at `76a43bef:38`)
     3. `deps.contractCandles.IngestionService` (was `deps.contractCandles.IngestionService` at `76a43bef:38`)
     4. `deps.backtests.RunService` (was `deps.backtests.RunService` at `76a43bef:39`)
     5. `deps.screenings.RunService` (was `deps.screenings.runService` at `76a43bef:39`)
   - All five positions, call order, early-return partial `InterruptedWorkDto` structs, and concrete providers match `76a43bef` identically.
3. **`3dd44bef` S1016 struct conversions (`ToWriteDto`):**
   - `ContractTradeReviewRequest` → `ContractTradeReviewWriteDto` (`contract_dto.go:239-245`): 5 fields (`WentWell string`, `WentWrong string`, `NextTime string`, `ExecutionScore int`, `MistakeTagIDs []uint`), identical order/types.
   - `SpotTradeReviewRequest` → `SpotTradeReviewWriteDto` (`spot_dto.go:213-219`): 5 fields (`WentWell string`, `WentWrong string`, `NextTime string`, `ExecutionScore int`, `MistakeTagIDs []uint`), identical order/types.
   - `TradeTagRequest` → `TradeTagWriteDto` (`tag_dto.go:9-12`): 2 fields (`Kind string`, `Name string`), identical order/types.
   - Nothing dropped, added, or reordered; JSON tags on the three request structs are unchanged.
4. **Assistant (`claude_assistant_proxy.go`, `proxies.go`) and Replica (`internal/replica/**`):**
   - `internal/infrastructure/assistant/claude_assistant_proxy.go`: `assistantSystemPrompt`, `requestTimeout`, tool-schema parsing, prompt caching breakpoints, token usage accounting, and error wrapping are byte-identical once `vo.` → `assistant.` qualifiers are stripped.
   - `cmd/server/proxies.go` (`5d72e801`): `applicationConfig.Assistant.ApiKey` and all 6 constructor arguments to `NewClaudeAssistantProxy` are unchanged; only the import alias `claude` changed.
   - `internal/replica/`: contains only heartbeat (`usecase.go`, `entity.go`), job leadership lease (`job_leadership_usecase.go`, `job_leadership_domain.go`, `job_leadership_entity.go`, `job_leadership_dto.go`), and interrupted-work cleanup (`interrupted_work_usecase.go`, `interrupted_work_dto.go`, `repository.go`); zero trade-copy logic exists or changed.
5. **`strategybot/round_usecase_test.go` `externalTestImports` entry:**
   - `internal/strategybot/round_usecase_test.go:30,299` imports `internal/tradejournal` (level 9, above `strategybot` level 8) solely to construct `tradejournal.NewTradeJournalLinkService(...)`, replacing the previous `domain/service` entry. Justified: replacing it with a mock would stop exercising the real `TradeJournalLinkService` integration inside the round tests.
6. **Goldens, expectations, test counts, mocks, `singleuse` 141 → 140, `README.md`, import levels, and commit hygiene:**
   - `cmd/server/testdata/route_guards.golden.txt`: **byte-identical** to `76a43bef` (0 diff).
   - `cmd/server/testdata/route_handlers.golden.txt`: **exact 50 lines** changed (36 in `07ad8bdc`, 9 in `2431b2b7`, 5 in `757f12cb`), programmatically verified 0 non-owner-column diffs across all 141 lines.
   - `wire_type_names.golden.txt`, `schema.golden.txt`, `testdata/`, `postman/`, `go.mod`, `go.sum`, `.github/`, and `test/`: untouched.
   - Zero expected values edited: Wave 14 assertion/expectation normalization diff = **-0 / +0**; Wave 15 = **-3 / +3**, strictly the constant rename `screeningPeriodEnd` → `lastFinishedDayEnd` (`48e5fb03`, identical timestamp value). `956016aa` (`spotBoughtAt` → `journalBuyAt`) and `79ace864` (`aStoredPendingRevision` → `aWaitingStrategyScriptRevision`) preserve identical fixture values.
   - Test counts: `go test -list . ./cmd/... ./internal/...` = **3,198**; `git grep '^func (Test|Benchmark)'` = **3,200** at `76a43bef`, **3,200** at `387efdc8`, **3,200** at `7b57808b` (0 removed, 0 added, identical name set).
   - Mocks in sync (`CI/lint` `51946686910`: `mocks match the interfaces they are generated from: success`; consolidated `//go:generate go tool mockgen` verified in all 4 `repository.go` files).
   - **`singleuse` baseline 141 → 140 (`cmd/server.assistantQueriesFor` → `internal/assistant.Deps.queriesOffered`):** Verified how the dropped entry cleared `tools/singleuse`: `assistantQueriesFor` (previously a 10-parameter free function in `cmd/server/assistant_registration.go` called once in `register` and twice in `assistant_queries_test.go`) moved to `internal/assistant/delivery.go:97` as `func (deps Deps) queriesOffered(assistantRevisionApplication *AssistantRevisionApplication) []IAssistantQuery`. It still has **one** production caller (`Register` at `internal/assistant/delivery.go:70`) plus two test callers (`internal/assistant/delivery_test.go:19,49`), and cleared `tools/singleuse` because `tools/singleuse/private_functions.go:52-55` exempts methods called from outside their own type (`.claude/rules/architecture.md:85`: 「由自己型別以外呼叫的 method」). Because `Deps` is the real feature dependency struct owning 9 of the 10 inputs — not a data-less wrapper invented to dodge the check — putting `queriesOffered` on `Deps` follows `.claude/rules/architecture.md:57-66` (collapsing 10 arguments to 1 while keeping the 16-capability pin tests directly callable) and matches the Wave 1b `<feature>Deps.register` precedent; no new exception was added and the remaining 11 moved entries (`tradejournal` 1, `assistant` 9, `replica` 1) follow their packages accurately.
   - `README.md` (`a3a1efab`, `7b57808b`) and `.claude/rules/architecture/go-package-by-feature.md`: project tree, Code First entity steps, and mockable interface steps match the on-disk layout (see Nit N-1 below for two stale lines left in the Assistant section).
   - `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm `tradejournal` (level 9), `symbolscreening` (level 9), `assistant` (level 9), and `replica` (level 0) import only strictly lower-level features and `utilities/*`, with zero old-layer or infrastructure production imports.
   - All 38 commits in `76a43bef..cf8036c7` have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By`, and English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Wave 14 (`tradejournal`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

#### Wave 15 (`symbolscreening`, `assistant`, `replica`)

- **Important:** None.
- **Nit:**
  1. **`README.md:682,695`** — Two stale references remain in the Assistant section after `a3a1efab` updated the neighboring lines (`README.md:643-644,661`) to point to `internal/assistant/delivery.go` and `internal/assistant/delivery_test.go`: line 682 still names `domains.AssistantReadableReason` (now `assistant.AssistantReadableReason` in `internal/assistant/domain.go:53`) and line 695 still directs developers adding a new `IAssistantRevisionApplier` to add it to `cmd/server/assistant_registration.go` (the applier slice moved to `internal/assistant/delivery.go:59-62`).
     - *Scenario:* A developer adding a new `IAssistantRevisionApplier` follows `README.md:695`, opens `cmd/server/assistant_registration.go`, and finds only a `Deps` forwarding call with no applier list. (Acceptable to sweep in Wave 35 alongside the remaining doc updates.)
- **Pre-existing:** None noted in this diff.

- **Sensitive paths touched:** `.sdd/REVIEW.md` (`50e218af`, broadens `strategybot` to `internal/strategybot/**`), `internal/infrastructure/persistence/schema_migrator.go` (qualifier-only updates in both waves, 0 logic diffs), `internal/strategybot/round_usecase_test.go` (import/qualifier update `service.` → `tradejournal.`), and `internal/infrastructure/assistant/claude_assistant_proxy.go` + test (qualifier-only `vo.` → `assistant.`; becoming Sensitive in Wave 16 per lead decision).
- **Secrets / policy:** None (automated scan across all non-move production commits found 0 hardcoded secrets, 0 raw SQL additions, 0 floating-point money fields, 0 `any`/`interface{}` data polymorphism, and 0 `time.Now()`/`time.Sleep()` calls; all 141 route guards including `RequiresAdministrator` on screening and `RequiresSignIn` on journal/assistant remain byte-identical).

### Lead decision on the Sensitive path of the assistant's proxy

`internal/infrastructure/assistant/**` is a Sensitive path from now on: it calls Claude with the API key. The table of `.sdd/REVIEW.md` lists it with
its place of today and after the move, `internal/infrastructure/claude/**`.

### Next

Wave 14 (`tradejournal`) **PASS** (0 Important, 0 Nit, 0 Pre-existing) and Wave 15 (`symbolscreening`, `assistant`, `replica`) **PASS** (0 Important, 1 Nit, 0 Pre-existing; CI green on `51946686910`). All 27 features have moved; ready to proceed to Wave 16 (infrastructure folders, including adding `internal/infrastructure/assistant/**` as Sensitive per lead decision).

---

## Wave 16 — implementer

- **Date:** 2026-12-26
- **Range:** `a4e857d2..4fe2fe01`, 23 commits, the first included. The commit of these sections comes after them and changes this document only.
- **What moved:** `persistence` → `postgres`; `marketdata` and `exchange` → `binance`, `fugle`, `marketrouting` and `venuehttp`; `script` → `yaegi`;
  `assistant` → `claude`; `messaging` → `telegram`. `security` stays. `clock` is gone. The tests stand beside the code, in the same package.

| Commit | Message | declarationdiff |
|---|---|---|
| `a4e857d2` | `docs(review): count what speaks to Claude as sensitive` | **0 differ**: documents only |
| `40fad71a` | `docs(readme): point at where the assistant's rules live now` | **0 differ**: `README.md` only |
| `08481035` | `refactor(security): take the time from a function` | 8: the caching token proxy, its tests, the composition root |
| `968efd4a` | `refactor(exchange): take the time from a function` | 18: the order and key check proxies, their tests, `newProxies` |
| `b8992615` | `refactor(market-data): take the time from a function` | 34: the margin tier, contract symbol and Fugle proxies, their tests, `newProxies` |
| `98d19812` | `refactor(server): tell the time with a function instead of a clock object` | 38: `cmd`, the clock that goes, three storage test helpers |
| `bba26da2` | `refactor(telegram): name the folder that sends messages after its provider` | 1: `agreedExceptions` |
| `2d4f1ade` | `refactor(claude): name the folder that speaks to Claude after its provider` | 1: `agreedExceptions` |
| `846fc419` | `refactor(yaegi): name the folder that runs the scripts after its interpreter` | 2: `agreedExceptions`, `externalTestImports` |
| `b6e424b0` | `refactor(market-data): let another package ask for the client the venues share` | 14: `newHttpClient` → `NewHttpClient` and its 12 callers |
| `89ffb66e` | `refactor(market-data): let Fugle's live candles wait in a buffer of their own` | 2: the new constant and the method that uses it |
| `7b81ee17` | `test(market-data): part the tests of Fugle and of the routing from Binance's` | 18: tests only |
| `98708e20` | `refactor(venuehttp): give what every venue's client shares a folder of its own` | **0 differ** |
| `f1fe3d92` | `refactor(marketrouting): give the choice of a venue by market a folder of its own` | **0 differ** |
| `edc28cc8` | `refactor(fugle): give the Taiwan stock venue a folder of its own` | 1: `agreedExceptions` |
| `2caa443d` | `refactor(market-data): pin the type name the live feed writes to the log` | 1: `binanceLiveStreamSocket.read` |
| `40529454` | `refactor(binance): give the crypto venue a folder of its own` | 1: `agreedExceptions` |
| `cfc4e8d0` | `refactor(binance): put orders and key checks beside the venue's market data` | 2: `agreedExceptions`, one of two equal `signedRequestWindow` |
| `785245cc` | `test(postgres): tell the tests' stored figure from the one of production` | 5: tests only |
| `48bd6dfd` | `refactor(postgres): name the folder that stores after its database` | 2: `agreedExceptions`, the relative path in `storedSampleText` |
| `e7e3442b` | `test(security): put the tests beside what they test` | **0 differ** |
| `9b395dff` | `docs(rules): say that the infrastructure folders have moved` | **0 differ**: documents only |
| `4fe2fe01` | `test(binance): hold the type name the live feed writes to the log` | 1 added: the test |

### Sensitive paths: entries changed in `.sdd/REVIEW.md`

| Commit | Before | After |
|---|---|---|
| `a4e857d2` | not listed | `internal/infrastructure/assistant/**`, later `claude/**` (lead decision) |
| `2d4f1ade` | `internal/infrastructure/assistant/**` | `internal/infrastructure/claude/**` |
| `846fc419` | `internal/infrastructure/script/**` | `internal/infrastructure/yaegi/**` |
| `cfc4e8d0` | `internal/infrastructure/exchange/**` | `internal/infrastructure/binance/binance_contract_order_*.go`, `internal/infrastructure/binance/binance_trading_key_*.go` |
| `48bd6dfd` | `internal/infrastructure/persistence/contract_auto_order_repository.go` | `internal/infrastructure/postgres/contract_auto_order_repository.go` |
| `48bd6dfd` | `internal/infrastructure/persistence/schema_migrator.go`, `…/database.go` | `internal/infrastructure/postgres/schema_migrator.go`, `…/database.go` |
| `9b395dff` | `internal/infrastructure/security/**`, "Moves with: infrastructure" | the same path, "does not move" |

### Every production line that changed by more than a package qualifier or a rename

| Where | Before → after | Reason |
|---|---|---|
| Six proxies: order, key check, margin tier, contract symbol lookup, Fugle market data, caching token | `clockProxy` → `now func() time.Time`; `clockProxy.Now()` → `now()`, also in the `nil` checks of the symbol lookup | One way to tell the time. Each call is at the same place; the timestamp of a signed request is still that moment in milliseconds |
| `cmd/server` and `cmd/migrate` | `SystemClockProxy` → `currentTime()`, still `time.Now().UTC()`; `clock.Sleep` → `time.Sleep`, which is all it did | Nothing in production needs the clock object any more |
| `cmd/server/proxies.go` | `newProxies` lost its clock parameter; the import alias `claude` is gone | The folder has that name now |
| `venuehttp.NewHttpClient` | Was `newHttpClient`; got a comment | Two packages use it. The pooled transport is still one object |
| `FugleIntradayLiveMarketDataProxy.FollowKCandles` | `liveKCandleBufferSize` → `fugleLiveKCandleBufferSize`, both 16 | The constant stands with Binance |
| `signedRequestWindow` in the margin tier proxy | Removed; the equal one (5 s) of the key check proxy is used | One package cannot declare it twice. It stands in a Sensitive file |
| `binanceLiveStreamSocket.read` | The decode error goes through `wiretypename.Keep(…, wiretypename.MarketData)` | Its log line names a type with its package, so the move would have changed it |

Nothing else changed in `internal/infrastructure`: in `postgres`, `telegram`, `claude` and `yaegi` no production line differs but the package clause.

### Behaviour

- **Database:** no SQL, name or tag changed. `schema.golden.txt` moved byte-identical.
- **Orders:** signing, retries, limits and texts are as they were. The order and key check proxies differ by the clock only.
- **Goldens:** no line changed in any of them.
- **CI:** the memory-cap step runs `./internal/infrastructure/yaegi/...`, changed in the same commit as the move.

### For the reviewer

1. **Please look at `cfc4e8d0` and `968efd4a` first.** They touch what signs real orders.
2. **`2caa443d` keeps a log line, not an answer.** `4fe2fe01` holds it; the test was seen failing without the pin, with `binance.` in the text.
3. **`claude_assistant_proxy.go`, `toolsFor`:** its error would name `claude.toolSchema` instead of `assistant.toolSchema`. It is not pinned: the schemas
   are constants of ours, and it fails only if one of them is no JSON object.
4. **Three tests more, one less:** the Fugle rows of the type name test stand in a test of their own, the log line has one, and
   `TestCurrentTimeIsNowInUtc` took the place of `TestSystemClockProxyNow`. No case was dropped.
5. **For the lead, not changed here:** two files that hold a secret are not Sensitive, and were not before. `internal/infrastructure/telegram/**` puts the bot token
   in the address it calls. `binance/binance_contract_maintenance_margin_tier_proxy.go` signs with the account's secret.
6. **For wave 17:** `domain/interface.IClockProxy` and its mock are used by the tests of `internal/job` only.

## Wave 16 — checks

- Every one of the 23 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race`, storage (485 passed, 0 skipped) and
  acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- Golden lines changed: 0. All 22 golden files have the same content as at `d9dad65c`; `schema.golden.txt` only moved. `test/` and `postman/`: no change.
- No expected value edited. All assertions and mock expectations of the tests were compared before and after, with package names taken out: what is left is
  the clock's mock expectations, which are gone, and two assertions that are new.
- Tests by name: gone `TestSystemClockProxyNow`; new `TestCurrentTimeIsNowInUtc`, `TestAnUnreadableFugleAnswerIsReportedWithTheSameTypeNames` and
  `TestAMessageOfAnotherShapeIsLoggedWithTheSameTypeName`. In `cmd` and `internal`: 3,198 before, 3,200 after, and never fewer in between.
- `singleuse` baseline: 140 → 140. The exceptions follow their package.
- The memory cap of the script sandbox is proved on Linux only, so by CI and not by the local gate.

---

## Wave 16 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `d9dad65c..bcd3dee7` (24 commits total; working tree clean before this report)
  - **Wave 16 (infrastructure folders, clock removal, Wave 15 lead decision & nit):** `a4e857d2..4fe2fe01` (23 commits, 230 files changed outside ignored mocks and `.sdd/`, +1,743 / -1,807)
  - **Docs:** `bcd3dee7` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +96)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `51981132958`, head `bcd3dee7`):**
  - `CI/lint`: PASS (1m9s; `golangci-lint` 0 issues; `no private function is used in one place only` PASS; `the singleuse baseline did not grow` PASS — 146 on `main` → 140 here; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS on `./internal/infrastructure/yaegi/...` — both `TestCompartmentStopsAScriptThatEatsPastTheMemoryCap` with all 4 subtests and `TestWorkerCapsItsMemoryBeforeServing` passed with 0 skips in 12.937s)
  - `CI/unit`: PASS (3m22s; `internal/infrastructure/yaegi` ok in 117.514s)
  - `CI/storage`: PASS (6m11s; `storage tests that ran: 485`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (2m20s)
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual line-by-line read of every signing/order production file (`binance_contract_order_proxy.go`, `binance_trading_key_verification_proxy.go`, `binance_contract_maintenance_margin_tier_proxy.go`, `binance_contract_order_wire.go`, `binance_trading_key_wire.go`), `venuehttp/http_client.go`, `postgres/stored_json_samples_test.go`, and every non-move production diff (`a4e857d2`, `40fad71a`, `08481035`, `968efd4a`, `b8992615`, `98d19812`, `b6e424b0`, `89ffb66e`, `2caa443d`, `4fe2fe01`, `9b395dff`) plus full automated purity/invariant checks (no external skill scripts run) + `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md` and `DESIGN.md` Wave 16. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (140), `tools/declarationdiff` across all 24 commits (including `-rename newHttpClient=NewHttpClient` on `b6e424b0` and `-rename storedFigure=aStoredFigure` on `785245cc`), full-file import- and qualifier-stripped production line equality across all 10 move commits (125 production `.go` files), SQL/GORM tag diff check across all `postgres` production files, git blob hash equality of `schema.golden.txt`, entry-by-entry comparison and on-disk glob check of `.sdd/REVIEW.md` Sensitive paths against `d9dad65c`, live-feed log line comparison against `main:internal/infrastructure/marketdata/binance_live_stream_socket.go`, automated assertion/expectation normalization diff across all modified `*_test.go` files, automated policy/secret/SQL/float-money/`time.Now`/`time.Sleep` scan across all non-move production commits, `go test -list . ./cmd/... ./internal/...` (3,200) and `git grep '^func (Test|Benchmark)'` exact name parity (3,200 → 3,202), `go list` import graphs for all 9 infrastructure packages, zero stray references to old infrastructure folder names outside `.sdd/2026-*`, and `-race` tests on all infrastructure packages with tests (`telegram`, `claude`, `fugle`, `binance`, `marketrouting`, `security`, `yaegi`), `cmd/server`, `internal/domain/models/dto/tests`, `internal/controller/tests`, and `internal/job/tests`. Storage tests, acceptance tests, Linux script memory-cap proofs, and full mock regeneration parity relied on PR #138 CI (`51981132958`) and static inspection.

### Lead decisions respected

1. **Deferred Sensitive paths (Wave 17):** Per lead decision already made, `internal/infrastructure/telegram/**` and `internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go` become Sensitive in Wave 17 and are not flagged here.
2. **Unreachable `claude.toolSchema` error text:** Per lead decision already made, `claude_assistant_proxy.go` `toolsFor` changing its unreachable schema-decode error text from `assistant.toolSchema` to `claude.toolSchema` (reachable only on a broken compile-time constant schema) is accepted and not flagged here.
3. **`domain/interface.IClockProxy`:** Per lead decision already made, `IClockProxy` and its mock remain for Wave 17 (`internal/job` tests).
4. **Wave 15 lead decision & nit (`a4e857d2`, `40fad71a`):** `internal/infrastructure/assistant/**` → `internal/infrastructure/claude/**` is added to `.sdd/REVIEW.md` Sensitive paths, and `README.md:686,697` fixes the two stale Assistant references noted in Wave 15 Nit N-1.

### Contract audit — Wave 16 (infrastructure folders, `a4e857d2..4fe2fe01`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W16-1 | `968efd4a`, `cfc4e8d0` | Signing and order-execution code (`BinanceContractOrderProxy`, `BinanceTradingKeyVerificationProxy`, `BinanceContractMaintenanceMarginTierProxy`, wire types) keeps HMAC-SHA256 signing, query/header construction, `recvWindow` (`signedRequestWindow`), retries, limits, timeouts, error codes, and texts unchanged; only the time source and the duplicate 5 s constant differ, with every user reading the same `5 * time.Second` value. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/infrastructure/binance` passes locally under `-race` (`9.728s`); zero expected values edited in order/key/margin-tier tests. **Code:** Full line-by-line read of all 5 production files + `git diff -M d9dad65c..4fe2fe01` confirmed only `package exchange` → `package binance`, `clockProxy` → `now func() time.Time` (`:309` in `binance_contract_order_proxy.go`, `:47` in `binance_trading_key_verification_proxy.go`), and removal of the duplicate `const signedRequestWindow = 5 * time.Second` from `binance_contract_maintenance_margin_tier_proxy.go` (both former copies were `5 * time.Second`; all 3 callers now read `binance_trading_key_verification_proxy.go:21`). |
| W16-2 | `08481035`, `968efd4a`, `b8992615`, `98d19812` | Every clock replacement keeps the exact same call sites and evaluation moments; `internal/infrastructure/clock` is removed; production wiring (`cmd/server`, `cmd/migrate`) passes real UTC system time (`time.Now().UTC()`, identical to `SystemClockProxy.Now`) and `time.Sleep` (identical to `SystemClockProxy.Sleep`), never a fixed or test clock. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `TestCurrentTimeIsNowInUtc` (`cmd/server/current_time_test.go:10-15`) preserves both assertions of the removed `TestSystemClockProxyNow` verbatim; `security`, `binance`, `fugle`, and `cmd/server` pass under `-race`. **Code:** Audited all 12 proxy call sites (`CachingAccessTokenProxy` 2, `BinanceContractOrderProxy` 1, `BinanceTradingKeyVerificationProxy` 1, `BinanceContractMaintenanceMarginTierProxy` 1, `BinanceContractSymbolLookupProxy` 4 `nil` checks + 4 reads, `FugleMarketDataProxy` 1), `cmd/server/current_time.go:6-8`, `cmd/migrate/main.go:26,67,107`, and every `cmd/server/*_registration.go` / `proxies.go` / `dependencies.go` / `upward_services.go` site. Zero stray `clock`/`SystemClockProxy` references outside `.sdd/2026-*`. |
| W16-3 | `89ffb66e` | Fugle live candles receive their own buffer-size constant (`fugleLiveKCandleBufferSize`) equal to the former `liveKCandleBufferSize`, keeping buffer capacity and back-pressure unchanged. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/infrastructure/fugle` passes under `-race` (`2.036s`). **Code:** Before (`d9dad65c`), `binance_live_market_data_proxy.go:18` defined `liveKCandleBufferSize = 16` used at `fugle_intraday_live_market_data_proxy.go:61`; after (`89ffb66e`), `internal/infrastructure/fugle/fugle_intraday_live_market_data_proxy.go:18,65` declares `const fugleLiveKCandleBufferSize = 16` and passes it to `make(chan livefollow.LiveKCandleVo, fugleLiveKCandleBufferSize)`. |
| W16-4 | `b6e424b0`, `98708e20` | Exporting `newHttpClient` → `venuehttp.NewHttpClient` keeps identical client config (per-venue `Timeout` and the single shared `marketDataTransport` pool) for all 12 callers. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `binance` and `fugle` pass under `-race`; `declarationdiff -rename newHttpClient=NewHttpClient b6e424b0~1 b6e424b0` = 1 differ (added doc comment only); `declarationdiff` on `98708e20` = **0 differ**. **Code:** `internal/infrastructure/venuehttp/http_client.go:16-34` preserves `marketDataTransport` (`MaxIdleConns=100`, `MaxIdleConnsPerHost=32`, `MaxConnsPerHost=64`, `IdleConnTimeout=90s`, `ResponseHeaderTimeout=0`) and all 12 caller files (13 call sites: 9 Binance proxies incl. 2 in `BinanceContractTradeHistoryProxy`, 3 Fugle proxies). |
| W16-5 | `2caa443d`, `4fe2fe01` | The type name written to the log by the Binance live feed on a shape-mismatch JSON error is pinned to the old text (`marketdata.binanceLiveStreamMessage`) matching what `main` logs. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `TestAMessageOfAnotherShapeIsLoggedWithTheSameTypeName` (`internal/infrastructure/binance/binance_live_market_data_proxy_test.go:506-520`) passes under `-race` and asserts `"live market data: unreadable message from "+venue.url()+": json: cannot unmarshal array into Go value of type marketdata.binanceLiveStreamMessage\n"`. **Code:** Verified directly against `main:internal/infrastructure/marketdata/binance_live_stream_socket.go:104-106`, which logs `decodeError` from `json.Unmarshal(body, &message)` on `marketdata.binanceLiveStreamMessage`; `wiretypename.Keep(decodeError, wiretypename.MarketData)` reproduces the exact string. |
| W16-6 | `bba26da2`, `2d4f1ade`, `846fc419`, `98708e20`, `f1fe3d92`, `edc28cc8`, `40529454`, `cfc4e8d0`, `48bd6dfd`, `e7e3442b` | Pure moves produce 0 unintended production declaration changes and identical production lines once imports/qualifiers are stripped; SQL, table/column names, GORM tags, schema/FK/stored-JSON goldens are unchanged; `48bd6dfd` `storedSampleText` still reads the same file; CI memory-cap path moves with `yaegi` and both proofs run. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `declarationdiff` shows 0 unintended prod decl diffs across all 10 move commits; stripped prod comparison across 125 prod `.go` files shows 0 non-identical files outside the deduplicated `signedRequestWindow` in `cfc4e8d0`; `schema.golden.txt` blob SHA identical (`dd93eed8960b8842cd1e4fa5784ce8c12f472413`); CI `51981132958` passed both memory-cap proofs on `./internal/infrastructure/yaegi/...` (0 skips), 485 storage tests (0 skips), and 21 acceptance tests (0 skips). **Code:** 0 SQL/GORM tag diffs in `postgres` (`schema_migrator.go` & `database.go` differ strictly in `package persistence` → `package postgres`); `storedSampleText` (`internal/infrastructure/postgres/stored_json_samples_test.go:19`) uses `filepath.Join("..", "..", "domain", "models", "dto", "tests", "testdata", "stored", fileName)`, resolving to the exact same `internal/domain/models/dto/tests/testdata/stored/<fileName>` path. |
| W16-7 | `a4e857d2`, `2d4f1ade`, `846fc419`, `cfc4e8d0`, `48bd6dfd`, `9b395dff` | Every Sensitive path entry in `.sdd/REVIEW.md` is updated to the new infrastructure folders with none dropped and every listed path matching real files on disk. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Docs:** Entry-by-entry comparison against `d9dad65c:.sdd/REVIEW.md` confirmed 0 dropped entries, `claude/**` added per Wave 15 lead decision, `exchange/**` (6 files) replaced by `binance/binance_contract_order_*.go` + `binance/binance_trading_key_*.go` (exact 6 matching files), `script/**` → `yaegi/**` (28 files), `persistence/{contract_auto_order_repository,schema_migrator,database}.go` → `postgres/...` (3 files), `security/**` kept (13 files). Every row in the table resolves to ≥1 existing file on disk. |
| W16-8 | `d9dad65c..bcd3dee7` | 0 golden lines changed; 0 expected values edited; tests 3,198 → 3,200 (`TestSystemClockProxyNow` replaced without assertion loss, Fugle type-name split preserves every row, log pin added); mocks in sync; `singleuse` = 140; commit hygiene clean; `bcd3dee7` report only. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** 0 diff across all 22 golden files, `postman/`, `go.mod`, `go.sum`, `test/`; assertion/expectation normalization diff = `-19` removed `clockProxy.EXPECT().Now()` lines and `+3` new-test lines; `go test -list . ./cmd/... ./internal/...` = **3,200** (`git grep '^func (Test|Benchmark)'` = 3,200 → 3,202: `-TestSystemClockProxyNow`, `+TestCurrentTimeIsNowInUtc`, `+TestAnUnreadableFugleAnswerIsReportedWithTheSameTypeNames`, `+TestAMessageOfAnotherShapeIsLoggedWithTheSameTypeName`); `singleuse` = **140**; CI `51981132958` mocks in sync. **Code:** All 3 Fugle rows moved verbatim in `7b81ee17`; all 24 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with 0 `Co-Authored-By`; `bcd3dee7` modifies `REVIEW-REPORT.md` only. |

**Orphans:** None. `internal/infrastructure/` now contains exactly the 9 target packages (`binance`, `claude`, `fugle`, `marketrouting`, `postgres`, `security`, `telegram`, `venuehttp`, `yaegi`) with zero remaining `tests/` subdirectories and zero stray references to `persistence`, `marketdata`, `exchange`, `script`, `assistant`, `messaging`, or `clock` outside `.sdd/2026-*`.

### Independent verification of key invariants

1. **Signing & order execution (`968efd4a`, `cfc4e8d0`) — read line by line:**
   - `internal/infrastructure/binance/binance_contract_order_proxy.go` (378 lines): HMAC-SHA256 signing in `send` (`:305-343`), `timestamp` (`contractOrderProxy.now().UnixMilli()`), `recvWindow` (`signedRequestWindow.Milliseconds()`), `X-MBX-APIKEY` header, URL building (`apiBaseUrl+path+"?"+signedQuery`), all 10 order/position/leverage/protective methods, `fillOf`, `stateOf`, `failureOf`, and all Traditional Chinese messages are byte-identical to `d9dad65c:internal/infrastructure/exchange/binance_contract_order_proxy.go`.
   - `internal/infrastructure/binance/binance_trading_key_verification_proxy.go` (98 lines): `VerifyTradingKey` signing (`verificationProxy.now().UnixMilli()`, `signedRequestWindow.Milliseconds()`, HMAC-SHA256, `X-MBX-APIKEY`), timeout/network/HTTP/JSON error classification, and permission decoding are byte-identical to `d9dad65c:internal/infrastructure/exchange/binance_trading_key_verification_proxy.go`.
   - `binance_contract_order_wire.go` and `binance_trading_key_wire.go`: `package exchange` → `package binance` only.
   - `signedRequestWindow`: confirmed via `git grep` on `d9dad65c` and `4fe2fe01` that both former definitions (`exchange/binance_trading_key_verification_proxy.go:22` and `marketdata/binance_contract_maintenance_margin_tier_proxy.go:23`) equalled `5 * time.Second`; after `cfc4e8d0`, only `binance/binance_trading_key_verification_proxy.go:21` declares `const signedRequestWindow = 5 * time.Second` (in a Sensitive file), and all 3 callers (`binance_contract_order_proxy.go:310`, `binance_trading_key_verification_proxy.go:48`, `binance_contract_maintenance_margin_tier_proxy.go:76`) read it.
2. **Clock replacements (`08481035`, `968efd4a`, `b8992615`, `98d19812`):**
   - Verified every proxy call site stays at the exact same location and evaluation moment: `CachingAccessTokenProxy.ClaimsOf` (`caching_access_token_proxy.go:59,69`), `BinanceContractOrderProxy.send` (`:309`), `BinanceTradingKeyVerificationProxy.VerifyTradingKey` (`:47`), `BinanceContractMaintenanceMarginTierProxy.FetchMaintenanceMarginLadders` (`:75`), `BinanceContractSymbolLookupProxy` (`:222-223,275-278,302,310,330,338`), and `FugleMarketDataProxy.FetchKCandles` (`:58`).
   - Verified production wiring: `cmd/server/current_time.go:6-8` (`func currentTime() time.Time { return time.Now().UTC() }`) and `cmd/migrate/main.go:26` (`currentTime := func() time.Time { return time.Now().UTC() }`) match the deleted `SystemClockProxy.Now()` identically; `time.Sleep` in `backtest_registration.go`, `contract_k_candle_registration.go`, `k_candle_registration.go`, and `symbol_screening_registration.go` matches `SystemClockProxy.Sleep` identically. No fixed or test clock is wired in production.
3. **Fugle buffer (`89ffb66e`), `venuehttp.NewHttpClient` (`b6e424b0`), and live-feed log pin (`2caa443d` / `4fe2fe01`):**
   - `fugleLiveKCandleBufferSize = 16` (`internal/infrastructure/fugle/fugle_intraday_live_market_data_proxy.go:18,65`) equals `liveKCandleBufferSize = 16` (`internal/infrastructure/binance/binance_live_market_data_proxy.go:18`).
   - `venuehttp.NewHttpClient` (`internal/infrastructure/venuehttp/http_client.go:29-34`) preserves the single `marketDataTransport` pool and per-caller `Timeout` across all 12 caller files (13 call sites).
   - `binanceLiveStreamSocket.read` (`2caa443d`) passes `decodeError` through `wiretypename.Keep(decodeError, wiretypename.MarketData)`; verified against `main:internal/infrastructure/marketdata/binance_live_stream_socket.go:104-106` that `4fe2fe01`'s pinned log line (`live market data: unreadable message from <url>: json: cannot unmarshal array into Go value of type marketdata.binanceLiveStreamMessage\n`) matches `main` byte-for-byte.
4. **Pure moves, SQL/schema invariance, and `storedSampleText`:**
   - `tools/declarationdiff` across all 24 commits matched the implementer table entry for entry, with **0** unintended production declaration changes on any move commit (`98708e20`, `f1fe3d92`, `e7e3442b`: 0 differ; `bba26da2`, `2d4f1ade`, `edc28cc8`, `40529454`: 1 `agreedExceptions`; `846fc419`: `agreedExceptions` + `externalTestImports`; `cfc4e8d0`: `agreedExceptions` + duplicate `signedRequestWindow`; `48bd6dfd`: `agreedExceptions` + `storedSampleText` relative path).
   - Stripped production line comparison across all 125 production `.go` files in the 10 move commits confirmed **0 non-identical files** outside the removed duplicate `signedRequestWindow` constant in `cfc4e8d0`.
   - `postgres` SQL/GORM tag diff across all 52 production files = 0 lines (`schema_migrator.go` and `database.go` change `package persistence` → `package postgres` only); `schema.golden.txt` git blob SHA is unchanged (`dd93eed8960b8842cd1e4fa5784ce8c12f472413`); `storedSampleText` (`internal/infrastructure/postgres/stored_json_samples_test.go:19`) points to the exact same `internal/domain/models/dto/tests/testdata/stored/<fileName>` file after collapsing `tests/`.
   - `.github/workflows/ci.yml:126` moved to `./internal/infrastructure/yaegi/...` in the same commit as the `yaegi` move (`846fc419`), and CI `51981132958` proved both Linux memory-cap tests ran and passed with 0 skips.
5. **Sensitive paths (`.sdd/REVIEW.md`), goldens, tests, mocks, `singleuse`, and commit hygiene:**
   - Entry-by-entry comparison of `.sdd/REVIEW.md` against `d9dad65c`: 0 entries dropped, all 6 moved Sensitive rows accurately updated (`claude/**` added and moved, `yaegi/**`, `binance/binance_contract_order_*.go` + `binance/binance_trading_key_*.go` matching all 6 former `exchange/**` files, `postgres/{contract_auto_order_repository,schema_migrator,database}.go`, `security/**` marked `does not move`), and every listed path matches existing files on disk.
   - Goldens: 0 lines changed across all 22 golden files.
   - Tests & expectations: 0 expected values edited (normalized diff = `-19` removed `clockProxy.EXPECT().Now()` lines, `+3` new-test lines); `go test -list . ./cmd/... ./internal/...` = **3,200** (up from 3,198); `TestCurrentTimeIsNowInUtc` keeps both assertions of `TestSystemClockProxyNow` verbatim; `TestAnUnreadableFugleAnswerIsReportedWithTheSameTypeNames` keeps all 3 Taiwan-stock rows moved from `venue_answer_type_names_test.go` verbatim.
   - Mocks in sync (CI `51981132958`); `singleuse` baseline = **140** (entries followed moved packages, 0 added); `golangci-lint run` = 0 issues; all 24 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with 0 `Co-Authored-By` and English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `internal/infrastructure/binance/binance_contract_order_*.go`, `internal/infrastructure/binance/binance_trading_key_*.go`, `internal/infrastructure/claude/**`, `internal/infrastructure/yaegi/**`, `internal/infrastructure/security/**`, `internal/infrastructure/postgres/{contract_auto_order_repository,schema_migrator,database}.go`, `cmd/server/auto_order_registration.go`, `cmd/migrate/main.go`, `.github/workflows/ci.yml`, `.sdd/REVIEW.md`. Every signing, sealing, JWT-caching, sandbox memory-cap, migration, and repository ownership-guard behaviour is unchanged.
- **Secrets / policy:** None (automated scan across all non-move production commits found 0 hardcoded secrets, 0 raw SQL additions, 0 floating-point money fields, 0 `any`/`interface{}` data polymorphism, and only the 2 intentional `time.Now().UTC()` composition-root definitions in `cmd/server/current_time.go` and `cmd/migrate/main.go`).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Lead decision on two more Sensitive paths

Two more places that hold a secret are Sensitive paths from now on, and the table of `.sdd/REVIEW.md` lists them:
`internal/infrastructure/telegram/**`, which puts the bot token in the address it calls, and
`internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go`, which signs with the account's secret.

### Next

Wave 16 (infrastructure folders) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `51981132958`). Ready to proceed to Wave 17 (`job`, `registerFeatures`, empty layers removal, and adding `internal/infrastructure/telegram/**` and `internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go` to `.sdd/REVIEW.md` Sensitive paths per lead decision).


---

## Wave 17 — implementer

- **Date:** 2026-12-27
- **Range:** `d79236f5..b4664fe2`, 13 commits, the first included. The commit of these sections comes after them and changes this document only.
- **What changed place:** the jobs say what they need in `internal/job/repository.go`; `cmd/server/dependencies.go` builds and registers every feature in
  `registerFeatures`; the CORS middleware and the checks that span every feature stand in `cmd/server`, the samples of stored JSON in
  `internal/infrastructure/postgres`. `internal/{application,controller,domain}` are gone.

| Commit | Message | declarationdiff |
|---|---|---|
| `d79236f5` | `docs(review): count two more places that hold a secret as sensitive` | **0 differ**: documents only |
| `c3f9038e` | `refactor(pendingmessage): test with the transaction the strategy bots declare` | 3: the unused interface that goes, tests |
| `b6d268a5` | `test(job): take the time from a function` | 13: the clock interface that goes, tests |
| `b0610f2d` | `refactor(job): keep the interface of a job beside the jobs` | **0 differ** (mock names mapped) |
| `4c2340d1` | `refactor(job): declare what the jobs need of the features` | 41: 17 interfaces added, 18 constructors and 6 structs that take them |
| `e15d576e` | `test(job): put the tests beside the jobs` | **0 differ** |
| `a2cb3deb` | `refactor(job): call the scheduler a scheduler` | 1: `JobScheduler` got a comment (names mapped) |
| `9ac648d2` | `refactor(server): put the CORS middleware beside the engine it guards` | 2: the two guard tests that name its folder |
| `9680494c` | `test(server): keep the checks that span every feature beside the wiring` | 2: relative paths in a test |
| `8c12baf7` | `test(postgres): keep the samples of stored JSON beside the storage` | 2: relative paths in tests |
| `dbae098e` | `refactor: remove the empty layers` | 2: the import level test |
| `6a039a5b` | `refactor(server): register every feature in one place` | 70: 63 `…Deps`, wrapper types and `register` methods gone, 7 changed |
| `b4664fe2` | `docs(rules): say that the code has moved` | **0 differ**: documents only |

### Lead decision on services a lower feature asks

DESIGN said that dependencies that point up are set afterwards with `SetXxx`. There is no construction cycle, so no setter is needed, and one would fail only
at run time, in `autoorder` too. **Decision:** the five services are built first inside `registerFeatures` and passed to constructors; `SetXxx` only where a
construction cycle leaves no other way. DESIGN (wave 17) and the architecture rules say so now.

### Sensitive paths: entries changed in `.sdd/REVIEW.md`

| Commit | Before | After |
|---|---|---|
| `d79236f5` | not listed | `internal/infrastructure/telegram/**`, `internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go` (lead decision) |
| `9ac648d2` | `internal/controller/middlewares/**` | `cmd/server/cors_middleware.go` |
| `6a039a5b` | `cmd/server/auto_order_registration.go` | `cmd/server/dependencies.go`, which wires every feature: any change to it is `High` from now on |
| `b4664fe2` | three columns: today, after the move, moves with | one column. The set of 24 paths is the same, and each one exists |

### Every production line that changed by more than a package qualifier or a rename

| Where | Before → after | Reason |
|---|---|---|
| 18 jobs in `internal/job` | Parameters and fields name an interface of `repository.go` instead of a concrete application | The consumer says what it needs. No statement in any `Start`, `Stop` or round changed |
| `cmd/server/dependencies.go` | `registerRoutes`, 25 `register` methods, `foundation` and `newUpwardServices` → one `registerFeatures` | One place, no layers of wrappers. The order of the calls is the same; all 299 fields given to the features are there, with the same values |
| `cmd/server/dependencies.go` | The market catalogue is built before the request guards instead of after `/health` | It is a value made of the settings; nothing can tell |
| `cmd/server/background_jobs.go`, `main.go` | `features.replicas.interruptedWork` → `features.interruptedWork`, likewise `pendingMessages`, `autoOrders`, `summaries` | The wrapper types with one field are gone |
| `cmd/server/background_jobs.go` | `jobLeadershipApplicationFor` stands here | Its file is gone; its content is the same |
| `internal/job/scheduler.go` | A comment on the type | It had none |
| `Makefile` | The comment above `mock` | It named a folder that is gone |

### Behaviour

- **Jobs:** which jobs are built, their order, intervals, switches and the lease are untouched: in `background_jobs.go` only field names differ.
- **Start and stop:** `main.go` and `serve.go` differ by names only.
- **Routes and guards:** `route_guards.golden.txt` is byte-identical. `route_handlers.golden.txt` changed in one line, in the owner column, in the commit of
  the rename (`6a039a5b`): `GET /health | registerRoutes.func1` → `registerFeatures.func1`.

### `singleuse`

Baseline 140 → 139: `cmd/server.registerRoutes` left it. One agreed exception, with its own reason: `cmd/server.registerFeatures`. No method that frames a
lock was made an exception; those stay in the baseline until the shape waves reach them.

### For the reviewer

1. **Please read `6a039a5b` first**, field by field against the files it removes. It gives `autoorder` and `strategybot` what they place orders with.
   `TestRoutesAndBackgroundJobsShareWhatMustExistOnce` holds that nothing is built twice.
2. **Test expectations that changed on purpose, none loosened:**
   - `import_levels_test.go`: an import of an old layer is refused now, because the folder has no level. Its row that used `application/run.go` as the example of
     an allowed outer folder uses `job/scan_job.go`; a new row holds that `application` is refused.
   - `TestClientAddressIsBelievedOnlyFromTrustedProxies` mounts the whole program instead of the request guards alone. Same rows, same addresses.
   - The job tests where the clock mock allowed no `Sleep` now fail in the `sleep` they pass, so they are as strict as before.
3. **`TestCorsMiddleware…` and the guard tests** are in package `main`; nothing in production can import them.

## Wave 17 — checks

- Every one of the 13 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race` and a PostgreSQL (9,459 tests and subtests passed at the
  end, no storage test skipped) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- Skipped in every local gate, before and after: the three memory-cap tests of the script sandbox, which need Linux, and
  `TestContractExecuteForEachCandleKeepsEachRunAsCheapOnALongReplay`, which skips itself under `-race`. CI runs all four in a step of their own.
- Tests by name, in `cmd` and `internal`: 3,200 at every commit. From `9680494c~1` to the end the list of names is the same. One subtest is new, the old
  layer that comes back.
- Goldens, by content: against `d530008d` only the `GET /health` line of `route_handlers.golden.txt` differs. Against `d97d9bc` that file is the only one
  that differs too, in its owner column. The schema and every sample of stored JSON are byte-identical. `test/`, `postman/`, `go.mod` and `.github/`: no change.
- All assertions and mock expectations were compared before and after, with package names taken out. Gone: the 15 expectations of the clock mock, and one
  `require.NoError(t, refusal)` that `mountProgram` makes instead.
- `go-trading-mcp` (`c751ce0`): `backendanswers -check` on `b4664fe2`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 140 → 139, and one agreed exception, `cmd/server.registerFeatures`.

---

## Wave 17 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `d530008d..9946e031` (14 commits total; working tree clean before this report)
  - **Wave 17 (jobs, `registerFeatures`, old layers removal, docs, Wave 16 lead decision):** `d79236f5..b4664fe2` (13 commits, 119 files changed outside ignored mocks and `.sdd/`, +892 / -1,616)
  - **Docs:** `9946e031` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +91)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `51999730057`, head `9946e031`):**
  - `CI/lint`: PASS (1m12s; `golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `the singleuse baseline did not grow` PASS — `baseline entries: 146 on main, 139 here`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS with 0 skips)
  - `CI/unit`: PASS (2m59s)
  - `CI/storage`: PASS (6m6s; `storage tests that ran: 489`, 0 skipped — up 4 from 485 because the 4 stored-JSON tests moved into `internal/infrastructure/postgres/` in `8c12baf7`; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (37s)
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Full line-by-line read of `cmd/server/dependencies.go` (`6a039a5b`) against every removed wiring file at `d530008d` (`registerRoutes`, 25 `*_registration.go` files, `foundation.go`, `upward_services.go`), `cmd/server/background_jobs.go`, `cmd/server/main.go`, `cmd/server/serve.go`, `cmd/server/import_levels_test.go`, `cmd/server/request_admission_test.go`, `cmd/server/shared_objects_test.go`, `internal/market/domain.go`, `internal/job/repository.go`, `internal/job/scheduler.go`, and every commit diff in `d79236f5..b4664fe2`, plus mechanical verification of all 299 `Deps` fields across all 20 `Register` calls and all 5 non-`Register` / 5 upward-service constructors, `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md` and `DESIGN.md` Wave 17. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (139), `tools/declarationdiff` across all 13 commits (with mock `-rename`s on `b0610f2d` and scheduler `-rename`s on `a2cb3deb`), byte-level golden comparison against both `d530008d` and `d97d9bc`, per-commit `func (Test|Benchmark)` count and exact name parity across all 14 commits (`d530008d..b4664fe2`), `go test -list . ./cmd/... ./internal/...` (3,200), package list and exported production API diff before/after `dbae098e` and across `d530008d..b4664fe2`, `go list` import inspection for `internal/job`, entry-by-entry comparison and on-disk existence check of all 24 Sensitive paths in `.sdd/REVIEW.md`, normalized assertion/expectation diff across all modified `*_test.go` files, automated policy/secret/SQL/float-money/`time.Now`/`time.Sleep` scan across all added production lines, stale doc reference grep across the repo, and `-race` tests on `cmd/server` (`64.076s`), `internal/job` (`11.577s`), `internal/pendingmessage` (`1.469s`), and the moved stored-JSON unit tests in `internal/infrastructure/postgres` (`1.628s`). Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, full mock regeneration parity, and `go-trading-mcp` `backendanswers -check` relied on PR #138 CI (`51999730057`) and the implementer's recorded verification.

### Lead decisions respected

1. **Two more Sensitive paths (`d79236f5`):** `.sdd/REVIEW.md` adds `internal/infrastructure/telegram/**` and `internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go` and `REVIEW-REPORT.md` records the decision under Wave 16.
2. **No `SetXxx` — Option A (`6a039a5b`, `b4664fe2`):** The five upward services (`strategyScriptService`, `strategyBotService`, `tradingStrategyService`, `symbolScreeningProfileService`, `tradeJournalLinkService`) are constructed once inside `registerFeatures` before the lower features that ask them questions and injected via constructors; `DESIGN.md` Wave 17 and `.claude/rules/architecture/go-package-by-feature.md` are updated to match.
3. **`cmd/server.registerFeatures` agreed exception (L2, `6a039a5b`):** `tools/singleuse/exceptions.go:19` replaces the `cmd/server.registerRoutes` baseline entry with `cmd/server.registerFeatures` carrying its own reason; baseline drops 140 → 139 and no lock-framing exceptions were added.

### Contract audit — Wave 17 (`d79236f5..b4664fe2`)

| Clause | Commit(s) | Spec Oracle | Audit (Test / Code → Status) | Concrete Evidence |
|---|---|---|---|---|
| W17-1 | `6a039a5b` | `registerFeatures(engine, database, settings)` replaces `registerRoutes`, 25 `register` methods, `foundation`, and `newUpwardServices` with identical call order, all 299 feature `Deps` fields and non-`Register` constructor arguments carrying identical values/shared instances (especially `autoorder` and `strategybot`), identical route groups and middleware order, preserved startup refusal priority (`TRUSTED_PROXY_CIDRS` before `os.Executable`), and unobservable pure move of `market.NewMarketCatalogDomain`. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `cmd/server` passes locally under `-race` (`64.076s`), including `TestRoutesAndBackgroundJobsShareWhatMustExistOnce`, `TestEveryRouteKeepsItsGuardsInOrder`, `TestEveryRouteIsAnsweredByItsRecordedHandler`, `TestInvalidTrustedProxiesStopStartup`, and `TestClientAddressIsBelievedOnlyFromTrustedProxies`. **Code:** Mechanical + line-by-line diff against `d530008d` confirmed 0 diffs across all 20 `Register` calls (278 top-level + 21 nested Vo = 299 fields), all 15 `autoorder` args, all 30 `strategybot` fields, all 5 upward services, and all shared instances (`stored.tradingSymbol`, `stored.contractTradingSymbol`, `strategyBotService`, `stored.strategyBot`, `currentTime`, `stored.transaction`, `markets`, summary flights, order flow). `market.NewMarketCatalogDomain` (`internal/market/domain.go:349-360`) is a pure map copy with `MarketCrypto` fallback and zero side effects. |
| W17-2 | `b0610f2d`, `4c2340d1`, `e15d576e`, `a2cb3deb` | `internal/job/repository.go` holds `IBackgroundJob` plus 17 consumer-side interfaces with copied signatures; jobs stop importing concrete use cases; `cmd/server/background_jobs.go` injects the exact same concrete applications in the same order with identical intervals, switches, leader lease, start/stop/wait, and shutdown order; `BackgroundJobManager` → `JobScheduler` is a pure rename; job tests move beside the jobs. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/job` (`11.577s`) and `cmd/server` (`64.076s`) pass locally under `-race`; `declarationdiff` = **0 differ** on `b0610f2d` (with mock `-rename`s), **0 differ** on `e15d576e`, and **1 differ** (added doc comment on `JobScheduler`) on `a2cb3deb` (with scheduler `-rename`s). **Code:** `internal/job/repository.go:13-118` defines `IBackgroundJob` + all 17 interfaces; `go list` confirms `internal/job` production imports only DTO/constant packages (`contractmarketdata`, `kcandle`, `market`, `replica`). All 18 job files in `4c2340d1` changed imports, 6 struct field types, and 18 constructor parameter types only (0 lines changed in any `Start`/`Stop`/`Finished`/round body). `git diff d530008d..b4664fe2 -- cmd/server/background_jobs.go cmd/server/main.go cmd/server/serve.go` confirmed only field unwrapping, `job.IBackgroundJob`, `JobScheduler` rename, and moving `jobLeadershipApplicationFor` verbatim. |
| W17-3 | `c3f9038e`, `b6d268a5` | `domain/interface/i_transaction_repository.go`, `domain/interface/i_clock_proxy.go`, and their mocks are removed; nothing still references them; no test assertion or strictness is lost. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `internal/pendingmessage` (`1.469s`) and `internal/job` (`11.577s`) pass under `-race`; normalized assertion/expectation diff across all modified `*_test.go` files = `-16 / +0` (strictly 15 removed `clockProxy.EXPECT()` calls + 1 `require.NoError(t, refusal)` moved inside `mountProgram`). The 3 job test fixtures that forbade `Sleep` (`k_candle_ingestion_job_records_test.go:97`, `k_candle_ingestion_job_test.go:56,197`) pass `sleep := func(time.Duration) { t.Error("a round waited, although no call failed") }`. **Code:** `git grep` confirmed 0 remaining Go references to `IClockProxy`, `BackgroundJobManager`, `domain/interface`, or `domaininterface`; `ITransactionRepository` exists only as feature-owned interfaces in `autoorder`, `backtest`, `strategybot`, and `symbolscreening`. |
| W17-4 | `9ac648d2`, `9680494c`, `8c12baf7`, `dbae098e` | `internal/{application,controller,domain}` are completely removed with zero production code left behind or silently dropped; CORS, cross-feature guard tests, and stored-JSON tests/samples move cleanly; `import_levels_test.go` refuses returning old layers; `TestClientAddressIsBelievedOnlyFromTrustedProxies` mounts the whole program with identical rows and addresses. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** `cmd/server` and `internal/infrastructure/postgres` (`TestEverythingStoredAsJsonNamesItsKeys`, `TestStored*`) pass locally under `-race`; CI `51999730057` ran 489 storage tests (485 + 4 moved stored-JSON tests, 0 skipped). `declarationdiff` showed exact expected path/table deltas (`9ac648d2`: 2, `9680494c`: 2, `8c12baf7`: 2, `dbae098e`: 2). **Code:** `git ls-tree` at `b4664fe2` confirmed `internal/{application,controller,domain}` are empty/gone; `8c12baf7..dbae098e` removed 0 production packages (only `.gitkeep`, `Makefile` comment, `import_levels_test.go`). `import_levels_test.go:41,107-109` drops `application`/`controller`/`domain` from `outerFolders`, updates the outer-folder example to `job/scan_job.go`, and adds `"an old layer that comes back"`. `cmd/server/request_admission_test.go:22-78` preserves all 3 rows and expected addresses verbatim behind `mountProgram(t, engine)`. |
| W17-5 | `d79236f5..b4664fe2` | Goldens: only `route_handlers.golden.txt` `GET /health` owner changes (`registerRoutes.func1` → `registerFeatures.func1` in `6a039a5b`); `route_guards`, `wire_type_names`, `schema`, FK, and all 16 stored-JSON goldens are byte-identical (also vs `d97d9bc`); 3,200 tests at every commit with identical names; mocks in sync; `singleuse` 140 → 139 with only `cmd/server.registerFeatures` as agreed exception. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Test:** Programmatic diff confirmed 0 diff on `route_guards.golden.txt`, `wire_type_names.golden.txt`, `schema.golden.txt`, and all 16 `testdata/stored/*.json` (identical vs both `d530008d` and `d97d9bc`), and exactly 1 changed line (`GET /health`) in `route_handlers.golden.txt` (0 non-owner diffs vs `d97d9bc`). `go test -list . ./cmd/... ./internal/...` = **3,200** (`git grep '^func (Test|Benchmark)'` = **3,202** with identical name set at every commit in `d530008d..b4664fe2`). CI `51999730057` verified mocks in sync; `singleuse` = **139** (`tools/singleuse/exceptions.go:19` is the sole non-`baseline` entry). |
| W17-6 | `d79236f5`, `9ac648d2`, `6a039a5b`, `b4664fe2`, `9946e031` | `.sdd/REVIEW.md` Sensitive table is one column with all 24 paths (22 prior paths adjusted for CORS/dependencies + 2 new paths from `d79236f5`), none dropped, all existing on disk; rules, `CLAUDE.md`, `README.md`, `DESIGN.md`, and `Makefile` match the new layout; `9946e031` touches `REVIEW-REPORT.md` only. | `asserts-oracle` / `produces-oracle` → ✅ `conforms` | **Docs:** Programmatic comparison of `.sdd/REVIEW.md` against `d530008d` confirmed 22 → 24 paths (`internal/controller/middlewares/**` → `cmd/server/cors_middleware.go`, `cmd/server/auto_order_registration.go` → `cmd/server/dependencies.go`, + `internal/infrastructure/telegram/**` and `internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go`), 0 dropped, 0 missing on disk. `git grep` found 0 stale references to `internal/(application|controller|domain)/`, `registerRoutes`, `*_registration.go`, or `BackgroundJobManager` outside `.sdd/2026-*`. `9946e031` modifies `REVIEW-REPORT.md` only; all 14 commits authored/committed by `CodeMachine0121 <CodeMachine0121@gmail.com>` with 0 `Co-Authored-By`. |

**Orphans:** None. `internal/` now contains only the 27 feature packages, 2 shared folders (`domainerror`, `utilities`), and 4 outer folders (`config`, `infrastructure`, `job`, `testsupport`), matching `.claude/rules/architecture/go-package-by-feature.md` and `cmd/server/import_levels_test.go` with zero old-layer directories left.

### Independent verification of key invariants

1. **`6a039a5b` (`cmd/server/dependencies.go`) verified field-by-field against `d530008d`:**
   - **Call & middleware order:** `newRepositories` → `market.NewMarketCatalogDomain` (pure value move from after `/health`; `internal/market/domain.go:349-360` allocates a new map, copies `rulesByMarket`, inserts `MarketCrypto` fallback, returns value with no I/O, clock, or error) → `accessTokens` → `engine.Use(NewCorsMiddleware)` → `requestadmission.Register` (returns refusal immediately before `newProxies`, keeping `TRUSTED_PROXY_CIDRS` refusal ahead of `os.Executable()`) → `newProxies` → `GET /health` → all 25 features in identical level order (`user` through `replica`).
   - **All 299 `Deps` fields & all non-`Register` constructors:** Mechanical AST/text comparison across all 20 `Register` calls verified **278 top-level + 21 nested Vo = 299 fields (289 leaf fields), 0 diffs**. Line-by-line check confirmed every argument and shared instance of all 5 upward services and all 5 non-`Register` constructors:
     - `autoorder.NewContractAutoOrderService` (`cmd/server/dependencies.go:363-379`): all 15 arguments identical (`stored.contractAutoOrder`, `strategyBotService`, `stored.strategyBot`, `stored.strategyBot`, `stored.binanceTradingKey`, `stored.contractTradingSymbol`, `stored.pendingMessage`, `stored.transaction`, `outside.secretSeal`, `outside.contractOrder`, `outside.tradingKeyVerification`, `currentTime`, `settings.Replica.Name`, `settings.AutoOrder.ExecutionTimeout`, `settings.AutoOrder.MaxConcurrentExecutions`).
     - `strategybot.Register` (`cmd/server/dependencies.go:445-476`): all 30 `Deps` fields identical, wiring the same `strategyBotService`, `tradeJournalLinkService`, `telegramDeliveryService`, `binanceTradingKeyService`, `pendingMessageService`, `candles.SummaryFlight`, `contractCandles.SummaryFlight`, `contractOrderFlowService`, `outside.strategyBotScripts.{spot,contract}`, `requiresSignIn`, and `requiresWebSignIn`.
     - `pendingmessage.NewPendingMessageService` (`:341-350`): passes `strategyBotService` twice (`IStrategyBotHalter` and `ISentSignalForgetter`), identical to `d530008d`.
     - `replica.NewInterruptedWorkApplication` (`:524-529`): preserves the exact 5-provider argument order (`assistants.ConversationService`, `candles.IngestionService`, `contractCandles.IngestionService`, `backtests.RunService`, `screenings.RunService`).
2. **Jobs (`b0610f2d`, `4c2340d1`, `e15d576e`, `a2cb3deb`) and removal of `IClockProxy` / `ITransactionRepository` (`c3f9038e`, `b6d268a5`):**
   - `internal/job/repository.go` declares `IBackgroundJob` + 17 consumer-side interfaces with verbatim copied signatures; compiler enforcement via `cmd/server/background_jobs.go` proves exact compatibility with all 18 injected concrete applications.
   - `cmd/server/background_jobs.go`, `cmd/server/main.go`, and `cmd/server/serve.go` preserve identical job list, registration order, intervals, feature toggles (`BackgroundJobsEnabled`, `> 0`, `HasAccountCredentials()`), `SafetyMargin/2`, startup heartbeat/interrupted-work sweep, `RegisterOnShutdown` hooks, and shutdown sequence (`StopAll` → `stopLiveFollows` → `server.Shutdown` → `releaseLeadership`).
   - Zero references remain in Go code to `IClockProxy`, `BackgroundJobManager`, `domain/interface`, or `domaininterface`.
3. **Old layers removal (`9ac648d2`, `9680494c`, `8c12baf7`, `dbae098e`):**
   - Production package comparison `d530008d → b4664fe2` shows only `internal/controller/middlewares` (moved to `cmd/server/cors_middleware.go`), `internal/domain/interface` (`IBackgroundJob` moved to `internal/job/repository.go`, unused `IClockProxy`/`ITransactionRepository` deleted), and `internal/domain/interface/mocks` removed; `8c12baf7 → dbae098e` removed 0 production packages. Exported API diff matches those exact moves/renames plus the 17 new job consumer interfaces.
   - `cmd/server/import_levels_test.go` now rejects any re-introduced `application`, `controller`, or `domain` folder; `cmd/server/plain_decimal_guard_test.go` (`sourceRoot = "../../internal"`) and `internal/infrastructure/postgres/stored_json_tags_test.go` (`filepath.Join("..", "..")`) and `stored_json_samples_test.go` (`filepath.Join("testdata", "stored", fileName)`) all point to the exact intended directories and pass locally under `-race`.
4. **Goldens, tests, mocks, `singleuse`, `.sdd/REVIEW.md`, and docs:**
   - Goldens: against `d530008d`, only `cmd/server/testdata/route_handlers.golden.txt:43` changed (`GET /health | registerRoutes.func1` → `registerFeatures.func1` in `6a039a5b`); `route_guards.golden.txt` (`f49bf8681c`), `wire_type_names.golden.txt`, `schema.golden.txt` (`dd93eed896`), and all 16 `testdata/stored/*.json` files are byte-identical (and `route_guards`, `schema`, and all 16 stored JSON files are also byte-identical to `d97d9bc`, with `route_handlers` differing only in the owner column across 141/141 routes).
   - Tests: `3,200` (`go test -list . ./cmd/... ./internal/...`; `3,202` `func (Test|Benchmark)` declarations) with identical names at every commit in `d530008d..b4664fe2`; `test/`, `postman/`, `go.mod`, `go.sum`, and `.github/` untouched.
   - `singleuse`: baseline `140 → 139`, with `cmd/server.registerFeatures` as the single agreed exception (`tools/singleuse/exceptions.go:19`).
   - `.sdd/REVIEW.md`: 1-column Sensitive table with all 24 paths verified on disk (`0` dropped, `0` missing); all rule docs, `CLAUDE.md`, `README.md`, `DESIGN.md`, and `Makefile` accurately reflect the completed package-by-feature layout.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, bugs, or security regressions found.

- **Sensitive paths touched:** `cmd/server/cors_middleware.go` (moved from `internal/controller/middlewares/cors_middleware.go`, `package main` only), `cmd/server/dependencies.go` (single assembly root verified field-by-field against `d530008d`, including `autoorder`, `strategybot`, `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, and middleware order), `.sdd/REVIEW.md`.
- **Secrets / policy:** None (automated scan across all added production lines in `d530008d..b4664fe2` found 0 hardcoded secrets, 0 raw SQL calls, 0 floating-point money fields, 0 `any`/`interface{}` data polymorphism, and 0 `time.Now()`/`time.Sleep()` calls).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 17 (`job`, `registerFeatures`, and removal of `internal/{application,controller,domain}`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `51999730057`). All packages stand in their package-by-feature folders; ready to proceed to Wave 18 (shape waves).

---

## Wave 18 — implementer

- **Date:** 2026-12-27
- **Range:** `db146651..06137477`, 28 commits, the first included. The commit of these sections comes after them and changes this document only.
- **What changed shape:** `market`, `position`, `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica`.
  In the last six, `Service` and its forwarding `Application` are one `UseCase`.
- **U4 was already done:** the per-wave commit table names U4 in row 18, which is wave 1a (`e749036`). `RenewConnectorSession` was there before this wave.

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `db146651` | Tests only, see below | No production line |
| `a95ca9b0` | `market`: the last candle of a session is worked out once; `emptyWindow` and `overlappingCandleOpenTimes` inlined, `neverCloses` merged into `NeverCloses` | `ClampToTradingSession` keeps its own overlap test, so a session shorter than one candle answers as before; that case is now tested |
| `66ff1826` | `position`: `positionSizingModeFailure` inlined | Same text, same place |
| `9063d13f` | `position`: `ExitOn` is one switch | Same order of questions. A throw-away test gave 1,000,000 random bars to the old and the new body: no difference. 20 cases stay as a test |
| `9e8480ca` | `replica`: `heldDuty` (`held_duty.go`) holds the duty and its lock | Same clock readings, same lock, same moments of loss |
| `91489cb1` | `replica`: five copies of "fail what was left" are one loop | Same order; stops at the first failure with the counts before it |
| `e7027710` | `replica`: `JobLeadershipUseCase`, `InterruptedWorkUseCase`, `ReplicaPresenceUseCase` | Names and one layer of forwarding |
| `20a7724f` | `telegramdelivery`: `botTokenTail` inlined into `ToEntity` | Same expression |
| `bbdf7b2e` | `telegramdelivery`: `TelegramDeliveryUseCase` | Names and forwarding |
| `596fdd05` | `binancetradingkey`: `BinanceTradingKeyUseCase` | Names and forwarding |
| `aa9fbd2b` | `requestadmission`: the allowance ledger moves to `request_allowance_ledger.go`, its tests too | `declarationdiff`: 0 differ |
| `1247cf07` | `RequestAllowanceLedgerDomain` → `RequestAllowanceLedger` | Name only |
| `4e9f1c6b` | `requestadmission`: `RequestAdmissionUseCase` | Names and forwarding |
| `2b513f5b` | `user`: `lockServed` inlined into `AfterFailure` | Same condition |
| `b9ff4d3d` | `user`: `session.ToDomain()`, `SessionDomain.CheckRenewalBy`, `AccessTokenClaimsVo.BelongsToConnector` | Channel, audience, expiry in the same order with the same refusal. Revoked is still asked first, in the use case, because it tears the chain down |
| `08cb7215` | `user`: `userIdentities` holds what is remembered, what is being looked up, and their one lock | Same critical sections. 4 results → 3 and 5 parameters → 1 |
| `ac6f0c9a` | `user`: `signInLockouts` (`sign_in_lockouts.go`) holds refusal, count, retries, log line | Three attempts, same clock readings, same log text, still silent and without a write for an unknown address |
| `2121edc7` | `user`: `UserUseCase` | Names and forwarding |
| `4a79f818` | `user`: `AuthenticationUseCase` answers who a caller is; the middleware and `GET /users/me` use it | The four methods moved with their statements. It shares the one identity memory with `UserUseCase` |
| `30476858` | A test only | No production line |
| `24b9f2e7` | `connectorauthorization`: `ConnectorAuthorizationCode.ToDomain()` | Conversion on the source |
| `83c2647e` | `ConsentRedirect` on the policy; the loop over trusted addresses is one question | Same address; the first entry that matches still decides |
| `a2750036` | `singleUseCodes` finds a code, redeems it, and ends the sign-in of a replayed one | Same calls in the same order; the digest is still made once; a failed revoke still fails the request |
| `9e33437f` | `connectorauthorization`: `ConnectorAuthorizationUseCase` | Names and forwarding |
| `97a1743e` | The grant-type switch (APP 2.7) moves from the handler to `IssueConnectorTokens` of the use case | An empty or unreadable grant is `invalid_request`, an unknown one `unsupported_grant_type`: same status, same bytes, no log line. `Cache-Control: no-store` is still set first |
| `c3f6e98a` | `user`: `land` nests three levels, not four | Same lock; the waiters are still woken before it is let go |
| `73760ca2` | `position`: the constructor with six parameters is inlined into `OpenFor`, its only caller | Same refusals; the entry price is worked out before the first one now, which is arithmetic without an error |
| `06137477` | Documents: `UL-MAP.md` and 「遷移狀態」 | No code |

### Characterization tests added

- `market`: `TestTradingKCandleCountIncludesBothEnds`, `TestSessionElapsedStaysWithinTheSession`, `TestASessionShorterThanOneCandle`.
- `position`: `TestContractPositionExitOnTakesTheFirstExitTheBarReaches`, `TestAContractLongWithoutLeverageIsNeverLiquidated`.
- `user`: `TestUserIdentityMemoryStaysWithinItsCapacity`, `TestUserIdentityMemoryLooksNothingUpForACallerWhoHasLeft`,
  `TestAnAbsentUserIdentityMemoryRemembersNothing`, and the subtest "no proof at all is refused without reading any".
- `connectorauthorization`: the subtest "an unsupported grant is told which ones are, and leaves no log line".

Each was green on the old code first.

### `singleuse`

Baseline 139 → 130; the target was 136. Gone, by name: `market.MarketDomain.emptyWindow`, `market.MarketDomain.overlappingCandleOpenTimes`,
`position.positionSizingModeFailure`, `replica.JobLeadershipService.forgetDuty`, `telegramdelivery.TelegramDeliveryDomain.botTokenTail`,
`user.SignInLockoutDomain.lockServed`, `user.UserIdentityMemory.finishFlight`, `user.UserIdentityMemory.recallOrStartFlight`,
`user.UserService.countFailedSignIn`. One entry only follows its rename: `cmd/server.jobLeadershipApplicationFor` → `jobLeadershipUseCaseFor`.
**None of the 11 lock-framing exceptions was used.** `recallOrJoin` and `land` pass because `UserIdentityMemory` calls them on another type, `userIdentities`,
which has its own state: the entries, the flights and the lock.

### Functions with more than five outermost statements

Counted by a script: functions above five statements, five parameters, three results or three levels. No parameter (injected dependencies aside), result or
nesting limit is broken any more. Validation and error handling do not count as things done.

| Functions | Why they stay |
|---|---|
| `user` `SignIn` (7 things without the refusals), `RotateSession` (7); `connectorauthorization` `ExchangeAuthorizationCode` (9) | One security order from top to bottom, and it must be read as one. What belonged to others has moved out; the rest would be private functions used once |
| `binancetradingkey` `SaveTradingKey` (8) | Seal, ask Binance, store: two seals and one refusal in this feature's words. Same reason |
| `position` `ContractPositionTermsDomain.OpenFor` (9), `NewContractTradingRulesDomain` (6), `ExitOn` (9) | One calculation, each line the input of the next; `ExitOn` names its values and then has one switch |
| `requestadmission` `allowanceShard.admit` (12), `Admit` (7) | One lock around a linked list. **The longest one left:** splitting it gives single-use private functions |
| `user` `recallOrJoin` (6), `land` (7) | One lock each |
| `connectorauthorization` `StartConnectorAuthorization` (6), `RefusalRedirect` (6); `Register` of five features | One step over with one line each; `Register` is one kind of registration |
| `NewMarketDataKindDomain`, `SessionElapsedAt`, `ClampToTradingSession`, `NewAggregationIntervalDomain`, `NewContractTradingModeDomain`, `RefusalFor`, `NewSpotOnlyReplayDomain`, `NewPositionSizingDomain`, `IdentifyUser`, `respondWithError`, `NewEmailDomain`, `RecallOrFetch`, `RegisterUser`, `ChangePassword`, `Occupy`, `Vacate`, `NewConnectorClientRegistrationDomain`, `IssueConnectorTokens` (handler), `NewConnectorRedirectUriDomain`, `newTrustedRedirectUriPrefix`, `matches`, `unredeemed`, `RegisterConnectorClient`, `GetConnectorAuthorizationRequest`, `ApproveConnectorAuthorization`, `DenyConnectorAuthorization`, `IntrospectAccessToken`, `SaveDeliverySetting`, `NewBinanceTradingKeyDomain`, `Renew` | More than five statements only because of refusals: five things or fewer |

### For the reviewer

1. **Please read `ac6f0c9a`, `a2750036` and `08cb7215` first:** lockout, single-use codes, and the lock of the identity memory.
2. **Tests that are built differently, with the same expectations:** the middleware tests build `AuthenticationUseCase` with the four things it needs, not
   the whole sign-in. Test names follow the renames; `TestUserServiceAndConnectorAuthorizationServiceCacheInvariants` is
   `TestUserIdentityMemoryIsSharedByIdentifyingAndSigningIn`.
3. **Question for the lead:** `LiveStreamOccupancyDomain` also holds a lock and running counts, like the ledger. DOM A8 names only the ledger, so it is left
   as it is.

## Wave 18 — checks

- Every one of the 28 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks deleted and generated again without a difference, all tests with `-race`, storage on a PostgreSQL (489 passed, 0 skipped) and
  acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- From `9063d13f` on, the gate ran the tests of `yaegi` and `cmd/server` in several processes side by side, to be faster. The number of passed tests is the
  same as before that: 8,723.
- Unit tests and subtests passed: 8,686 at `a454b66a`, 8,723 from `db146651`, 8,724 from `30476858`. Test functions: 3,229 → 3,237. None dropped; the others
  that differ by name are renames.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod` and `.github/`: **no line changed**, `route_guards.golden.txt` and `route_handlers.golden.txt` included.
- Assertions and mock expectations: every removed line was compared with the added ones, with the renamed types and receivers taken out. Each has its
  counterpart; no expected value was edited.
- `go-trading-mcp` (`c751ce0`): `backendanswers -check` on `06137477`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 139 → 130. The one agreed exception is still `cmd/server.registerFeatures`.

---

## Wave 18 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `a454b66a..9cfd9589` (29 commits total; working tree clean before this report)
  - **Wave 18 (first SHAPE wave — `market`, `position`, `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica`):** `db146651..06137477` (28 commits, 101 files changed outside ignored mocks and `.sdd/`, +2,696 / -2,686)
  - **Docs:** `9cfd9589` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +99)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52058643948`, head `9cfd9589`):**
  - `CI/lint`: PASS (1m25s; `golangci-lint` 0 issues; `go run ./tools/singleuse` PASS; `baseline entries: 146 on main, 130 here`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS on `./internal/infrastructure/yaegi/...` with 0 skips)
  - `CI/unit`: PASS (2m50s)
  - `CI/storage`: PASS (4m14s; `storage tests that ran: 489`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (31s)
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every reshaped production body across all 28 commits (`ac6f0c9a`, `a2750036`, `08cb7215`, `c3f6e98a`, `2b513f5b`, `b9ff4d3d`, `2121edc7`, `4a79f818`, `24b9f2e7`, `83c2647e`, `9e33437f`, `97a1743e`, `aa9fbd2b`, `1247cf07`, `4e9f1c6b`, `9e8480ca`, `91489cb1`, `e7027710`, `20a7724f`, `bbdf7b2e`, `596fdd05`, `a95ca9b0`, `66ff1826`, `9063d13f`, `73760ca2`, `06137477`) and both test commits (`db146651`, `30476858`), plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Wave 18, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (130), `tools/declarationdiff` on `aa9fbd2b` (0 differ) and `1247cf07` with `-rename`s (0 differ), `-race` tests across all 8 reshaped features (`market`, `position`, `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica`), their consumers (`job`, `pendingmessage`, `strategybot`), and `cmd/server`, plus 5× `-race` stress runs on `user`, `connectorauthorization`, `requestadmission`, and `replica`; independent execution of `go-trading-mcp` `tools/backendanswers -commit 06137477 -check` against Docker (`all 23 answers of 06137477353ef8aed9303147de5e75db58882ce0 equal those of 4065d8e4134204f4dba7d909e0142aba7688d4b7`); automated normalized diff of all 118 removed assertion/expectation lines across modified `*_test.go` files (0 unmatched); exact 1-to-1 test name mapping across the whole repo (`3,229 → 3,237`, 42 renames + 8 new, 0 removed); zero-diff verification on all goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum`, and `.github/`; stale old-name grep (0 hits); policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines; and commit identity/hygiene check across all 29 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and full mock regeneration parity were verified via PR #138 CI (`52058643948`).

### Lead decisions respected

1. **`LiveStreamOccupancyDomain` stays for now:** Renamed in Wave 28; not flagged here.
2. **U4 already completed in Wave 1a (`e749036`):** `RenewConnectorSession` was already separated before Wave 18; not flagged here.

### Behaviour-equivalence audit (old vs new code side by side)

| Area | Commit(s) | Verification |
|---|---|---|
| **Sign-in lockouts** (`sign_in_lockouts.go`, `sign_in_domain.go`, `usecase.go`) | `ac6f0c9a`, `2b513f5b` | **Equivalent.** `signInFailureCountingAttempts = 3`, `FailureThreshold`, `LockoutDuration`, served-lock reset (`user.LockedUntil != nil && !signInLockoutDomain.locked()` inlining `lockServed`), and `AfterSuccess` reset (`FailedSignInCount: 0, LockedUntil: nil`) are identical. In `SignIn`, `now := userUseCase.now()` is read once before `signInLockouts.refusalAt(user, now)` and reused for `recordSuccess` and session lifetimes; `refusalAt` still runs before `passwordProofProxy.Matches`; an unregistered address (`user.ID == 0`) still runs `passwordProofProxy.Matches` against empty proof (no email enumeration timing leak) and `signInLockouts.record` still returns `nil` without writing; `recordFailure` retries up to 3 times on `ErrSignInLockoutStateStale`, reloads via `FindOne`, short-circuits if concurrently locked (`lockout.Refusal() != nil`), logs the exact string `"sign in lockout: account %d shut until %s after %d consecutive failures"` only on `recordError == nil && nextStanding.LockedUntil != nil`, and returns `ErrSignInLockoutStateStale` if retries exhaust unlocked. `recordSuccess` still fails closed on DB error. |
| **Single-use authorization codes** (`single_use_codes.go`, `code_domain.go`, `usecase.go`) | `a2750036`, `24b9f2e7` | **Equivalent.** `opaqueIdentifierProxy.DigestOf(exchange.Code())` is still computed once before `singleUseCodes.unredeemed`. `unredeemed` maps `ErrConnectorAuthorizationCodeNotFound` → `ErrConnectorGrantInvalid`, propagates other DB errors, converts via `storedCode.ToDomain()`, and calls `revokedReplay` when `authorizationCode.Redeemed()` (`SessionChainID != ""`). `ExchangeAuthorizationCode` preserves expiry (`!now.Before(ExpiresAt)`), `Accepts` (`Resource != ""`, exact client/redirect match, `subtle.ConstantTimeCompare` on S256 verifier digest), user lookup, and token mint/issue order before `redeem`. `redeem` calls Postgres `Redeem` (transactional `UPDATE ... WHERE id = ? AND session_chain_id = ''`, guaranteeing single-use under concurrent races); on `ErrConnectorAuthorizationCodeAlreadyRedeemed`, re-reads by digest to discover the winner's committed `SessionChainID` and calls `revokedReplay`. `revokedReplay` checks `authorizationCode.Redeemed()` (identical to old `sessionChainID != ""`), revokes the chain, fails the request if `RevokeChain` errors, and otherwise returns `ErrConnectorGrantInvalid`. |
| **User identity memory & lock** (`user_identities.go`, `identity_memory.go`) | `08cb7215`, `c3f6e98a` | **Equivalent & race-free.** Mutex scope is identical: `recallOrJoin`, `land`, and `forget` each lock `identities.mutex` with `defer identities.mutex.Unlock()`; DB `fetch` still runs unlocked in a detached goroutine bounded by `userLookupTimeout = 5s` (`context.WithoutCancel`). `flight.lookUp` writes `flight.user` (stripped to `ID`, `Email`, `IsEnabled`, `IsAdmin`), `flight.err`, and `flight.panicMessage` strictly before `land` closes `flight.done` (Go memory-model happens-before guarantees race-free waiter reads); `flight.stale` is only read/written under `identities.mutex`. In `c3f6e98a`, `defer close(flight.done)` executes in LIFO order before `defer identities.mutex.Unlock()`, after `delete(identities.flights, flight.userID)` and (when caching) after two-pass capacity eviction (expired first, then arbitrary keys until `< maxEntries`) and `identities.entries[flight.userID]` insertion — preserving exact wakeup, eviction, nil-receiver, cancelled-context, stale-flight, and panic re-propagation behaviour. Verified under `go test -race -count=5 ./internal/user/...`. |
| **Session renewal, claims & `AuthenticationUseCase`** (`session_domain.go`, `session_entity.go`, `session_vo.go`, `authentication_usecase.go`, `delivery.go`) | `b9ff4d3d`, `4a79f818` | **Equivalent.** `RotateSession` still checks `session.Revoked()` first (triggering `tornDownChain`) before `session.CheckRenewalBy(connectorClientIdentifier, now)` (identical order: `!HeldBy || ConnectorWithoutAudience || Expired`, returning `ErrAuthenticationRequired` without teardown). `AccessTokenClaimsVo.BelongsToConnector()` preserves `Audience != "" || ConnectorClientIdentifier != ""`. `AuthenticationUseCase` moves `IdentifyUser`, `IdentifyActivatedUser`, `IdentifyActivatedWebUser`, `IdentifyActivatedAdministrator`, `activatedUserByID`, and `identifiedUserByID` verbatim and shares the single `userIdentityMemory` pointer with `UserUseCase` in `user.Register`. |
| **Connector grant-type switch & consent/trust** (`delivery.go`, `token_delivery.go`, `token_dto.go`, `domain.go`, `vo.go`, `usecase.go`) | `97a1743e`, `83c2647e` | **Equivalent.** `IssueConnectorTokens` handler sets `Cache-Control: no-store` first, maps bind failure to `ErrConnectorTokenRequestInvalid` (`400 invalid_request`), and forwards `ConnectorTokenGrantDto` to `ConnectorAuthorizationUseCase.IssueConnectorTokens`. Inside the use case: `""` → `ErrConnectorTokenRequestInvalid` (`400 invalid_request`), `"authorization_code"` (`connectorAuthorizationCodeGrant`) → `ExchangeAuthorizationCode(ctx, grantDto.ToCodeExchangeDto())`, `"refresh_token"` (`connectorRefreshTokenGrant`) → `RenewConnectorSession(ctx, grantDto.ToRenewalDto())`, and any other grant → `ErrConnectorGrantTypeUnsupported` (`400 unsupported_grant_type`, `"只支援 authorization_code 與 refresh_token"`, no log line — mapped explicitly before `default:` in `respondWithProtocolError`). `NewConnectorRedirectUriDomain` `slices.ContainsFunc` short-circuits identically on first exact or trusted-prefix match; `ConsentRedirect` preserves the exact URL encoding. |
| **`RequestAllowanceLedger` & `heldDuty` / `failWorkOutside`** (`request_allowance_ledger.go`, `held_duty.go`, `job_leadership_usecase.go`, `interrupted_work_usecase.go`) | `aa9fbd2b`, `1247cf07`, `9e8480ca`, `91489cb1` | **Equivalent.** `declarationdiff` confirms **0 differ** on `aa9fbd2b` and **0 differ** on `1247cf07` (with `-rename RequestAllowanceLedgerDomain=RequestAllowanceLedger -rename NewRequestAllowanceLedgerDomain=NewRequestAllowanceLedger`), proving `allowanceShard.admit`, FNV-1a shard selection, peer `trySweep`, `sweepRefilled`, `unlink`, and `Admit` are AST-identical. `heldDuty` preserves the mutex, unlocked clock reads before DB `Acquire` and before `IsHeldAt`, and identical `Renew` / `EndIfRunOut` / `IsHeldAt` / `End` lease transitions. `failWorkOutside` loops the 5 providers in identical order (`answers`, `historySyncs`, `contractHistorySyncs`, `backtestRuns`, `symbolScreeningRuns`) and stops at the first error with prior counts; verified `SymbolScreeningRunService.FailInterruptedWork` returns `(0, err)` on failure so the 5th-provider error path is identical. |
| **Six merged Service+Application → UseCase** (`replica`, `telegramdelivery`, `binancetradingkey`, `requestadmission`, `user`, `connectorauthorization`) + `cmd/server` wiring | `e7027710`, `bbdf7b2e`, `596fdd05`, `4e9f1c6b`, `2121edc7`, `9e33437f` | **Equivalent.** Every removed `*Application` struct (`JobLeadershipApplication`, `TelegramDeliveryApplication`, `BinanceTradingKeyApplication`, `RequestAdmissionApplication`, `UserApplication`, `ConnectorAuthorizationApplication`) was verified line by line against `a454b66a`: all 6 were pure 1-line forwarders with zero validation, error wrapping, logging, or transaction logic. `cmd/server/{dependencies,background_jobs,main,serve}.go` changed type/variable names only. |
| **`market`, `position`, `telegramdelivery` domain cleanups** (`market/domain.go`, `position/{contract_domain,sizing_domain,domain,terms_domain}.go`, `telegramdelivery/domain.go`) | `a95ca9b0`, `66ff1826`, `9063d13f`, `73760ca2`, `20a7724f` | **Equivalent.** In `market`: `eachTradingDaySession` supplies `sessionEnd.Add(-KCandleInterval)` once; `ClampToTradingSession` inlines `overlappingCandleOpenTimes` and `emptyWindow` verbatim (preserving `DailyEnd == DailyStart`); `HoldsTrading` via `TradingBucketCountBetween(..., KCandleInterval) > 0` is mathematically equivalent because every non-empty overlap adds `>= 1`. In `position`: `ExitOn` single switch with `isNoBetterThan` verified equivalent across all 5 branches for both Long and Short (`stopIsNearer` only evaluated when `stopReached` already holds `HasStopLoss`); `OpenFor` computes `entryPrice := slippage.BuyingAt(fillPrice)` (pure decimal arithmetic) before `!canStake \|\| !entryPrice.IsPositive() \|\| !stake.IsPositive()`; `positionSizingModeFailure` inline is identical. In `telegramdelivery`: `tailStart := len(botToken) - botTokenTailLength; tailStart > 0` is equivalent to `len(botToken) > botTokenTailLength`. |

### Independent verification of invariants

1. **Characterization tests & zero edited expected values (`db146651`, `30476858`, all modified `*_test.go`):**
   - All 8 new test functions (`TestTradingKCandleCountIncludesBothEnds`, `TestSessionElapsedStaysWithinTheSession`, `TestASessionShorterThanOneCandle`, `TestContractPositionExitOnTakesTheFirstExitTheBarReaches`, `TestAContractLongWithoutLeverageIsNeverLiquidated`, `TestUserIdentityMemoryStaysWithinItsCapacity`, `TestUserIdentityMemoryLooksNothingUpForACallerWhoHasLeft`, `TestAnAbsentUserIdentityMemoryRemembersNothing`) and both new subtests (`"no proof at all is refused without reading any"`, `"an unsupported grant is told which ones are, and leaves no log line"`) exercise real production behavior and assert concrete outputs/errors/log silence that fail on regression.
   - Across all modified `*_test.go` files in `a454b66a..06137477`: **118** removed assertion/expectation lines, **0** unmatched after normalizing renamed Service/Application/UseCase/Ledger identifiers.
   - Whole-repo `func Test` count: **3,229 → 3,237** (42 exact 1-to-1 renames, 8 new tests, **0 removed**).
   - Zero lines changed in any `*.golden.txt` (including `route_guards.golden.txt` and `route_handlers.golden.txt`), `*/testdata/*`, `test/`, `postman/`, `go.mod`, `go.sum`, or `.github/`.
2. **`singleuse` baseline (`139 → 130`, target `136`) & mocks:**
   - All 9 removed entries (`market.MarketDomain.{emptyWindow,overlappingCandleOpenTimes}`, `position.positionSizingModeFailure`, `replica.JobLeadershipService.forgetDuty`, `telegramdelivery.TelegramDeliveryDomain.botTokenTail`, `user.SignInLockoutDomain.lockServed`, `user.UserIdentityMemory.{finishFlight,recallOrStartFlight}`, `user.UserService.countFailedSignIn`) were verified genuinely inlined or moved onto cohesive stateful/responsibility objects (`heldDuty`, `userIdentities`, `signInLockouts`), with zero closures or exported wrappers added to hide them.
   - Zero lock-framing exceptions added to `tools/singleuse/exceptions.go`; `cmd/server.registerFeatures` remains the sole non-baseline exception; `cmd/server.jobLeadershipApplicationFor` cleanly tracks its rename to `jobLeadershipUseCaseFor`.
   - Zero stale old Service/Application/Ledger names remain outside `.sdd/2026-*` and `.claude/*`; mocks verified in sync by CI `52058643948`.
3. **End-to-end compatibility (`backendanswers -check`) & commit hygiene:**
   - Independently ran `go run ./tools/backendanswers -commit 06137477 -check` from `go-trading-mcp` against Docker: **all 23/23 recorded answers match `4065d8e4` byte-for-byte**.
   - All 29 commits (`db146651..9cfd9589`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `9cfd9589` modifies `REVIEW-REPORT.md` only; `06137477` updates `.sdd/UL-MAP.md` and `.claude/rules/architecture/go-package-by-feature.md` only.
   - `REVIEW-REPORT.md` records the functions over five outermost statements and their justifications as required by `DESIGN.md` Wave 18.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths touched:** `internal/user/**`, `internal/requestadmission/**`, `internal/connectorauthorization/**`, `internal/telegramdelivery/**`, `internal/binancetradingkey/**`, `cmd/server/dependencies.go`. Lockout enforcement, constant-time verification, email-enumeration timing protection, single-use authorization code replay teardown, identity-memory mutex discipline, rate-limit admission arithmetic, secret sealing, and wiring order are unchanged.
- **Secrets / policy:** None (automated scan across all added production lines found 0 hardcoded secrets, 0 raw SQL calls, 0 floating-point money fields, 0 `any`/`interface{}` data polymorphism, 0 `panic`/`log.Fatal`, and 0 `time.Now()`/`time.Sleep()` calls).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 18 (first SHAPE wave: `market`, `position`, `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `52058643948`; `backendanswers -check` 23/23 green on `06137477`). Ready to proceed to Wave 19.

---

## Wave 19 — implementer

- **Date:** 2026-12-27
- **Range:** `a658964d..b252961e`, 10 commits, the first included, and the late `528920c0`, made after the commits of wave 20.
- **What changed shape:** `tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`. In all four, `Service` and its forwarding `Application` are one
  `UseCase`.
- **U5 was already done** in wave 1a (`1ced285f`). The numbers in the per-wave commit table are row numbers, not wave numbers.

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `a658964d` | Tests only, see below | No production line |
| `f219184b` | One generic `SummarizedSeriesReader` for spot and contract | The two bodies differed in types only. Same calls, order and stretches; proved on a PostgreSQL for each entity |
| `fbb6863a` | One generic `KCandleIngester`: a round, a backfill and the walk of a history sync | Contracts now pass two steps they did not have. `ClampToTradingSession` returns the window as it is for a market that never closes; `NoteHeldInFull` counts for the closed-day rule, and only the Taiwan stock source answers `ErrMarketDataNotHeld` |
| `cf6c8730` | One generic `KCandleHistorySyncs` records the runs of both markets | Same writes, same three attempts for the ending, same log texts, same recovery from a panic |
| `ed3c3a74` | `KCandleContractBucketDomain.ToDto()`; `intervalFor` and `readDisplayableCandleCount` inlined | The bucket sorts a copy; the refusals keep their order |
| `d093c190` | The closure ledger judges which markets are shut | Same rule, same lock; an unreachable source still never counts |
| `38bd7a4e` | `kcandlesummary`: a symbol's recent days are planned in one place | Spot first, then contracts; error texts kept |
| `5df885b6` | `tradingsymbol`: sorting with `slices` | Symbols are unique, so the order is the same |
| `0fd6b628` | Seven `Service` + `Application` pairs are seven `UseCase`s | Names and one layer of forwarding |
| `b252961e` | Documents: `UL-MAP.md` and 「遷移狀態」 | No code |
| `528920c0` | `WalkHistory` nests three levels, not four | Same two questions in the same order |

### Characterization tests added

- Both markets: `Test{Spot,Contract}LatestBucketsAreReadStretchByStretch`, `Test{Spot,Contract}HistorySyncWritesEveryStepOfARefusedWalk`,
  `Test{Spot,Contract}HistorySyncThatPanicsIsLoggedAndClosedAsFailed`,
  `Test{Spot,Contract}HistorySyncWritesProgressOnceAndTheEndingUpToThreeTimes`; spot only: `TestSpotHistorySyncReportsASymbolItCannotLookUp`.
- On a PostgreSQL: `Test{Spot,Contract}LatestBucketsAgainstStorage`, `Test{Spot,Contract}HistorySyncAgainstStorage`,
  `TestGetKCandleContractSeriesAgainstStorage`.

Each was green on the old code first.

### `singleuse`

Baseline 130 → 119; the target was 125. Gone, by name: `kcandle.KCandleIngestionService.{ingestSymbol,recordRunningHistorySync}`,
`kcandle.kCandleHistorySyncRunner.recordProgress`, `kcandle.KCandleHandler.readDisplayableCandleCount`, `kcandle.coarsestBucketSpan`, `kcandle.intervalFor`,
`contractkcandle.ContractKCandleIngestionService.{ingestSymbol,recordRunningHistorySync}`,
`contractkcandle.contractKCandleHistorySyncRunner.{recordProgress,recordPositionStatisticProgress}`,
`contractkcandle.KCandleContractSeriesDomain.mergeBucket`. No entry was added and no lock-framing exception was used.

### Functions with more than five things done

Counted by a script, then read; validation and error handling do not count. No function nests deeper than three levels. `figures` of
`contractkcandle/series_domain.go` returns four values and is as it was.

| Functions | Why they stay |
|---|---|
| `tradingsymbol` `ListTradingSymbols`, `RegisterHeld…` (2), `RegisterDefaultTradingSymbols`, `RefreshTradingSpecifications`, `ApplyTo` | One pass over one list each; the parts are used once |
| `kcandle` `StartSymbolHistorySync`, and the one of `contractkcandle` | Refuse, write the run down, then start: one order that must be read as one |
| `kcandle` series `ToDto`, `Buckets`, `ReachingBackTo`, `Summaries`, `NewKCandleSummaryPlanDomain`; `contractkcandle` `NewKCandleContractDomain`, both `ToDto` | One calculation, each line the input of the next |
| `KCandleSummaryFlight.Do`, `judge` of the closure ledger, `RunRound` of `kcandlesummary`, `UpdateKCandle…` handlers, `Register` | One lock, one round, one request, or one kind of registration |

## Wave 20 — implementer

- **Date:** 2026-12-27
- **Range:** `5fdbf829..b11e5aef`, 9 commits, the first included.
- **What changed shape:** `contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`. In all five the use case is called `UseCase`.
- **B2 was already done** in wave 1a (`116851e0`).

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `5fdbf829` | Tests only, see below | No production line |
| `4e009444` | `kCandleFollowRegistry` holds the lock, the follows and the lines for both use cases; a viewer and the snapshot cursor are objects; `relayed bool` is the line's named feed | Same critical sections; lines are still ended and cancelled outside the lock; channels are closed by the same goroutine as before |
| `b88dd594` | `kCandleFollowEventStream` writes headers, events and heartbeats | Same bytes; flushed only after a whole frame, and a failed write still ends the stream |
| `3f8792b5` | `pendingSnapshots` holds what waits to be written, and its order | Same size, same drop rule and log text, same lock |
| `0a03e079` | `contractOrderFlowDayGatherer` gets one day | The body moved; the clock is still read after the day's lock is won |
| `87e1be88` | `contractSeriesRounds` chooses the contracts for funding rates and position statistics | The two bodies differed in names only. Clock before the list, then all contracts at once |
| `b834f466` | `Service` and `Application` are one `UseCase`; the `Feature` of `contractmarketdata` has three fields, not six | Names and one layer of forwarding |
| `61c6de9c` | Documents: 「遷移狀態」 | No code |
| `b11e5aef` | `orderFlowTallies` makes a bar's footprint; `Footprinting` nests three levels, not four | Same additions in the same order, so the same floats; the lower level still wins a tie |

### Characterization tests added

- `contractorderflow` (coverage 45.8 % → 98.1 %): `TestADayIsReadFromTheSourceItsAgeCallsFor`,
  `TestAnInterruptedDayIsAskedOnlyForTheRestAndThenRemembered`, `TestRunsNeedingTheSameDayAtOnceFetchItOnce`,
  `TestRunningOutOfTimeIsToldApartByWhoseTimeItWas`, `TestARunNeedingNoOrderFlowKeepsItsBarsAsTheyAre`, `TestTheLeastRecentlyUsedDayIsForgottenFirst`.
- `livefollow`: `TestAnEventThatCannotBeWrittenWholeEndsTheStream`, `TestAViewerWithoutAPlaceIsToldInOneEventAndTheStreamStaysOpen`,
  `TestStoppingTheFeatureEndsBothKindsOfFollow`, `TestClosedCandlesBeyondTheQueueAreDroppedAndNamed`,
  `TestASnapshotStoreThatFailsIsLoggedAndTheNextSightingStillWritten`, `TestARelayThatCannotReadIsToldAsStalledAndTriesAgainFromTheSamePlace`.
- `contractmarketdata`: `TestAStatisticHistorySyncWalksTheArchiveDayByDay`. `watchlist`: `TestAWatchlistChangeThatFailsSaysWhoseFaultItIs`.

Each was green on the old code first.

### `singleuse`

Baseline 119 → 108; the target was 114. Gone, by name: `contractorderflow.ContractOrderFlowService.gatherDay`,
`livefollow.KCandleContractFollowService.leave`,
`livefollow.KCandleFollowService.{leave,noLivePlaceUpdates,retireUnwantedChannels,startMissingChannels,takeDepartedChannels}`,
`livefollow.kCandleFollowFeed.{consume,waitOrDone}`, `livefollow.kCandleSnapshotRelay.{advance,cursorOf}`. No entry was added and
**no lock-framing exception was used**: the registry's methods are called by the use cases, and it has its own state.

### Functions with more than five things done

No function nests deeper than three levels. `newKCandleFollowFeed` takes six values, which are its dependencies and settings.

| Functions | Why they stay |
|---|---|
| `contractorderflow` `gather` (14) and `AttachFootprints` (12) | **The two longest left.** Memory, archive, live venue, under one lock, in an order that must be read as one; the parts would be private functions used once |
| `contractorderflow` `Footprinting`, `Extending`, `Record`, `Recall`, `Keep`, `Gathering` | One calculation or one lock each |
| `livefollow` `takeLineLeftBy`, `takeUnwanted`, `stop`, `join`, `publish`, `put`, `takeAll` | One lock each |
| `livefollow` `followRoster`, `WatchKCandles` | One round and one arrival, top to bottom |
| `contractmarketdata` `catchUpSymbol`, `recordSymbol`, `RefreshLadders`, `SyncHistory`, `runForWatched` | Read, ask, store, report for one contract or one round |
| `watchlist` `AddToWatchlist`; `chartdrawing` `Replace`, `AppendAssistantDrawings`, `RemoveAssistantDrawings`, `NewAssistantChartDrawingBatchDomain`, `NewChartDrawingStyleDomain`, `AddAssistantDrawings`; `Register` | One order of steps, or one step over with one line each |

### For the reviewer

1. **Please read `4e009444` first** (lock scope, who closes which channel), then `fbb6863a` and `cf6c8730` (one body for two markets).
2. **Four rows of `cmd/server/shared_objects_test.go` are gone:** "spot/contract ingestion service" and "spot/contract follow service". Their types no
   longer exist; the rows for the merged use cases stay and still expect exactly one of each.
3. Two tests are renamed for what they show now: `TestSelectClosedDropsTheCandleStillRunning` is `TestACandleStillRunningHasNotClosed`,
   `TestSelectClosedKeepsEveryCandleWhenAllHaveFinished` is `TestEveryFinishedCandleHasClosed`. The other renames follow their types.

## Waves 19 and 20 — checks

- Every one of the 20 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks generated again without a difference, all tests with `-race`, storage on a PostgreSQL (494 passed, 0 skipped) and acceptance
  (20 passed; the one that needs Linux skips on macOS and runs in CI).
- `livefollow` on its merged use cases: 20 runs with `-race`, and 8 more on one and on four processors: green. `contractorderflow`: 40 runs with `-race`
  without `TestARunMayHoldTwoMillionLevelsButNoMore`, which takes 22 seconds under `-race` and ran once in every gate. Its first try, 6 runs with that test
  in, stopped at the 110-second limit; no test had failed. These runs came before `b11e5aef`, which touches no goroutine or lock.
- Unit tests and subtests passed: 8,724 at `e06012e0`, 8,745 from `a658964d`, 8,743 from `0fd6b628`, 8,778 from `5fdbf829`, 8,776 from `b834f466`. The two
  steps down are the four rows named above. Storage: 489 → 494. Test functions: 3,236 → 3,264; none dropped, the others that differ by name are renames.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum` and `.github/`: **no line changed**.
- Assertions and mock expectations: every removed line was compared with the added ones, with renamed types, receivers and methods taken out. Apart from
  the four rows, each has its counterpart; no expected value was edited.
- `go-trading-mcp` (`c751ce0`): `backendanswers -check` on `528920c0`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 130 → 119 → 108. The one agreed exception is still `cmd/server.registerFeatures`.

---

## Waves 19 and 20 — review

- **Verdict:**
  - **Wave 19 (`tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 20 (`contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `e06012e0..3c8e47d5` (21 commits total; working tree clean before this report)
  - **Wave 19 (`tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`):** `a658964d..b252961e` (10 commits, 96 files changed outside ignored mocks and `.sdd/`, +2,812 / -2,569) plus late `528920c0` (1 commit, 1 file, +5 / -5)
  - **Wave 20 (`contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`):** `5fdbf829..b11e5aef` (9 commits, 78 files changed outside ignored mocks and `.sdd/`, +2,327 / -1,807)
  - **Docs:** `3c8e47d5` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +130)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52066848359`, head `3c8e47d5`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `baseline entries: 146 on main, 108 here`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS on `./internal/infrastructure/yaegi/...` with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 494`, 0 skipped — up 5 from 489 with the 5 new PostgreSQL storage tests in `a658964d`; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every reshaped production body across all 20 code/docs commits in Waves 19 and 20 (`f219184b`, `fbb6863a`, `cf6c8730`, `ed3c3a74`, `d093c190`, `38bd7a4e`, `5df885b6`, `0fd6b628`, `b252961e`, `528920c0`, `4e009444`, `b88dd594`, `3f8792b5`, `0a03e079`, `87e1be88`, `b834f466`, `61c6de9c`, `b11e5aef`) and both characterization-test commits (`a658964d`, `5fdbf829`), full read of `internal/market/domain.go`, `internal/kcandle/ingestion_domain.go`, `internal/infrastructure/binance/binance_contract_market_data_proxy.go`, `internal/livefollow/{follow_symbol,follow_channel,follow_feed,feed_entity}.go`, `internal/kcandle/summary_entity.go`, `internal/contractkcandle/summary_entity.go`, and `internal/tradingsymbol/{contract_entity,contract_usecase}.go`, plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Waves 19–20, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (108), `-race` tests across all 9 reshaped packages and `cmd/server` (including `go test -race -count=20 ./internal/livefollow/...` passing in `113.724s`, `go test -race -count=20 -skip TestARunMayHoldTwoMillionLevelsButNoMore ./internal/contractorderflow/...` passing in `3.116s`, and `go test -race -count=1 -run TestARunMayHoldTwoMillionLevelsButNoMore ./internal/contractorderflow/...` passing in `22.201s`), independent execution of `go-trading-mcp` `tools/backendanswers -commit 528920c0 -check` against Docker (`all 23 answers of 528920c0e9fe2513be14658031d84b172b81cb18 equal those of 4065d8e4134204f4dba7d909e0142aba7688d4b7`), `go test -list . ./cmd/... ./internal/...` (3,236) and exact whole-repo `func (Test|Benchmark)` 1-to-1 rename & addition audit (`3,237 → 3,265` / `3,236 → 3,264` unique: 50 exact renames, 28 brand-new tests, 0 removed), automated normalized diff of all 116 removed assertion/expectation lines across modified `*_test.go` files (4 unmatched = the exact 4 removed `*Service` rows in `cmd/server/shared_objects_test.go`), zero-diff verification on all goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum`, and `.github/`, `go list` import graphs for all 9 packages, stale `Service`/`Application` grep across all 9 packages (0 hits), policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines (0 hits), and commit identity/hygiene audit across all 21 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and full mock regeneration parity were verified via PR #138 CI (`52066848359`).

### Behaviour-equivalence audit — Wave 19 (`tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`)

| Area | Commit(s) | Verification |
|---|---|---|
| **Generic `KCandleIngester` for spot & contract** (`kcandle/{ingester,ingestion_domain,ingestion_vo,ingestion_usecase,repository,vo}.go`, `contractkcandle/{ingestion_usecase,ingestion_vo,history_sync_runner}.go`) | `fbb6863a`, `528920c0` | **Equivalent — concrete contract proof.** (1) **`ClampToTradingSession`:** `ContractKCandleIngestionUseCase` sets `roundTheClockMarket = marketCatalogDomain.MarketOf(string(market.MarketCrypto))`. In `internal/config/application_config.go:754`, `MarketCrypto` is `{}` (`TradingSession.Location == nil`, matching `NewMarketCatalogDomain`'s fallback), so `MarketDomain.NeverCloses()` (`internal/market/domain.go:207-209`) is unconditionally `true`. `ClampToTradingSession` (`internal/market/domain.go:39-41`) immediately returns `window` unchanged whenever `NeverCloses()` holds. Every chunk produced by `HistoryChunks` satisfies `StartTime <= EndTime` (`!IsEmpty()`); even on a hypothetical empty chunk, both old (`0 >= 0` from `TradingKCandleCountBetween`) and new (`if tradableChunk.IsEmpty()`) skip without calling `FetchKCandles`. (2) **`NoteHeldInFull` & `ErrMarketDataNotHeld`:** `KCandleSymbolIngestionReportDomain.NoteHeldInFull()` (`internal/kcandle/ingestion_domain.go:228-230`) only resets the unexported counter `presumedClosedDaysInARow = 0` — zero DB writes, zero logs, zero DTO counter changes. That counter is read solely in `NotePresumedClosedDay`, which runs only on `errors.Is(fetchError, ErrMarketDataNotHeld)`. Exhaustive grep of `ErrMarketDataNotHeld` and full read of the sole contract source (`internal/infrastructure/binance/binance_contract_market_data_proxy.go:1-284`) confirm no contract source can ever return `ErrMarketDataNotHeld` (only `internal/infrastructure/fugle/fugle_market_data_proxy.go:142` wraps it for Taiwan stocks). (3) **`528920c0` nesting reduction:** Truth-table verified across all 3 `(isHeldNowhere, NotePresumedClosedDay)` branches in `WalkHistory` (`internal/kcandle/ingester.go:124-136`): short-circuit `&&` skips `NotePresumedClosedDay` when `!isHeldNowhere`, preserves `NoteFetchFailure` strictly for `!isHeldNowhere`, and preserves `recordProgress` + `return nil` identically. `HasClosed` (`!openTime.After(LatestClosedOpenTime())`) is instant-identical to prior `.UTC().After(...)`, and `IngestWindow` (`Save`) vs `WalkHistory` (`SaveAllIfAbsent`) + spot `marketClosureLedger.isPresumedClosed` pre-check match side-by-side. |
| **Generic `KCandleHistorySyncs`** (`kcandle/{history_syncs,history_sync_domain,history_sync_vo,ingestion_usecase,repository}.go`, `contractkcandle/{history_sync_domain,ingestion_usecase}.go`) | `cf6c8730` | **Equivalent.** Identical constants (`progressWriteAttempts = 1`, `endingWriteAttempts = 3`, `betweenWriteAttempts = 2 * time.Second`, `kCandleHistorySyncInterrupted = "interrupted by restart"`), identical `startMutex` lock around `CountRunning` → `capacity.Admit` → `Save`, identical `ErrKCandleHistorySyncRunNotFound` on `!found`, and identical `FailRunningOutside(..., "interrupted by restart", syncs.now())`. Log texts and panic recovery match byte-for-byte per entity via `syncs.name`: spot `"k candle history sync"` (`"%s %d panicked: %v\n%s"`, `"k candle history sync broke down"`, `"%s %d could not be brought up to date: %v"`) and contract `"contract k candle history sync"` (same templates). Preserves the subtle spot-vs-contract progress distinction: `KCandleHistorySyncRunDomain` holds `fetchFailureReason` off `syncRun` until `Ended()` (so spot progress writes omit `FetchFailureReason`, matching old `progressedRun()`), whereas `KCandleContractHistorySyncRunDomain` records candle and position-statistic progress directly onto `syncRun` (matching old `currentRun()`). |
| **Generic `SummarizedSeriesReader`** (`kcandle/{summarized_series_reader,summary_domain,summary_entity,entity,repository,vo,usecase}.go`, `contractkcandle/{summarized_series_reader,summary_entity,entity,usecase}.go`) | `f219184b` | **Equivalent.** Zero SQL or repository implementation changes; calls identical `FindInRange`, `FindLatestBefore`, `FindDaysInRange`, and `SaveSummarized` methods with identical limits, stretches, and `KCandleSummaryFlight.Do` single-flight coalescing. `Read`, `Summaries`, and `ReadLatestBuckets` preserve exact ordering, empty-probe early return (`len(anyMinute) == 0`), `DaysFromFirstMinute`, `mergeDay` (`NewKCandleSummaryDayDomain` / `NewKCandleContractSummaryDayDomain`), `CandlesWithin` (`IncludesSummary` using `ToKCandle().OpenTime.UTC()` / `ToKCandleContract().OpenTime.UTC()`), and `CountingOpenTimes` stretch stepping. Verified against PostgreSQL by the new `Test{Spot,Contract}LatestBucketsAgainstStorage` and `TestGetKCandleContractSeriesAgainstStorage` tests in CI `52066848359`. |
| **Bucket copy-sort, inline interval/count, closure ledger, summary plan, contract symbol sort, UseCase merges** | `ed3c3a74`, `d093c190`, `38bd7a4e`, `5df885b6`, `0fd6b628`, `b252961e` | **Equivalent.** `ed3c3a74`: `KCandleContractBucketDomain.ToDto()` clones via `slices.Clone(bucketDomain.kCandles)` before `slices.SortFunc` (no caller slice mutation); inlined `intervalFor` preserves all 5 refusal/fitting branches in identical order; inlined `readDisplayableCandleCount` keeps identical 400 JSON. `d093c190`: `kCandleIngestionMarketClosureLedger.judge` records only `WasAsked` symbols into `hasProduced` (unreachable sources still never count), skips `isOpen || NeverCloses()` and `SessionElapsedAt < RoundCoverage()`, and acquires `mutex` cleanly via `defer Unlock()`. `38bd7a4e`: `SummarizeRecentDays` keeps spot-then-contract order, identical `recentDaysOf` plan window/maxBucketCount, and exact error formats (`"summarize %s: %w"` / `"summarize contract %s: %w"`). `5df885b6`: `ContractTradingSymbol.Symbol` is the primary key (`contract_entity.go:13`) and `ListContractTradingSymbols` already deduplicates into `dtoBySymbol` before `slices.Sorted(maps.Keys(dtoBySymbol))`, producing the identical sorted order. `0fd6b628`: all 7 removed `*Application` types (`TradingSymbolApplication`, `ContractTradingSymbolApplication`, `KCandleApplication`, `KCandleIngestionApplication`, `KCandleContractApplication`, `KCandleContractIngestionApplication`, `KCandleSummaryApplication`) verified line-by-line as pure 1-line forwarders. |

### Behaviour-equivalence audit — Wave 20 (`contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`)

| Area | Commit(s) | Verification |
|---|---|---|
| **Live follow registry, viewer, cursor & named feed** (`livefollow/{follow_registry,follow_viewer,snapshot_cursor,follow_channel,follow_feed,follow_symbol,snapshot_relay,usecase,contract_usecase}.go`) | `4e009444` | **Equivalent & race-free.** (1) **Lock scope & ordering:** `kCandleFollowRegistry` protects `follows`, `channels`, and `stopped` under `registry.mutex` with `defer Unlock()` in `watch`, `watchFollowed`, `takeLineLeftBy`, `takeUnwanted`, `openMissing`, and `followedSymbolCount`, and explicit `Unlock()` in `stop` before ending lines/follows. Lock order is strictly acyclic (`registry.mutex` → `follow.mutex`; `follow_symbol.go` never calls back into `registry`). Blocking operations (`openChannel.end()`, `departingChannel.cancel()`, `follow.end()`, `persistence.stop`) all execute strictly outside `registry.mutex`. `kCandleSnapshotCursor` evaluates `now().Add(-freshFor)` before locking `cursor.mutex`, matching old `cursorOf`/`advance`. (2) **Channel lifecycle & goroutines:** `viewerBufferSize = 8` and fixed-roster no-place buffer `1` are unchanged. `follow.join()`, `follow.leave()`, `follow.publish()`, and `follow.end()` all synchronize under `follow.mutex`, so `publish()` never sends on a closed channel and non-blocking `select { case updates <- update: default: }` back-pressure is unchanged. `stop()` ends every channel (`cancel()` + `<-finished`, closed by `defer close(openChannel.finished)` in `feed.keep`) before calling `follow.end()` and (for spot, on first stop only via `bool` return) `persistence.stop`. `takeLineLeftBy` verifies `registry.follows[symbol] == viewer.follow` (safe across replaced/retired follows) and cancels `departingChannel` outside the lock when the last non-rostered viewer leaves; `feed.keep` exits cleanly on `<-executionContext.Done()` (`time.After(retryDelay)` does not leak on Go 1.27.5). Fixed-roster off-roster viewers still get one status update (`unavailable` or `market_closed`) on a buffer-1 channel closed on `<-executionContext.Done()`. (3) **`relayed bool` → named `*kCandleFollowFeed`:** Every `false` path maps to `feed` (`"spot"` / `"contract"`) and every `true` path maps to distinct pointer `relayFeed` (`"spot relay"`); `takeUnwanted` checks `openChannel.feed == feed`, `openChannel.deliver` reads `followChannel.feed`, and `throttledSince` preserves `now` for spot and `time.Time{}` for contracts. Verified with `go test -race -count=20 ./internal/livefollow/...` (0 races, 0 failures). |
| **SSE event stream writer & pending snapshots queue** (`livefollow/{event_stream,delivery,pending_snapshots,follow_persistence}.go`) | `b88dd594`, `3f8792b5` | **Equivalent.** `kCandleFollowEventStream` sets identical 4 SSE headers (`Content-Type`, `Cache-Control`, `Connection`, `X-Accel-Buffering`), preserves `ssePingFrame` (`": ping\n\n"`), `sseDataPrefix` (`"data: "`), `sseEventEnd` (`"\n\n"`), pre-encoded `EncodedJson` fast path with `json.Marshal` fallback, flushes strictly after a complete frame succeeds, returns on first write error without flushing (ending the stream), and resets the 25 s `heartbeat` ticker only after a successful event write. `pendingSnapshots` preserves identical UTC `(symbol, openTime)` key, closed-wins rule (`if isWaiting && waiting.Closed && !snapshot.Closed { return }`), move-to-back arrival ordering via `slices.DeleteFunc` + `append`, mutex scope, and value-struct (`LiveKCandleSnapshot` has no slice/map/pointer fields) copy-out in `takeAll()`. |
| **Order flow day gatherer & tallies/footprint** (`contractorderflow/{day_gatherer,usecase,domain}.go`) | `0a03e079`, `b11e5aef` | **Equivalent.** `contractOrderFlowDayGatherer.gather` moves `gatherDay` verbatim: `memory.Gathering` lock held via `defer releaseGathering()`, `now()` read after lock acquisition and cache miss, identical archive/live fallback, partial-minute preservation on live interruption, and error text `"%w：%s 的 %s 歷史檔不存在"`. `orderFlowTallies.at` and `orderFlowTallies.footprint` iterate `slices.Sorted(maps.Keys(tallies))` (ascending `int64` level order, identical to `slices.SortFunc(..., cmp.Compare[int64])`), accumulating `Delta` in identical order and updating `PointOfControl` strictly on `levelVolume > busiestVolume` so ties keep the lower level as before. Verified with `go test -race -count=20` on `internal/contractorderflow/...` (+ `-race -count=1` on the 2M-level test). |
| **Contract series rounds & Wave 20 UseCase merges** (`contractmarketdata/{series_rounds,*_usecase,delivery}.go`, `contractorderflow/usecase.go`, `livefollow/*usecase.go`, `watchlist/*usecase.go`, `chartdrawing/usecase.go`) | `87e1be88`, `b834f466`, `61c6de9c` | **Equivalent.** `contractSeriesRounds.runForWatched` reads `now()` before `FindWatched` and fans out with a plain `sync.WaitGroup`; `runForOne` validates/trims symbol, checks `FindBySymbol`, and reads `now()` before calling `catchUp` — identical for both funding rates and position statistics. In `b834f466`, all 6 removed `*Application` types (`ChartDrawingApplication`, `ContractFundingRateApplication`, `ContractMaintenanceMarginTierApplication`, `ContractPositionStatisticApplication`, `KCandleContractFollowApplication`, `KCandleFollowApplication`) were verified line-by-line as pure 1-line forwarders, `WatchlistApplication`/`ContractWatchlistApplication` renamed cleanly to `UseCase`, and `contractmarketdata.Feature` collapsed from 6 fields to the 3 merged UseCases. |

### Independent verification of invariants

1. **Characterization tests (28 new) & zero edited expected values (`a658964d`, `5fdbf829`, all modified `*_test.go`):**
   - Verified all 28 new tests (14 in Wave 19 `a658964d`, including 5 PostgreSQL storage tests; 14 in Wave 20 `5fdbf829`) assert concrete outputs, statuses, counts, error sentinels/wording, log lines, wait durations, or LRU eviction order that fail on regression.
   - Whole-repo `func (Test|Benchmark)` audit across `e06012e0..528920c0`: **3,237 → 3,265** (**3,236 → 3,264** unique names; `go test -list . ./cmd/... ./internal/...` = **3,236**). All 50 removed names map 1-to-1 to renamed tests (48 `Service`/`Application` → `UseCase` renames + 2 `SelectClosed` → `HasClosed` renames), 28 are brand-new, and **0** were dropped.
   - Normalized diff of all **116** removed assertion/expectation lines across modified `*_test.go` files: **112** match 1-to-1 after type/method rename normalization; the **4** unmatched lines are exclusively `"spot ingestion service"`, `"contract ingestion service"`, `"spot follow service"`, and `"contract follow service"` in `cmd/server/shared_objects_test.go`, whose `*Service` types no longer exist while the 4 merged `*UseCase` rows (`spot ingestion`, `contract ingestion`, `spot follow`, `contract follow`) remain with `expectedCount: 1`.
   - Zero lines changed in any `*.golden.txt`, `*/testdata/*`, `test/`, `postman/`, `go.mod`, `go.sum`, or `.github/`.
2. **`singleuse` baseline (`130 → 119 → 108`, targets `125` / `114`) & mocks:**
   - All 22 removed entries (11 in Wave 19, 11 in Wave 20) were verified genuinely eliminated (inlined, unified across spot/contract, or moved onto cohesive stateful/responsibility objects `KCandleIngester`, `KCandleHistorySyncs`, `KCandleContractBucketDomain`, `kCandleFollowRegistry`, `kCandleFollowChannel`, `kCandleSnapshotCursor`, `contractOrderFlowDayGatherer`). Automated scan confirmed **0** local closures (`:= func(`) added in production code to disguise single-use helpers.
   - Zero lock-framing exceptions added; `cmd/server.registerFeatures` remains the sole non-baseline entry in `tools/singleuse/exceptions.go`.
   - Mocks confirmed in sync by CI `52066848359` (`mocks match the interfaces they are generated from: PASS`); zero stale `Service`/`Application` names remain in any of the 9 reshaped packages; `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm clean level compliance.
3. **End-to-end compatibility (`backendanswers -check`), CI, & commit hygiene:**
   - Independently ran `go run ./tools/backendanswers -commit 528920c0 -check` from `go-trading-mcp` against Docker: **all 23/23 recorded answers equal `4065d8e4` byte-for-byte**.
   - CI run `52066848359` on `3c8e47d5` passed `lint`, `unit`, `storage` (494 storage + 21 acceptance, 0 skipped), and `vulnerabilities`.
   - All 21 commits (`a658964d..3c8e47d5`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `3c8e47d5` modifies `REVIEW-REPORT.md` only; `REVIEW-REPORT.md` records the functions over five outermost statements and their justifications as required by `DESIGN.md`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Wave 19 (`tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

#### Wave 20 (`contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`)

- **Important:** None.
- **Nit:** None.
- **Pre-existing:** None noted in this diff.

- **Sensitive paths touched:** `cmd/server/dependencies.go` and `internal/strategybot/{delivery,round_usecase}.go` (`0fd6b628`, `b834f466`) — verified line-by-line to contain strictly renamed UseCase type/field/variable updates with zero behaviour, wiring-order, or auto-order changes.
- **Secrets / policy:** None (automated scan across all added production lines in `e06012e0..528920c0` found 0 hardcoded secrets, 0 raw SQL calls, 0 floating-point money fields, 0 `any`/`interface{}` data polymorphism outside generic type parameters, 0 `panic`/`log.Fatal`, and 0 `time.Now()`/`time.Sleep()` calls).

### Next

Wave 19 (`tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`) **PASS** (0 Important, 0 Nit, 0 Pre-existing) and Wave 20 (`contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `52066848359`; `backendanswers -check` 23/23 green on `528920c0`). Ready to proceed to Wave 21.

---

## Wave 21 — implementer

- **Date:** 2026-12-27
- **Range:** `d315f674..5cf4b888`, 17 commits, the first included.
- **What changed shape:** `strategyscript`, `tradingstrategy`, `indicator`, `symbolscreening`. In all four the use case is called `UseCase`.
- **Rows of the commit table in DESIGN that belong to these features** were all done in wave 1a: M1 (`8a0ffb11`), M2 (`f6489188`), K4 (`49433dde`),
  P3 (`6338ecfb`), S1 (`db60364d`), S2 (`128267e4`). Row 21 (B3) is `autoorder` and is not part of this wave.
- **Script sandbox:** no file under `internal/infrastructure/yaegi/` changed.

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `d315f674` | Tests only, see below | No production line |
| `a2b116ec` | `StrategyScriptParameterDomain` knows which values its kind takes; the predicates left the entity | Same rules in the same order, same texts |
| `ce39635d` | Requests and entities turn into their DTOs in one place each | Same fields; an empty list stays a list |
| `5e8811fd` | `StrategyScriptAccessUseCase` reads and resolves a script for the features that run one | The same two repositories, asked in the same order |
| `fec5fa0d` | `strategyscript`: services and applications are use cases | Names and one layer of forwarding |
| `30c18c54` | `tradingstrategy`: the same | Names and one layer of forwarding; the second ownership read before a delete is kept |
| `bdabaf60` | `indicator`: a contract candle turns itself into a script bar; `timelineDomain` finds the latest record before a moment; `contractAlignmentRecordReader` does the three parallel reads; `respondWithError` is one `switch` in `calculate` | Still strictly before the bar's close; same three reads in one `errgroup`, lead-in still last; the errors are asked in the same order |
| `c08747ba` | `RunSubjectDto`: the use case, not each entrance, settles whether a run names a script or carries one | Still refused before anything is read, with the same 400 and text; the assistant gives the same error |
| `4e0512d0` | `indicator`: `Spot…`, `Contract…` and `IndicatorCalculationUseCase` | Names |
| `64338338` | Tests only | No production line |
| `01c2ce91` | `Prepare` (120 lines): kept candles and kept settlements say what is missing; one store for each asks the venue | Same calls in the same order; the clock is read once, after the listing; same boundaries |
| `4bea56f2` | `run` (135 lines): `symbolScreening` judges one symbol and replays the baseline; `writeWhileRunning` is the one write | Still one candidate after another; the stop is asked at the same places, before the symbol's own error; same transaction, 10-second limit and logs |
| `e062a2bc` | Gaps, rank, figures and the owner check live with their data | Overlap is now held + held − combined, exact in whole nanoseconds; compared with the old double loop on 20,000 random pairs. The first wrong figure is still the one reported |
| `002a2e4d` | `symbolscreening`: use cases. `SubmitRun` and `DeleteExpired` had logic and moved into `SymbolScreeningRunUseCase` | The profile is still frozen before the list is read; the runs are still deleted before the market data |
| `82dbf3e2` | Tests only | No production line |
| `f965f306` | One signal source checks itself; a comparison has its own constructor | Same rules in the same order, same texts |
| `5cf4b888` | Documents: 「遷移狀態」 | No code |

### Characterization tests added

- `strategyscript`: `TestDeclaringAParameterReportsTheFirstRuleItBreaks`, `TestApplyingReadsTheSuppliedValuesBeforeItJudgesThem`,
  `TestResolvingAScriptABotDependsOn`, `TestStrategyScriptUseCaseReportsAScriptThatCannotBeReadOrRewritten`.
- `tradingstrategy`: `TestTradingStrategyUseCaseStopsAtTheStepThatFails`, `TestTradingStrategyRouterRefusesARewriteItCannotRead`,
  `TestASignalSourceReportsTheFirstRuleItBreaks`, `TestAConditionGroupIsRefusedForTheFirstConditionInsideThatIsWrong`.
- `indicator`: `TestCalculateIndicatorRunsTheCallersOwnScriptWithTheValuesItCarries`, `TestCalculateIndicatorRefusesKnobsTheCallerDeclaredOrSetWrongly`,
  `TestCalculateIndicatorRefusesARunThatIsNotExactlyOneThing` (committed with `c08747ba`; run on the code before it: green).
- `symbolscreening`: `TestSymbolScreeningRunWritesEveryStepInOrder`, `…RunReplaysWithoutTheMarginLaddersItCannotRead`, `…RunAsksOnlyForTheBaselineItNeeds`,
  `…FetchesOnlyTheCandlesItIsMissing`, `…FetchesOnlyTheSettlementsItIsMissing`, `…KeepsWhatItFetchedWithTheMomentItWasFetched`, `…FailsWhatAVanishedReplicaLeftRunning`.

Each was green on the old code first.

### `singleuse`

Baseline 108 → 97; the target was 104. Gone, by name: `assistant.IndicatorCalculationAssistantQuery.calculate`,
`indicator.IndicatorCalculationHandler.respondWithError`, `indicator.IndicatorCalculationRequest.parameterValueDtos`,
`strategyscript.StrategyScriptMarketplaceService.requireOwnership`, `strategyscript.StrategyScriptParametersDomain.declares`,
`strategyscript.StrategyScriptRequest.parameterWriteDtos`, `strategyscript.StrategyScriptService.isPublished`, `strategyscript.settleStrategyScriptParameter`,
`tradingstrategy.TradingStrategy.signalSourceDtos`, `tradingstrategy.TradingStrategyRequest.signalSourceWriteDtos`,
`tradingstrategy.TradingStrategySignalSource.parameterValueDtos`. **None of the four features has an entry left.** No entry was added and
**no lock-framing exception was used**.

### Functions with more than five things done

No function nests deeper than three levels.

| Functions | Why they stay |
|---|---|
| `symbolscreening` `run` | **The longest left**, about 60 lines: read, judge each, compare, rank, end. Half of it is the four ways to stop early |
| `symbolscreening` `judge`, both `Judge`, both `covering`, `RunClaimedScreening`, `record`, `end` | One order of gates, one read-ask-keep, or one lock each |
| `symbolscreening` `NewSymbolScreeningProfileDomain`, `NewSymbolScreeningFiguresDomain`, `CompareRecommendation`, `ContributionAgainst`, `Succeeded`, `FailedFor` | One rule or one figure to a line |
| `indicator` `CalculateIndicator`, `CalculateContractIndicator`, `resolveRunnable`, `NewIndicatorCalculationDomain`, `calculate`, `read` | One calculation or one table of answers, top to bottom |
| `strategyscript` `NewStrategyScriptDomain`; `tradingstrategy` `NewTradingStrategyDomain`, `preparedRewrite`; `Register` | One order of checks, or one line to a route |

### For the reviewer

1. **Please read `4bea56f2` first** (where a stop is noticed, what is written when), then `01c2ce91` and `bdabaf60`.
2. `cmd/server/shared_objects_test.go`: the rows "symbol screening" and "symbol screening run service" are now "symbol screening profiles" and
   "symbol screening runs". The application type no longer exists. Both still expect exactly one.
3. `symbolscreening.Deps` takes six settings as one `SymbolScreeningRunSettingsDto`; the values in `cmd/server/dependencies.go` are the same six.
4. The domain models of the screening are still built with `NewXxxDomain(entity)`, not `entity.ToDomain()`.

## Wave 21 — checks

- Every one of the 17 commits passed the whole gate by itself, checked out in a clone, one gate at a time: build, vet (also with the tags), lint,
  `singleuse`, all mocks generated again without a difference, all tests with `-race`, storage on a PostgreSQL (494 passed, 0 skipped) and acceptance
  (20 passed; the one that needs Linux skips on macOS and runs in CI, as do the memory-cap proofs).
- Unit tests and subtests passed: 8,776 at the end of wave 20, 8,824 from `d315f674`, 8,827 from `c08747ba`, 8,836 from `64338338`, 8,837 from `82dbf3e2`.
  Test functions: 3,264 → 3,282: 18 new, none dropped, the others that differ by name are `…Application…` → `…UseCase…`.
- The screening tests ran 12 times with `-race`, the job and replica tests that touch it 5 times: green.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum`, `.github/` and `internal/infrastructure/yaegi/`: **no line changed**.
- Assertions and mock expectations: every removed line was compared with the added ones, with renamed types and receivers taken out. Without a counterpart
  are the two rows of `shared_objects_test.go` named above and five `require.NoError` on building a `RunSubjectDomain`, which tests no longer build
  themselves. No expected value was edited.
- `go-trading-mcp` (`c751ce0`): `backendanswers -check` on `5cf4b888`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 108 → 97. The one agreed exception is still `cmd/server.registerFeatures`.

---

## Wave 21 — review

- **Verdict:** **PASS** (0 Important, 1 Nit, 0 Pre-existing)
- **Range reviewed:** `f8c9f709..21c2373c` (18 commits total; working tree clean before this report)
  - **Wave 21 (`strategyscript`, `indicator`, `tradingstrategy`, `symbolscreening`):** `d315f674..5cf4b888` (17 commits, 105 files changed outside ignored mocks and `.sdd/`, +3,604 / -2,884)
  - **Docs:** `21c2373c` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +89)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52091390143`, head `21c2373c`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `baseline entries: 146 on main, 97 here`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS on `./internal/infrastructure/yaegi/...` with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 494`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every reshaped production body across all 17 commits (`4bea56f2`, `e062a2bc`, `01c2ce91`, `bdabaf60`, `a2b116ec`, `ce39635d`, `5e8811fd`, `fec5fa0d`, `30c18c54`, `c08747ba`, `4e0512d0`, `002a2e4d`, `f965f306`, `5cf4b888`) and all 3 test-only commits (`d315f674`, `64338338`, `82dbf3e2`), full read of `cmd/server/dependencies.go` diff, `cmd/server/shared_objects_test.go`, `internal/symbolscreening/{candidate_domain,run_domain,runner,screening}.go`, `internal/indicator/{contract_domain,contract_usecase,delivery,usecase}.go`, and `internal/strategyscript/{run_domain,access_usecase}.go`, plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Wave 21, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (97), `-race` tests across `internal/strategyscript`, `internal/indicator`, `internal/tradingstrategy`, `internal/symbolscreening` (plus `-race -count=5`, `13.241s`), `internal/assistant`, `internal/job` (plus `-race -count=5`, `49.531s`), `internal/replica` (plus `-race -count=5`, `1.327s`), and `cmd/server` (guard/shared-objects `12.328s` + loopback stream timeout test `5.536s`), independent analytical proof and throwaway Go equivalence/fuzz test (all boundary cases + 50,000 random pairs) for the `e062a2bc` overlap algorithm, independent execution of `go-trading-mcp` `tools/backendanswers -commit 5cf4b888 -check` against Docker (`all 23 answers of 5cf4b888bf472bdd990157dac3883122f06846e6 equal those of 4065d8e4134204f4dba7d909e0142aba7688d4b7`), exact whole-repo `func (Test|Benchmark)` audit (`3,238 → 3,256` unique, `go test -list` = `3,254`: 60 1-to-1 `Application → UseCase` renames, 18 new tests, 0 dropped), normalized assertion/expectation diff across all modified `*_test.go` files, zero-diff check on `internal/infrastructure/yaegi/`, goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum`, and `.github/`, `go list` import graphs for all 4 features, stale `Service`/`Application` grep across all 4 features and consumers (0 hits), policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines (0 violations), and commit identity/hygiene check across all 18 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and mock regeneration parity were verified via PR #138 CI (`52091390143`).

### Behaviour-equivalence audit (old vs new code side by side)

| Area | Commit(s) | Verification |
|---|---|---|
| **`symbolScreeningRunner.run` & `symbolScreening`** (`symbolscreening/{runner,screening,candidate_domain,market_data_domain,run_domain}.go`) | `4bea56f2` | **Equivalent.** Candidates are still screened strictly sequentially in pasted order: `record(processing, index)` → `screening.judge` → `record(judged, index+1)`. Inside `judge`, `stopCause` is checked immediately after `Prepare` (before `prepareError`) and immediately after `replay` (before `replayError`); inside `baseline`, `stopCause` is checked after `Prepare`/`replay` (before `replayError` and before returning `baseline.Unavailable(symbol, replayError)`). `stopCause` is byte-identical to prior `runStopped` (`ErrBacktestTimeAllowanceSpent` preserved via `context.Cause`, otherwise `errSymbolScreeningRunEndedElsewhere`). `Passed` and `Rejected` both overwrite `Status`, `Stage`, `Reason`, and `Findings` via `endedAs`, and `baseline.Compared` only reads `closedTradesBySymbol` for `Passed` candidates, so storing `nil` for non-passed candidates has no effect. `writeWhileRunning` uses the identical 10 s `symbolScreeningWriteTimeout` transaction (`Atomically`), saves candidates, checks `UpdateIfRunning`, and runs `CancelUnfinished` iff `run.HasFailed()`: `record` passes `Advanced` (status `running` → `HasFailed() == false`), `end(nil, ...)` passes `Succeeded` (`HasFailed() == false`), and `end(err, ...)` passes `FailedFor` (always sets status `SymbolScreeningRunFailed` → `HasFailed() == true`), matching prior `if screeningError != nil` exactly. All three log templates (`panicked`, `replays without margin ladders`, `ending could not be written`) are unchanged. |
| **Overlap algorithm, gaps, rank, figures & ownership** (`symbolscreening/{candidate_domain,profile_domain,profile_figures_domain,profile_usecase,run_usecase}.go`) | `e062a2bc` | **Equivalent — analytical proof + edge-case test.** Both `timelineDomain` and `baseline` are built by `NewSymbolScreeningHoldingTimelineDomain` over the same period `[S, E]` (verified all production and test callers), which clamps every interval to `[S, E]`, drops zero-length/inverted intervals, sorts by `StartTime`, and merges overlapping/touching intervals into strictly disjoint positive-length sets $U_A = \bigcup I_i$ and $U_B = \bigcup J_j$ with exact nanosecond measures $\mu(U_A) = \text{held}$ and $\mu(U_B) = \text{baseline.heldTime()}$. Merging `slices.Concat(A, B)` yields disjoint intervals with union $U_A \cup U_B$ and measure $\mu(U_A \cup U_B) = \text{combined.heldTime()}$. By inclusion-exclusion, $\sum_{i,j}\mu(I_i \cap J_j) = \mu(U_A \cap U_B) = \mu(U_A) + \mu(U_B) - \mu(U_A \cup U_B) = \text{held} + \text{baseline.heldTime()} - \text{combined.heldTime()}$. For every span representable without `time.Time.Sub` saturation ($\le 292.47$ years; production caps `HistoryDays` at 1,825 days $\approx 5$ years), even when `held + baseline.heldTime()` exceeds `math.MaxInt64` (e.g. two 200-year holdings inside a 290-year period), Go's defined two's-complement wraparound modulo $2^{64}$ cancels the intermediate overflow and returns the exact overlap $\in [0, 2^{63}-1]$. Independently verified via a scratch Go test covering empty/disjoint, touching (day and 1 ns), zero-length, inverted, containment, identical, unsorted/duplicated/out-of-period trades, 200–292-year spans near `math.MaxInt64`, and 50,000 randomized nanosecond-precision pairs: 0 mismatches. `longestGapDays` is identical. `CompareRecommendation` uses `cmp.Or(byGapReduction, cmp.Compare(othersReturn, ownReturn), cmp.Compare(own.Position, others.Position))` with identical passed-first / position tie-breaking. `NewSymbolScreeningFiguresDomain` checks all 7 rules with identical defaults, bounds, names, and error formats and returns the first failure in exact order via `cmp.Or` (zero-value `decimal.Decimal{}` equals `decimal.Zero`). `findOwned` in `profile_usecase.go` and `run_usecase.go` is identical across all 6 callers. |
| **`Prepare` split into kept domains & stores** (`symbolscreening/{market_data_domain,market_data_store,market_data_usecase,profile_domain,run_domain,runner}.go`) | `01c2ce91` | **Equivalent.** Call order is unchanged: `LookUpSymbol` (`"行情取不到：%w"`) → `!listing.IsListed` (returns non-error `SymbolScreeningMarketDataDomain` with empty candles) → `listing.Specification.Symbol == ""` (`"幣安沒有提供這個合約的交易規格"`) → `now := marketDataService.now()` (read once, strictly after listing checks) → `kCandleStore.covering` → `settlementStore.covering` → `NewContractReplayInputDomain(..., now)`. `SymbolScreeningKeptKCandlesDomain` preserves the exact continuity test (`len > 0 && !first.After(window.StartTime) && last.Sub(first) == (len-1)*step`), next start (`last.OpenTime.Add(step)`), `< endTime` gate, mark-price fallback to traded OHLC, `FetchedAt: now`, and `SaveAll`/`CompletedWith` order. `SymbolScreeningKeptSettlementsDomain` preserves `SettlementStartTime() = FetchStartTime().Add(-24h)`, `8h` lead-in and freshness boundaries (`!first.After(start+8h)`, `last.Before(end-8h)`), `>= endTime` filter, `FetchedAt: now`, and `"資金費率取不到：%w"` wrapping. `DeleteExpired` keeps `cutoff := now().Add(-retention)` and k-candles-before-settlements order. |
| **`indicator` bars, `timelineDomain`, parallel reader & `respondWithError`** (`contractkcandle/dto.go`, `indicator/{timeline_domain,contract_alignment_record_reader,contract_domain,contract_usecase,delivery,domain}.go`) | `bdabaf60` | **Equivalent.** `KCandleContractDto.ToVo()` maps every OHLCV/mark/index/premium field identically. `timelineDomain.latestBefore(moment)` sorts a cloned slice with `Compare` and calls `slices.BinarySearchFunc(..., moment, ...)`, which returns the smallest index where `momentOf(record) >= moment`; hence `earlierCount` is the exact count of records strictly before `moment` (`bucketEnd`) and `earliestFirst[earlierCount-1]` is identical to the prior monotonic scan. `contractAlignmentRecordReader.read` launches the exact same 3 `errgroup` goroutines (`FindInRange`, `FindLatestBefore`, `FindStatisticTimesInRange` + `FindAtTimes`) and appends `leadInSettlement` last when `hasLeadIn`. `alignmentDomain.OpenTimes()` returns `bucket.OpenTime.UTC()` in bar order (matching `AttachFootprints` 1-to-1). In `delivery.go`, the `switch` evaluates every error sentinel and predicate (`ErrStrategyScriptNotFound` 404 → `ErrStrategyScriptMarketDataKindMismatch` 400 → `ErrIndicatorCalculationCandleCountExceeded` 400+`field` → `ErrObservationWindowHoldsNoTrading` 400+flag → `CandleCoverageShortfall` 400+counts → `ErrContractOrderFlowRefused` / `ErrIndicatorCalculationValidation` 400 → `UndeclaredParameterName` 400+`parameterName` → `ErrIndicatorScriptCompartmentsBusy` 503+flag → `ErrIndicatorScriptFailed` 422 → default 502) in identical precedence order with identical JSON keys and messages. |
| **`StrategyScriptParameterDomain`, `RunSubjectDto`, `StrategyScriptAccessUseCase`, DTO inlining & UseCase merges** (`strategyscript/*`, `tradingstrategy/*`, `indicator/*`, `symbolscreening/*`, `assistant/*`) | `a2b116ec`, `ce39635d`, `5e8811fd`, `fec5fa0d`, `30c18c54`, `c08747ba`, `4e0512d0`, `002a2e4d`, `f965f306` | **Equivalent** (with 1 minor Nit on IEEE-754 `-0.0` boolean signbit in `a2b116ec`, below). `a2b116ec`: `StrategyScriptParameterDomain` moves predicates off `StrategyScriptParameter` entity and preserves validation order (blank name → rune length > 64 → kind → value → duplicate name → second order-flow price step) and `Applying` order (all supplied names checked before any value validation). `ce39635d`: all 5 inlined conversions pre-allocate `make(..., 0, len(...))`, keeping empty slices non-nil JSON arrays `[]`. `5e8811fd`: `StrategyScriptAccessUseCase` queries `strategyScriptRepository` then `publishedStrategyScriptRepository` (skipping publication lookup for owners) in identical order, inlining `isPublished`. `c08747ba`: `resolveRunnable` calls `runSubjectDto.ToDomain()` first before any repository read; `NewRunSubjectDomain` only ever returns `ErrRunSubjectAmbiguous`, mapped to 400 with identical message in `indicator/delivery.go` and returned verbatim by `IndicatorCalculationAssistantQuery`. `fec5fa0d`: `StrategyScriptUseCase` and `StrategyScriptMarketplaceUseCase` keep exact ID-zero, ownership, running-bot, usage-switch, and `RewrittenAs` order. `30c18c54`: `TradingStrategyUseCase` preserves ownership → bot-reference → second ownership read → `Delete` order in `DeleteTradingStrategy`, and identical create/update/inspect order. `4e0512d0`: pure renames to `SpotIndicatorCalculationUseCase`, `ContractIndicatorCalculationUseCase`, `IndicatorCalculationUseCase`. `002a2e4d`: `SymbolScreeningRunUseCase.Submit` freezes the profile via `profileUseCase.SnapshotFor` before parsing the symbol list, and `DeleteExpired` deletes finished runs before expired market data. `f965f306`: `TradingStrategySignalSourceDomain` (`NewTradingStrategySignalSourceDomain` + `CheckScript`) and `newTradingStrategyComparisonDomain` preserve exact rule order and error texts. |
| **Composition root & shared objects** (`cmd/server/{dependencies,background_jobs,main,mounted_program_test,shared_objects_test,submitted_decimal_refusal_test}.go`) | `5e8811fd`, `fec5fa0d`, `30c18c54`, `4e0512d0`, `002a2e4d` | **Equivalent.** `strategyScriptAccessUseCase` is constructed once (`cmd/server/dependencies.go:305`) and that exact instance is shared by `tradingStrategyUseCase`, `symbolScreeningProfileUseCase`, `strategyscript.Register` (`scripts.Access`), `indicator`, `backtest`, `strategybot`, and `assistant`. `tradingStrategyUseCase` is constructed once (`:317`) and shared by `strategyscript`, `tradingstrategy`, `backtest`, `strategybot`, `tradejournal`, and `assistant`. `symbolScreeningProfileUseCase` is constructed once (`:319`) and shared by `strategyscript` and `symbolscreening`. `SymbolScreeningRunSettingsDto` (`:473-480`) carries the exact 6 config fields (`Replica.Name`, `SymbolScreening.MaximumCandidatesPerRun`, `SymbolScreening.TimeAllowance`, `BacktestDefaultWarmupBarCount`, `SymbolScreening.RunRetention`, `SymbolScreening.MarketDataRetention`). `screenings.Runs` wires both background jobs, `replica.NewInterruptedWorkUseCase`, and `server.RegisterOnShutdown(features.screenings.Runs.StopWaiting)`. `shared_objects_test.go:196-197` replaces the removed `*SymbolScreeningApplication`/`*SymbolScreeningRunService` rows with `*SymbolScreeningProfileUseCase` and `*SymbolScreeningRunUseCase` (`expectedCount: 1` each) and passes under `-race`. |

### Independent verification of invariants

1. **Script sandbox (`internal/infrastructure/yaegi/`), goldens & frozen paths:**
   - `git diff f8c9f709..5cf4b888` confirmed **0 lines changed** in `internal/infrastructure/yaegi/`, any `*.golden.txt`, `*/testdata/*`, `test/`, `postman/`, `go.mod`, `go.sum`, or `.github/`. CI run `52091390143` confirmed both Linux script memory-cap proofs ran and passed with 0 skips.
2. **Characterization tests (18 new) & zero edited expected values (`d315f674`, `c08747ba`, `64338338`, `82dbf3e2`):**
   - Verified all 18 new test functions exercise real production behaviour and assert concrete statuses, JSON bodies, error messages/sentinels, repository call order, fetch windows, timestamps, and counts.
   - Whole-repo `func (Test|Benchmark)` audit across `f8c9f709..5cf4b888`: **3,238 → 3,256** unique names (`go test -list . ./cmd/... ./internal/...` = **3,254**): 60 exact 1-to-1 `Application → UseCase` renames, 18 new tests, **0 dropped**.
   - Normalized diff of all **14** removed assertion/expectation lines across modified `*_test.go` files: 7 are receiver/method renames (`marketplaceApplication` → `marketplaceUseCase`, `application.DeleteProfile` → `profiles.Delete`), 2 are the renamed `shared_objects_test.go` rows, and 5 are removed `require.NoError(t, subjectError)` lines where tests no longer construct `RunSubjectDomain` directly before calling the use case. **0 expected values were edited.**
3. **`singleuse` baseline (`108 → 97`, target `104`) & mocks:**
   - All 11 removed entries (`assistant.IndicatorCalculationAssistantQuery.calculate`, `indicator.IndicatorCalculationHandler.respondWithError`, `indicator.IndicatorCalculationRequest.parameterValueDtos`, `strategyscript.StrategyScriptMarketplaceService.requireOwnership`, `strategyscript.StrategyScriptParametersDomain.declares`, `strategyscript.StrategyScriptRequest.parameterWriteDtos`, `strategyscript.StrategyScriptService.isPublished`, `strategyscript.settleStrategyScriptParameter`, `tradingstrategy.TradingStrategy.signalSourceDtos`, `tradingstrategy.TradingStrategyRequest.signalSourceWriteDtos`, `tradingstrategy.TradingStrategySignalSource.parameterValueDtos`) were verified genuinely eliminated; **0 entries remain** in `strategyscript`, `indicator`, `tradingstrategy`, or `symbolscreening`.
   - Automated scan confirmed **0** local closures (`:= func(`) added in production code to disguise single-use helpers, and **0** lock-framing exceptions added (`cmd/server.registerFeatures` remains the sole non-baseline entry).
   - Mocks confirmed in sync by CI `52091390143`; stale `Service`/`Application` grep across all 4 features and consumers returned **0 hits**; `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm clean import-level compliance.
4. **End-to-end compatibility (`backendanswers -check`), CI, & commit hygiene:**
   - Independently ran `go run ./tools/backendanswers -commit 5cf4b888 -check` from `go-trading-mcp` against Docker: **all 23/23 recorded answers equal `4065d8e4` byte-for-byte**.
   - CI run `52091390143` on `21c2373c` passed `lint`, `unit`, `storage` (494 storage + 21 acceptance, 0 skipped), and `vulnerabilities`.
   - All 18 commits (`d315f674..21c2373c`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `21c2373c` modifies `REVIEW-REPORT.md` only; `REVIEW-REPORT.md` records the functions over five outermost statements and their justifications as required by `DESIGN.md`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths touched:** `cmd/server/dependencies.go` (shared UseCase wiring and `SymbolScreeningRunSettingsDto` verified line-by-line) and `internal/strategybot/{delivery,round_usecase}.go` (type/field rename to `*strategyscript.StrategyScriptAccessUseCase` and `*tradingstrategy.TradingStrategyUseCase` only, zero behaviour change). `internal/infrastructure/yaegi/**` untouched.
- **Secrets / policy:** None (automated scan across all added production lines in `d315f674..5cf4b888` found 0 hardcoded secrets, 0 raw SQL calls, 0 floating-point money fields, 0 `any`/`interface{}` data polymorphism outside generic `[T any]` on `timelineDomain`, 0 `panic`/`log.Fatal`, and 0 `time.Now()`/`time.Sleep()` calls).

#### Nit

1. **`internal/strategyscript/parameter_domain.go:100-103`** — `StrategyScriptParameterDomain.Taking` preserves IEEE-754 negative zero (`-0.0`) on boolean parameters instead of canonicalizing it to `+0.0`.
   - *Scenario:* Before `a2b116ec`, `settleStrategyScriptParameterValue` explicitly wrote `settledParameter.DefaultValue = 0` before checking `IsTrue()`, so JSON `{"name":"flag","kind":"boolean","defaultValue":-0}` (which `encoding/json` decodes to `-0.0` with `math.Signbit == true`) normalized to `+0.0` and serialized as `"defaultValue":0`. Now `case StrategyScriptParameterKindBoolean: if value != 0 { value = 1 }` leaves `-0.0` unchanged (`-0.0 != 0` is `false`), so `ToDto()` serializes `"defaultValue":-0` via `encoding/json` (though `IsTrue()`/`BooleanOf()` still evaluate `false`). Adding `else { value = 0 }` restores exact `+0.0` canonicalization.

#### Pre-existing

None noted in this diff.

### Next

Wave 21 (`strategyscript`, `indicator`, `tradingstrategy`, `symbolscreening`) **PASS** (0 Important, 1 Nit, 0 Pre-existing; CI green on `52091390143`; `backendanswers -check` 23/23 green on `5cf4b888`). Ready to proceed to Wave 22 (`pendingmessage`, `autoorder`).

---

## Wave 22 — implementer

- **Date:** 2026-12-27
- **Range:** `2e1f11f1..b88b55b4`, 14 commits, the first included. The commit of these sections comes after them and changes this document only.
- **What changed shape:** `pendingmessage`, `autoorder`. In both the use case is called `UseCase`.
- **Rows of the commit table in DESIGN that belong to these features** were done in wave 1a, nothing was left to do:
  - B3: `180a72f0` (`AutoOrderBotVo`, `IAutoOrderBotReader`).
  - B6: test first `430a2b22`, then `dbc9b87c` and `ab86b937`. I ran the test at `430a2b22`, on the old code: **green**, the case "a failure halfway leaves
    the bot running and the message unsettled" included. The old code already found the bot locked, checked and updated it in one transaction; the row moved that
    behind one call. This wave does not touch `HaltForRefusedMessage`. Forgetting the signal is still a call of its own, for expired messages only.
- **No behaviour change was needed**, so nothing was asked of the lead.

### The Nit of wave 21

It was a real change. At `f8c9f709` a boolean given as `-0.0` was settled as `0`; after wave 21 it stayed `-0`. `2e1f11f1` restores the old behaviour, both when a
parameter is declared and when a value is applied. Its test passes on `f8c9f709`, fails on `d257ca12` and passes now.

### Commits

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `2e1f11f1` | The fix above, with its test | Restores what was there before wave 21 |
| `a5d25dd8` | Tests only, `autoorder` and one storage test | No production line |
| `b760bffd` | Tests only, `pendingmessage` | No production line |
| `67baa283` | `trimSchedule` holds the time of the last trim and its lock | Same check and write in one hold; a trim that fails still counts as this minute's |
| `40c93e1c` | `pendingMessageDispatch` takes, sends or gives up one message; `DispatchPendingMessages` was 146 lines, is 51 | Same calls, clock readings and log texts in the same order. The count is an atomic number instead of a number and a lock |
| `372153ab` | `PendingMessageUseCase` | Names and one layer of forwarding |
| `611a4abc` | `RoundMessageDto` (8 parameters → 2) and `LifecycleMessageDto` | Same fields into the same row |
| `0b33d650` | `wantsProtection` stands where it is asked | Same expression |
| `562e5447` | `contractAutoOrderProgressWriter` does the three kinds of write | See "Writes" below |
| `3de466c5` | `orderRunPreparer` reads what the steps decide on | Same reads in the same order, moved |
| `a8564b6b` | One type per step behind `IContractAutoOrderStep`; `orderRun.carryOut` claims, prepares and walks | See the table of steps |
| `ebce34d9` | `ContractAutoOrderUseCase` | Names and one layer of forwarding; the 15 constructor arguments in `cmd/server/dependencies.go` keep their order |
| `271e33bd` | `message_domain.go`; the step names go to `vo.go` | `declarationdiff`: 0 differ |
| `b88b55b4` | Documents: `UL-MAP.md` and 「遷移狀態」 | No code |

### `autoorder`: each step, before and after

Every step gets the context of the venue calls, as before. The old branch is a method of `ContractAutoOrderService` at `d257ca12`.

| Step | Old branch | New type | Order of what it does (the same in both) |
|---|---|---|---|
| Close | `close`, `takeDownGuards` | `closeStep` | Find the close by its id (only with a key) → brakes, then the position mode once → read the position → smaller of the bot's and the venue's quantity → place the reduce-only close → cancel the stop, then the target → order and position in one transaction |
| Open | `open`, `recordEntryPlaced` | `openStep` | Work the limit out → find the entry by its id (only with a key and a tick) → brakes → settle without a tick → leverage → place the entry → write the order alone → act on the entry |
| Follow entry | `followEntry`, `actOnEntry`, `resolveEntry` | `followEntryStep` | Clock → key that cannot be opened, no key → find the entry → resolve when it works no more; otherwise clock → later order → wait, or cancel → look once more when it is not found → resolve or wait |
| Protect | `protect` | `protectStep` | Stop, then target: find, place when not found → an unclear answer within the window waits at once → otherwise log and go on → order and position in one transaction. Brakes are not asked |
| Settle | `default` of the loop | `settleStep` | `Settled` at the clock → order, switches, message in one transaction |

- **Shared by the steps** (`orderRun`): `refuseToSend`, `fail`, `reschedule`, `record`, `settle`. `refuseToSend` and `fail` are the old bodies.
- **Which step comes next** is still `ContractAutoOrderDomain.NextStep`. It returns only the five names in the table of steps, so the old `default` is the row "settle".
- **Writes:** `save` (old `saveProgress`), `saveWithPosition` (old `recordStep`) and `settle`. The check "saved, and still held" stood three times and is one method,
  `saveWhileHeld`. Transactions begin and end where they did; the entry just placed is still written alone, outside one.

### Lines of `autoorder` that changed by more than a move or a rename

| Where | What | Reason |
|---|---|---|
| `settle_step.go` | Settling gets the context of the calls, not the one of the look | The writer strips deadline and cancellation (`WithoutCancel`) and sets its own; the two contexts carry the same values |
| `close_step.go`, `protect_step.go`, `follow_entry_step.go` | The finished order and position are handed to `record` as values, not in a closure | `AfterClose`, `AfterCloseVanished` and `AfterProtection` only calculate. After a close they now run before the guards are cancelled, and are thrown away when a cancel is unclear |
| `progress_writer.go` | `AutoOrderSwitchOffVo` instead of a list and a flag | Same list: empty for all bots, one kind for contract bots |
| `protect_step.go` | One variable for the answer instead of two | Same answer |
| `run.go` | A table of steps instead of a `switch`; the run is filled in by the preparer instead of returned | Same five names; a run that cannot be prepared ends as before |
| `usecase.go` | The count is an atomic number | Same count |
| `domain.go` | `wantsProtection` inlined; `SettledByFailure` returns the value above | Same texts, same kinds |

No line that works out a quantity, price, rounding, leverage or client order id changed.

### Old and new against each other

A throw-away test gave the same **60,000 random orders** to the old code (`b760bffd`) and to the final one: random targets, holdings, brakes, keys, venue answers and
storage failures, with a clock that moves at every reading. Compared were every venue call with its arguments, every write with the whole row and whether it stood in a
transaction, every clock reading, every log line and the count. **No difference.** The runs reached every step, all kinds of refusal, lost claims and failed writes.

### Characterization tests added

- `autoorder`, by use case: `TestEveryStepOfAnAutoOrderActsAndWritesInItsOrder`, `TestAVenueCallThatFailsIsTheLastOneOfItsLook`,
  `TestAGuardWithoutAClearAnswerHoldsBackTheNextOne`, `TestAnAutoOrderThatCannotBeWrittenStopsThereAndSaysWhy`,
  `TestAStepOrAnEndingThatLostItsClaimIsRolledBackAlone`, `TestAnAutoOrderLogsWhatTheVenueRefusedWithoutStopping`,
  `TestATickSizeThatCannotBeReadSendsNothing`, `TestWhatTheVenueDidIsWrittenDownAfterTheCallerHasGone`, `TestAutoOrdersAreCarriedOutSideBySideUpToTheLimit`.
- `autoorder`, by domain model: queueing, next step, brakes, close quantity, withdrawing, exits, protection and the whole message text (8 tests).
- `pendingmessage`: `TestAQueuedMessageIsHandledInOneOrderWhateverComesOfIt` (14 endings), `TestATrimThatFailedIsNotTriedAgainWithinTheMinute`,
  `TestMessagesAreSentSideBySideUpToTheLimit`, `TestQueueingWhatABotSaysAboutItself`, `TestAnAutoOrderMessageIsWorthSendingForAnHour`.
- Storage: `TestAnAutoOrdersEndingIsWrittenWhollyOrNotAtAll`.

All were green on the old code first. To see that the ones by use case can fail, I broke the old code in seven ways (deadlines, one check of the account, an unclear guard,
a lost claim, the switches, the limit): each was caught.

### `singleuse`

Baseline 97 → 89; the target was 96. Gone, by name: `autoorder.ContractAutoOrderDomain.wantsProtection`,
`autoorder.ContractAutoOrderService.{close,execute,followEntry,open,prepare,protect}`, `pendingmessage.PendingMessageService.isTrimDue`.
**No lock-framing exception was used.** `trimSchedule.takeTurn` is called from another type and has its own state: the time and the lock.

### Functions with more than five outermost statements

No function has more than five parameters (injected dependencies aside), three results or three levels.

| Functions | Why they stay |
|---|---|
| `closeStep.take`, `openStep.take`, `followEntryStep.take` and `actOn`, `refuseToSend` | One order of questions and calls that must be read as one; most statements are the ways to stop early |
| `carryOut` | Claim, deadline, prepare, table, loop |
| `prepare` | Bot, tick, key, opening it |
| `protectStep.take`, `ExecuteDueAutoOrders`, `DispatchPendingMessages` | One loop and what it needs |
| `ContractAutoOrderDomain`: `NextStep`, `CloseOrderFor`, `EntryOrder`, `AfterEntryPlaced`, `ResolveEntry`, `AfterOpen`, `ProtectiveOrders`, `AfterProtection`, `Settled`, `settledAs`; `PendingMessageDomain.AfterAttempt` | One decision, one calculation, or one field to a line. **Left as they are on purpose:** they hold the prices and quantities |
| `ContractAutoOrderMessageDomain.Text` | **The longest left:** one message, top to bottom, a line for each fact |

### For the reviewer

1. **Please read `a8564b6b` first**, with `usecase.go` of `d257ca12` beside it, then `562e5447`.
2. `cmd/server/shared_objects_test.go`: the row "pending message" names `PendingMessageUseCase`; it still expects one.
3. `IContractAutoOrderStep` stands in `step.go`, not in `repository.go`: it is no dependency from outside, and nothing mocks it.
4. The domain models are still built with `NewXxxDomain(entity)`, not `entity.ToDomain()`, as in the waves before.
5. `strategybot` and `job` changed only where they name or call these two features.

## Wave 22 — checks

- Every one of the 14 commits passed the whole gate by itself, checked out in a clone, one commit at a time: build, vet (also with the tags), lint, `singleuse`, all
  mocks deleted and generated again without a difference, all tests with `-race`, storage on a PostgreSQL (495 tests, 0 skipped) and acceptance (20 passed; the one
  that needs Linux skips on macOS and runs in CI). From `a5d25dd8` on, the parts of one gate ran side by side, `yaegi` and `cmd/server` in several processes, and
  storage and acceptance each on a database of its own. The commit of these sections, documents only, is checked by CI.
- Unit tests and subtests passed: 8,912 at `2e1f11f1`, 9,021 at `a5d25dd8`, 9,040 from `b760bffd` to the end. These count every `--- PASS` line, so they are not
  comparable with the figures of wave 21. Test functions: 3,282 → 3,306: 24 new, none dropped or renamed.
- The tests of `autoorder` and `pendingmessage` ran 150 times with `-race` on the final code: green.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum` and `.github/`: **no line changed**.
- Assertions and mock expectations: every removed line of the tests that were there before was compared with the added ones, with the renamed types taken out. Only
  the way the use cases and `RoundMessageDto` are built differs. No expected value was edited.
- `go-trading-mcp` (`c751ce0`): `backendanswers -check` on `b88b55b4`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 97 → 89. The one agreed exception is still `cmd/server.registerFeatures`.

## Wave 22 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `d257ca12..12fe850c` (15 commits total; working tree clean before this report)
  - **Wave 22 (`pendingmessage`, `autoorder`, Wave 21 Nit fix):** `2e1f11f1..b88b55b4` (14 commits, 45 files changed outside ignored mocks and `.sdd/`, +2,612 / -907)
  - **Docs:** `12fe850c` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +131)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52098981417`, head `12fe850c`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `baseline entries: 146 on main, 89 here`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS on `./internal/infrastructure/yaegi/...` with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 495`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every changed production line in `internal/autoorder/` (comparing `d257ca12:internal/autoorder/usecase.go` and `domain.go` against `usecase.go`, `run.go`, `run_preparer.go`, `progress_writer.go`, `step.go`, `close_step.go`, `open_step.go`, `follow_entry_step.go`, `protect_step.go`, `settle_step.go`, `domain.go`, `message_domain.go`, `vo.go`), `internal/pendingmessage/` (comparing `d257ca12:internal/pendingmessage/usecase.go` and `domain.go` against `usecase.go`, `dispatch.go`, `trim_schedule.go`, `dto.go`, `domain.go`), `internal/strategyscript/parameter_domain.go` (against `f8c9f709`), `internal/strategybot/{usecase,delivery}.go`, `internal/job/{contract_auto_order_execution,pending_message_dispatch}_job.go`, and `cmd/server/dependencies.go`; full read of all 24 new characterization tests and every diff hunk in all 12 modified existing test files; plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Wave 22, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (89), `go run ./tools/declarationdiff ebce34d9 271e33bd` (`0 differ, of 10694 names`), `go test -race -count=30 ./internal/autoorder/... ./internal/pendingmessage/...` (`3.446s` and `1.649s`, all green), `go test -race ./internal/strategyscript/... ./internal/strategybot/... ./internal/job/...` and `cmd/server` (including `TestServerKeepsAStreamOpenPastTheReadTimeoutButDropsASlowBody`, `11.726s`), independent execution of `go-trading-mcp` `tools/backendanswers -commit b88b55b4 -check` against Docker (`all 23 answers of b88b55b43791eecda3f93dddc7cf2ebbc8f2651c equal those of 4065d8e4134204f4dba7d909e0142aba7688d4b7`), exact whole-repo `func (Test|Benchmark)` audit (`3,282 → 3,306` unique, `go test -list` = `3,278`: 24 new, 0 dropped, 0 renamed, 0 expected values edited), zero-diff check on goldens/`testdata/`/`test/`/`postman/`/`go.mod`/`go.sum`/`.github/`/entities/repositories/mocks/`internal/infrastructure/{yaegi,binance,telegram,security}/`, `go list` import graphs for `internal/autoorder` and `internal/pendingmessage`, stale `Service`/`Application` grep (0 hits), policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines (0 hits), and commit identity/hygiene check across all 15 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and mock regeneration parity were verified via PR #138 CI (`52098981417`).

### Behaviour-equivalence audit (old vs new code side by side)

| Area | Commit(s) | Verification |
|---|---|---|
| **`autoorder` steps & loop** (`usecase.go`, `run.go`, `step.go`, `{close,open,follow_entry,protect,settle}_step.go`, `domain.go`, `message_domain.go`, `vo.go`) | `a8564b6b`, `0b33d650`, `271e33bd` | **Equivalent — every production line read beside `d257ca12:internal/autoorder/usecase.go`.** `orderRun.carryOut` performs the identical `Claim` (`now()`, `claimedAt + executionTimeout`), `ClaimedBy`, `WithDeadline(executionContext, claimedUntil - 1s)`, `prepare`, and step loop over the exact 5 `ContractAutoOrderStepVo` values returned by `NextStep`. All 5 step types share the same `*orderRun` pointer, preserving `run.accountChecked` across close → open in a reverse. `closeStep.take` + `takeDownGuards` keep the exact order (`FindMarketOrder` when `hasCredential` → `refuseToSend` → `ReadPosition` → `CloseOrderFor` → `PlaceMarketOrder` → `CancelProtectiveOrder` stop then target → `record`), and because `AfterClose` / `AfterCloseVanished` are pure value computations, `run.order` and `run.position` stay unmutated during `takeDownGuards` (so an `Uncertain` guard cancel discards them and reschedules the unmutated order, matching the former `applyClose` closure). `openStep.take` + `followPlaced` keep the exact order (`EntryOrder` → `FindOrder` when `hasCredential && hasTickSize` → `refuseToSend` → `!hasTickSize` settle → `PrepareIsolatedLeverage` → `PlaceLimitOrder` → `AfterEntryPlaced` → standalone `progressWriter.save` outside tx → `followEntryStep(step).actOn`). `followEntryStep.{take,actOn,resolve}` keep identical clock readings (`now` captured once before `ExistsUnsettledAfter` and reused on `AwaitingEntry`), `unsealable`/`!hasCredential` checks, `FindOrder`, `ShouldWithdrawEntryAt`, `CancelOrder`, `NotFound` re-lookup, and `ResolveEntry` settle-vs-record split. `protectStep.take` keeps stop-then-target order, `!hasCredential` skip, `FindProtectiveOrder` → `PlaceProtectiveOrder`, short-circuit `MayKeepTryingProtectionAt(now())` only on `Uncertain`, identical log line, and `AfterProtection` → `record` (never consulting brakes). `settleStep.take` passes `callContext` to `run.settle`, which immediately calls `context.WithTimeout(context.WithoutCancel(callContext), writeTimeout)` — stripping `callContext`'s deadline/cancellation while keeping `executionContext`'s values — and preserves exact clock evaluation order (`order.Settled(..., now())` before `progressWriter.settle`'s `now()`). `refuseToSend` and `fail` match `d257ca12` line-for-line, including `VerifyTradingKey` and `AutoOrderSwitchOffVo` (`[]string{}` for `KeyRejected`, `[]string{"contractKCandle"}` for `NoContractPermission`, zero value otherwise). Midway failures on `save`, `saveWithPosition`, or `settle` abort the run, roll back transactions on DB error or claim loss, log `"contract auto order %d stopped for now: %v"`, and leave the claim to expire for retry. Zero changes to quantity, price, tick rounding, leverage, or client order ID calculations; `wantsProtection` inlined verbatim; `declarationdiff ebce34d9 271e33bd` = `0 differ, of 10694 names`. `settledCount` (`atomic.Int64`) is only incremented via `Add(1)` and read once via `Load()` after `waitGroup.Wait()`, equivalent to the prior mutex-guarded `int`. |
| **`contractAutoOrderProgressWriter` & `orderRunPreparer`** (`progress_writer.go`, `run_preparer.go`) | `562e5447`, `3de466c5` | **Equivalent.** `save`, `saveWithPosition`, and `settle` each build `context.WithTimeout(context.WithoutCancel(callContext), writer.writeTimeout)` (`executionTimeout`) and share `saveWhileHeld` (`SaveProgress(..., replicaName)` → error or `!held` returning `errContractAutoOrderClaimLost`). `save` writes the order alone outside a transaction; `saveWithPosition` runs `SaveProgress` then `UpdateAutoOrderPosition` in one `Atomically` transaction; `settle` reads `writer.now()` before `Atomically`, then runs `SaveProgress`, conditional `DisableAutoOrderByOwner`, and `pendingMessageRepository.Enqueue` in exact order inside one transaction. `orderRunPreparer.prepare` executes the exact read order (`ReadAutoOrderBot` → `FindBySymbol` ignoring lookup error/unregistered/invalid tick → `FindOneByUser` treating `ErrBinanceTradingKeyNotConfigured` or `!ContractTradingEnabled` as no credential → `Unseal` both keys, joining errors, logging identical text and setting `unsealable = true`). |
| **`ContractAutoOrderUseCase` & composition root** (`autoorder/usecase.go`, `cmd/server/dependencies.go`, `job/contract_auto_order_execution_job.go`) | `ebce34d9` | **Equivalent.** Removes the 1-method forwarding `ContractAutoOrderExecutionApplication` wrapper. Verified all 15 arguments of `autoorder.NewContractAutoOrderUseCase` at `cmd/server/dependencies.go:350-366` match `d257ca12` in exact order and instances (`stored.contractAutoOrder`, `strategyBotService`, `stored.strategyBot`, `stored.strategyBot`, `stored.binanceTradingKey`, `stored.contractTradingSymbol`, `stored.pendingMessage`, `stored.transaction`, `outside.secretSeal`, `outside.contractOrder`, `outside.tradingKeyVerification`, `currentTime`, `settings.Replica.Name`, `settings.AutoOrder.ExecutionTimeout`, `settings.AutoOrder.MaxConcurrentExecutions`). |
| **`pendingmessage` dispatch, concurrency, trim schedule & DTOs** (`usecase.go`, `dispatch.go`, `trim_schedule.go`, `dto.go`, `domain.go`, `strategybot/{usecase,delivery}.go`, `job/pending_message_dispatch_job.go`) | `67baa283`, `40c93e1c`, `372153ab`, `611a4abc` | **Equivalent.** `DispatchPendingMessages` (146 → 51 lines) + `pendingMessageDispatch.{claim,giveUpExpired,send,abandon}` preserve every call, clock reading (`lookedAt`, `claimedAt`, `settledAt`), early-return failure path, and log template verbatim (including logging `"is being sent again"` only when `claimed && IsBeingSentAgain()`, forgetting the signal before abandoning expired messages, halting before abandoning refused messages, and counting a sent message even when `MarkSent` errors). **Atomic count concurrency proof:** previously `deliveredMutex` guarded solely `deliveredCount++` (`d257ca12:usecase.go:160-162`) with no paired variable; now every goroutine calls `deliveredCount.Add(1)` (atomic RMW, zero lost updates) and the sole read `int(deliveredCount.Load())` occurs strictly after `waitGroup.Wait()` (happens-before every goroutine exit, no torn state possible). `trimSchedule` is held by value on `*PendingMessageUseCase`; `takeTurn(lookedAt)` checks and updates `lastTrimmedAt` under one `sync.Mutex` `defer Unlock()` hold before `DeleteSettledBefore`, so a failed trim still counts as this minute's. `RoundMessageDto` and `LifecycleMessageDto` carry the exact fields into `NewRoundPendingMessageDomain` / `EnqueueLifecycleMessage` (`internal/strategybot/usecase.go:627-632,1008-1011`). Delivery order, retries, expiry, stored values, halt reasons, and `StrategyBotService.HaltForRefusedMessage` are untouched. `cmd/server/dependencies.go:329-338` constructs one `PendingMessageUseCase` with all 8 arguments unchanged and shares it across `strategybot.Register` and `PendingMessageDispatchJob` (`shared_objects_test.go:199` green). |
| **Wave 21 Nit fix (`-0.0` boolean parameter)** (`strategyscript/parameter_domain.go`, `parameter_domain_test.go`) | `2e1f11f1` | **Equivalent to `f8c9f709`.** `StrategyScriptParameterDomain.Taking` explicitly assigns `isTrue := value != 0; value = 0; if isTrue { value = 1 }` for `StrategyScriptParameterKindBoolean`, normalizing IEEE-754 `-0.0` to `+0.0` on both declare (`NewStrategyScriptParameterDomain`) and apply (`Applying`), matching `f8c9f709`'s `settleStrategyScriptParameterValue`. `TestABooleanGivenAsNegativeZeroIsSettledAsZero` pins both paths on JSON output and `math.Signbit`. |

### Independent verification of invariants

1. **Characterization tests (24 new), zero dropped, zero edited expected values (`2e1f11f1`, `a5d25dd8`, `b760bffd`):**
   - `a5d25dd8` and `b760bffd` are strictly test-only commits preceding all refactor commits, adding 23 characterization tests (9 `autoorder` use-case sequence/failure/deadline/concurrency tests, 8 `autoorder` domain/message tests, 5 `pendingmessage` dispatch/trim/concurrency/queueing tests, and 1 PostgreSQL atomic rollback test `TestAnAutoOrdersEndingIsWrittenWhollyOrNotAtAll`), plus `TestABooleanGivenAsNegativeZeroIsSettledAsZero` in `2e1f11f1` = **24 new test functions**. Every new test asserts concrete behaviour (exact venue call traces and arguments, transaction boundaries, rollback, log texts, deadlines, concurrency limits via `testing/synctest`) and fails on regression.
   - Whole-repo `func (Test|Benchmark)` audit across `d257ca12..b88b55b4`: **3,282 → 3,306** unique names (`3,283 → 3,307` total; `go test -list . ./cmd/... ./internal/...` = **3,278**): 24 new, **0 dropped, 0 renamed**.
   - Full hunk-by-hunk audit of all 12 modified existing test files confirmed **0 expected values edited** (only `Service`/`Application` → `UseCase` type/variable renames and `RoundMessageDto` struct wrapping).
   - Local `-race -count=30` runs on `./internal/autoorder/...` (`3.446s`) and `./internal/pendingmessage/...` (`1.649s`) passed with 0 race findings; `-race` on `strategyscript`, `strategybot`, `job`, and `cmd/server` passed.
2. **`singleuse` baseline (`97 → 89`, target `96`), closures, interfaces & mocks:**
   - All 8 removed entries (`internal/autoorder.ContractAutoOrderDomain.wantsProtection`, `internal/autoorder.ContractAutoOrderService.{close,execute,followEntry,open,prepare,protect}`, `internal/pendingmessage.PendingMessageService.isTrimDue`) were verified eliminated; **0 entries remain** in `autoorder` or `pendingmessage`.
   - Zero local closures (`:= func(`) added in production code to disguise single-use helpers; **0 lock-framing exceptions** added (`cmd/server.registerFeatures` remains the sole non-baseline entry).
   - `IContractAutoOrderStep` stands in its own non-implementation file `internal/autoorder/step.go` with 5 concrete step implementations (`closeStep`, `openStep`, `followEntryStep`, `protectStep`, `settleStep`) and no mock, conforming to `.sdd/REVIEW.md` and `.claude/rules/refactoring.md`.
   - Zero entity, repository, or mock files changed; mocks confirmed in sync by CI `52098981417`; stale `Service`/`Application` grep returned 0 hits; `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm clean import-level compliance.
3. **Goldens, frozen paths, `backendanswers -check`, CI & commit hygiene:**
   - Zero lines changed in any `*.golden*`, `*/testdata/*`, `test/`, `postman/`, `go.mod`, `go.sum`, `.github/`, or `internal/infrastructure/{yaegi,binance,telegram,security}/`.
   - Independently ran `go run ./tools/backendanswers -commit b88b55b4 -check` from `go-trading-mcp` against Docker: **all 23/23 recorded answers equal `4065d8e4` byte-for-byte**.
   - CI run `52098981417` on `12fe850c` passed `lint`, `unit`, `storage` (495 storage + 21 acceptance, 0 skipped), and `vulnerabilities`.
   - All 15 commits (`2e1f11f1..12fe850c`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `12fe850c` modifies `REVIEW-REPORT.md` only; `REVIEW-REPORT.md` lists functions over five outermost statements with justifications per `DESIGN.md`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths touched:** `internal/autoorder/**` (every changed production line audited side-by-side against `d257ca12`), `cmd/server/dependencies.go` (all 15 `NewContractAutoOrderUseCase` and 8 `NewPendingMessageUseCase` wiring arguments verified verbatim), `internal/strategybot/{delivery,usecase}.go` (`PendingMessageUseCase` rename and `RoundMessageDto`/`LifecycleMessageDto` wrapping only; `HaltForRefusedMessage` untouched). `internal/infrastructure/postgres/contract_auto_order_repository.go` and `internal/infrastructure/{binance,security,telegram,yaegi}/**` untouched.
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism, `panic`/`log.Fatal`, `time.Now()`/`time.Sleep()`, or hidden closures across all added production lines).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 22 (`pendingmessage`, `autoorder`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `52098981417`; `backendanswers -check` 23/23 green on `b88b55b4`). Ready to proceed to Wave 23 (`backtest`).

---

## Wave 23 — implementer

- **Date:** 2026-12-27
- **Range:** `2817b046..d6e8965f`, the first included: 16 commits up to `cb53fb2b`, then `ec1f8485` (this document) and `d6e8965f` (one test, see "The red CI run").
- **What changed shape:** `backtest`. Every orchestration in it is called `UseCase`.
- **Rows of the commit table in DESIGN that belong to this feature** were done in wave 1a, nothing was left to do: K1 `e20b50d1`, P2 `76bbf02d`,
  S1 `db60364d`, M4 `b743216b`, P1 `0854899e`, B4 `ae6540a8`.
- **No behaviour change was needed**, so nothing was asked of the lead.

### Commits

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `2817b046` | Tests only: the whole feature from outside, and the edges of the runs | No production line |
| `0c780eb0` | `anyKindReplay` validates and replays any of the four kinds; the same `switch` stood in the runner, the sweep and the submissions | Same calls per kind, same order |
| `1e0b12e0` | A sweep names the cells it judges (`ParameterSweepTrialDomain`) | Same cells in the same order, same texts |
| `3c3e0160` | `BacktestRequestPartsDomain` opens a request by its kind; `WithinStretch` leaves the DTO | Works on a copy, as before |
| `292d6b77` | Four submissions as DTOs; validation in one place, `ValidateRequest` | The order of the refusals is held by the golden: 91 submissions |
| `112ed219` | Default warm-up and legacy trading mode leave the DTOs | `cmp.Or` with the same two values |
| `08fe4290` | `readReplayBars` and `readReplayCandles` return one parcel; `SignalScriptVo` | Same reads, same order, same limits |
| `d9bc855b` | `activeRunners` and `cancellationWatch` | See "The queue" |
| `a935fa65` | `BacktestPortfolioResultDomain.ToDto` (117 lines → 43) in parts; `PortfolioShareDomain` instead of `BacktestExecutionDto.ScaledBy` | Same additions in the same order, same stable sorts |
| `1f86af3e` | `WalkForwardCalendarDomain` lays the windows | Same formula, still safe from overflow |
| `7a0f8582` | `ContractRunTermsDomain`, `SignalSourceIntervalsDomain`, `SweptRunDomain` out of the run | The trading mode is still refused before the portfolio |
| `bd533326` | A simulation is given the backtest (up to 9 parameters → 4 or 5); `FundingScheduleDomain`; `ReplaySignalSourceDomain` | Same values, read from where they came from |
| `8f04e4f3` | Run application and run service become `BacktestRunUseCase`; `BacktestRunSettingsDto` | Three forwarders gone; the loop that fills the worker places is the old one |
| `cbd177d7` | `Service` and `Application` → `UseCase`, with `UL-MAP.md` and 「遷移狀態」 | Names only |
| `60e96e39` | One comment stood above the wrong method | Comment only |
| `cb53fb2b` | Seven long domain files, and `run_domain.go`, split by duty | `declarationdiff`: 0 differ, of 10,809 names |
| `d6e8965f` | Tests only: the fractions of a report are compared to ten digits | No production line |

### The queue

| What | Before | Now |
|---|---|---|
| Runs in flight | `sync.Map`, an atomic count and a `WaitGroup` beside each other | The same three behind one lock, `activeRunners`. Added before the goroutine starts, taken out as its last step |
| Free places | count < workers, one claim after another | The same |
| Watch for a cancel | `watchForCancellation` on the runner | `cancellationWatch.Follow`: same ticker, same 10 seconds for a read, same log text; it goes on after a failed read and stops when the run is gone, ended or on another replica |
| `cancel` and `interrupt` | Flag set under the lock, replay stopped after it | Replay stopped while the lock is held. It only cancels a context, which waits for nobody |
| Progress, ending, retention, interrupted work | — | Lines not changed, apart from where the settings are read |

### Old and new against each other

A throw-away test sent the same **30,000 random submissions** through the routes of the old code (`2817b046`, whose production code is that of `e9bbe06d`) and of the
final one, and ran each accepted one from the queue. Random were the kind (spot, contract, both with a script or a trading strategy), symbol, stretch, interval, knobs,
capital, sizing, exit levels, costs, slippage, fill timing, leverage, trading mode, split, accumulation, portfolio, sweep and walk-forward. Compared were the answer,
every read with its stretch and limit, every script call with a digest of its bars, every write of the run, and the whole report. **No difference.**

- 24,776 succeeded, 4,918 were refused, 306 failed while running. Of the succeeded: 4,593 portfolios, 2,951 accumulations, 3,474 sweeps and 1,641 walk-forward validations;
  1,345 reports contained a liquidation.
- To see that the test can fail, one figure of the portfolio was changed by one part in ten million: 233 of 1,500 differed.
- **What it does not cover:** the scripts are stand-ins that trade on price moves, not compiled ones; no run was cancelled in it. Cancelling, interrupting and failed writes are held by
  the tests of the runs.

### The red CI run

CI `52107290418` on `ec1f8485` failed: 9 of the 91 cases of the new `TestEverySubmissionIsAnsweredReadAndRunTheSameWay`. The golden held digests of whole reports, recorded on an
arm64 Mac. That processor multiplies and adds in one step, the one of CI does not, so some floating-point figures end in other digits. **It is not the reshaping:** built for
amd64, the old production code fails the same 9 cases. `d6e8965f` rounds the fractions to ten digits before the digest; amounts of money are still compared whole. The
golden was recorded again on the **old** production code; only its 28 lines "result of … bytes …" changed. Old and new code pass it on both arm64 and amd64.

- **Until `d6e8965f`, each commit of this wave is red on amd64 in that one test.** The history was not rewritten, as it was pushed.
- The random comparison compares every digit. Repeated with both codes built for amd64, 4,500 submissions: no difference.

### Characterization tests added

`TestEverySubmissionIsAnsweredReadAndRunTheSameWay` (91 cases, golden `testdata/submissions.golden.txt`), `TestBacktestRunUseCaseHandsOnEveryFailedReadAndWrite`,
`TestBacktestRunnerOutlivesWritesThatFail`, `TestBacktestRunnerChecksAgainAfterAStatusItCouldNotRead`,
`TestContractBacktestUseCaseReplaysMarketDataPreparedByTheCaller`, `TestReplaysThatRunOutOfTimeSaySoWhateverStoppedThem`. All were green on the old code first.

### `singleuse`

Baseline 89 → 86; the target was 93. Gone, by name: `backtest.BacktestRequest.parameterValueDtos`,
`backtest.ContractTradingStrategyBacktestRequestDto.tradingMode`, `backtest.backtestRunner.watchForCancellation`. `backtest` holds none any more.
**No lock-framing exception was used.**

### Left as they are

| Functions | Why |
|---|---|
| `NewBacktestDomain` (143 lines, **the longest left**), `NewContractBacktestDomain`, `NewDcaPlanDomain`, `NewBacktestPortfolioDomain`, `NewWalkForwardValidationDomain`, `NewParameterSweepAxisDomain`, `NewTradingStrategyReplaySourcesDomain`, `NewReplaySignalSourceDomain` | One list of checks. Its order decides which refusal is answered |
| `NewBacktestRequestPartsDomain`, `NewSubmittedBacktestRunDomain` | One branch for each kind |
| `ToDto` of the three simulations, both `ReplayOver`, `Apply` of both accounts, `SummaryDto`, `MoneyWeightedReturn`, `CorrelationWith`, `SharpeRatio`, `BacktestTradeStatisticsDomain.ToDto`, `NewDepositPeriodCalendarDomain` | One walk or one calculation. Left on purpose: they hold the fills, the fees and the figures |
| The replays and readers of both backtest use cases, `RunSweep`, `ValidateSweep`, `RunWalkForwardValidation`, `RunPortfolioBacktest`, `Cancel`, `ReplayAdvanced`, `end`, `BacktestRunDomain.ToDto` | A sequence of calls, most statements being the ways to stop early, or a field to a line |
| `NewContractReplayInputDomain` | **Six parameters, one over the limit.** `symbolscreening` builds it; it was so before |
| `BacktestRunRequestDto.SpotExecution` | Reads only its own fields, which a DTO may |

### For the reviewer

1. **Please read `292d6b77` first**, the order of the refusals, then `d9bc855b` and `a935fa65`.
2. `cmd/server/shared_objects_test.go`: the rows "backtest run" and "backtest run service" named two types that are one now, so the second row is gone.
3. `292d6b77` changed how about 45 test calls are built, and `bd533326` three; the expected values are the same.
4. The test files were not split with the domain files; a test stands in the file it stood in.
5. `tradejournal`, `symbolscreening`, `assistant`, `replica` and `job` changed only where they name or call this feature.

## Wave 23 — checks

- Every one of the 16 commits, and `d6e8965f`, passed the whole gate by itself on an arm64 Mac, checked out in a clone, one commit at a time: build, vet (also with the tags), lint, `singleuse`, all
  mocks deleted and generated again without a difference, all tests with `-race`, storage on a PostgreSQL (495 tests, 0 skipped) and acceptance (20 passed; the one
  that needs Linux skips on macOS and runs in CI). The parts of one gate ran side by side, `yaegi` and `cmd/server` in four processes each, and storage and acceptance
  each on a database of its own. In that gate storage ran without `-race`; on `cb53fb2b` it ran with it too. The commit of these sections, documents only, is checked by CI.
- Unit tests and subtests passed: 9,151 from `2817b046` to `bd533326`, 9,150 from `8f04e4f3` on. The one less is the row of `shared_objects_test.go` named above.
- Test functions: 3,306 → 3,312: 6 new, none dropped, 18 renamed from `Service` or `Application` to `UseCase`.
- The tests of `backtest` ran 40 times with `-race` on the final code: green.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum` and `.github/`: **no line that was there before changed**. One golden is new, `submissions.golden.txt`
  (1,377 lines); `d6e8965f` recorded 28 of its lines again, on the old code.
- Assertions and mock expectations: every removed line of the tests was compared with the added ones, with the renamed types taken out. Only the way things are built or
  called differs. No expected value was edited.
- The packages `backtest` imports are the same as before.
- `go-trading-mcp` (`c751ce0`): `backendanswers -check` on `cb53fb2b`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 89 → 86. The one agreed exception is still `cmd/server.registerFeatures`.

## Wave 23 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `e9bbe06d..97fb438c` (19 commits total, first wave commit `2817b046` included; working tree clean before this report)
  - **Wave 23 (`backtest`):** `2817b046..cb53fb2b` (16 commits) + `d6e8965f` (test fix for cross-architecture float digits in the new golden) — 91 files changed outside ignored mocks and `.sdd/`, +7,304 / -4,437
  - **Docs:** `ec1f8485`, `97fb438c` (2 commits: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +114)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52108294732`, head `97fb438c`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `the singleuse baseline did not grow` PASS at `86`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 495`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/prune`, `CI/deploy`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every production commit from `2817b046` through `cb53fb2b` plus `d6e8965f` (with focused deep reads of `292d6b77`, `d9bc855b`, `a935fa65`, `8f04e4f3`, `0c780eb0`, `1e0b12e0`, `3c3e0160`, `112ed219`, `08fe4290`, `1f86af3e`, `7a0f8582`, `bd533326`, `cbd177d7`, `60e96e39`, `cb53fb2b`, and `cmd/server` / caller wiring); plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Wave 23, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (`86`), `go run ./tools/declarationdiff 60e96e39 cb53fb2b` (`0 differ, of 10809 names`), `go test -race -count=20 ./internal/backtest/...` (`49.233s`, all green), `go test -race` across `cmd/server` (including `TestServerKeepsAStreamOpenPastTheReadTimeoutButDropsASlowBody`), `internal/job`, `internal/assistant`, `internal/symbolscreening`, `internal/tradejournal`, and `internal/replica`, independent reproduction of `d6e8965f`'s `feature_test.go` and `testdata/submissions.golden.txt` directly against an archived copy of the old `e9bbe06d` production code on both `arm64` and `GOARCH=amd64` (91/91 green on both architectures, and `GOARCH=amd64` 91/91 green on `HEAD`), independent execution of `go-trading-mcp` `tools/backendanswers -commit cb53fb2b -check` against Docker (`all 23 answers of cb53fb2bc518e789240a88de7a3cd51d4262dabc equal those of 4065d8e4134204f4dba7d909e0142aba7688d4b7`), whole-repo test count and assertion diff audit (`3,278 → 3,284` via `go test -list . ./cmd/... ./internal/...`; 6 new, 18 renamed `Service`/`Application` → `UseCase`, 0 dropped, 0 expected values edited), zero-diff check on pre-existing goldens/`testdata/`/`test/`/`postman/`/`go.mod`/`go.sum`/`.github/`/entities/repositories/mocks, `go list` import check on `internal/backtest`, stale `Service`/`Application` grep (0 hits), policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines (0 hits), and commit identity/hygiene check across all 19 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and mock regeneration parity were verified via PR #138 CI (`52108294732`).

### Behaviour-equivalence audit (old vs new code side by side)

| Area | Commit(s) | Verification |
|---|---|---|
| **Four submissions as DTOs & `ValidateRequest`** (`submission_dto.go`, `delivery.go`, `contract_delivery.go`, `trading_strategy_delivery.go`, `usecase.go`, `trading_strategy_usecase.go`, `contract_usecase.go`, `run_usecase.go`, `any_kind_replay.go`) | `292d6b77` | **Equivalent — audited side-by-side including cases outside the 91-case golden.** All four `ToSubmissionDto` / `ToRunRequestDto` conversions carry the identical fields, with contract portfolio kept inside `ContractScript.Portfolio` / `ContractTradingStrategy.Portfolio` (leaving `BacktestRunRequestDto.Portfolio == nil`). Moving `RunSubjectDto.ToDomain()` from `BacktestHandler` into `BacktestUseCase` preserves HTTP 400 and exact text because `NewRunSubjectDomain` only ever returns `ErrRunSubjectAmbiguous`, which `BacktestHandler.respondWithError` now maps to `http.StatusBadRequest`. In `ValidateRequest`, `NewBacktestRunCompositionDomain(request)` runs first: for contract requests, `request.SpotExecution()` returns zero `BacktestExecutionDto{}` (so `NewDcaPlanDomain` returns non-accumulating, `nil`) and `request.Portfolio == nil`, making composition a no-op so `ValidateContractBacktests` / `ValidateContractTradingStrategyBacktests` still refuse spot-only execution/portfolio via `NewContractReplayExecutionDomain` before reading venue rules or checking sweep/walk-forward. For trading strategy submissions, passing `compositionError` through `authorship.AttributeFailure` is a no-op because `AttributeFailure` only wraps `ErrIndicatorScriptFailed` and `ErrIndicatorParameterNotDeclared`, never `ErrBacktestValidation`. Pre-populating `ParameterSweep` and `WalkForwardValidation` on `runRequest` before `ValidateRequest` does not alter `ValidatePortfolioBacktest` (only reached when both are nil) or `ValidateSweep` (`CellRequest` clears `ParameterSweep`, `WalkForwardValidation`, `Portfolio` to `nil`). Inlined `subjectOf` still runs only after `ValidateRequest` succeeds. |
| **Queue, `activeRunners`, `cancellationWatch`, & `BacktestRunUseCase` merge** (`active_runners.go`, `cancellation_watch.go`, `runner.go`, `run_domain.go`, `run_usecase.go`, `run_dto.go`, `delivery.go`, `run_delivery.go`, `cmd/server/dependencies.go`, `cmd/server/shared_objects_test.go`, `internal/job/`, `internal/replica/`) | `d9bc855b`, `8f04e4f3` | **Equivalent & race-free.** `activeRunners` replaces the separate `sync.Map`, `atomic.Int32`, and `sync.WaitGroup` behind one `sync.Mutex`, preserving `count` even if a test claims the same ID twice. `ClaimAndRun` still locks oldest queued inside `Atomically`, calls `runners.Add(id, runner)` synchronously before `go runner.run()`, and `runner.run()` runs `defer runners.End(id)` outermost (after panic recovery, `end()`, and `stopReplaying()`). `activeRunners.List()` returns a slice copy under `mutex` so `StopRunners()` invokes `runner.interrupt()` without holding `activeRunners.mutex`, avoiding lock-order inversions, and `WaitUntilEnded()` waits outside the mutex. `cancel()` and `interrupt()` call stdlib `context.CancelFunc` under `progressMutex`; grep confirmed 0 `context.AfterFunc` registrations anywhere in the repo, so cancellation never blocks or re-enters. `cancellationWatch.Follow` keeps the identical ticker, 10s read timeout, log text, retry on failed read, and stop condition (`!found \|\| !NewBacktestRunDomain(stored).IsRunningOn(watch.claimed.ReplicaName)`, where `Claimed` sets `ReplicaName = settings.ReplicaName` and `Status = running`); `defer stopReplaying()` cancels `replayContext` on every exit path, stopping the ticker and preventing leaked watchers. `8f04e4f3` removes the three forwarding wrappers (`ListRuns`, `GetRun`, `CancelRun`), preserves constructor clamps (`max(ProgressWriteEveryBars, 1)`, `max(StatusCheckInterval, time.Millisecond)`, `max(WorkerCount, 1)`), preserves `RunClaimedBacktests` worker-place fill loop, retention, interruption, and progress/end writes verbatim; `cmd/server/dependencies.go` wires the single `*BacktestRunUseCase` to routes, jobs, and `replica.NewInterruptedWorkUseCase`. `go test -race -count=20 ./internal/backtest/...` passed (`49.233s`). |
| **Portfolio reporting & `PortfolioShareDomain`** (`portfolio_domain.go`, `portfolio_usecase.go`, `usecase.go`, `dto.go`) | `a935fa65` | **Equivalent — identical float evaluation order, sorts, and rounding.** `BacktestPortfolioResultDomain.ToDto` (117 → 43 lines) delegates to `PortfolioTotalsDomain`, `PortfolioAccumulationDomain`, `PortfolioCurvesDomain`, `PortfolioPerformanceDomain`, and `BacktestSleeveDomain.{ToPortfolioSymbolResultDto,CorrelationsWith}` in the exact same sleeve order `0..N-1` and equity-point order, executing the exact same `decimal.Decimal` and `float64` operations in the exact same order, the exact same `slices.SortStableFunc` on `depositDtos` and `orderDtos` by `one.Time.Compare(other.Time)`, and the exact same `AverageEntryPrice` clearing. `PortfolioShareDomain` replaces `BacktestExecutionDto.ScaledBy` and the `positionSizingShare` closure (`OfPositionSizing` scales fixed amounts by `share` and leaves percentage values untouched, bit-identical to `Mul(decimal.NewFromInt(1))`). `ValidateBacktestSleeve` / `RunBacktestSleeve` / `sleeveOf` preserve spot-script vs spot-strategy dispatch. |
| **Multi-kind dispatch, sweep trials, request copies, defaults, readers, walk-forward calendar, run terms, simulations, renames & file splits** (`any_kind_replay.go`, `parameter_sweep_*.go`, `request_parts_domain.go`, `contract_*.go`, `usecase.go`, `trading_strategy_*.go`, `walk_forward_domain.go`, `run_domain.go`, `simulation_domain.go`, `recurring_deposit_domain.go`, `delivery.go`, split domain files) | `0c780eb0`, `1e0b12e0`, `3c3e0160`, `112ed219`, `08fe4290`, `1f86af3e`, `7a0f8582`, `bd533326`, `cbd177d7`, `60e96e39`, `cb53fb2b` | **Equivalent.** `0c780eb0`: `anyKindReplay.{ValidateAll,Replay}` and `BacktestRunResultDto.{ToBacktestRunSummaryDto,ToParameterSweepCellDto,ToEntity}` match all four kinds and priority order (`WalkForwardValidation` → `ParameterSweep` → `Portfolio` → single replay) verbatim. `1e0b12e0`: `ParameterSweepTrialDomain` emits the same axis-value and combination cells in the same order with identical refusal texts. `3c3e0160`: `BacktestRequestPartsDomain.{WithinStretch,WithNumber,WithParameterValue}` always allocates a fresh struct copy and clones modified slices (`signalSources`, `ParameterValues`), never mutating caller requests; `ParameterSweepValuesDomain` preserves exact validation order and `QuoRem` arithmetic. `112ed219`: `cmp.Or` replaces zero checks for `DefaultWarmupBarCount` and `LegacyTradingStrategyTradingMode` with identical defaults; `parameterValueDtos` inlined. `08fe4290`: `readReplayBars` and `readReplayCandles` execute the exact same repository reads in the exact same order with the exact same limits; coarser sources with 0 finished bars keep identical handling; `SignalScriptVo` carries script + parameters. `1f86af3e`: `WalkForwardCalendarDomain.WindowCount` is the exact De Morgan equivalent of the prior overflow-safe guard (`tuningDays >= stretchDays \|\| validationDays > stretchDays-tuningDays`) with identical window boundaries. `7a0f8582`: `ContractRunTermsDomain` is still evaluated inside the kind switch in `NewSubmittedBacktestRunDomain` before the portfolio block, so trading mode is still refused before portfolio; `SignalSourceIntervalsDomain` and `SweptRunDomain` preserve exact fallbacks. `bd533326`: the three simulations read the exact same fields off `BacktestDomain` / `ContractBacktestDomain`; `FundingScheduleDomain` preserves sort + two-pointer `TakeWithin` + `slices.IndexFunc` for `settledAtOpen`; `ReplaySignalSourceDomain` preserves exact per-source validation order and wording. `cbd177d7` (+756/-756) renames `Service`/`Application` → `UseCase` across `backtest`, callers, `UL-MAP.md`, and rules with 0 stale names left. `60e96e39` moves one doc comment. `cb53fb2b` splits 8 long domain files with `declarationdiff 60e96e39 cb53fb2b` = `0 differ, of 10809 names`. |

### Independent verification of invariants

1. **Red CI run & `d6e8965f` (`testdata/submissions.golden.txt`):**
   - Confirmed `internal/backtest/testdata/submissions.golden.txt` is **new** in this wave (`git cat-file -e e9bbe06d:internal/backtest/testdata/submissions.golden.txt` fails: did not exist at `e9bbe06d`). Zero pre-existing goldens or `testdata/` files were modified.
   - Confirmed `d6e8965f` changes only 28 `"result of ... bytes ..."` digest lines in `testdata/submissions.golden.txt` (56 diff lines, 0 non-digest lines changed).
   - Verified `wholeFeatureFraction` (`[:\[,]-?\d+(\.\d+)?([eE][-+]?\d+)?\b`) matches only unquoted JSON numbers (fractions/floats), formatting them to 10 significant digits (`strconv.FormatFloat(value, 'g', 10, 64)`), whereas `shopspring/decimal.Decimal` monetary amounts marshal as quoted JSON strings (preceded by `"` rather than `:`, `[`, or `,`) and are therefore still compared byte-for-byte exact.
   - **Independent reproduction on old code:** Archived `e9bbe06d` into a throwaway scratch directory, copied `d6e8965f`'s `feature_test.go` and `testdata/submissions.golden.txt` unmodified into it, and ran `TestEverySubmissionIsAnsweredReadAndRunTheSameWay` on both `arm64` and `GOARCH=amd64`: **all 91/91 cases passed on the old `e9bbe06d` production code on both architectures**, and `GOARCH=amd64` passed 91/91 on `HEAD` as well. Per lead decision, commits prior to `d6e8965f` being red on amd64 in this new test are accepted and not flagged.
2. **Tests, `singleuse`, closures, imports & mocks:**
   - Test functions: `go test -list . ./cmd/... ./internal/...` = `3,284` (up from `3,278` at Wave 22: **6 new**, **18 renamed** from `Service`/`Application` to `UseCase`, **0 dropped**; `3,306 → 3,312` across the whole repo). Full assertion/expectation diff scan across all modified existing test files confirmed **0 expected values edited** (only type/variable renames and submission/constructor call-shape updates; `shared_objects_test.go` collapses the merged `*BacktestRunApplication` + `*BacktestRunService` rows into `*BacktestRunUseCase`).
   - `singleuse` baseline: **89 → 86** (target `93`), removing `internal/backtest.BacktestRequest.parameterValueDtos`, `internal/backtest.ContractTradingStrategyBacktestRequestDto.tradingMode`, and `internal/backtest.backtestRunner.watchForCancellation`; **0 entries remain** in `backtest`.
   - Zero hidden closures added in production code (`shortfallAt` and `shareOf` in the diff were verified pre-existing at `e9bbe06d` and merely moved by `cb53fb2b`); **0 lock-framing exceptions** added (`cmd/server.registerFeatures` remains the sole non-baseline entry).
   - Zero entity, repository, or mock files changed; mocks confirmed in sync by CI `52108294732`; `internal/backtest` import list conforms to level 8; 0 stale `Service`/`Application` names remain for `backtest`.
3. **`backendanswers -check`, CI & commit hygiene:**
   - Independently ran `go run ./tools/backendanswers -commit cb53fb2b -check` from `go-trading-mcp` against Docker: **all 23/23 recorded answers equal `4065d8e4` byte-for-byte**.
   - CI run `52108294732` on `97fb438c` passed `lint`, `unit`, `storage` (`495` storage + `21` acceptance, 0 skipped), and `vulnerabilities`.
   - All 19 commits (`2817b046..97fb438c`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `REVIEW-REPORT.md` lists functions over five outermost statements with justifications per `DESIGN.md`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths touched:** `cmd/server/dependencies.go` (4 lines: `Backtests.*` field renames to `*UseCase` and `backtests.RunService` → `backtests.Runs`, wiring the identical single instances). No other Sensitive path touched.
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism, `panic`/`log.Fatal`, `time.Now()`/`time.Sleep()`, or newly added single-use closures across all added production lines).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 23 (`backtest`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `52108294732`; `backendanswers -check` 23/23 green on `cb53fb2b`). Ready to proceed to Wave 24 (`strategybot`).

## Wave 24 — implementer

- **Date:** 2026-12-27
- **Range:** `5822a745..667586a5`, the first included: 13 commits, then this document.
- **What changed shape:** `strategybot`. Every orchestration in it is called `UseCase`.
- **Rows of the commit table in DESIGN that belong to this feature** were done before, nothing was left to do: M3 `9ed64b5d`, B2 `116851e0` and `ab86b937`, B3 `180a72f0`,
  B6 `430a2b22`, `dbc9b87c` and `ab86b937`, M4 `b743216b`, S1 `db60364d`, P1 `0854899e`, B4 `ae6540a8`.
- **No behaviour change was needed**, so nothing was asked of the lead.

### Commits

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `5822a745` | Tests only: the whole feature from outside, 155 cases | No production line |
| `0e540af6` | `StrategyBotAccessUseCase`: what lower features ask about a bot | The methods moved, with the same reads and the same transaction. It needs storage only, so it is built before the features, as the service was |
| `b26cf3fd` | `StrategyBotRoundDomain` and `StrategyBotWatchedSymbolRoundDomain` work a round out; `roundPlayer`, `watchedSymbolRoundPlayer`, `signalReader` and `positionSuggester` fetch what it needs | Same reads and clock reads in the same order, same log texts. See "A round" |
| `3a14575f` | `StrategyBotRoundBookingUseCase` with `RecordRound`; `StrategyBotRoundBookingDomain`; `watchedSymbolRoundWriter` | See "RecordRound" |
| `aa6ad2c5` | Service and application become `StrategyBotUseCase`; `StrategyBotRewriteDomain` | What the application read first is still read first; the checks under the lock keep their order |
| `164f727f` | `StrategyBotRunApplication` → `StrategyBotRoundUseCase` | Names only |
| `40d7029a` | A round makes its own deadline | Same parent context and same length; booking still outlives a cancelled scan |
| `0574d86e` | `StrategyBotStoredMarketDomain`: what blanks in older rows mean, out of the entity | Same defaults |
| `83be50fb` | `SuggestedPositionDomain` words the position and gives the auto order its quantity | One set of refusals instead of two equal ones; the texts are held by the golden |
| `7cfba9ea` | Name, symbols, interval, slippage tolerance and shares each check themselves | `NewStrategyBotDomain` calls them in the old order, so the first refusal is the same |
| `8969f9d4` | `ContractPlannedOpeningDomain` out of `PlanOnContractVenue` | Same calculations on the same values |
| `f2a06dea` | `domain.go` and `round_domain.go` split by duty | `declarationdiff`: 0 differ, of 10,943 names |
| `667586a5` | Three comments, `UL-MAP.md`, 「遷移狀態」 | No code |

### RecordRound

| Step | Before | Now |
|---|---|---|
| Lock the bot, compare `dueAt`, free the claim of a round that is too late | in the transaction | The same, asked through `IsDueAt` |
| The clock | read once, after that comparison | The same |
| Run state, then for each symbol in order: history, round message, auto order, halt message; then the stop message, then the claim | one function | The same order in the same transaction. `watchedSymbolRoundWriter` does one symbol |
| Whether an auto order is queued | the round has an intent, and the **locked** bot is running with auto order on | The same three conditions on the same locked row, in `AutoOrder` |
| A symbol dropped while the round ran | skipped | The same, in `WatchedSymbolBookings` |
| Return value | also the bot, which no caller read | Applied or not, and the error |

`EnableAutoOrder` and `DisableAutoOrder` are the old two halves, one after the other: key status, owned bot, rules, one write that names the key. The routes still ask for
`RequiresWebSignIn`.

### A round

The strategy and its scripts are read once, then all symbols run at the same time, and in each symbol all sources. A contract reads its newest candle first and is refused
when that is too old; a spot round reads its price last, and only for a new signal. The return to holding still has no plan, no journal link and no auto order.

### Old and new against each other

A throw-away test (not committed) uses the harness of `5822a745`: the real feature behind its routes, the scan and the questions of the lower features, with everything around it writing down what it is asked.
It ran against the old production code (that of `bf3b1ae7`) and the new.

- **60,000 random bots, 389,430 steps, 4.5 million lines of journal: no difference.** They ran in two sets of 30,000; the second also had broken conditions and missing, foreign and chart-only scripts.
- A step is a scan, a round by hand, create, rewrite, start, stop, delete, auto order on or off, a read, a refused message, a forgotten signal, or a question about a bot. State carries over from step to step.
- Random were kind, symbols, sizing, exits, leverage, direction, shares, notifications, signals, candle age, venue rules, margin tiers, funding, open positions, unsettled orders, the key and its
  markets. In about a third of the steps one storage step failed; in a quarter the bot changed between the read and the lock.
- Compared as exact text were every write, begin, commit and roll back, claim and release, queued message and auto order, time left, log line and answer, and how often the clock was read.
- They hold 16,390 queued auto orders, 79,746 queued round messages, 14,782 roll backs, 4,220 switches on and 7,743 switches off. The test runs 95.1 % of the statements of the package.
- **That it can fail:** seven faults were put in one at a time, such as an auto order that ignores the stored switch, or a stopped bot. Each was found, in 7 to 231 of 3,000 bots.
- **An eighth was not found:** a stop loss exactly at the liquidation price. No random bot met it. A separate test of 864 openings, 8 of them exactly there, shows old and new equal and finds that fault.
- **What it does not cover:** storage is a stand-in, so the SQL of claims and leases is held by the storage tests, and no repository was changed; the scripts are stand-ins.

### Characterization tests added

`TestABotReadsWritesQueuesAndAnswersTheSameWay`, 155 cases, golden `testdata/bot_journal.golden.txt` (2,340 lines). Coverage of the package went from 91.9 % to 97.5 %. It was
green on the old code, on arm64 and amd64.

### `singleuse`

Baseline 86 → 76; the target was 83. `strategybot` holds none any more. Gone, by name:

- `ContractAutoOrderIntentDomain.openQuantity`, `StrategyBot.tradingDirections`, `StrategyBotMessageDomain.positionPlanLines`, `StrategyBotMessageDomain.returnToHoldText`
- `StrategyBotRunApplication.composeRoundMessage`, `.playRound`, `.playWatchedSymbolRound`, `.readSignals`
- `skippedRound`, `suggestingRound`

**No lock-framing exception was used.**

### Production files changed by more than a rename

| File | Reason |
|---|---|
| `access_usecase.go` | New: the questions of lower features, moved out of `usecase.go` |
| `usecase.go` | Service and application in one; booking, access and the rewrite rules moved out |
| `rewrite_domain.go` | New: what a rewrite keeps, and what refuses it |
| `round_usecase.go` | Playing and claiming moved out; the deadline is made in one place |
| `round_player.go`, `watched_symbol_round_player.go`, `signal_reader.go`, `position_suggester.go` | New: the parts of the old run application |
| `round_domain.go`, `round_outcome_domain.go` | The decision of a round; the outcome part only moved |
| `round_booking_usecase.go`, `round_booking_domain.go`, `watched_symbol_round_writer.go` | New: `RecordRound` and the claims |
| `round_dto.go` | `StrategyBotRoundDecisionDto` became a Domain Model; two DTOs for values that travel together |
| `entity.go`, `watched_symbol_entity.go`, `stored_market_domain.go` | Defaults for old rows left the entity |
| `message_domain.go`, `auto_order_domain.go`, `suggested_position_domain.go` | One reading of the suggested position |
| `domain.go`, `settings_domain.go`, `capital_allocation_domain.go` | Each setting checks itself |
| `position_plan_domain.go`, `contract_domain.go` | The planned contract opening; the suggestion of a round |
| `market_domain.go`, `run_state_domain.go` | Moved out of `domain.go`; new are `ConditionLines` (from the message) and `IsDueAt` (from `RecordRound`) |
| `delivery.go` | `Deps` carries the repositories instead of the service; `Register` builds the use cases. No route or guard changed |

Outside the feature only `cmd/server/dependencies.go` (wiring) and a field name in `internal/job/strategy_bot_scan_job.go`.

### Left as they are

| Functions | Why |
|---|---|
| `NewStrategyBotDomain`, `NewStrategyBotCapitalAllocationDomainOf` | One list of checks. Its order decides which refusal is answered |
| `UpdateStrategyBot`, `ListRunRecords`, `StartStrategyBot`, `settle`, `RecordRound`, `watchedSymbolRoundPlayer.play` | A sequence of calls, most statements being the ways to stop early |
| `PlanFor`, `PlanOnContractVenue`, `ContractPlannedOpeningDomain.ToPositionPlanDto` | One calculation, or a field to a line |

### For the reviewer

1. **Please read `3a14575f` first**, `RecordRound` old against new, then `b26cf3fd` and `aa6ad2c5`.
2. How tests build the use cases changed with the constructors; no expected value did.
3. The test files were not split with the domain files.

## Wave 24 — checks

- Every one of the 13 commits passed the whole gate by itself on an arm64 Mac, checked out in a clone, one commit at a time: build, vet, lint, `singleuse`, all mocks generated again without a
  difference, all tests with `-race`, storage on a PostgreSQL (495 passed, 0 skipped) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
  This document is checked by CI.
- Unit tests and subtests passed: 9,150 before the wave, 9,306 on each commit.
- Test functions (`go test -list . ./...`): 3,289 → 3,290: 1 new, none dropped, 100 renamed with their use case.
- The tests of `strategybot` ran 20 times with `-race` on the final code, on 1, 6, 9 and 12 processors, and 1,500 random bots ran with `-race`: green.
- Built for amd64, the tests are green on the old and the new code. 1,200 random bots give the same journal on old and new, and on amd64 and arm64.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum`, `.github/` and the mocks: **no line that was there before changed.** One golden is new.
- Assertions and mock expectations: every removed line of the older tests has an equal added one once the renamed types are taken out. No expected value was edited.
- The packages `strategybot` imports are the same as before.
- `go-trading-mcp` (`c45ff0f`): `backendanswers -check` on `667586a5`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 86 → 76. The one agreed exception is still `cmd/server.registerFeatures`.

## Wave 24 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `bf3b1ae7..d4c35348` (14 commits total; working tree clean before this report)
  - **Wave 24 (`strategybot`):** `5822a745..667586a5` (13 commits, 58 files changed, +6,672 / -2,693)
  - **Docs:** `d4c35348` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +126)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52114188144`, head `d4c35348`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `singleuse` baseline 146 on `main` → 76 here; mocks in sync; script memory-cap proofs ran on `./internal/infrastructure/yaegi/...` with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 495`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every changed production line in `internal/strategybot/` (comparing `bf3b1ae7` `usecase.go`, `round_usecase.go`, `domain.go`, `position_plan_domain.go`, `entity.go`, `watched_symbol_entity.go`, `message_domain.go`, `auto_order_domain.go`, `delivery.go`, and `watched_symbol_domain.go` against `round_booking_usecase.go`, `round_booking_domain.go`, `watched_symbol_round_writer.go`, `round_usecase.go`, `round_player.go`, `watched_symbol_round_player.go`, `signal_reader.go`, `position_suggester.go`, `round_domain.go`, `round_outcome_domain.go`, `round_dto.go`, `usecase.go`, `access_usecase.go`, `rewrite_domain.go`, `run_state_domain.go`, `entity.go`, `watched_symbol_entity.go`, `stored_market_domain.go`, `suggested_position_domain.go`, `auto_order_domain.go`, `message_domain.go`, `domain.go`, `settings_domain.go`, `capital_allocation_domain.go`, `market_domain.go`, `contract_domain.go`, `position_plan_domain.go`, and `delivery.go`), `cmd/server/dependencies.go`, and `internal/job/strategy_bot_scan_job.go`; plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Wave 24, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (76), `go run ./tools/declarationdiff 8969f9d4 f2a06dea` (`0 differ, of 10943 names`), `go test -race -count=20 ./internal/strategybot/...` (`10.205s`, all green), `go test -race -count=1 ./cmd/server/...` (`67.110s`), `./internal/job/...`, `./internal/autoorder/...`, `./internal/pendingmessage/...`, `./internal/strategyscript/...`, `./internal/tradingstrategy/...`, and `./internal/assistant/...` (all green), independent reproduction of the 155 characterization cases (`TestABotReadsWritesQueuesAndAnswersTheSameWay`) on `bf3b1ae7` production code (`5822a745` archived to scratch) and `667586a5` on both `arm64` and `GOARCH=amd64` (155/155 green in all four runs), independent execution of `go-trading-mcp` (`c45ff0f`) `tools/backendanswers -commit 667586a5 -check` against Docker (23/23 byte-equal to `4065d8e4`), exact whole-repo `func (Test|Benchmark)` audit (`3,313 → 3,314`, `go test -list` = `3,285`: 1 new top-level characterization test, 100 renamed with their use case, 0 dropped), normalized assertion/expectation audit across all modified existing `*_test.go` files (0 expected values edited), zero-diff check on existing goldens/`testdata/`/`test/`/`postman/`/`go.mod`/`go.sum`/`.github/`/`repository.go`/`repository_mock.go`, `go list` import graph for `internal/strategybot`, stale `StrategyBotService`/`StrategyBotApplication`/`StrategyBotRunApplication` grep (0 hits), policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines (0 hits), and commit identity/hygiene check across all 14 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and mock regeneration parity were verified via PR #138 CI (`52114188144`).

### Behaviour-equivalence audit (old vs new code side by side)

| Area | Commit(s) | Verification |
|---|---|---|
| **`RecordRound` & `StrategyBotRoundBookingUseCase`** (`round_booking_usecase.go`, `round_booking_domain.go`, `watched_symbol_round_writer.go`, `run_state_domain.go`) | `3a14575f` | **Equivalent — read line-by-line beside `bf3b1ae7:internal/strategybot/usecase.go`.** `RecordRound` runs inside `transactionRepository.Atomically`, takes the row lock via `strategyBotRepository.FindOneLocked(transactionContext, id)`, and checks `NewStrategyBotRunStateDomain(storedBot).IsDueAt(dueAt)` (`NextRunAt.UTC().Equal(dueAt.UTC())`); when the bot moved on, it calls `ReleaseRoundClaim(transactionContext, id, claimant)` and returns `(false, transactionError)` without touching anything else. Otherwise `bookingUseCase.now()` is read once at the exact same moment after the `dueAt` check, `NewStrategyBotRoundOutcomeDomain(outcomeDto).ApplyTo(...)` computes `(endedBot, botHaltReason)`, and `UpdateRunState(transactionContext, booking.EndedBot())` writes first. `WatchedSymbolBookings()` iterates `outcomeDto.WatchedSymbolOutcomes` in order, skipping any symbol dropped from the locked `storedBot`. For each remaining symbol, `watchedSymbolRoundWriter.write` executes in exact order inside the same transaction: (1) `strategyBotRunRecordRepository.Append` (all 8 `StrategyBotRunRecordWriteDto` fields identical), (2) `pendingMessageRepository.Enqueue` when `HasMessage` (same `RoundMessageDto`, `RunNumber`, `Text`, `TriggerInterval`, `ranAt`), (3) `contractAutoOrderRepository.Enqueue` strictly on the **locked** row when `HasAutoOrderIntent && storedBot.AutoOrderEnabled && NewStrategyBotRunStateDomain(storedBot).IsRunning()` (same `ToAutoOrderBotVo(symbol)`, `dueAt`, `runNumber`, `AutoOrderIntent`, `ranAt`), and (4) `pendingMessageRepository.Enqueue` for watched-symbol halt notice when `HaltsTheWatchedSymbol() && botHaltReason == StrategyBotHaltNone && IsRunning()`. After the symbol loop, `StoppedMessage()` queues the bot halt notice iff `botHaltReason != StrategyBotHaltNone`, sets `applied = true`, and calls `ReleaseRoundClaim(transactionContext, id, claimant)`. Any midway failure returns the error, rolls back the whole transaction (nothing stays written), returns `(false, transactionError)`, and `runOneRound` logs the exact same texts (`"strategy bot %d: could not record its round: %v"`, `"strategy bot %d: could not free its claim: %v"`) and calls `ReleaseStrategyBotClaim` under `context.WithTimeout(context.WithoutCancel(executionContext), 15s)`. `ClaimDueStrategyBots`, `ClaimStrategyBot` (with `StrategyBotAlreadyRunningARound()`), and `ReleaseStrategyBotClaim` match `bf3b1ae7` line for line with identical clock readings. |
| **Round playing, signals, position suggestion & deadline** (`round_usecase.go`, `round_player.go`, `watched_symbol_round_player.go`, `signal_reader.go`, `position_suggester.go`, `round_domain.go`, `round_outcome_domain.go`, `round_dto.go`) | `b26cf3fd`, `164f727f`, `40d7029a` | **Equivalent.** `RunDueRounds` claims due bots with `roundClaimDuration()` (`roundTimeout + 15s`), logs the exact full-batch message, runs each bot concurrently in `waitGroup.Go`, and returns `len(dueBots), nil`. `runOneRound` creates `roundContext` with `NewStrategyBotRoundDomain(botDto).Deadline(roundUseCase.roundTimeout)` (shorter of positive `TriggerIntervalMinutes` and `roundTimeout`) and books with `context.WithoutCancel(executionContext)` + `15s` timeout. `roundPlayer.play` selects `WatchedSymbolRounds()` identically, reads `GetTradingStrategy` and each `ResolveOwnedCalculationScript` once in order (logging `"strategy bot %d: round could not read its rules: %v"` and classifying failures via `StrategyBotRoundFailureDomain`), and plays symbols concurrently into indexed slots. `watchedSymbolRoundPlayer.play` checks contract `GetLatestKCandleContract` + `RequireCurrentMarket(reference, player.now())` (same 5-minute staleness allowance and clock moment) before `signalReader.read` (reads `reader.now()` once, runs sources concurrently on `[endTime-1m, endTime]`, returns first error in source order), evaluates `round.Decide` (`buyCondition` then `sellCondition`), handles non-sending / return-to-hold conclusions with identical log lines (`round.Subject()` = `"strategy bot %d on %s"`), reads spot `GetLatestKCandle` only on a new signal, invokes `positionSuggester.suggest` (`StrategyBotPositionSuggestionDomain` + venue reads only when `NeedsVenue()`, clearing tiers on error, ending in `journalLinkOfferer.OfferJournalLink`), and builds `ToSuggestingOutcomeDto` (preserving `HasMessage`, `PositionPlan`, `AutoOrderIntent`, and `JournalLinkIdentifier`/`ReferencePrice`). |
| **`StrategyBotUseCase`, `StrategyBotAccessUseCase`, `StrategyBotRewriteDomain`, guards & clocks** (`usecase.go`, `access_usecase.go`, `rewrite_domain.go`, `delivery.go`, `job/strategy_bot_scan_job.go`) | `0e540af6`, `aa6ad2c5`, `667586a5` | **Equivalent.** `EnableAutoOrder` reads `GetTradingKeyStatus` → `findOwnedBot` → `RequireEnableable` → idempotent `IsEnabled()` → atomic `EnableAutoOrder(ctx, id, storedBot.OwnerID, ConfiguredAt)`; `DisableAutoOrder` remains the emergency brake checking ownership only. `StartStrategyBot` preserves `GetDeliverySetting` → `findOwnedBot` → idempotent `IsRunning()` → `CountRunningByOwner` → `RequireStartable` → `runState.Start(botUseCase.now())` → `UpdateRunState` → `announce`. `StopStrategyBot` reads `runState.IsRunning()` before `UpdateRunState`, clears `HaltReason`, and announces only when it transitioned from running. `UpdateStrategyBot` preserves `readFollowedTradingStrategy` → `findOwnedBot` → `StrategyBotRewriteDomain.Retaining` → `settle` → `Atomically(FindOneLocked → RequireAllowing [RequireEditable + AutoOrderEnabled direction guard] → WatchedSymbolRewrites [all symbols on direction change, then dropped symbols, each checking ExistsUnsettled + RequireFlatForDirectionChange/RequireRemovable] → Save)`. `DeleteStrategyBot`, `ListStrategyBots`, `GetStrategyBot`, `ListRunRecords`, and `StrategyBotAccessUseCase` (`ReadReferencesTo`, `ReadReferencesToStrategyScript`, `ReadAutoOrderBot`, `HaltForRefusedMessage` under `Atomically` + `FindOneLocked`, `ForgetSentSignal`) are line-by-line identical. All 11 routes keep their exact paths, order, and guards (`RequiresSignIn` on 9 routes; `RequiresWebSignIn` on `POST`/`DELETE /strategy-bots/:id/auto-order`). All 6 clock call sites fire at the exact same moments as `bf3b1ae7`. |
| **Rules moved out of entity, settings, suggested position & liquidation edge** (`entity.go`, `watched_symbol_entity.go`, `stored_market_domain.go`, `suggested_position_domain.go`, `message_domain.go`, `auto_order_domain.go`, `domain.go`, `settings_domain.go`, `capital_allocation_domain.go`, `market_domain.go`, `contract_domain.go`, `position_plan_domain.go`) | `0574d86e`, `83be50fb`, `7cfba9ea`, `8969f9d4`, `f2a06dea` | **Equivalent.** `StrategyBotStoredMarketDomain` moves legacy blank `MarketDataKind` → `"kCandle"` and contract blank `ContractTradingMode` → `"longShort"` defaults, `TradingDirections()` (`nil` for spot), and contract-only `AutoOrderPosition` DTO visibility out of `StrategyBot`/`StrategyBotWatchedSymbol` with zero schema/tag changes. `SuggestedPositionDomain` unifies message wording (`SizeLines`, `ExitLines`, `FundingLines`, `WarningLines`, `IsOpenable`) and `OpenQuantity()` refusal texts byte-for-byte. `NewStrategyBotDomain` invokes `StrategyBotNameDomain`, `StrategyBotSymbolsDomain`, `MarketDataKindDomain`, `StrategyBotTriggerIntervalDomain`, `PositionPlanDomain`, `StrategyBotCapitalAllocationDomain`, `TradingStrategyID`, `Leverage`, `StrategyBotEntrySlippageToleranceDomain`, `StrategyBotTradingDirectionDomain`, and `StrategyBotNotificationDomainSettling` in the exact prior order with identical thresholds and error texts. `ContractPlannedOpeningDomain` (`contract_domain.go:118-197`) preserves `CannotBeLiquidated()`, `ToPositionPlanDto()`, and `LiquidatesBefore(stopLossPrice)` identically: strict `LessThan` (long) / `GreaterThan` (short) against unrounded `contractPosition.LiquidationPrice()`, so a stop loss **exactly at** the liquidation price still evaluates `LiquidatesBeforeStop = false` (stop fires first); `PlanFor`'s rough `stopLoss * leverage >= 100` rule is unchanged. `declarationdiff 8969f9d4 f2a06dea` confirmed `0 differ, of 10943 names` on the domain file split. |
| **Composition root (`cmd/server/dependencies.go`, Sensitive) & `strategybot.Register`** | `0e540af6`, `3a14575f`, `aa6ad2c5`, `164f727f` | **Equivalent.** Verified every dependency passed to `StrategyBotAccessUseCase`, `StrategyBotRoundBookingUseCase`, `StrategyBotRoundUseCase`, and `StrategyBotUseCase` matches the exact repository, proxy, use case, and `currentTime` instances previously passed to `StrategyBotService`, `StrategyBotApplication`, and `StrategyBotRunApplication`. `strategyBotAccessUseCase` is constructed once before features (`dependencies.go:306`) and shared by `tradingStrategyUseCase`, `pendingMessageUseCase`, `strategyscript.Register`, `contractAutoOrderUseCase`, and `strategybot.Register`. `feature.Rounds` (`*StrategyBotRoundUseCase`) remains the single shared instance used by both `POST /strategy-bots/:id/runs` and `StrategyBotScanJob`. Nothing was double-built where it was shared (`TestRoutesAndBackgroundJobsShareWhatMustExistOnce` passed). |

### Independent verification of invariants

1. **Characterization tests (155 new cases, 1 new golden), zero dropped, zero edited expected values (`5822a745`):**
   - Verified `5822a745` is strictly test-only (0 production lines changed), adding `bot_journal_test.go`, `feature_test.go`, and the new golden `internal/strategybot/testdata/bot_journal.golden.txt` (2,340 lines, never modified after `5822a745`). Subsequent commits only updated constructor wiring in `bot_journal_test.go:opensTheFeature()`; `feature_test.go` and the golden were never touched again.
   - Independently reproduced `TestABotReadsWritesQueuesAndAnswersTheSameWay` against `bf3b1ae7` production code (`5822a745` extracted to scratch) and against `667586a5` on both architectures: **155/155 PASS** on `bf3b1ae7` (`arm64`), **155/155 PASS** on `bf3b1ae7` (`GOARCH=amd64`), **155/155 PASS** on `667586a5` (`arm64`), and **155/155 PASS** on `667586a5` (`GOARCH=amd64`).
   - Whole-repo `func (Test|Benchmark)` audit across `bf3b1ae7..667586a5`: **3,313 → 3,314** (`go test -list . ./cmd/... ./internal/...` = **3,285**): 1 new top-level `TestABotReadsWritesQueuesAndAnswersTheSameWay`, 100 renamed cleanly with their use case, **0 dropped**.
   - Normalized assertion/expectation multiset diff across all modified existing `*_test.go` files confirmed **0 edited expected values** (0 unmatched minus, 0 unmatched plus).
   - Local `go test -race -count=20 ./internal/strategybot/...` passed in `10.205s` with 0 race findings; `-race` on `cmd/server`, `job`, `autoorder`, `pendingmessage`, `strategyscript`, `tradingstrategy`, and `assistant` all passed.
2. **`singleuse` baseline (`86 → 76`, target `83`), closures, mocks & imports:**
   - All 10 removed entries match the implementer's list by name (`ContractAutoOrderIntentDomain.openQuantity`, `StrategyBot.tradingDirections`, `StrategyBotMessageDomain.{positionPlanLines,returnToHoldText}`, `StrategyBotRunApplication.{composeRoundMessage,playRound,playWatchedSymbolRound,readSignals}`, `skippedRound`, `suggestingRound`); **0 entries remain** in `internal/strategybot`.
   - Zero local closures (`:= func(`) added in production code to disguise single-use helpers; **0 lock-framing exceptions** added (`cmd/server.registerFeatures` remains the sole non-baseline entry).
   - `internal/strategybot/repository.go` and `repository_mock.go` untouched; mocks verified in sync by CI `52114188144`; `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm clean level-8 imports; stale `StrategyBotService`/`StrategyBotApplication`/`StrategyBotRunApplication` grep returned 0 hits.
3. **Goldens, frozen paths, `backendanswers -check`, CI & commit hygiene:**
   - Zero lines changed in any pre-existing `*.golden*`, `*/testdata/*`, `test/`, `postman/`, `go.mod`, `go.sum`, `.github/`, or `repository_mock.go`.
   - Independently ran `go run ./tools/backendanswers -commit 667586a5 -check` from `go-trading-mcp` (`c45ff0f`) against Docker: **all 23/23 recorded answers equal `4065d8e4` byte-for-byte** (including `strategy_bot.json` and `strategy_bot_runs.json`).
   - CI run `52114188144` on `d4c35348` passed `lint`, `unit`, `storage` (495 storage + 21 acceptance, 0 skipped), and `vulnerabilities`.
   - All 14 commits (`5822a745..d4c35348`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `d4c35348` modifies `REVIEW-REPORT.md` only; `REVIEW-REPORT.md` lists functions over five outermost statements with justifications per `DESIGN.md`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths touched:** `internal/strategybot/**` (every changed production line audited side-by-side against `bf3b1ae7`, including `RecordRound` locked-row auto-order queueing, `EnableAutoOrder`/`DisableAutoOrder`, `RequiresWebSignIn` route guards, and liquidation/stop-loss edge) and `cmd/server/dependencies.go` (all shared and wired instances verified verbatim). No other Sensitive paths touched.
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism, `panic`/`log.Fatal`, `time.Now()`/`time.Sleep()`, or hidden closures across all added production lines).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 24 (`strategybot`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `52114188144`; `backendanswers -check` 23/23 green on `667586a5`). Ready to proceed to Wave 25 (`tradejournal`).

## Wave 25 — implementer

- **Date:** 2026-12-27
- **Range:** `d3a75b4a..69fb3c20`, the first included: 13 commits.
- **What changed shape:** `tradejournal`. Every orchestration in it is called `UseCase`.
- **Rows of the commit table in DESIGN that belong to this feature:** B5 was done before (`66b581cf`); nothing was left to do.
- **No behaviour change was needed**, so nothing was asked of the lead.

### Commits

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `d3a75b4a` | Tests only: both journals from outside, through their routes | No production line |
| `7ada4c3c` | Plan, note, source and review have one shape for spot and contract (`TradePlanDto`, `TradeNoteDto`, `TradeSourceDto`, `TradeReviewDto` and their written forms) | Same JSON keys in the same order; the golden holds the bodies |
| `78388f08` | `TradeTagsDomain` replaces and sorts a trade's tags | Same order of ids, same refusals |
| `d1684bf8` | `TradeRulesDomain` and `TradeFillsDomain`: the rules on fills, plans, notes and reviews | Checks run in the old order. The words that differ between the journals are in `TradeRulesWordingVo` |
| `01d709a9` | `TradeOutcomeDomain`, `ContractTradeLiquidationDomain`: profit, R, excursion, slippage | Every decimal and float operation is in the old order |
| `e081bf27` | `TradeResultsDomain`, `TradeDistributionDomain` and the tallies: the statistics | Sums still run over the trades in the old order |
| `7eb22ea3` | The entity becomes a domain model through `record.ToDomain()`; `HoldingEnd(now)`; one `TradeStatusVo` | The stored status texts are the same three |
| `e176feb4` | `TradeListQueryDomain`, `FollowedStrategyUseCase` | Same refusals, same reads |
| `34ea12dd` | Reading what the market said is apart from keeping trades | Same reads in the same order |
| `41733fa6` | One object per journal works out a new trade; storing it stays in the use case | Same reads, then the same write |
| `2fcc00d6` | Service and application become `UseCase` | Names only |
| `e7102edc` | Long domain files split by duty | `declarationdiff`: 0 differ, of 11,025 names |
| `69fb3c20` | `UL-MAP.md`, 「遷移狀態」 | No code |

### Old and new against each other

A throw-away test (not committed) fills journals with random trades and writes down every outcome and statistic as exact text. It ran on the old production code (`d3a75b4a`) and on the new.

| Run | Books | Lines compared | Result |
|---|---|---|---|
| arm64 | 20,000 | 855,371 | no difference |
| amd64 | 6,000 | 256,461 | no difference |
| arm64, funding settlements over the whole holding | 10,000 | 683,363 | no difference |
| amd64, the same | 2,800 | 119,491 | no difference |

- **That it can fail:** four faults were put in one at a time: another comparison at the holding window, the request for extremes left out, a name reported as found when it was not, and an average worked
  out as `total * (1/n)`. All four were seen, in each of 4 runs.
- **A fifth change was not seen:** `!Before` in place of `After` for a settlement exactly at the end of the holding. The answer is the same for both.
- **What it does not cover:** storage is a stand-in. The repositories changed only in the name of a type.

### Characterization tests added

`TestTheJournalsReadWriteAndAnswerTheSameWay`, golden `testdata/journal_feature.golden.txt`. Coverage of the package is 97.0 %. Not reached: the message for an open trade without an id, answers for an empty
ledger that cannot be stored, and `TableName`. Other tests hold the link to the journal.

### `singleuse`

Baseline 76 → 75; the target was 82. `tradejournal` holds none any more. Gone: `SpotTradeJournalService.holdingEndOf`. **No lock-framing exception was used.**

### Left as they are

| Functions | Why |
|---|---|
| The constructors that open a trade, `Open` | One list of checks. Its order decides which refusal is answered |
| `ToDto` of the entities | A field to a line |
| `CompareWithBacktest` and `Compose` for spot and contract | They look alike but call different replays with different figures |
| The check of a plan against the direction | Spot has no direction; one shared form would need a flag |

### For the reviewer

1. **Please read `01d709a9` and `e081bf27` first**: the numbers.
2. Seen and left alone: an open contract trade with leverage 0 divides by zero. The API refuses to store one.
3. `cmd/server/dependencies.go` (Sensitive) changes in names only.

## Wave 26 — implementer

- **Date:** 2026-12-27
- **Range:** `a42105fe..49636d0a`, the first included: 17 commits, then this document.
- **What changed shape:** `job`, `config`, `assistant`, `cmd/server`, `cmd/migrate`; one method was added to `replica`. The suffix migration is finished: no `Service` or `Application` type is left.
- **`internal/infrastructure/claude` was not touched**, so prompts, limits and the handling of the key are as they were.
- **No behaviour change was needed**, so nothing was asked of the lead.

### Commits

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `a42105fe` | Tests only: when all 18 jobs run, stop and log | No production line |
| `64b44189` | Four jobs with a loop of their own run on `repeatingRound`; `kCandleIngestionRound` is shared by spot and contract | See "Jobs" |
| `def830ec` | `newRepeatingRoundOnDuty` asks about the duty for 8 jobs; `workerRound` lets go of running work for 2 | See "Jobs" |
| `5bc563dc` | Tests only: what every environment variable does | No production line |
| `7bbd0acd` | `application_config.go` split; every part of the settings reads itself | See "Settings" |
| `0a61940f` | Tests only: every assistant tool, conversation and decision, through the routes | No production line |
| `623d7858` | One decode and one way to write an answer for all tools | See "Assistant tools" |
| `ba6346d9` | `AssistantCandleStretchDomain`; the arguments turn themselves into a request | Same checks in the same order |
| `3ebe7acb` | `OwnedConversationUseCase`, `assistantCapabilities`; `assistantAnswerWriter` holds the loop | Same reads, writes, log lines and limits; the golden holds what the assistant is sent |
| `dc4d01ad` | One table maps refusals to statuses for both handlers | Same statuses and bodies |
| `1904d390` | Service and application become `UseCase` | Names only |
| `5e288b5a` | Tests only: the order everything starts and stops in | No production line |
| `62842f0f` | `InterruptedWorkDto.Counts()` | Same log lines in the same order |
| `0f3eabae` | `servedProgram` and `backgroundWork`; `backgroundJobs` belongs to the registered features | `5e288b5a` holds the order of start and shutdown |
| `66fba98b` | `cmd/migrate` reports registered symbols in one place | Old and new program against two fresh databases, run twice: same output |
| `35a10b60` | The assistant's long files split by duty | `declarationdiff`: 0 differ, of 11,086 names |
| `49636d0a` | `UL-MAP.md`, README, rules: the suffix row of 「遷移狀態」 is gone | No code |

### Jobs

Every job runs a round at once on start, never two at a time, and looks again at "stop" and at the done context before a round. `Stop` lets a running round finish. The first interval counts from the **end** of
the first round, except for the bot scan, where it always counted from the **start**; `newRepeatingRoundFromStart` keeps that.

| Job | Loop before | Loop now | Asks about the duty | Finished |
|---|---|---|---|---|
| `KCandleIngestionJob` | its own | `repeatingRound` | each round; off duty it remembers to backfill | round ended |
| `ContractKCandleIngestionJob` | its own | `repeatingRound` | the same | round ended |
| `LiveFollowRosterJob` | its own | `repeatingRound`, at the shorter of the two intervals as before | each round; off duty it relays | round ended |
| `StrategyBotScanJob` | its own, counted from the start | `newRepeatingRoundFromStart` | no | round ended |
| `KCandleSummaryJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | each round, skips off duty | round ended |
| `ContractFundingRateIngestionJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `ContractPositionStatisticIngestionJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `ContractMaintenanceMarginTierRefreshJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `ContractTradingSpecificationRefreshJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `BacktestRunRetentionJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `SymbolScreeningRetentionJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `InterruptedWorkSweepJob` | `repeatingRound` | `newRepeatingRoundOnDuty` | the same | round ended |
| `BacktestRunWorkerJob` | `repeatingRound` and a goroutine | `workerRound` | no | round ended, then `StopRunners` returned |
| `SymbolScreeningRunWorkerJob` | `repeatingRound` and a goroutine | `workerRound` | each round; off duty it stops the runner | round ended, then `StopRunner` returned |
| `ContractAutoOrderExecutionJob`, `PendingMessageDispatchJob`, `JobLeadershipLeaseJob`, `ReplicaHeartbeatJob` | `repeatingRound` | unchanged | no | round ended |

The proof is `TestEveryJobKeepsItsSchedule`: every job on a clock of its own (`testing/synctest`) through 11 kinds of day: quick and slow rounds, a long first or second round, a stop in the middle of a round, a done context,
failures, and the duty won and lost. The golden was written on the old loops and did not change.

### Settings

- `TestEverySettingIsReadAsWrittenDown`: 153 variables with 25 values each, and 10 combinations that contradict each other. The golden (5,674 lines) holds the settings and every refusal in its order.
- Throw-away: 20,000 random environments on old and new gave the same 164,526,723 bytes. A `<` changed to `<=` was seen.

### Assistant tools

`decodedArguments` reads what a tool is sent; `strictlyDecodedArguments` also refuses unknown fields and trailing text. Only the two rewrites did that before, and only they do it now. The names of the argument structs are
shown in error texts, so none was renamed.

A throw-away test sent random text to the real feature behind its routes, on the old production code (`0a61940f`) and on the new (`49636d0a`):

- **200,000 tool calls and 20,000 decisions on a proposed rewrite, 466,148 lines: no difference.** All 16 tools; the text is a good one with pieces cut out, added, doubled or replaced.
- In a sample of 2,000 calls, 984 were refused as not legal JSON, 116 named an unknown field, 86 a moment that cannot be read, 35 had text after the end, and 571 were answered.
- **That it can fail:** six faults were put in one at a time, and all were seen: trailing text accepted, unknown fields accepted, type names not kept, one candle too few, an end time read when none was given,
  and another status for a proposal that was already decided.

### Characterization tests added

| Test | Golden | Coverage of the package |
|---|---|---|
| `TestEveryJobKeepsItsSchedule` | `job/testdata/job_schedule.golden.txt` | all 18 jobs |
| `TestEverySettingIsReadAsWrittenDown` | `config/tests/testdata/every_setting.golden.txt` | 97.4 % |
| `TestTheAssistantFeatureAsWrittenDown` | `assistant/testdata/assistant_feature.golden.txt` | 97.6 % |
| `TestServeStartsAndStopsEverythingInOrder` | in the test | start, shutdown, and a server that cannot listen |

Each was green on the old code first.

### `singleuse`

Baseline 75 → 50; the target was 50. Gone, by name:

- `cmd/server`: `backgroundJobsFor`, `jobLeadershipUseCaseFor`, `releaseLeadership`, `serve`
- `internal/assistant`: `AssistantConversationHandler.readID`, `AssistantConversationService.{recentMessagesOf, runAssistantQueries, runAssistantQuery, start}`, `AssistantPendingRevisionHandler.respondWithError`,
  `IndicatorCalculationAssistantQuery.requestFor`, `mostRecentClosedTrades`
- `internal/config`: `boolWithDefault`, `hostnameOrRandomName`, `loadAsWritten`, `loadTaiwanStockConfig`, `marketRules`, `nonNegativeIntWithDefault`, `nonNegativeSecondsWithDefault`, `timeZoneWithDefault`
- `internal/job`: `ContractKCandleIngestionJob.run`, `KCandleIngestionJob.run`, `LiveFollowRosterJob.run`, `StrategyBotScanJob.run`, `repeatingRound.run`

**No lock-framing exception was used.** The 3 entries of `internal/infrastructure/claude` belong to wave 27.

### Left as they are

| What | Why |
|---|---|
| `NewAssistantConversationUseCase` with 9 parameters | Injected dependencies and settings, which do not count |
| `ConfirmPendingRevision` | A sequence of checks. Their order decides the refusal |
| `RecordCreatedSubject` beside `RecordCreation` | One returns the error, the other logs it; a test asserts each |
| Argument structs that look alike (parameter values; the two candle tools) | Their names appear in error texts |
| `main` | Setup, one thing after the other |
| `internal/config/tests` | An older folder; moving it belongs to the test waves |

### For the reviewer

1. **Please read `64b44189`, `623d7858` and `0f3eabae` first.**
2. Sensitive: in `cmd/server/dependencies.go` `registerFeatures` now builds the job leadership itself and hands it back; before, `main` built it. It is still one object, built from the same repository, name and settings.
   The other changes there are names.
3. Four tests in `cmd/server` were renamed with the function they call, and one gets the leadership from `registerFeatures`. Their expectations are the same.

## Waves 25 and 26 — checks

- **The whole gate, one commit at a time,** in a clone on an arm64 Mac: the 24 commits `d3a75b4a..1904d390` and the last one, `49636d0a`. That is build, vet, lint, `singleuse`, all mocks generated again without a
  difference, all tests with `-race`, storage on a PostgreSQL (495 passed, 0 skipped) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- **A shorter gate, as the parallel phase allows,** for the five commits between them (`5e288b5a`, `62842f0f`, `0f3eabae`, `66fba98b`, `35a10b60`): build, vet, `singleuse`, and the tests with `-race` of the packages each one
  touches. `cmd/migrate` has no tests; see the comparison of the two programs above.
- **One red run, not caused by the code:** the first full gate of `5e288b5a` failed twice. Lint refused to start beside the lint of another agent. Five migration tests met PostgreSQL's limit of 1,600 columns, because the same
  database had been used for every run and its tables keep the place of each dropped column. From then on every gate got new databases; storage passed on `49636d0a`.
- Unit tests and subtests passed: 9,233 before the waves, 9,376 after wave 25, 9,580 after wave 26.
- Test functions (`go test -list . ./...`): 3,290 → 3,295: 5 new, none dropped, 45 renamed with what they test.
- The tests of `tradejournal`, `assistant`, `job` and `cmd/server` ran 5 times with `-race` on the final code: green. Built for amd64, those of the same packages and of `config` are green.
- Goldens, `testdata/`, `test/`, `postman/`, `go.mod`, `go.sum` and `.github/`: **no line that was there before changed.** Four goldens are new. In the mocks one comment changed, the command that made
  `tradejournal/repository_mock.go`.
- Assertions and mock expectations: every removed line of the older tests has an equal added one once the renamed types are taken out. No expected value was edited.
- Imports: `tradejournal` also imports `maps`, `assistant` also `slices`. No package of ours was added anywhere.
- `go-trading-mcp` (`c45ff0f`): `backendanswers -check` on `49636d0a`: all 23 answers equal the recorded ones.
- `singleuse` baseline: 76 → 75 → 50. The one agreed exception is still `cmd/server.registerFeatures`.

## Wave 30 — implementer

- **Date:** 2026-12-27
- **Range:** `79a7e9d8..fd309522`, the first included: 7 commits, then this document.
- **What changed:** mocks are written by mockery (testify) for `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey` and `replica`.
  The other features keep mockgen until their wave.
- **No production line changed** apart from the `go:generate` line of six `repository.go`. No assertion, expected value or test name changed.

### Tooling (`79a7e9d8`)

| Part | Now |
|---|---|
| `.mockery.yml` | mockery v3.9.2, `template: testify`, `repository_mock.go`, `MockXxx`. All 25 packages are listed with `all: false`; converting one turns it to `true`, so agents do not edit the same lines, and mockery does not refuse an empty list |
| `make mock` | Deletes the generated mocks of **both** kinds, runs `go generate`, then mockery |
| CI | Runs `make mock` and compares the whole tree, so there is one recipe |
| `go.mod` | `objx` (indirect), which `testify/mock` needs. mockery runs by `go run` and is not in `go.mod` |
| Documents | The testing rule, `README.md` and `.sdd/REVIEW.md` name both kinds. The full text and the sample in the testing rule stay for wave 35 |

`repository_mock.go` is not a test file, so the server links testify now, as it linked gomock before: 52.65 MB → 52.92 MB.

### Features

| Commit | Feature | `EXPECT()` before | after |
|---|---|---:|---:|
| `e37fdc89` | `requestadmission` | 7 | 7 |
| `1a868411` | `user` | 293 | 293 |
| `8422d064` | `connectorauthorization` | 127 | 127 |
| `85669528` | `telegramdelivery` | 44 | 44 |
| `c4e440e5` | `binancetradingkey` | 26 | 26 |
| `fd309522` | `replica` | 46 | 46 |

- In the first five, `Once`, `Times(n)` and `Maybe` together are exactly as many as `EXPECT()`: no expectation is left without a count.
- `replica`: 18 of the 46 are its own mocks and are converted. The other 28 are mocks of `assistant`, `kcandle`, `contractkcandle`, `backtest` and `symbolscreening`
  in `interrupted_work_usecase_test.go`; they change with those features, so gomock is still imported there.
- **Lines in other packages:** a test that builds a mock of these features stops compiling when the mock changes kind. As agreed with the lead, the same commit changes only
  those lines: `testsupport/signed_in.go`, `infrastructure/security`, `tradejournal`, `job`, `strategybot`, `pendingmessage`, `autoorder` and `cmd/server`.
- The conversion was done by a type-aware script (not committed) that stops at what it does not know. Two places were done by hand: a controller handed on as a parameter in
  `tradejournal/journal_feature_test.go`, and `.After(firstRenewal)`, now `.NotBefore(firstRenewal)`, in `job/job_leadership_lease_job_test.go`.

### Proof that a wrong call still fails

Faults were put in one at a time with `go test -overlay`; nothing was committed.

| Feature | One call dropped | One call added | Two calls swapped |
|---|---|---|---|
| `requestadmission` | the token is never read: 4 tests fail | a second token is read: 3 | no order is expected, before or now |
| `user` | a renewal does not look the user up: 3 | sign-in reads the user twice: 5 | each of the three `InOrder`: 1 each |
| `connectorauthorization` | a denial is not stored: 2 | a client is saved twice: 2 | no order is expected, before or now |
| `telegramdelivery` | a removal is not stored: 2 | a message is sent twice: 2 | no order is expected, before or now |
| `binancetradingkey` | a removal is not stored: 2 | a key is verified twice: 2 | no order is expected, before or now |
| `replica` | the duty is not given back: 1 | the duty is taken twice: 6 | losing the duty before gaining it: 1 (in `job`) |

- The swaps were made in the expectations of the tests; the drops and additions in production code.
- **A first try at the `replica` swap was not caught**, because the call that had to come first was `Maybe()`. An optional call holds nothing back in testify, nor did `AnyTimes()` in
  gomock. With a required call it fails. The converted test has the required call first.
- All expectations of `requestadmission` were `AnyTimes()`, so its dropped call is caught by the assertions, not by the mock.

### Checks

Run on `fd309522`, rebased onto `21c40670`:

| Check | Result |
|---|---|
| `go build`, `go vet` (also with the tags `acceptance` and `livecheck`), `golangci-lint`, `singleuse` | clean |
| `make mock` | no difference |
| `go test -race ./...` | 44 packages pass, no race |
| Storage, on its own PostgreSQL | 495 pass, 0 skipped |
| Acceptance | 20 pass; `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` skips on macOS and runs in CI |
| Tests listed by `go test -list` | 3,295 before and after |
| `govulncheck` | nothing found (before the rebase, which changed only this document) |

## Wave 32 — implementer

- **Date:** 2026-12-27
- **Range:** `96893010..81a4dcc1`, the first included: 5 commits, then this document.
- **What changed:** mocks are written by mockery (testify) for `strategyscript`, `indicator`, `tradingstrategy`, `symbolscreening` and `backtest`.
- **No production line changed** apart from the `go:generate` line of five `repository.go`. No test was dropped or renamed and no expected value changed.

### Features

| Commit | Feature | `EXPECT()` before | after | `Times(0)` removed | Tests before and after |
|---|---|---:|---:|---:|---:|
| `96893010` | `strategyscript` | 139 | 138 | 1 | 122 |
| `7139521e` | `indicator` | 192 | 192 | 0 | 123 |
| `c9698ead` | `tradingstrategy` | 82 | 81 | 1 | 69 |
| `521062ea` | `symbolscreening` | 232 | 231 | 1 | 70 |
| `81a4dcc1` | `backtest` | 307 | 300 | 7 | 351 |

- Counted are all `EXPECT()` in the folder, also those of mocks of other features. Those stay gomock until their wave, so gomock is still imported in most of these files.
- **Lines in other packages** changed only where they use these mocks: `assistant`, `job`, `replica`, `strategybot`, `tradejournal`, `testsupport/strategyscripttest`,
  `infrastructure/postgres` and `infrastructure/yaegi`. Five more `Times(0)` went there (3 in `assistant`, 2 in `tradejournal`).
- A type-aware script (not committed) did the conversion. By hand: `Times(0)`, `MaxTimes`, `MinTimes`, and helpers that were handed a controller and now get `t`.
- Two empty helpers went with their `Times(0)`: `expectNoMarketplaceQuestion` and `queuesNothing`. A comment on their fixture says that a call nobody expects fails the test.

### Not a plain translation

| Where | Before | Now |
|---|---|---|
| `TestStrategyScriptRouterSwitchesUsage` | `MaxTimes(1)`: a refusal could write once | Exactly one write when the switch succeeds, none when it is refused. testify cannot say "at most once" |
| `TestBacktestRunnerStopsPromptlyOnceItsRunIsCancelled` | `MinTimes(1)` status reads | `Once()`: the watch returns when it sees the cancel |
| `backtest/run_usecase_test.go` | — | `backtestRunner` has a `String()` in the tests. testify prints every argument of a call, and read the fields of a runner that another goroutine was writing: `-race` failed in two tests. Production code has no such race |

### Proof that a wrong call still fails

Faults were put in one at a time with `go test -overlay`, before the rebase; nothing was committed.

| Feature | One call dropped | One call added | Two calls swapped |
|---|---|---|---|
| `strategyscript` | a withdrawal is not stored | the marketplace is asked about an own script; a script is deleted twice | the two reads of a rewrite |
| `indicator` | a contract script is not run; window progress is not told | a refused request runs its script; a spot script runs twice | window progress told backwards (production code, caught in `backtest`) |
| `tradingstrategy` | a deletion is not stored | a refused strategy is saved (also caught in `assistant`); deleted twice | the two reads of a rewrite |
| `symbolscreening` | a failed run keeps its unfinished candidates | a run ended elsewhere cancels its candidates; a profile is deleted twice | two saves of candidates |
| `backtest` | a result is not saved | a refused request counts the owner's runs; a run is saved over the limit; a result is saved for a run ended elsewhere; a claim is saved twice | two status reads |

- Every fault in the table failed at least one test. Drops and additions were made in production code; swaps in the expectations, except where noted.
- `indicator` has no ordered expectation on its own mocks in its own tests. Its three `InOrder` are on a mock of `contractorderflow`.
- One extra fault passed in `tradingstrategy`: it sat in `ResolveRunnableStrategyScript`, which that feature does not call. The same fault in `ResolveOwnedStrategyScript` fails there.

### Tests that stay in an external package

`strategyscript` (5 files), `tradingstrategy` (2) and `indicator` (1). This wave did not move them. The use case and route tests build real use cases of higher features, so joining would be an
import cycle; whether each file still needs it was not checked one by one.

### Checks

On `81a4dcc1`, on top of `312a14fc`:

| Check | Result |
|---|---|
| `go build`, `go vet` (also with the tags `acceptance` and `livecheck`), `golangci-lint`, `singleuse` | clean |
| `make mock` | no difference |
| `go test -race ./...` | 44 packages pass, no race, on the second run. In the first, `TestFetchKCandlesHoldsItselfToTheRateTheSourceAllows` in `binance` failed: 32.5 ms between two requests instead of 35, on a busy machine. This wave does not touch that package, and the test passed 10 times alone |
| Storage, on a PostgreSQL of its own | 783 tests and subtests pass, 0 skipped |
| Acceptance | 20 pass; `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` skips on macOS and runs in CI |
| Tests listed by `go test -list` | 3,295 before and after |

- Each of the five commits builds and vets after the rebase. The `-race` tests of the touched packages ran on each commit before it.
- Before the rebase `backtest` and `symbolscreening` each ran 12 times with `-race`: green.

## Wave 27 — implementer

- **Date:** 2026-12-27
- **Range:** `e466e772..78ff029a`, the first included: 12 commits, then this document.
- **What changed shape:** `internal/infrastructure`: `binance`, `fugle`, `telegram`, `claude`, `security`, `yaegi`, `postgres`. Outside it only `tools/singleuse/exceptions.go`,
  the sensitive paths in `.sdd/REVIEW.md` and one row of 「遷移狀態」.
- **No behaviour change was needed**, so nothing was asked of the lead.

### Commits

| Commit | What was reshaped | Why behaviour is the same |
|---|---|---|
| `e466e772` | Tests only: what every outside source is sent and how its answers are read | No production line |
| `e84e70e0` | `binanceSignedRequest` builds, signs and sends; used by orders, key verification and margin tiers. A refusal sorts itself (`toContractOrderCallVo`) | See "Signed requests" |
| `24ff4790` | `binancePublicSource` asks; `binanceCoalescedSnapshot` replaces the two equal caches of the contract lookup | Same address, query, wait, status check and error texts, held by the golden |
| `b0b27c83` | `binanceLiveStreamPool` holds the shared connections; three one-use functions went inline | Same locks around the same steps; held by the live stream tests with `-race` |
| `476dc899` | `fugleCandleSource` asks; `fugleIntradayFeed`, `fugleLatestMinutes` and `fuglePollPace` run a live follow | Same requests and texts, held by the golden and the live follow tests |
| `ed604316` | The Telegram answer names the reason itself | The same conditions in the same order. The address still never reaches an error |
| `da89b695` | `claudeTurnRequest` and `claudeAnswer` convert themselves | The recorded body is the same; the system prompt was not touched |
| `155c6276` | `accessTokenClaimsMemory` | The two methods moved with the lock and the map |
| `1ecc2e0e` | `newPreparedScript`; one run and one run per candle share the preparation | Same allowance, same capped slices, same texts. Limits of the compartment were not touched |
| `aacf9ee9` | `violatesUniqueIndex` replaces the hand-written checks of twelve repositories | Same code and same index name in each place |
| `dabd059b` | `SchemaMigrator` (1,074 lines in its file, now 194) hands each data move and each list of retirements to an object of its own | See "Schema" |
| `78ff029a` | Test only: another broken index is not taken for the rule | No production line |

### Signed requests

| Step | Before, three copies | Now, one |
|---|---|---|
| The clock | read by the caller when it sends | The same: the caller reads it and hands it in |
| Parameters | `timestamp` and `recvWindow` set, then encoded | The same, in a copy, so the caller's values are not written to |
| Signature | hex HMAC-SHA256 of the encoded query, added last as `&signature=` | The same |
| Request | `X-MBX-APIKEY`, no body, sent once, no retry | The same |
| An order that cannot be built | refused; it never left | The same, told apart by `binanceUnbuildableRequestError` |
| An order that got no answer | outcome uncertain | The same |

### Schema

No statement, tag, transaction or lock changed, and no data move was removed.

- The storage tests that migrate ran on the old and the new code against a PostgreSQL that logs every statement: 132,371 lines each. Once running numbers and times are taken
  out, the only differences are the random name of a savepoint and four `CREATE TABLE` lines, of `ConnectorAuthorizationCodes` and `TradingStrategyConditionNodes`. This wave touches
  neither entity; GORM keeps the constraints of a table in a map, so their order in the statement varies.
- **What that does not cover:** the lines were compared as a set, not one by one in order, because GORM also asks after its constraints in a varying order.

### Characterization tests added

Recorded on the old code and green there with `-race`. No golden was written again since.

| Test | Holds |
|---|---|
| `TestEverySignedRequestReachesTheVenueAsItAlwaysHas` | 15 signed calls, each against some 89 answers: the request as sent, and what the answer is taken for (2,846 lines) |
| `TestASignedRequestIsStampedOnceAndOnlyWhenItIsSent` | When the clock is read |
| `TestEveryPublicRequestReachesTheVenueAsItAlwaysHas` | 8 calls without an account against 31 answers (850 lines) |
| `TestFugleIsAskedAndReadAsItAlwaysHas` | What Fugle is asked and how its answers are read (94 lines) |
| `TestADeliveryIsSentAndReadAsItAlwaysHas`, `TestADeliveryThatCannotBeBuiltNeverSaysTheToken` | What Telegram is sent and which reason an answer gives (188 lines); the one error that could carry the token |
| `TestTheAssistantIsAskedAndReadAsItAlwaysHas` | What Claude is asked and how its answer is read (574 lines) |

**That tests can fail:** 21 faults were put in one at a time, and 19 were found. One of the other two is not a fault: claims remembered past their expiry are still refused when they are
read. The other showed a real gap, any broken unique index taken for the rule; `78ff029a` closes it and finds that fault.

### `singleuse`

Baseline 50 → **0**; the target was 0. The `baseline` marker had no user left, so it is gone too; CI still counts the name. **No lock-framing exception was used.** The one agreed
exception is still `cmd/server.registerFeatures`. Gone, by name:

- `claude`: `ClaudeAssistantProxy.messagesFor`, `.replyOf`, `.toolsFor`
- `binance`: `BinanceContractOrderProxy.failureOf`; `fetchPage` of `BinanceContractFundingRateProxy`, `BinanceContractMarketDataProxy` and `BinanceMarketDataProxy`;
  `BinanceContractSymbolLookupProxy.storeCatalogue`, `.storeFundingIntervals`; `BinanceLiveMarketDataProxy.connectionWithRoom`; `binanceKLine.tradeCount`; `binanceLiveKLine.figures`;
  `binanceLiveStreamConnection.unsubscribe`
- `fugle`: `FugleIntradayLiveMarketDataProxy.ask`, `.effectiveInterval`, `.poll`, `.publish`; `FugleMarketDataProxy.ask`, `.fetchDay`, `.isSameLocalDay`
- `telegram`: `TelegramMessageDeliveryProxy.reasonFrom`, `.sendMessageAddress`
- `security`: `CachingAccessTokenProxy.recall`, `.remember`
- `yaegi`: `indicatorScriptRunner.execute`, `.executeForEachElement`; `indicatorScriptShape.readSignal`, `.valueOf`
- `postgres`: `ConversationRepository.appendFailureOf`; `writeFailureOf` of `KCandleContractHistorySyncRunRepository`, `KCandleHistorySyncRunRepository`, `StrategyBotRepository` and
  `TradingStrategyRepository`; `StrategyScriptRepository.isNameAlreadyHeld`, `.replaceParameters`; `UserRepository.isEmailAlreadyHeld`; `orderedQueryRecords`; `readConversation`
- `SchemaMigrator`: `allocateWatchedSymbolCapital`, `clearOwnerlessRows`, `copyMarketplaceDependencies`, `createPartialIndexes`, `dropRetiredColumns`, `dropRetiredIndexes`,
  `moveBotSymbolsOntoWatchedSymbols`, `moveRulesOntoTradingStrategies`, `moveTradingModesOntoBots`, `prepareForTheMove`, `pushIdentifiersPastEveryBot`, `renameMovedRuleTables`

### Checks

- On `78ff029a`, after the rebase onto the first testify mocks: build, vet (also with both tags), lint, `singleuse`, all mocks generated again without a difference, all tests with `-race`,
  storage with `-race` (496 passed, 0 skipped) and acceptance (20 passed; the one that needs Linux skips on macOS and runs in CI).
- Every commit alone: build, vet of `internal/infrastructure` and `tools`, `singleuse`.
- The memory cap of the compartment is proved only on Linux, so by CI.
- Test functions: 8 new, none dropped. No older test file or golden was edited.

### Left as they are

| What | Why |
|---|---|
| `Migrate` | One sequence whose order is the point |
| `FugleSymbolLookupProxy` | It looks like the shared source, but is not one of the listed entries and words its errors in its own way |
| `SymbolScreeningProfileRepository` | It takes any broken unique index for a taken name. Asking for the one index would change behaviour |
| The hand-written `CREATE UNIQUE INDEX … WHERE` | Known debt in the architecture file, to be done as work of its own. The statements are the same |

### For the reviewer

1. **Please read `e84e70e0` first**, it signs real orders, then `dabd059b`, then `24ff4790`.
2. The types that hold only a database (`tradingStrategyRuleMove`, `watchedSymbolMove`, `tradingModeMove`) are one data move each. Please judge whether that is a duty of its own.

## Waves 25 and 26 — review

- **Verdicts:**
  - **Wave 25 (`tradejournal`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 26 (`assistant`, `job`, `config`, `cmd`, `replica`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `33ffa7fa..21c40670` (31 commits total; working tree clean before this report)
  - **Wave 25 (`tradejournal`):** `d3a75b4a..69fb3c20` (13 commits, 78 files changed outside ignored mocks and `.sdd/`, +7,492 / -3,613)
  - **Wave 26 (`job`, `config`, `assistant`, `cmd`, `replica`):** `a42105fe..49636d0a` (17 commits, 90 files changed outside ignored mocks and `.sdd/`, +13,339 / -3,344)
  - **Docs:** `21c40670` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md`, +184)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52127289999`, head `21c40670`):**
  - `CI/lint`: PASS (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `singleuse` PASS, `baseline entries: 146 on main, 50 here`; mocks in sync; `yaegi` script memory-cap proofs ran with 0 skips)
  - `CI/unit`: PASS
  - `CI/storage`: PASS (`storage tests that ran: 495`, 0 skipped; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities`: PASS (`govulncheck`)
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Manual side-by-side old-vs-new code read of every production commit across Wave 25 (`7ada4c3c..e7102edc`, with deep line-by-line reads of `01d709a9` outcome/liquidation, `e081bf27` statistics/live-comparison, `d1684bf8` shared rules/fills, `78388f08` tags, `7eb22ea3` `ToDomain`/`HoldingEnd`/`TradeStatusVo`, `e176feb4` list query & followed strategies, `34ea12dd` holdings/market-facts/figures, `41733fa6` opening use cases, `2fcc00d6` renames, and `e7102edc` domain file splits) and Wave 26 (`64b44189..35a10b60`, with deep line-by-line reads of `64b44189`/`def830ec` `repeatingRound`/`workerRound`/`kCandleIngestionRound` and all 18 jobs, `7bbd0acd` every `internal/config/*.go` file against `33ffa7fa:internal/config/application_config.go`, `623d7858` `decodedArguments`/`strictlyDecodedArguments`/`renderedOutcome` across all 16 tools and 2 revision appliers, `ba6346d9` `AssistantCandleStretchDomain`/request builders, `3ebe7acb` `OwnedConversationUseCase`/`assistantCapabilities`/`assistantAnswerWriter`, `dc4d01ad` shared `refusalStatuses`/`pathIDOf`, `62842f0f` `InterruptedWorkDto.Counts()`, `0f3eabae` `cmd/server` `servedProgram`/`backgroundWork`/`dependencies.go`, and `66fba98b` `cmd/migrate`); plus `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Waves 25–26, and `.claude/rules/`. Local runs verified `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run` (0 issues), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (`50`), `go run ./tools/declarationdiff 2fcc00d6 e7102edc` (`0 differ, of 11025 names`), `go run ./tools/declarationdiff 66fba98b 35a10b60` (`0 differ, of 11086 names`), `go test -race -count=5` across `./internal/tradejournal/...` (`15.421s`), `./internal/assistant/...` (`20.872s`), `./internal/job/...` (`60.822s`), `./internal/config/...` (`29.026s`), `./internal/replica/...` (`10.605s`), `go test -race -count=1 ./cmd/server/...` (`82.959s`), `GOARCH=amd64 go test -count=1` across `./internal/tradejournal/...` (`11.732s`), `./internal/assistant/...` (`12.655s`), `./internal/job/...` (`20.029s`), `./internal/config/...` (`11.640s`), `./internal/replica/...` (`9.358s`), and `./cmd/server/...` (`29.003s`), independent `GOARCH=amd64` reproduction of all four new characterization goldens directly against archived pre-refactor commits (`d3a75b4a` `1.499s`, `a42105fe` `1.805s`, `5bc563dc` `2.176s`, `0a61940f` `2.063s`), independent execution of `go-trading-mcp` (`c45ff0f`) `tools/backendanswers -commit 49636d0a -check` against Docker (`all 23 answers of 49636d0a4177d46e0b02a880fcffb7b66c16ebff equal those of 4065d8e4134204f4dba7d909e0142aba7688d4b7`), exact whole-repo `func (Test|Benchmark)` audit (`3,287 → 3,292` in `cmd`+`internal`, `go test -list . ./cmd/... ./internal/...` = `3,290`: 5 new, 45 renamed cleanly, 0 dropped), assertion/expectation diff audit across all 27 modified existing `*_test.go` files (73 diff lines, all pure type/constant/variable renames, 0 expected values edited), characterization-test immutability check after creation, zero-diff check on pre-existing goldens/`testdata/`/`test/`/`postman/`/`go.mod`/`go.sum`/`.github/`/`internal/infrastructure/claude/**`, `go list` import graphs, stale `Service`/`Application` struct grep (0 hits across `internal/` and `cmd/`), policy/secret/SQL/float-money/`any`/`time.Now`/`time.Sleep`/closure scan on added production lines, and commit identity/hygiene check across all 31 commits. Full PostgreSQL storage tests, acceptance tests, Linux script memory-cap proofs, and mock regeneration parity were verified via PR #138 CI (`52127289999`).

### Behaviour-equivalence audit (old vs new code side by side)

#### Wave 25 (`tradejournal`)

| Area | Commit(s) | Verification |
|---|---|---|
| **Outcome & liquidation (`TradeOutcomeDomain`, `ContractTradeLiquidationDomain`, `EntryLeverage`)** | `01d709a9` | **Equivalent — every decimal and float operation read in exact order beside `33ffa7fa`.** `ContractTradeOutcomeDomain.Outcome()` preserves `GrossProfit` → `Sub(totalFee)` → conditional `Add(funding.Amount)`, `EntryNotional` → `DivRound(EntryLeverage(), averagePriceScale)` (using `smallestTradeLeverage` when `!Leverage.IsPositive()`), `PlannedRisk`, `RMultipleOf(netProfit)`, `RMultipleUnavailableReason` (`"noStopLoss"`), `FloatingProfit` (`"notOpen"` / `"noLatestPrice"` / `OpenProfitAt`), `Excursion`, `ProfitCaptureRate` (nil while held or non-positive favorable profit, else `GrossProfit().Div(FavorableProfit).InexactFloat64()`), `EntrySlippagePercentage` (nil if invalid or non-positive reference; `AverageEntryPrice().Sub(ref)`, negated on short, `Div(ref).Mul(100).InexactFloat64()`), `ReturnOnMarginPercentage`, and `ImplausibleFeeFillIDs`. `ContractTradeLiquidationDomain.Estimate(isHeld)` keeps the exact branch order (`!isHeld` → `"notOpen"`, `!rulesRequested` → `"notComputed"`, `!hasTradingRules` → `"noTradingSpecification"`) and isolated-margin formula (`NewHeldContractPositionDomain(direction, averageEntryPrice, openQuantity, record.Leverage, TierFor(averageEntryPrice.Mul(openQuantity))).LiquidationPrice()`, `CannotBeLiquidated` when `!IsPositive()`, else `RoundedToTick`). `SpotTradeOutcomeDomain.Outcome()` delegates to the same `TradeOutcomeDomain` with `PositionDirectionLong` and preserves `BuyCost` and `ReturnRate` verbatim. |
| **Statistics, distributions, tallies & live comparison (`TradeResultsDomain`, `TradeWinTallyDomain`, `TradeDistributionDomain`, `SpotTradeStatisticsDomain`, `ContractTradeStatisticsDomain`, `LiveComparisonDomain`)** | `e081bf27` | **Equivalent — sums and sorts run in identical order.** `NewTradeResultsDomain(closedTrades).InClosingOrder()` clones and `slices.SortStableFunc`s by `ClosedAt.Compare`. `TradeWinTallyDomain` iterates in closing order for `WinCount`, `WinRate`, `NetProfit`, `ProfitFactor` (`winningProfit.Div(losingLoss).InexactFloat64()`), `RMultiples`/`AverageRMultiple`, `ReturnRates`/`AverageReturnRate`, `EntrySlippagePercentages`/`AverageEntrySlippagePercentage` (`total += figure` then `total / float64(len)`), and `FollowingATradingStrategy` (order-preserving `DeleteFunc`). `ContractTradeStatisticsDomain` keeps `RExcludedCount = TradeCount - RMultipleTradeCount`, `CumulativeR` (skipping `RMultiple == nil`, exact float addition order), `contractTradeRBars` (identical 6 bars and `>`/`<=` bounds), `MistakeCosts` (skipping `RMultiple == nil`, first-appearance order before `slices.SortStableFunc` on `TotalRMultiple`), and `FeeToGrossProfitRatio`. `SpotTradeStatisticsDomain` keeps `[MarketTaiwanStock, MarketCrypto]`, `CumulativeProfit`, `spotTradeReturnBars` (identical 6 bars), and `MistakeCosts` (first-appearance order, `slices.SortStableFunc` on `TotalNetProfit`). `ContractTradeLiveComparisonDomain.Plan()` and `SpotTradeLiveComparisonDomain.Plan()` preserve lexicographical `BySymbol()` order, `HoldingStretch()`, and first-wins tie-breaking in `slices.MaxFunc` (strictly matching prior `After` comparison). |
| **Shared shapes, tags, rules, fills, status texts, queries, market facts, openings, renames & splits** | `7ada4c3c`, `78388f08`, `d1684bf8`, `7eb22ea3`, `e176feb4`, `34ea12dd`, `41733fa6`, `2fcc00d6`, `e7102edc`, `69fb3c20` | **Equivalent.** `TradePlanDto`, `TradeNoteDto`, `TradeSourceDto`, `TradeReviewDto`, `TradeDistributionBarDto` preserve every JSON key and field order; entity structs (`ContractTradeRecord`, `SpotTradeRecord`, `TradeTag`, `TradeJournalSetting`) keep all column/FK tags and `TableName()` untouched. `TradeTagsDomain.WithKind` checks tag kind in input order with identical refusal text (`標籤「%s」不能用在這裡`) and preserves other-kind + new-tag order via `DeleteFunc` + `Concat`; `ToDtos()` preserves setup/mistake split order. `TradeRulesDomain` + `TradeFillsDomain[Fill ITradeFill]` keep exact check order (`CheckNewFill`, `CheckSubmittedFillCount`, `CheckRecordedFillChange`, `CheckPlan`, `CheckReview`, `NoteOf`, `indexOf`) and journal-specific sentinels/wording via `TradeRulesWordingVo`. `TradeStatusVo` preserves the exact three stored status values (`"open"`, `"closed"`, `"reviewed"`) across domain, repositories, and `schema_migrator.go`. `TradeListQueryDomain` keeps check order (status → market → symbol → period → limit clamp `[20, 200]`) and reads `now` only when `Period != ""`. `ContractTradeHoldingsDomain`, `ContractTradeMarketFactsUseCase`, `ContractTradeFiguresUseCase`, `SpotTradeFiguresUseCase`, `ContractTradeOpeningUseCase`, `SpotTradeOpeningUseCase`, `FollowedStrategyUseCase`, and `OwnedTradeTagUseCase` execute the exact same repository reads, validations, clock calls, and writes in order. `ITradeFill` and `ITradeResult` are declared in `repository.go` as generic type constraints on two concrete types and excluded from `mockgen` (`-exclude_interfaces=ITradeFill,ITradeResult`), leaving all mocked repository/reader interfaces unchanged. `declarationdiff 2fcc00d6 e7102edc` = `0 differ, of 11025 names`. |

#### Wave 26 (`job`, `config`, `assistant`, `cmd`, `replica`)

| Area | Commit(s) | Verification |
|---|---|---|
| **All 18 background jobs on `repeatingRound`, `newRepeatingRoundOnDuty`, `workerRound` & `InterruptedWorkDto.Counts()`** | `64b44189`, `def830ec`, `62842f0f` | **Equivalent — every job verified side-by-side.** `repeatingRound.Start` runs the first round immediately via `openWith`, checks `done`/`executionContext.Done()` twice around `ticker.C` so a pending tick cannot beat a stop, lets an in-flight round finish on `Stop()`, and closes `finished` on exit. `newRepeatingRound` starts the ticker after the first round (17 jobs); `newRepeatingRoundFromStart` starts the ticker before the first round (`StrategyBotScanJob`, matching its prior loop). `kCandleIngestionRound` keeps `needsBackfill` reset off-duty, preserved on backfill error, and identical `"k candle"` / `"contract k candle"` failure/skip log lines for `KCandleIngestionJob` and `ContractKCandleIngestionJob`. `LiveFollowRosterJob` ticks at `min(interval, dutyCheckInterval)`, switches immediately on leader/relay transition, throttles refreshes by `interval`, and keeps identical log texts. All 8 on-duty jobs (`KCandleSummaryJob`, `ContractFundingRateIngestionJob`, `ContractPositionStatisticIngestionJob`, `ContractMaintenanceMarginTierRefreshJob`, `ContractTradingSpecificationRefreshJob`, `BacktestRunRetentionJob`, `SymbolScreeningRetentionJob`, `InterruptedWorkSweepJob`) use `newRepeatingRoundOnDuty` (`!IsLeader()` skips round while ticker continues); `InterruptedWorkDto.Counts()` produces byte-identical log text for both startup and sweep. `workerRound` waits for `<-repeatingRound.Finished()` before calling `StopRunners`/`StopRunner` and closing `finished` (`BacktestRunWorkerJob`, `SymbolScreeningRunWorkerJob`; the latter still calls `StopRunner()` off duty). The 4 jobs already on `repeatingRound` (`ContractAutoOrderExecutionJob`, `PendingMessageDispatchJob`, `JobLeadershipLeaseJob`, `ReplicaHeartbeatJob`) are unchanged. |
| **Settings (`internal/config/**`, Sensitive)** | `7bbd0acd` | **Equivalent — all 153 environment variables verified against `33ffa7fa:internal/config/application_config.go`.** Every env var name, default value, unit, parsing boundary (`intWithDefault(k, 1, d)` == `<= 0` fallback, `intWithDefault(k, 0, d)` == `< 0` fallback, `jobIntervalWithDefault` `<= 0` → `0`, `timeOfDayWithDefault`, `stringWithDefault`, `commaSeparatedList*`, `BACKGROUND_JOBS_ENABLED` `unreadableSwitch != nil \|\| backgroundJobsEnabled`), Taiwan stock timezone fallback (`Asia/Taipei` → `UTC`) and `MarketRules`, and all four consistency/clamping rules (`DatabaseConfig.consistent`, `JobLeadershipConfig.consistent`, `PendingMessageConfig.outlasting(telegram.RequestTimeout)`, `AutoOrderConfig.outlasting`) are identical. No startup refusal text or order changed. |
| **Assistant tools, conversations, revisions, refusal table & splits (`internal/assistant/**`; Sensitive `internal/infrastructure/claude/**` untouched)** | `623d7858`, `ba6346d9`, `3ebe7acb`, `dc4d01ad`, `1904d390`, `35a10b60`, `49636d0a` | **Equivalent.** `internal/infrastructure/claude/**` has **0 changed lines** (prompts, limits, and API key handling untouched). `decodedArguments[Arguments]` (`json.Unmarshal` + `wiretypename.Keep(..., AssistantQueries)`) serves the 11 standard JSON-decoding tools; `strictlyDecodedArguments[Arguments]` (`DisallowUnknownFields()` + `decoder.More()` refusal `參數只能是一個 JSON 物件，後面不得再有其他內容` + `wiretypename.Keep`) serves exclusively the 2 revision appliers (`StrategyScriptRevisionApplier`, `TradingStrategyRevisionApplier`); `renderedOutcome` preserves exact `"render <subject>: %w"` error texts; all frozen argument struct names stay untouched. `AssistantCandleStretchDomain` keeps `startTime` → `endTime` RFC3339 check order and exact empty/truncation notices; `indicatorCalculationAssistantArguments.ToRequestDto` keeps empty `endTime` as zero `time.Time`; `newRecentClosedTrades` keeps the 50-trade cap and exact notice. `OwnedConversationUseCase`, `assistantCapabilities`, and `assistantAnswerWriter` preserve `Ask` validation order (ask → clock → daily usage → open/ownership/in-flight → reserve → background goroutine), `RecentMessages` empty slice on new conversation, panic recovery, usage accounting, tool-call-before-answer priority, and empty-answer failure (`ToEndedTurn`). `conversationRefusals` and `pendingRevisionRefusals` keep exact status priority and sentinels; `pathIDOf` keeps `parseError == nil && id != 0 && id <= math.MaxInt64`. `declarationdiff 66fba98b 35a10b60` = `0 differ, of 11086 names`. |
| **Composition root (`cmd/server/dependencies.go`, Sensitive), serving (`cmd/server/{main,serve,background_jobs}.go`), & `cmd/migrate`** | `0f3eabae`, `66fba98b` | **Equivalent.** `cmd/server/dependencies.go` updates only two UseCase names (`tradeJournalLinkUseCase`, `assistants.ConversationUseCase`) and constructs the single `replica.JobLeadershipUseCase` once inside `registerFeatures` with identical arguments (`stored.jobLeadershipLease`, `currentTime`, `replica.NewJobLeadershipTermDomain(settings.JobLeadership.LeaseDuration, settings.JobLeadership.SafetyMargin)`, `settings.Replica.Name`); `cmd/server/main.go` still sets `dutyHolder = nil` and logs both notices when `!applicationConfig.BackgroundJobsEnabled`. `servedProgram.serveUntil` + `backgroundWork.{start,end}` preserve the exact startup order (`RenewLeadership(5s)` → `StartAll` → `ListenAndServe`), shutdown order (`StopAll` → `stopLiveFollows` → `server.Shutdown(15s)` → deferred `cutOffRounds()` → `WaitAll(10s)` → `ReleaseLeadership(5s)`), and listen-failure order (`StopAll` → `stopLiveFollows` → deferred `end`). `cmd/migrate/main.go`'s `logRegistered` emits byte-identical output for all three symbol-registration steps. |

### Independent verification of invariants

1. **Characterization tests, differential proofs & `GOARCH=amd64` golden stability (`d3a75b4a`, `a42105fe`, `5bc563dc`, `0a61940f`, `5e288b5a`):**
   - Verified all five test commits touch **0 production lines** and none of the four new golden files (`journal_feature.golden.txt`, `job_schedule.golden.txt`, `every_setting.golden.txt`, `assistant_feature.golden.txt`) was ever modified after its creation commit. Verified the five characterization test files themselves kept all assertions intact (only 2 type renames in `journal_feature_test.go` and the `serve(...)` → `servedProgram{...}.serveUntil(...)` call update in `serve_order_test.go`).
   - **Independent `GOARCH=amd64` reproduction on old and new code:** Archived each pre-refactor test commit to scratch and ran on `GOARCH=amd64`, plus ran full package suites on `HEAD` on `GOARCH=amd64`:
     - `tradejournal`: `d3a75b4a` PASS (`1.499s`), `HEAD` PASS (`11.732s`), `-race -count=5` PASS (`15.421s`)
     - `job`: `a42105fe` PASS (`1.805s`), `HEAD` PASS (`20.029s`), `-race -count=5` PASS (`60.822s`)
     - `config/tests`: `5bc563dc` PASS (`2.176s`), `HEAD` PASS (`11.640s`), `-race -count=5` PASS (`29.026s`)
     - `assistant`: `0a61940f` PASS (`2.063s`), `HEAD` PASS (`12.655s`), `-race -count=5` PASS (`20.872s`)
     - `cmd/server`: `HEAD` `GOARCH=amd64` PASS (`29.003s`), `-race -count=1` PASS (`82.959s`)
   - Whole-repo `func (Test|Benchmark)` audit across `33ffa7fa..49636d0a`: **3,287 → 3,292** in `cmd/`+`internal/` (`go test -list . ./cmd/... ./internal/...` = **3,290**): 5 new, 45 renamed cleanly with their use case or function, **0 dropped**.
   - Assertion/expectation diff audit across all 27 modified existing `*_test.go` files (73 diff lines): **0 expected values edited** (100% pure type/constant/variable renames).
2. **`singleuse` baseline (`76 → 75 → 50`, targets `82` and `50`), closures, mocks & suffix closure:**
   - Wave 25 removed `internal/tradejournal.SpotTradeJournalService.holdingEndOf` (`76 → 75`, 0 remaining in `tradejournal`).
   - Wave 26 removed all 25 named entries across `cmd/server` (4), `internal/assistant` (8), `internal/config` (8), and `internal/job` (5) (`75 → 50`, 0 remaining in those packages; 3 entries remain in `internal/infrastructure/claude` for Wave 27).
   - **0 lock-framing exceptions** added (`cmd/server.registerFeatures` remains the sole non-baseline entry); **0 hidden closures** (`:= func(`) added in production code.
   - Mocks in sync verified by CI `52127289999` (`tradejournal/repository_mock.go` changed only its header comment for `-exclude_interfaces=ITradeFill,ITradeResult`); **0 stale `*Service`/`*Application` struct types** remain in `internal/` or `cmd/`; `go list` and `TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower` confirm clean import-level compliance.
3. **Goldens, frozen paths, `backendanswers -check`, CI & commit hygiene:**
   - Zero lines changed in any pre-existing `*.golden*`, `*/testdata/*`, `test/`, `postman/`, `go.mod`, `go.sum`, `.github/`, or `internal/infrastructure/claude/**`.
   - Independently ran `go run ./tools/backendanswers -commit 49636d0a -check` from `go-trading-mcp` (`c45ff0f`) against Docker: **all 23/23 recorded answers equal `4065d8e4` byte-for-byte**.
   - CI run `52127289999` on `21c40670` passed `lint`, `unit`, `storage` (`495` storage + `21` acceptance, 0 skipped), and `vulnerabilities`.
   - All 31 commits (`d3a75b4a..21c40670`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits; `REVIEW-REPORT.md` lists functions over five outermost statements with justifications per `DESIGN.md`.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths touched:**
  - `internal/config/**` (audited every env var, default, parser, and clamping rule against `33ffa7fa`; `AUTH_ACCESS_TOKEN_SIGNING_KEY`, `SECRET_SEAL_KEY`, `ANTHROPIC_API_KEY`, `CONTRACT_ACCOUNT_API_KEY`/`SECRET` keep empty defaults with no fallback secret).
  - `cmd/server/dependencies.go` (audited every wired and shared instance; `jobLeadership` built once with identical parameters).
  - `internal/infrastructure/postgres/schema_migrator.go` (`ContractTradeStatusOpen`/`SpotTradeStatusOpen` → `TradeStatusOpen`, both `"open"`, identical SQL).
  - `cmd/migrate/main.go` (`logRegistered` formatting helper only, zero schema or registration behaviour change).
  - `internal/infrastructure/claude/**`: **0 lines changed.**
- **Secrets / policy:** None (0 hits for hardcoded secrets, `float32`/`float64` money, raw SQL, `any`/`interface{}` data polymorphism outside generic type parameters and pre-existing GORM `[]any` slices, `panic`/`log.Fatal`, hidden closures, or new `time.Now()`/`time.Sleep()` calls — the sole `time.Now()` line in `internal/job/live_follow_roster_job.go` was pre-existing).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 25 (`tradejournal`) **PASS** and Wave 26 (`assistant`, `job`, `config`, `cmd`, `replica`) **PASS** (0 Important, 0 Nit, 0 Pre-existing; CI green on `52127289999`; `backendanswers -check` 23/23 green on `49636d0a`). Ready to proceed to Wave 27 (infrastructure).

## Wave 33 — implementer

- **Date:** 2026-12-27
- **Range:** `b8a01088..46fa5cda`, the first included: 4 commits, then this document.
- **What changed:** mocks are written by mockery (testify) for `pendingmessage`, `autoorder`, `strategybot` and `tradejournal`.
- **No production line changed** apart from the `go:generate` line of four `repository.go`. No test was dropped or renamed and no expected value changed.

### Features

| Commit | Feature | `EXPECT()` before | after | `Times(0)` removed |
|---|---|---:|---:|---:|
| `b8a01088` | `pendingmessage` | 55 | 55 | 0 |
| `7f90952c` | `autoorder` | 86 | 86 | 0 |
| `6bc7e966` | `strategybot` | 477 | 466 | 11 |
| `46fa5cda` | `tradejournal` | 439 | 437 | 2, both by wave 32 |

- Counted are all `EXPECT()` in the folder, also those of mocks of other features. Mocks of market-data features stay gomock until their wave, so gomock is still imported in
  `autoorder`, `strategybot` and `tradejournal`.
- **Lines in other packages** changed only where they use these mocks: `assistant`, `job`, `strategyscript`, `tradingstrategy`, `infrastructure/postgres` and
  `testsupport/autoordertest`.
- A type-aware script (not committed) did the conversion and stopped at what it did not know. Those places were done by hand.

### Not a plain translation

| Where | Before | Now |
|---|---|---|
| `strategybot/contract_usecase_test.go`, `expectsTheRewrite` | `MaxTimes(1)` | `Maybe()`, and the mock itself fails the test on a second save. testify cannot say "at most once" |
| `tradejournal`, tests that add several fills at once | `Times(expected)` where the case may expect 0 | The expectation is made only when more than 0 is expected: testify reads `Times(0)` as any number |
| `tradejournal/setting_usecase_test.go` | No `Return`; gomock answers zero values | `Return(nil)` |
| `tradejournal`, statistics over all time | `nil` or `gomock.Nil()` | `(*time.Time)(nil)`; testify tells a bare `nil` from a nil pointer |
| `pendingmessage/usecase_test.go`, two orders that span the bot's mocks | `After` | In the first commit a flag, since gomock and testify calls cannot be put in one order; `NotBefore` from the `strategybot` commit on |

### Proof that a wrong call still fails

Faults were put in one at a time with `go test -overlay`; nothing was committed. For `autoorder`, `strategybot` and `tradejournal` the same faults ran against the gomock tests too, and
the names of the failing tests were compared. The tests that write down every step in a journal were left out there, so that the mocks had to find the fault.

**`autoorder`, every call that sends, changes or cancels an order at the exchange.** Failing tests, subtests included, the same ones before and after:

| Call | Dropped | Sent twice |
|---|---:|---:|
| `PlaceMarketOrder` | 13 | 13 |
| `PlaceLimitOrder` | 29 | 29 |
| `PlaceProtectiveOrder` | 16 | 16 |
| `CancelOrder` | 11 | 11 |
| `CancelProtectiveOrder` | 10 | 10 |
| `PrepareIsolatedLeverage` | 30 | 30 |

| Order | Failing tests |
|---|---:|
| The entry order before the leverage | 19 |
| The guards taken down before the close | 8 |
| The guards taken down in the other order | 6 |
| The entry looked up again before its cancel | 11 |
| The entry order before the close | 13 |
| A cancel the venue does not expect | 13 |

| Feature | Dropped and doubled | Swapped |
|---|---|---|
| `pendingmessage` | 7 faults, all found | giving up before the halt, giving up before forgetting, reading the queue before the trim: all found |
| `strategybot` | each of 21 writes, 42 faults: 38 found in the package; the other 4 are `HaltForRefusedMessage` and `ForgetSentSignal`, found in `pendingmessage`. The same before and after | the claim released before the bot is written: found |
| `tradejournal` | each of 31 calls, 62 faults, all found | the three `InOrder` the other way round: all found |

- `tradejournal`: 60 of the 62 fail the same tests as before. For the other two (`FindClosedByOwner` asked twice) more tests fail now: gomock panicked while printing a nil `*time.Time`, which
  ended the run early.
- **A gap that was there before:** the three `InOrder` of `tradejournal` are pairs of equal calls with different answers. Swapping the two answers fails no test, with gomock or with testify,
  because the assertions do not tell them apart. Left as it is.
- After the rebase onto waves 27, 30 and 32 the faults ran again with the same result.

### Tests that stay in an external package

Files of `pendingmessage`, `autoorder`, `strategybot` and `tradejournal` that are in a `_test` package stay there; whether each still needs it was not checked.

### Checks

On `46fa5cda`, on top of `77cbbb24` (the suites ran on `aad30de9`; the one commit between them changes only this document):

| Check | Result |
|---|---|
| `go build`, `go vet` (also with the tags `acceptance` and `livecheck`), `golangci-lint`, `singleuse` | clean |
| `make mock` | no difference |
| `go test -race ./...` with storage, on a PostgreSQL of its own | 44 packages pass, no race. Skipped: three tests of the compartment limits (Linux, or no race detector), and `TestContractExecuteForEachCandleKeepsEachRunAsCheapOnALongReplay` |
| Acceptance | 20 pass; `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` skips on macOS and runs in CI |
| Tests listed by `go test -list` | 3,302 before and after |

- Before the rebase the four packages ran 10 times with `-race`: green. Each commit builds, vets and passes the `-race` tests of the packages it touches, but the storage tests ran on the tip only.

### Follow-up: a test of `backtest` that failed now and then

- CI on `4d5ca0b6` failed in `TestEverySubmissionIsAnsweredReadAndRunTheSameWay`: `close of closed channel`. The fault is in the test's fixture and is older than the mock waves.
- A run that ends at once frees its worker place, so the queue is looked at again. The fixture took that transaction for a second ending. `546637db` (test only) counts only a transaction that writes something.
- With 50 ms added after each claim (overlay, not committed) the old fixture fails, also on `21c40670`, before the mocks moved; the new one passes. At normal speed 200 runs with `-race` pass, in four processes of 50.
- Checks on `546637db`: static checks clean and `go test -race ./...` with storage passes. Acceptance passed on the third run (20 pass, 1 skip); the first two failed on a loaded machine that also went to sleep:
  five journeys, then only `TestLiveFollowJourney`, whose stream ended early (`EOF`). The cause was not traced.

## Wave 34 — implementer

- **Date:** 2026-12-27
- **Part 1, range:** `a002b99b..befcccdf`, the first included: 7 commits, then this document. Part 2, which drops gomock, waits for wave 31.
- **What changed:** mocks are written by mockery (testify) for `assistant` and `job`. The job tests that slept run on a fake clock, the benchmark and the speed comparison are gone, and the
  tests of `config` left their `tests/` folder.
- **No production line changed** apart from the `go:generate` line of two `repository.go`. No expected value changed.

### Features

| Commit | Feature | `EXPECT()` before | after | `Times(0)` removed |
|---|---|---:|---:|---:|
| `a002b99b` | `assistant` | 270 | 269 | 1 |
| `d9a3bb58` | `job` | 108 | 108 | 0 |

- Counted are all `EXPECT()` in the folder, also those of mocks of other features.
- **Lines in other packages** changed only where they use these mocks: `replica` and `job` for `assistant`, `cmd/server` for `job`. Their counts stay 46, 108 and 21.
- **Infrastructure and `cmd` have no mocks of their own.** What is left of gomock there, and in `testsupport`, are mocks of the features of wave 31; those lines change with them.
- A type-aware script (not committed) did the conversion and stopped at what it does not know. By hand: the one `Times(0)`, and helpers that were handed a controller and now get `t`.
  gomock's `Do` on a method without results is `Run`.
- Eight callbacks in `conversation_usecase_test.go` took `any` for the context; `RunAndReturn` is typed, so they take `context.Context` now.

### Proof that a wrong call still fails

Faults were put in one at a time with `go test -overlay`; nothing was committed. Every one failed at least one test.

| Feature | One call dropped | One call added | Two calls swapped |
|---|---|---|---|
| `assistant` | a refused rewrite is not handed back: 5 tests fail; the ending of an answer is not stored: the package runs into its time limit | a proposal is saved twice: 7; the conversations are read twice: 6; the assistant is asked before the place is reserved: 19 | the claim and the hand-back: 1; the two replies: 1 |
| `replica`, on a mock of `assistant` | the answers are not swept: 3 | — | — |
| `job` | a job is not started; a job is not stopped: caught | started twice: 1; stopped twice: 1 | no order is expected on its own mocks, before or now |
| `cmd/server`, on a mock of `job` | the jobs are not stopped: 4 | — | the live follows end before the jobs stop: 1 |

- The swaps of `assistant` were made in the expectations; all other faults in production code.

### Follow-up commits

| Commit | What |
|---|---|
| `cd37e7a8` | The 8 job tests that slept, and the one that timed the first round, run in a `testing/synctest` bubble with the same assertions. A job that ignores its stop fails them; so does one that runs a round for a tick that was waiting when it was stopped |
| `a3bf90a6` | `BenchmarkContractIndicatorCalculationReads`, its row counter and its row in the testing rule are gone |
| `083b1b50` | `TestContractExecuteForEachCandleKeepsEachRunAsCheapOnALongReplay` no longer compares the time and is called `TestContractExecuteForEachCandleAnswersEveryCandleOfALongReplay`. The other elapsed-time assertions check giving up or not waiting, which the rules allow |
| `edf43603` | The 11 test files and the golden of `config` move out of `tests/`, the last such folder; a pure move |
| `befcccdf` | They join `package config`; no import closes a circle |

- `assistant`, `job`, infrastructure and `cmd` have no test in an external package. `replica/interrupted_work_usecase_test.go` stays in one: it builds the real use cases of `assistant`,
  `backtest` and other higher features.
- **Not done:** `TestType_Behaviour` names and merging tests of the same method. DESIGN asks for a reviewed list first, and there is none.

### Checks of part 1

On `befcccdf`, on top of `4d5ca0b6`:

| Check | Result |
|---|---|
| `go build`, `go vet` (also with the tags `acceptance` and `livecheck`), `golangci-lint`, `singleuse` | clean |
| `make mock` | no difference (run on `083b1b50`; the two commits after it touch only the tests of `config`) |
| `go test -race ./...` with storage, on a PostgreSQL of its own | 44 packages pass, no race. Skipped: the same four compartment tests as in wave 33, which need Linux or no race detector |
| Acceptance | 20 pass; `TestAServiceThatCannotFindItsOwnBinaryRefusesToStart` skips on macOS and runs in CI |
| `go test -list . ./cmd/... ./internal/...` | 3,298 → 3,297: the benchmark is gone, one test has a new name |

- `assistant` and `replica` also ran 12 times and `job` 3 times with `-race`: green. That was before the rebase onto wave 33.

## Wave 27 — review

- **Verdict:** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Range reviewed:** `e466e772^..aad30de9` (13 commits total; working tree clean before this report)
  - **Wave 27 (infrastructure: `binance`, `fugle`, `telegram`, `claude`, `security`, `yaegi`, `postgres`):** `e466e772..78ff029a` (12 commits, 66 files changed, +7,429 / -2,454)
  - **Docs:** `aad30de9` (1 commit: `.sdd/2026-12-25-conventional-code/REVIEW-REPORT.md` +101, `.claude/rules/architecture/go-package-by-feature.md` ±2 updating the `singleuse` baseline row in 「遷移狀態」)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-27
- **PR #138 CI (run `52130633997`, landed head `4d5ca0b6` containing all of Wave 27; earlier runs `52129592569` on `aad30de9` and `52129976438` on `77cbbb24` were superseded and cancelled by parallel landings under `cancel-in-progress`):**
  - `CI/lint` (job `161196424761`): **PASS** (`golangci-lint` 0 issues; `go build` & `go vet` PASS; `no private function is used in one place only` PASS; `baseline entries: 146 on main, 0 here`; `mocks match the interfaces they are generated from` PASS; `the script memory cap was proved rather than skipped` PASS on `./internal/infrastructure/yaegi/...` — both `TestCompartmentStopsAScriptThatEatsPastTheMemoryCap` (all 4 subtests) and `TestWorkerCapsItsMemoryBeforeServing` passed with 0 skips)
  - `CI/storage` (job `161196424771`): **PASS** (`storage tests that ran: 496`, 0 skipped, including `TestOnlyTheNamedUniqueIndexIsTakenForItsRule`; `acceptance tests that ran: 21`, 0 skipped)
  - `CI/vulnerabilities` (job `161196424373`): **PASS**
  - `CI/unit` (job `161196424645`): every `internal/infrastructure/*` package **PASSED** (`binance` 10.963s, `claude` 2.942s, `fugle` 1.849s, `marketrouting` 1.023s, `security` 67.918s, `telegram` 1.780s, `yaegi` 119.276s); the overall `unit` job failed solely on an unrelated panic in `internal/backtest/feature_test.go:469` (`TestEverySubmissionIsAnsweredReadAndRunTheSameWay/a_symbol_that_cannot_be_read`: `panic: close of closed channel` from Wave 32 testify mocks, outside Wave 27's scope)
  - `CI/publish`, `CI/deploy`, `CI/prune`: skipped (main-only)
- **Ceiling:** Full line-by-line side-by-side old-vs-new code read of every production commit in `e466e772..78ff029a` (`e84e70e0`, `24ff4790`, `b0b27c83`, `476dc899`, `ed604316`, `da89b695`, `155c6276`, `1ecc2e0e`, `aacf9ee9`, `dabd059b`) plus the characterization and unit tests (`e466e772`, `78ff029a`) and report commit (`aad30de9`); `/review` (Pass A: integration/bug + Pass B: security) against `.sdd/REVIEW.md`, `DESIGN.md` Wave 27, and `.claude/rules/`. Local runs verified:
  - Independent reproduction of all characterization golden tests directly on the archived old code (`e466e772`): `go test -race -count=1` PASS on `binance` (`2.550s`), `fugle` (`2.433s`), `telegram` (`1.951s`), and `claude` (`1.522s`)
  - `go test -race -count=10 ./internal/infrastructure/binance/... ./internal/infrastructure/fugle/...` PASS (`binance` `97.681s`, `fugle` `14.588s`)
  - `go test -race -count=3` PASS on `telegram` (`3.598s`), `claude` (`7.260s`), `security` (`110.353s`), `yaegi` (`368.571s`), `marketrouting` (`2.804s`), and `-race -count=1` on `TestOnlyTheNamedUniqueIndexIsTakenForItsRule` (`postgres` `1.620s`)
  - Independent SQL diff of `SchemaMigrator` old (`aacf9ee9`) vs new (`dabd059b`) on a fresh `postgres:17-alpine` container (`go-trading-cc-review-w27-pg`, removed after) with `log_statement=all` running all 37 `TestSchemaMigrator*`, `TestMigrate*`, `TestMigratedSchemaIsTheRecordedOne`, `TestForeignKeyNamesStayTheOnesInTheDatabase`, and `TestEveryColumnIndexAndForeignKeyHasAPinnedName` tests against two fresh databases (`old_migrator_test` vs `new_migrator_test`)
  - `go build ./...`, `go vet ./...`, `go vet -tags "acceptance livecheck" ./...`, `golangci-lint run --allow-serial-runners` (`0 issues`), `go run ./tools/singleuse`, `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` (`0`)
  - Whole-repo `func (Test|Benchmark)` audit (`3,292 → 3,300`: 8 new, 0 dropped, 0 renamed, 0 existing test files or goldens touched), closure/policy scan on all added production lines, `.sdd/REVIEW.md` Sensitive paths on-disk & new-file coverage check, and commit identity/hygiene check across all 13 commits. Linux script memory-cap proofs, full 496-test storage suite, 21 acceptance tests, and mock regeneration parity were verified via PR #138 CI (`52130633997`).

### Behaviour-equivalence audit (old vs new code side by side)

| Area | Commit(s) | Verification |
|---|---|---|
| **`binanceSignedRequest` & `toContractOrderCallVo`** (`binance_signed_request.go`, `binance_contract_order_{proxy,wire}.go`, `binance_trading_key_{verification_proxy,wire}.go`, `binance_contract_maintenance_margin_tier_proxy.go`) | `e466e772`, `e84e70e0` | **Equivalent — every line of all three former copies compared side by side.** `binanceSignedRequest.sendThrough` copies `parameters` into a fresh `url.Values` (`maps.Copy`, safe when nil, never mutating the caller's map), sets `timestamp` (`stampedAt.UnixMilli()`) and `recvWindow` (`signedRequestWindow.Milliseconds()`, `5 * time.Second`), encodes keys in `url.Values.Encode()` alphabetical order, computes hex HMAC-SHA256 of `[]byte(unsignedQuery)` with `[]byte(credential.SecretKey)`, appends `&signature=`, builds `http.NewRequestWithContext(executionContext, method, address+"?"+signedQuery, nil)` (wrapping only build errors in `binanceUnbuildableRequestError`), sets `X-MBX-APIKEY`, and sends once via `httpClient.Do(request)` with no retry. Clock evaluation moment is unchanged for all three callers: `contractOrderProxy.now()` inside `send`, `verificationProxy.now()` inside `VerifyTradingKey`, and `tierProxy.now()` inside `FetchMaintenanceMarginLadders` (still after `tierProxy.pacer.WaitForTurn`). Error mapping is identical for all three: (1) `BinanceContractOrderProxy.send` distinguishes `binanceUnbuildableRequestError` (`ContractOrderFailureOtherRefusal`, `"無法組出這個請求"`) from `Do` errors (`ContractOrderFailureUncertain`, `"連不上幣安"`), keeps 5xx/429/418/unreadable-body handling and moves `failureOf` verbatim onto `binanceErrorResponse.toContractOrderCallVo(statusCode, path)` with the exact same 7-case switch order (`marginTypePath && -4046` → `BlamesTheKey || 401` → `insufficientBalanceCodes` → `venueRefusedCodes` → `accountSettingRefusedCodes` → `orderNotFoundCodes` → `unknownOutcomeCodes` → `OtherRefusal`); (2) `BinanceTradingKeyVerificationProxy.VerifyTradingKey` maps build errors to `TradingKeyVerificationFailureUnreachable` because `http.NewRequestWithContext` errors never wrap `context.DeadlineExceeded` or a `Timeout() == true` `net.Error`, and never leaks either key; (3) `BinanceContractMaintenanceMarginTierProxy.FetchMaintenanceMarginLadders` wraps `requestError` with `"reach contract account source: %w"`, matching both `.Error()` text and `Unwrap()` chain via `binanceUnbuildableRequestError`. Characterization golden `e466e772` (`httputil.DumpRequest(request, true)`, 15 calls × 89 answers, 2,846 lines, asserting neither secret appears) reproduced green with `-race` on old code (`e466e772`) and was never edited after creation. |
| **Binance public sources & `binanceCoalescedSnapshot`** (`binance_public_source.go`, `binance_coalesced_snapshot.go`, `binance_contract_{funding_rate,market_data,symbol_lookup,trade_history}_proxy.go`, `binance_market_data_proxy.go`) | `24ff4790` | **Equivalent.** `binancePublicSource.open` preserves `pacer.WaitForTurn` → `GET` request build (`"reach %s for %s: %w"`) → `httpClient.Do` (`"reach %s for %s: %w"`) → non-200 close and `"%s answered %d for %s"` across all five callers with identical `name` labels (`"contract funding rate source"`, `"contract market source"`, `"live trades"`, `"market source"`), HTTP client timeouts (`venuehttp.NewHttpClient`), and per-page response-body closing (explicit `_ = response.Body.Close()` per loop iteration in funding rates; `defer` in `readKLines`/`ask`/`fetchLivePage`). `binancePublicSource.readKLines` + `binanceKLinePageVo.holds` (`!Before(startTime) && !After(endTime)`) preserve query parameters (`symbolParameter = "symbol"` or `"pair"`), `wiretypename.Keep(..., MarketData)`, trailing-content rejection (`answer.More()`), and window filtering. `binanceCoalescedSnapshot[Snapshot]` matches both former caches (`catalogue` and `fundingIntervals`) in every detail: TTL (`keptFor == cacheTTL`, disabled when `<= 0 || now == nil`), independent `singleflight.Group` per struct instance (so key `"snapshot"` never collides across the two caches), double-checked `recall()` under `sync.RWMutex` read lock, `context.WithoutCancel` bounded by `fetchTimeout == requestTimeout == httpClient.Timeout`, `now().Add(keptFor)` computed before write lock, errors never cached, and waiter cancellation returning `executionContext.Err()` while leaving the coalesced fetch running. |
| **Binance live stream pool & wire inlines** (`binance_live_stream_pool.go`, `binance_live_market_data_proxy.go`, `binance_live_stream_connection.go`, `binance_{contract,live}_wire.go`) | `b0b27c83` | **Equivalent.** `binanceLiveStreamPool` holds the exact 6 fields (`baseUrl`, `streamsPerConnection`, `idleConnectionGrace`, `connectionRotationAge`, `mutex`, `connections`) adjusted by the 3 `With*` options; `pool.connectionWithRoom` keeps the exact `pool.mutex.Lock(); defer pool.mutex.Unlock()` scope (released before subscribing), ended-connection pruning, capacity reuse, and dialling. `binanceKLine.tradeCount`, `binanceLiveKLine.figures`, and `binanceLiveStreamConnection.unsubscribe` are inlined verbatim with identical lock release before `subscriber.end()`. Passed `-race -count=10` (`97.681s`). |
| **Fugle candle source & intraday feed** (`fugle_candle_source.go`, `fugle_intraday_feed.go`, `fugle_intraday_live_market_data_proxy.go`, `fugle_market_data_proxy.go`, `fugle_wire.go`) | `476dc899` | **Equivalent.** `fugleCandleSource.readCandles` preserves `pacer.WaitForTurn`, path escaping (`baseUrl+"/"+url.PathEscape(symbol)+"?"+queryValues.Encode()`), `X-API-KEY` header, `wiretypename.Keep(..., MarketData)`, trailing-content check, and `fugleRefusalError` (`"market source answered %d for %s"`). `FugleMarketDataProxy.FetchKCandles` preserves `localDayOf(now())` today check (intraday vs historical with `from`/`to`), 404 wrapping (`fmt.Errorf("%w: %w on %s", kcandle.ErrMarketDataNotHeld, refusal, requestedDate)` producing identical sentinel chain and text), and converting every reported candle before window filtering. `fuglePollPace.intervalFor`, `fugleIntradayFeed.{askRound,poll}`, and `fugleLatestMinutes.advance` keep identical slowdown math, warning log, rollover emission (`finishedKCandle` with `Closed: true` strictly before `formingKCandle`), channel close on exit, and context-cancellation semantics. Passed `-race -count=10` (`14.588s`) and golden reproduction on `e466e772`. |
| **Telegram, Claude, security & yaegi** (`telegram_message_delivery_proxy.go`, `telegram_wire.go`; `claude_{assistant_proxy,turn_request,answer}.go`; `access_token_claims_memory.go`, `caching_access_token_proxy.go`; `indicator_script_{runner,shape}.go`) | `ed604316`, `da89b695`, `155c6276`, `1ecc2e0e` | **Equivalent.** **Telegram (`ed604316`):** `sendMessageAddress` inlined verbatim; build error still returns fixed `errors.New("build message request failed")` so the bot-token URL never reaches any error or log (pinned by `TestADeliveryThatCannotBeBuiltNeverSaysTheToken`); `telegramSendMessageResponse.toDeliveryFailureReasonVo` keeps all 5 conditions in exact order (`decodeError == nil && Ok` → `200 && decodeError == nil` → `401 \|\| 404` → `400 \|\| 403` with `BlamesTheChat()` → `Unreachable`). **Claude (`da89b695`):** `assistantSystemPrompt` untouched byte-for-byte; API key, model, effort, maxTokens, and cache-control wiring untouched; `claudeTurnRequest.{toTools,toMessages}` and `claudeAnswer.toAssistantReplyVo` (including cached token usage sum) are line-for-line identical and held by `assistant_requests.golden.txt`. **Security (`155c6276`):** `accessTokenClaimsMemory` moves `cachedAccessTokenEntry`, `ttl`, `maxEntries`, `mutex`, `entries`, `recall`, and `remember` verbatim with identical SHA-256 keying, `ClaimsOf` clock call order, TTL clamping against `claims.ExpiresAt`, and bounded eviction. **Yaegi (`1ecc2e0e`):** `newPreparedScript` shares preparation across single and per-element runs with identical `dataSymbols`, signature check, and Traditional Chinese error texts; `runner.answer` copies `request.Input` to exact-length `isolatedInput` and passes 3-index capped slice `isolatedInput[parameters.ReplayWindowStart(elementCount):elementCount:elementCount]` per bar; `indicatorScriptShape.readValues` inlines `readSignal` and `valueOf` with identical signal validation, texts, and slice initialization; compartment timeout/memory limits untouched (proved on Linux in CI `161196424761`). All four packages passed `-race -count=3` locally. |
| **`violatesUniqueIndex` in twelve repositories & test** (`unique_index_violation.go`, `unique_index_violation_test.go`, 12 `*_repository.go` files) | `aacf9ee9`, `78ff029a` | **Equivalent — nothing broadened.** `violatesUniqueIndex` checks `errors.AsType[*pgconn.PgError](writeError)` with `Code == "23505"` (`uniqueViolationCode`) and `ConstraintName == indexName`, matching every one of the twelve repositories verbatim: (1) `chart_drawing_board_repository.go` (`ChartDrawingBoardOwnerMarketSymbolIndex`), (2) `contract_trade_record_repository.go` (`ContractTradeOneOpenPerSymbolDirectionIndex`), (3) `conversation_repository.go` (`AssistantTurnOneRunningPerConversationIndex`; also inlines `readConversation` and `orderedQueryRecords` verbatim into `FindOne`), (4) `k_candle_contract_history_sync_run_repository.go` (`KCandleContractHistorySyncOneRunningPerSymbolIndex`), (5) `k_candle_history_sync_run_repository.go` (`KCandleHistorySyncOneRunningPerSymbolIndex`), (6) `spot_trade_record_repository.go` (`SpotTradeOneOpenPerSymbolIndex`), (7) `strategy_bot_repository.go` (`StrategyBotNameIndex`), (8) `strategy_script_repository.go` (`StrategyScriptNameIndex`; also inlines `replaceParameters` verbatim into `Update`), (9) `symbol_screening_run_repository.go` (`SymbolScreeningOneActiveRunPerOwnerIndex`), (10) `trade_tag_repository.go` (`TradeTagOwnerKindNameIndex`), (11) `trading_strategy_repository.go` (`TradingStrategyNameIndex`), (12) `user_repository.go` (`UserEmailIndex`). `SymbolScreeningProfileRepository` (which intentionally maps any `23505` without constraint name) was rightly left untouched. `78ff029a` (`TestOnlyTheNamedUniqueIndexIsTakenForItsRule`) pins exact match, wrapped match, other unique index (`StrategyBots_pkey`), FK violation (`23503`), non-DB error, and nil. |
| **`SchemaMigrator` (1,074 → 194 lines)** (`schema_migrator.go`, `schema_migrator_{rule_move,watched_symbol_move,marketplace_copy_move,trading_mode_move,partial_indexes,retirements}.go`) | `dabd059b` | **Equivalent — verified both line-by-line and via fresh PostgreSQL 17 SQL diff.** `Migrate()` executes all 54 entities and all 13 steps in identical order (`ruleMove.renameTables` → `ruleMove.prepare` → `ruleMove.moveRows` → `ownerlessTables.clearIn` → `AutoMigrate` → `symbolMove.moveSymbols` → `symbolMove.allocateCapital` → `Transaction(newMarketplaceCopyMove(tx).run)` → `tradingModeMove.run` → `retiredColumns.dropFrom` → `retiredIndexes.dropFrom` → `partialUniqueIndexes.createIn` → `retiredConstraints.dropFrom`), and `Exclusively` keeps `schemaMigrationLockKey = 7_301_002` untouched. Every data move, idempotency guard (`HasTable`, `HasColumn`, `HasIndex`, `HasConstraint`, `OnConflict DoNothing`), transaction boundary, raw SQL statement (`ALTER INDEX IF EXISTS`, `setval`, `DROP INDEX IF EXISTS`, 6 `CREATE UNIQUE INDEX IF NOT EXISTS ... WHERE`, `pg_advisory_lock`/`unlock`), and retirement list (`retiredColumns` 4, `retiredIndexes` 11, `retiredConstraints` 6, `ownerlessTables` 2, `movedRuleTables` 3, `movedRuleColumns` 3, `movedRuleIndexes` 6, `retiredStrategyBotSymbolColumns` 8, `partialUniqueIndexes` 6) is identical. **Independent PostgreSQL 17 proof (`aacf9ee9` vs `dabd059b` on `go-trading-cc-review-w27-pg`, two fresh DBs, all 37 migrator/schema/FK tests passing on both):** `pg_dump --schema-only` (4,128 lines) is byte-for-byte identical outside PostgreSQL 17's random `\restrict`/`\unrestrict` token; total normalized SQL statements are **69,441 vs 69,441** with only 4 GORM `CREATE TABLE` constraint-order differences on untouched entities (`SymbolScreeningRuns`, `contract_trade_record_tags`, `spot_trade_record_tags`); and all **22,422** custom migrator, DML, partial-index, retirement, `setval`, and advisory-lock statements match in **exact execution sequence (`exact_sequence_equal=True`)**. |

### Judgment on the implementer's question (`tradingStrategyRuleMove`, `watchedSymbolMove`, `tradingModeMove`)

Each of the three types owns a distinct historical schema transition together with its retired row/table/column definitions in its own `schema_migrator_<move>.go` file, keeping `SchemaMigrator.Migrate()` as a clear coordinator (1,074 → 194 lines) and allowing each retired migration to be deleted as a self-contained unit once no older deployment can still rely on it (`tradingStrategyRuleMove` holds 3 steps, 2 multi-use helpers, and 3 mapping tables; `watchedSymbolMove` holds 2 steps plus its retired row/columns). `tradingModeMove` is the lightest of the three (a single `run()` method with no state beyond `database *gorm.DB`), but because it owns `retiredTradingStrategyModeRow` and is explicitly marked for deletion once the rolling-deploy window closes, keeping it parallel to the other three moves as a dedicated duty is reasonable and accepted under `.claude/rules/refactoring.md` (an object with its own responsibility, not a wrapper added to evade `singleuse`).

### Independent verification of invariants

1. **Goldens, tests & expected values:** Zero existing test files and zero existing golden files modified across `e466e772^..78ff029a`. All 5 new characterization golden files (`public_requests.golden.txt`, `signed_requests.golden.txt`, `assistant_requests.golden.txt`, `requests.golden.txt`, `deliveries.golden.txt`) were created in test-only commit `e466e772`, independently reproduced green with `-race` on `e466e772` (old code), and never modified afterwards. Whole-repo `func (Test|Benchmark)` count grew `3,292 → 3,300` (+8 new, 0 dropped, 0 renamed).
2. **`singleuse` baseline (`50 → 0`, target `0`), closures & mocks:** `go run ./tools/singleuse` PASS; `go run ./tools/singleuse -count-baseline tools/singleuse/exceptions.go` = **0** (`tools/singleuse/exceptions.go` now holds solely the owner-agreed `cmd/server.registerFeatures`, with the unused `baseline` constant removed). Automated scan of every added production line in `e466e772^..78ff029a` confirmed **0** local closures (`:= func(`) disguising single-use functions. Zero feature `repository.go` interfaces or mock files were modified in Wave 27, and CI `lint` (`161196424761`) confirmed mocks are in sync.
3. **`.sdd/REVIEW.md` Sensitive paths & commit hygiene:** Every Sensitive path row in `.sdd/REVIEW.md` resolves to ≥ 1 file on disk, and every newly created sensitive file in Wave 27 is explicitly covered (`internal/infrastructure/binance/binance_signed_request.go`, `internal/infrastructure/claude/claude_{answer,turn_request}.go`, all 6 `internal/infrastructure/postgres/schema_migrator_*.go` files via `schema_migrator*.go`, and `internal/infrastructure/security/access_token_claims_memory.go`). All 13 commits (`e466e772..aad30de9`) have author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, 0 `Co-Authored-By` trailers, and English Conventional Commits.

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail conditions, behaviour regressions, race hazards, or security issues found.

- **Sensitive paths audited:** `internal/infrastructure/binance/binance_signed_request.go`, `binance_contract_order_{proxy,wire}.go`, `binance_trading_key_{verification_proxy,wire}.go`, `binance_contract_maintenance_margin_tier_proxy.go`, `internal/infrastructure/telegram/**`, `internal/infrastructure/claude/**`, `internal/infrastructure/security/**`, `internal/infrastructure/yaegi/**`, `internal/infrastructure/postgres/schema_migrator*.go`. Signing, key secrecy, bot-token URL redaction, Claude system prompt and key handling, JWT SHA-256 claims cache and expiry bounds, Yaegi slice capping and compartment memory limits, and PostgreSQL schema migration order/locks/transactions are all preserved.
- **Secrets / policy:** None (added-line policy scan found only pre-existing GORM `entity any` / documented raw SQL statements / generic type parameters / Anthropic SDK `map[string]any` schema / moved `time.Now()` in `schema_migrator_marketplace_copy_move.go`; 0 new raw SQL statements, 0 floating-point money fields, 0 hardcoded secrets).

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Wave 27 (infrastructure) **PASS** (0 Important, 0 Nit, 0 Pre-existing; `singleuse` baseline at **0**; all infrastructure unit, `-race`, storage, acceptance, and Linux memory-cap checks green). Note that CI run `52130633997` on `4d5ca0b6` passed `lint`, `storage`, `vulnerabilities`, and all `internal/infrastructure/*` packages in `unit`, while `internal/backtest/feature_test.go:469` (Wave 32 mocks, outside Wave 27) failed `unit` and should be tracked separately.

## Wave 31 — implementer

- **Date:** 2026-12-28
- **Range:** `47b471fa..8fd69a95`, the first included: 9 commits, then this document.
- **What changed:** the mocks of `tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`, `contractmarketdata`, `contractorderflow`, `livefollow` and `chartdrawing` are generated
  by mockery (testify). `watchlist` has no mock of its own; its tests changed with the features whose mocks they use. No Go file imports gomock any more.
- **No production line changed** apart from the `go:generate` line of eight `repository.go`. No test was dropped or renamed and no expected value changed.

### Features

| Commit | Feature | `EXPECT()` before | after | Test functions before and after |
|---|---|---:|---:|---:|
| `47b471fa` | `tradingsymbol` | 110 | 105 | 51 |
| `43ffbf4b` | `kcandle` | 302 | 283 | 216 |
| `aacf4696` | `contractkcandle` | 216 | 205 | 121 |
| `5a22ae80` | `kcandlesummary` | 25 | 22 | 7 |
| `00a690a7` | `contractmarketdata` | 85 | 85 | 56 |
| `ee20489e` | `contractorderflow` | 6 | 6 | 24 |
| `a0ea9dcd` | `livefollow` | 67 | 67 | 116 |
| with the others | `watchlist` | 93 | 91 | 16 |
| `24defd91` | `chartdrawing` | 34 | 34 | 18 |

- Counted are the lines with `EXPECT()` in the folder, also for mocks of other features, over the whole wave. Fewer lines come from removed `Times(0)`: testify fails an unexpected call by
  itself. In `contractkcandle` 15 went and four that changed the answer of a helper are written out.
- `8fd69a95` drops the controller that the fixtures of `tradejournal` and `strategybot` still handed around when nothing used it any more.
- Other packages changed only where they use these mocks.

### Done by hand

| Where | What |
|---|---|
| `stretchOf` | The hand-written gomock matcher is a function given to `mock.MatchedBy` |
| `daysBetween` in both `summarized_series_reader_test.go` | Takes the answer as arguments; before, the caller replaced the answer on the returned call |
| `.After(firstCall)` in `kcandle` | `.NotBefore(firstCall)` |
| `kcandlesummary`, unreadable watchlist, was `MaxTimes(1)` | Stated per case: the contracts are read once, and not at all when the spot watchlist fails |
| `contractorderflow`, running out of time, was `MaxTimes(1)` | testify fails an optional call with a number of times that never came. It is `Maybe()`, and the test counts: at most one |
| `Times(testCase.expectedSaves)` in `tradejournal` | No expectation when it is 0: `Times(0)` means "any number" in testify |
| Controllers handed on as a parameter | `t` instead, or the `t` the fixture holds |

### Proof that a wrong call still fails

One fault at a time, nothing committed. Drops and additions were put in production code, swaps in the expectations (for `contractmarketdata` in production code).

| Feature | One call dropped | One call added | Two calls swapped |
|---|---|---|---|
| `tradingsymbol` | caught | caught | no order is expected, before or now |
| `kcandle` | caught | caught | caught, except two swaps below |
| `contractkcandle` | caught | caught | all caught |
| `kcandlesummary` | not tried on its own | not tried on its own | all caught |
| `contractmarketdata` | caught | caught | caught |
| `contractorderflow` | caught | caught | caught |
| `livefollow` | caught, by the timeout of the package | caught | caught, except three swaps below |
| `watchlist` | caught | caught | no order is expected, before or now |
| `chartdrawing` | caught | caught | all caught |

- **Five swaps are not caught, and the same five were not caught by gomock** on `1d12553e`: two in `kcandle/ingestion_usecase_test.go`, one in `livefollow/follow_persistence_test.go` and two in
  `livefollow/usecase_test.go`. The two calls are identical, or one is `Maybe()`, which holds nothing back.
- In `livefollow` a dropped trim, a dropped store and a snapshot written twice make the package hang until its timeout. That fails, but late and without naming the call.

### Checks

On `8fd69a95`, rebased onto `a3b60865`:

| Check | Result |
|---|---|
| `go build`, `go vet` (also with the tags `acceptance` and `livecheck`), `golangci-lint`, `singleuse` | clean |
| `make mock` | no difference |
| `go test -race ./...` without a database | 44 packages pass; the storage tests skip |
| Tests listed by `go test -list` | 3,302 before and after |

Before that last rebase, which brought documents and one test of `backtest`:

- `go test -race ./...` with storage on a PostgreSQL of its own passed, and every commit alone passed vet or `go test -race` of the packages it touches.
- Acceptance: five journeys (`ConnectorAuthorization`, `LiveFollow`, `ChartDrawing`, `KCandle`, `TradeJournal`) failed once, on a loaded machine that had just slept. A rerun of the same
  commit on a fresh database passed all 20. The log of the failed run is lost, so **its cause is not proved**.
- Goroutines, `-race` again and again, on the first version of the conversion: `livefollow` 15 times; `contractorderflow` 60 times without
  `TestARunMayHoldTwoMillionLevelsButNoMore`, which takes 37 s under `-race`.

The faults were also put in on that first version. The files of the nine folders were the same, byte for byte, after the conversion was run again on newer tips.

### Left for the end of the phase

`go.mod` still has the `mockgen` tool, and `README.md`, `CLAUDE.md`, two rule files and three comments in `strategybot` tests still name gomock.

---

## Lead decision — no test needs a database (2026-12-28)

The owner decided to remove every test that needs a real PostgreSQL, and the acceptance tests, from this repository and from
CI. No test here needs Docker any more.

- **Cost:** SQL, migrations, unique indexes, locks and transactions are no longer checked by any test. Nor are the wiring and
  the shutdown of the built program, which only the acceptance tests saw from outside. A green CI run says nothing about them.
- **Removed:** the 486 storage tests, all in `internal/infrastructure/postgres`, with `schema.golden.txt`; the 21 acceptance
  tests in `test/acceptance` with their goldens; the `storage` job. Top-level tests: 3,323 → 2,816. Publishing waits for
  `lint` and `unit`.
- **Kept:** the 10 tests of `internal/infrastructure/postgres` that need no database (pinned column, index and foreign key
  names, stored-JSON samples, pool settings, reading a unique violation), the script memory-cap proofs on Linux, and the
  route, guard and wire type name records.
- **Weaker than before:** `persistedEntities` in `schema_pins_test.go` was compared with what the migrator syncs, which took a
  database. It is now kept by hand: an entity left out of it is not checked for pinned names.
- **Production code only the removed tests used, left in place:** `postgres.NewDatabase`, `IndicatorCalculationDomain.Symbol`.
- Earlier rounds in this report cite storage and acceptance runs. They were true when written and stay as they are.

## Wave 34, part 2 — implementer

- **Date:** 2026-12-28
- **Range:** `f6d4c5f0..4ec61ca2`, the first included: 3 commits, then this document. It sits on `4a846bcb`, which removed the storage and acceptance tests.
- **What changed:** gomock is gone. No production line, no test and no expected value changed.
- Part 1 landed as `a002b99b..befcccdf`, report `d603877f`. Its first CI run was cancelled by the next push; run 52132100558 on `6ecf58d1`, which contains it, is green.

| Commit | What |
|---|---|
| `f6d4c5f0` | `go.mod` loses `go.uber.org/mock`, the `mockgen` tool line and the two modules only that tool needed. `make mock` runs mockery alone; CI calls `make mock`, so its step needs no change |
| `95d60c04` | Three comments in the `strategybot` tests say what the testify mocks do |
| `4ec61ca2` | The testing rule with its sample, the migration table, `CLAUDE.md`, `README.md` and `.sdd/REVIEW.md` name testify and mockery only |

### Done when

| Condition | Evidence |
|---|---|
| No gomock outside `.sdd/` | No mention left but the two checksum lines of `go.uber.org/mock` in `go.sum`. `go mod tidy` keeps them, because `gin` and `quic-go` name that module; no package of ours builds with it |
| No `tests/` folder | None: `internal/config/tests/` was the last |
| `go test ./... -race -count=3` | green: 44 packages pass, no race |
| `govulncheck` after `go mod tidy` | nothing found |

- One sample in `tools/declarationdiff` still has the header `Code generated by MockGen`: the tool compares old commits, which have such files. It goes with the tool in wave 35.
- Build, vet (also with the tag `livecheck`), `golangci-lint` and `singleuse` are clean, and `make mock` makes no difference.
- No storage or acceptance run: the owner had those tests removed.
- `TestType_Behaviour` names and merging tests of the same method moved to the naming phase, as the lead decided.

---

## Waves 30 to 34 — review

- **Verdicts:**
  - **Wave 30 (tooling, `requestadmission`, `user`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 31 (`tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`, `contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing`, controller cleanup):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 32 (`strategyscript`, `indicator`, `tradingstrategy`, `symbolscreening`, `backtest`, fixture fix `546637db`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 33 (`pendingmessage`, `autoorder`, `strategybot`, `tradejournal`):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 34 (Part 1: `assistant`, `job`, synctest, benchmark/timing cleanup, `config` test move; Part 2: drop gomock/mockgen):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
- **Ranges reviewed:**
  - **Wave 30:** `79a7e9d8^..312a14fc` (8 commits: tooling `79a7e9d8`, 6 features `e37fdc89..fd309522`, report `312a14fc`)
  - **Wave 32:** `96893010^..60626ba4` (6 commits: 5 features `96893010..81a4dcc1`, report `60626ba4`) + follow-up `546637db..a3b60865` (2 commits)
  - **Wave 33:** `b8a01088^..4d5ca0b6` (6 commits: 4 features `b8a01088..46fa5cda`, reports `54ce09df`, `4d5ca0b6`)
  - **Wave 34 (Part 1):** `a002b99b^..d603877f` (8 commits: `assistant`, `job`, `cd37e7a8`, `a3bf90a6`, `083b1b50`, `edf43603`, `befcccdf`, report `d603877f`)
  - **Wave 31:** `47b471fa^..4f8ae8a8` (10 commits: 8 mock features + `watchlist` + `8fd69a95`, report `4f8ae8a8`)
  - **Wave 34 (Part 2, landed during review):** `f6d4c5f0^..3215bf30` (4 commits: `f6d4c5f0`, `95d60c04`, `4ec61ca2`, report `3215bf30`)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-28
- **PR #138 CI:**
  - Run `52207699668` on `4a846bcb` (all of Waves 30–33 + Wave 34 Part 1): **PASS** (`lint`, `unit`, `vulnerabilities`; `publish`/`deploy`/`prune` skipped)
  - Run `52209136971` on `3215bf30` (including Wave 34 Part 2 dropping gomock): **PASS** (`lint` including `make mock` clean check and Linux script memory-cap proofs, `unit`, `vulnerabilities`)
- **Ceiling:** Whole-repository Go AST audit over all 3,852 `.EXPECT()` calls (`go/parser` + `go/ast`); per-wave and per-file automated diff audit over every non-mock `.go` file in all 5 waves; full line-by-line diff review of `internal/autoorder/**`, `internal/testsupport/autoordertest/**`, and `internal/strategybot/**`; per-feature diff sampling covering all 26 converted features; full review of every documented deviation and follow-up commit; 35 independent `go test -overlay` mutations across all 5 waves (including all 6 venue order/leverage calls in `autoorder`); local execution of `go build ./...`, `go vet ./...`, `go vet -tags livecheck ./...`, `go run ./tools/singleuse` (baseline `0`), `golangci-lint run --allow-serial-runners` (`0 issues`), and `go test -race ./...` across all packages (`2,816` top-level tests; storage and acceptance suites were intentionally removed by owner decision on `0edfad89..4a846bcb`).

### 1. Translation table & whole-repo structural audit

| Check | Scope | Result |
|---|---|---|
| Cardinality on every `.EXPECT()` | All 3,852 `.EXPECT()` calls via `go/ast` | **0 missing cardinality.** Every chain terminates in `.Once()`, `.Times(n)` (125 calls), or `.Maybe()` (955 calls). The 6 helper functions assigning `calls := repository.EXPECT()` (`strategybot/bot_journal_test.go`, `tradejournal/journal_feature_test.go`) were read in full; every `calls.<Method>` ends in `.Maybe()`, matching prior `.AnyTimes()`. **0 raw `.On(...)` calls.** |
| `.Times(0)` & dynamic `.Times(n)` | Whole repository | **0 `.Times(0)` calls.** All 8 non-literal `.Times(...)` calls audited: `livefollow/follow_persistence_test.go:33` (`1 + closedKCandleQueueSize`, strictly positive) and 7 calls in `tradejournal/{contract,spot}_usecase_test.go` (`testCase.expectedCreates` / `testCase.expectedSaves`, every one guarded by `if ... > 0`). |
| Mock construction & cleanup | Whole repository | **0 `&MockX{}`, `new(MockX)`, or `NewMockX(nil)` constructions.** Every mock uses mockery's `NewMockX(t)`, which calls `mock.Mock.Test(t)` and registers `t.Cleanup(func() { mock.AssertExpectations(t) })` so unexpected calls fail immediately and missing expected calls fail at test end. |
| `.Maybe()` vs prior `.AnyTimes()` | Every modified `.go` file across Waves 30–34 | **100% 1-to-1 match** outside the 5 documented `MaxTimes(1)`/`MinTimes(1)` cases (section 3 below). Zero expectations silently weakened from required to `.Maybe()`. |
| `mock.Anything` vs `gomock.Any()` & matchers | Per-hunk audit across all 5 waves | **0 concrete matchers weakened to `mock.Anything`.** All 50 `gomock.{Len,Cond,Nil,Eq,Not}` hunks translated faithfully (`mock.MatchedBy` or typed `(*time.Time)(nil)`). The only 3 hunks with more `mock.Anything` than `gomock.Any()` are in `contractkcandle/history_syncs_test.go`, where helper `archiveAnswers(day, ...)` (which passed `gomock.Any()` for `ctx`) was inlined with exact `"BTCUSDT"` and `day`. |
| `DoAndReturn`/`Do` → `RunAndReturn`/`Run` | Per-hunk audit across all 5 waves | **0 dropped argument assertions or checks** across all 238 `RunAndReturn` conversions. |
| `InOrder` / `After` → `mock.InOrder` / `NotBefore` | Whole repository | **61/61 `mock.InOrder` calls** and all 4 `.NotBefore(...)` calls preserved (`job_leadership_lease_job_test.go:62`, `kcandle/summarized_series_reader_test.go:329`, `pendingmessage/usecase_test.go:247,315`). |
| Production code & goldens | All 5 waves | **0 production logic lines changed** outside removing `//go:generate` lines from the 25 `repository.go` files and build/tooling/docs files. **0 pre-existing goldens edited** (`every_setting.golden.txt` pure move). |
| Assertions, test names, counts & gomock removal | All 5 waves | **0 expected values edited.** Only added assertions are stricter guards on former `MaxTimes(1)` sites (`strategybot/contract_usecase_test.go:490`, `contractorderflow/usecase_test.go:232`). Test list changes are solely the two design-mandated Wave 34 items (`a3bf90a6` benchmark drop, `083b1b50` replay timing removal & rename). Reported `EXPECT()` counts verified across all 26 features. **0 `gomock` references** remain outside `.sdd/` after `3215bf30`. All commits use author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>` with no `Co-Authored-By`. |

### 2. Full review of `autoorder` and `strategybot`

- **`internal/autoorder/**` & `internal/testsupport/autoordertest/not_involved.go` (read in full, 1,060 diff lines):** Every `ContractOrderProxy` call (`FindOrder`, `FindMarketOrder`, `FindProtectiveOrder`, `ReadPositionMode`, `ReadPosition`, `PrepareIsolatedLeverage`, `PlaceLimitOrder`, `PlaceMarketOrder`, `PlaceProtectiveOrder`, `CancelOrder`, `CancelProtectiveOrder`) and `VerifyTradingKey` call carries `.Once()` (with `.Times(3)`/`.Times(5)` preserved in `TestAutoOrdersAreCarriedOutSideBySideUpToTheLimit`). All 6 `mock.InOrder` chains (`limit_entry_usecase_test.go:92,267,324`, `usecase_test.go:560,624,643`) and all `RunAndReturn` payload assertions (symbol, side, price, quantity, trigger price, reduceOnly, clientOrderID, inside-transaction checks) are preserved verbatim. Journal fixtures (`step_order_usecase_test.go`, `usecase_test.go`) keep `.Maybe()` strictly where `.AnyTimes()` existed before.
- **`internal/strategybot/**` (read in full, 4,605 diff lines across all 8 test files):** Every non-`AnyTimes` expectation gained `.Once()` (or kept `.Times(n)`), all 11 `Times(0)` expectations were dropped so unexpected calls fail the mock, every `RunAndReturn` assertion is intact, and `expectsTheRewrite` (`contract_usecase_test.go:481-496`) enforces at-most-once via `assert.Zero(t, saved.ID, "the bot is saved more than once")` on `.Maybe()` (verified every caller passes non-zero `writeDto.ID = strategyBotID`). Stale `gomock` comments in `delivery_test.go` and `round_usecase_test.go` were cleaned up in `95d60c04`.

### 3. Verification of documented deviations & follow-up commits

| Item | File / Commit | Assessment |
|---|---|---|
| `MaxTimes(1)` → per-case `Once()` / omitted | `strategyscript/delivery_test.go:609-612`, `kcandlesummary/usecase_test.go:100-103` | **Stricter:** requires 1 call on success/clean-spot cases and 0 calls on refusal/error cases (formerly tolerated 1 write on refusal). |
| `MinTimes(1)` → `Once()` | `backtest/run_usecase_test.go:614-615` | **Stricter:** pins the single status read on cancellation. |
| `MaxTimes(1)` → `Maybe()` + explicit `<= 1` assertion | `strategybot/contract_usecase_test.go:481-496`, `contractorderflow/usecase_test.go:210-232` | **Equivalent:** `assert.Zero(t, saved.ID, ...)` and `atomic.Int32` `assert.LessOrEqual(t, timesAsked.Load(), int32(1))` enforce the same 0-or-1 bound testify cannot express directly. |
| `backtestRunner.String()` | `backtest/run_usecase_test.go` (`7139521e`) | **Equivalent (test-only):** formats immutable `backtestRunID` so testify's argument formatting does not race with concurrent runner state updates under `-race`. |
| Backtest fixture fix | `backtest/feature_test.go:467-470` (`546637db`) | **Equivalent (fixture bug fix):** requires `len(fixture.heardSoFar()) > len(heardBefore)` before `close(fixture.ended)` so a subsequent no-op queue check transaction after a fast-finishing run does not double-close the channel. Golden assertions untouched. |
| `Times(expectedCreates/Saves)` guarded by `> 0` | `tradejournal/{contract,spot}_usecase_test.go` | **Equivalent:** avoids testify's `Times(0)` = unlimited trap; unexpected calls fail when expected count is 0. |
| Explicit `Return(nil)` & typed `(*time.Time)(nil)` | `tradejournal/setting_usecase_test.go`, statistics tests | **Equivalent / stricter:** explicit nil return and typed pointer matching. |
| Cross-mock `NotBefore` | `pendingmessage/usecase_test.go:247,315`, `job/job_leadership_lease_job_test.go:62`, `kcandle/summarized_series_reader_test.go:329` | **Equivalent:** verified by mutation (swapping `Abandon` before `HaltForRefusedMessage` fails `TestAQueuedMessageIsHandledInOneOrderWhateverComesOfIt`). |
| `stretchOf` (`mock.MatchedBy`) & `daysBetween` | `{kcandle,contractkcandle}/summarized_series_reader_test.go` | **Equivalent:** same date-range predicate and `.Once()` return values. |
| `testing/synctest` in `job`, benchmark/timing cleanup, `config` test move | `cd37e7a8`, `a3bf90a6`, `083b1b50`, `edf43603..befcccdf` | **Conforms to `DESIGN.md` Waves 30–34:** identical assertions inside `synctest.Test` bubbles; obsolete benchmark removed; 47,000-bar contract replay correctness/memory-cap check kept without wall-clock flake; all 11 `config` test files verified identical after stripping `config.` qualifier. |

### 4. Independent `go test -overlay` mutation verification (35 / 35 caught)

Every mutation was injected via `go test -overlay` without modifying the worktree; every single one failed the target suite:

| Wave | Feature / Call | Drop | Double / Add | Swap order |
|---|---|---:|---:|---:|
| 30 | `user` (`FindOneByEmail`, `InOrder` `FindOne`), `replica` (`Release`), `binancetradingkey` (`VerifyTradingKey`) | 2/2 caught | 2/2 caught | 1/1 caught |
| 31 | `tradingsymbol` (`Save`), `contractmarketdata` (`InOrder` sync days) | 1/1 caught | 1/1 caught | 1/1 caught |
| 32 | `strategyscript` (`Delete`), `backtest` (result `Save`, `InOrder` `ReplayAdvanced`), `symbolscreening` (`CancelUnfinished`) | 3/3 caught | 1/1 caught | 1/1 caught |
| 33 | `autoorder` — **`PlaceMarketOrder`** | caught | caught | — |
| 33 | `autoorder` — **`PlaceLimitOrder`** | caught | caught | — |
| 33 | `autoorder` — **`PlaceProtectiveOrder`** | caught | caught | — |
| 33 | `autoorder` — **`CancelOrder`** | caught | caught | — |
| 33 | `autoorder` — **`CancelProtectiveOrder`** | caught | caught | — |
| 33 | `autoorder` — **`PrepareIsolatedLeverage`** | caught | caught | — |
| 33 | `autoorder` — order swaps (entry before leverage; guards before close; open before close in reverse) | — | — | 3/3 caught |
| 33 | `strategybot` (`Save`), `pendingmessage` (cross-mock `Abandon` before `HaltForRefusedMessage`), `tradejournal` (tag `Delete`) | 1/1 caught | 1/1 caught | 1/1 caught |
| 34 | `assistant` (pending revision `Save`, `InOrder` `Reply`), `job` (`JobScheduler.StartAll` / `StopAll`) | 1/1 caught | 2/2 caught | 1/1 caught |

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No weakened mock expectation, missing cardinality, lost ordering check, production change, edited expected value, or `.sdd/REVIEW.md` fail condition found.

#### Nit

None.

#### Pre-existing

None noted in this diff.

### Next

Waves 30, 31, 32, 33 and 34 **PASS** (0 Important, 0 Nit, 0 Pre-existing; 35/35 independent `go test -overlay` mutations caught; CI green on `52207699668` and `52209136971`; zero `gomock` left outside `.sdd/`). Ready for Wave 35 (rules and documents) and final review.

---

## Wave 28 — implementer

- **Date:** 2026-12-28
- **Range:** `ea6af723..078b4453`, the first included: 10 commits, on top of `a06d91ff`.
- **What changed:** names, and three functions that only removed tests had used. Renamed by a throwaway tool over `go/types`; the mocks come from `make mock`.

| Commit | What | Files | Names |
|---|---|---:|---:|
| `ea6af723` | `NewDatabase`, `IndicatorCalculationDomain.Symbol` and `LiveFollowRosterDomain.MarketOf` are gone: nothing called them | 3 | – |
| `db4e3de2` | `UL-MAP.md` names the renamed operations and types | 1 | – |
| `1cd261fb` | `KCandleContract…` → `ContractKCandle…` | 103 | 110 |
| `247ce39d` | `List…`, `FindByID`, `FindByEmail` in the repositories | 242 | 38 |
| `dc9f5b2a` | `Check…` for a method that only judges | 57 | 25 |
| `4c68224b` | yes/no questions | 41 | 20 |
| `3b0db223` | the feature leaves its own method names | 159 | 106 |
| `02f701f1` | proxies named after what they do: `IndicatorScriptProxy`, `SecretSealProxy`, `PasswordProofProxy`, `AccessTokenProxy`, `RefreshTokenProxy`, `OpaqueIdentifierProxy` | 26 | 47 |
| `78cf4ef1` | `Backtest` leaves the `position` types a bot uses too | 17 | 13 |
| `078b4453` | `LiveStreamOccupancyDomain` → `LiveStreamOccupancy`, with its file | 3 | 2 |

Files and names leave out the generated mocks; names are distinct words in the source, locals and test helpers included.

### Proof, per commit

- Every Go file of the eight renaming commits was read token by token against the commit before, comments left out: the only tokens that differ are identifiers. **No string, number or tag differs** outside `repository_mock.go`, where mockery writes the method name.
- One golden follows, by the owner-name rule: the owner column of `route_handlers.golden.txt`, in `1cd261fb` and `3b0db223`. Its methods and paths are the same, in the same order.
- No pin was missing: `wire_type_names`, the stored JSON, the schema and the refusal texts pass unedited.
- The whole gate and an unchanged schema on `4c68224b`, `3b0db223`, `02f701f1`, `78cf4ef1` and `078b4453`. The earlier ones passed build, vet and the golden tests; the whole gate ran on `247ce39d` and `dc9f5b2a` before they were rebased, and on `4c68224b`, which contains them, after.

### Kept

- Words the user reads or the database keeps: columns, keys, JSON tags, constraint names, log texts and values, the script types, the request structs and `ContractTradeRecord`, `SpotTradeRecord`, `TradeTag`.
- `CachingAccessTokenProxy`: its prefix tells it from the proxy it wraps. `BacktestPositionDomain`: only a replay holds one.

---

## Wave 29 — implementer

- **Date:** 2026-12-28
- **Ranges:** receivers, `ctx` and `err` `25cde0b9..2650abb6`; comments `cd9391df..0f6010c9`; test names `b195e474..cbdee992`. The first of each is included: 29 commits.
- **What changed:** names of receivers, parameters and variables, comments, and names of tests. No golden and no expected value.

### Receivers, `ctx` and `err`

One commit per area, by a tool that refuses to shadow.

| Area | Receivers | `ctx` | `err` |
|---|---|---|---|
| access | `25cde0b9` | `173cdef5` | `084441b0` |
| marketdata | `c565f4c0` | `5b7dbdf4` | `a3621e2c` |
| strategies | `a2402096` | `ad7b2bd5` | `de1c9427` |
| trading | `798b3917` | `c79be83f` | `7d4a07be` |
| operation | `f534062c` | `60b168f5` | `0438a220` |
| infrastructure | `c55f0858` | `230a3621` | `2650abb6` |

- **Receivers and `ctx`: the same program.** With every receiver, parameter and local replaced by the ordinal of its declaration, the sources before and after are identical, byte for byte, in all 12 commits.
- **The binary, where DESIGN asks for the same one:** `cmd/server` built with `-trimpath`, stripped and without a build id is the same for `173cdef5`, `60b168f5` and `230a3621`. For the others it is **not** the same file: the compiler orders some variables by name. The receiver commits change the code of 1 to 18 functions each; `5b7dbdf4`, `ad7b2bd5` and `c79be83f` change none. The proof above is the one that holds.
- **`err`:** every identifier still binds to the declaration it had, or to the `err` it was merged into. Errors handled one after the other in the same block share the variable; nothing else differs.
- **Kept their longer name:** 494 errors, where `err` would shadow another or two are needed at once, and 60 derived contexts.

### Comments

| Commit | What | Proof |
|---|---|---|
| `cd9391df` | Comments wrap at 120 columns, 648 files | `declarationdiff -ignore-comments`: 0 differ, of 10385 names |
| `ee2482ca` | 249 comments on types, interface methods and refusals whose name leaves something open; about 125 Chinese comments become English; 147 files | the same: 0 differ, of 10385 names |
| `0f6010c9` | `fix(tools)`: with `-ignore-comments`, a declaration that gained its first comment counted as changed. Found by `ee2482ca`; the new case fails without the fix | its own test |

- Both comment commits were also compared token by token without `declarationdiff`: no file differs in anything but comments.
- One line stays longer than 120: a `//nolint` in `binance_live_stream_connection.go`, which must stay on its line. Chinese left in comments quotes words of the product.

### Test names

The reviewed list is `TEST-NAMES.md` (`b195e474`), committed before the first rename.

| Commit | What | Tests |
|---|---|---:|
| `69ab0f50` | 16 tests that differed in literals only become 7 tables; the message names each | −9 |
| `93d4bf98` | access | 215 |
| `1a3c9aa0` | market data | 622 |
| `255aeb18` | strategies | 731 |
| `9d227c26` | trading | 503 |
| `56e3bb34` | operation | 398 |
| `cbdee992` | infrastructure, with the two names `ci.yml` asks for | 324 |

- **Only names:** the old files with the names of the list put in are the new files, byte for byte, in all 317 files of the six commits.
- **Count:** 2816 → 2807, the 9 merged ones. Seven tests of one function keep their bare name.
- **Not merged:** three more pairs have the same shape but check different promises.
- Older specs under `.sdd/` still say the old test names; `TEST-NAMES.md` translates them.

### Checks

- Whole gate and an unchanged schema on `2650abb6`, `cd9391df`, `0f6010c9` and `cbdee992`: build, vet (also `livecheck`), `golangci-lint`, `singleuse`, every test with `-race`. 0 failed. `make mock` makes no difference.
- No database test exists to run. These waves touch no SQL.
- CI: green on `078b4453` (52212652920), `2650abb6` (52213180110), `0f6010c9` (52213885827) and `cbdee992` (52214309611).

### For wave 35

- The testing rule does not say `TestType_Behaviour` yet.

---

## Wave 35 — implementer

- **Date:** 2026-12-28
- **What changed:** documents, and `tools/declarationdiff` is gone. No production line, no expected value.

| Commit | What |
|---|---|
| `docs(rules): the code lives in feature folders` | 「遷移狀態」 and every sentence about code that has not moved are gone. The import level check is described beside the levels. New: `TestType_Behaviour`. The exception for entities of other features (D7) stays in the table of differences. `tools/testshards`, which never existed, is no longer named |
| `docs(review): follow the code to its new places` | `repositories.go`, `proxies.go` and `background_jobs.go` were cut out of `cmd/server/dependencies.go` and are Sensitive like it. Every other path was checked: each matches a file |
| `docs: describe the new tree in the README` | The tree, and the steps for a new table, a new interface and a new job |
| `docs(ul-map): name the types as they are called now` | Six rows named types that are gone. 168 rows said "not implemented" although the code has a name; they name it now |
| `build: drop declarationdiff` | The tool and its 2 tests: 2807 → 2805 |
| `docs(refactor): record the reviews and the pull request` | This section, the summary below, `PR.md`, and section 6 of `DESIGN.md` |

- `git grep -nE 'internal/(application|controller|domain)/|gomock' -- ':!.sdd/2026-*'` finds nothing. No document outside the
  dated `.sdd/` folders tells anyone to run storage or acceptance tests, or Docker for tests.
- **Left:** 159 rows of `UL-MAP.md` still carry the old blank. Many are a rule or a number without a type of its own. A note at the
  top says that the blank does not mean the feature is missing. The names filled in were checked to exist; whether each is
  the best one for its term is for a reader who knows the business.

---

## Summary

Written by the implementer of wave 35 from the rounds above. It adds no verdict of its own.

| Waves | Content | Verdict of the independent review |
|---|---|---|
| 0, 1a | Pins and guards; the cuts | PASS |
| 1b | One registrar per feature | FAIL, then PASS in round 2: the start read the server binary before the trusted proxies |
| 2–15 | The moves | PASS |
| 16, 17 | Infrastructure, jobs, composition root | PASS |
| 18–27 | Shape | PASS |
| 28, 29 | Names, receivers, comments, test names | PASS (one Nit: three tool test names with a double underscore, fixed before the merge) |
| 30–34 | testify and mockery | PASS |
| 35 | Rules and documents | no independent review: documents only; the lead checked the "Done when" grep and that CI is green |

- **Important findings:** one, in wave 1b, fixed.
- **Behaviour:** the reviews found no change left in it, except the fixes that stand as `fix` commits of their own.

### Known gaps

1. **No test talks to a database** (owner decision, 2026-12-28). SQL, migrations, unique indexes, locks, transactions, and the start and
   shutdown of the built program are checked by nobody. The last runs of the storage and acceptance tests are in the rounds of waves 27 and 31 to 34.
2. `persistedEntities` in `schema_pins_test.go` is kept by hand: an entity left out is not checked for pinned names.
3. The recorded backend answers in `go-trading-mcp` are kept by hand (section 6 of `DESIGN.md`).
4. Three `InOrder` pairs in the `tradejournal` tests do not notice when the two answers are swapped. Older than this work.
5. An open contract trade with leverage 0 divides by zero (`internal/tradejournal/contract_outcome_domain.go`). Older than this work;
   the API refuses to store one.
6. Left for later: imports of another feature's entities and domain models (D7), and the functions with more than five steps that
   the shape waves list with a reason each.

---

## Waves 28 and 29 — review

- **Verdicts:**
  - **Wave 28 (names and unused-function removal):** **PASS** (0 Important, 0 Nit, 0 Pre-existing)
  - **Wave 29 (receivers, `ctx`, `err`, comments, `declarationdiff` fix, test merges and test names):** **PASS** (0 Important, 1 Nit, 0 Pre-existing)
- **Ranges reviewed:**
  - **Wave 28:** `ea6af723^..078b4453` (10 commits: unused-function removal `ea6af723`, `UL-MAP.md` `db4e3de2`, 8 rename commits `1cd261fb..078b4453`)
  - **Wave 29 — receivers / `ctx` / `err`:** `25cde0b9^..2650abb6` (18 commits: 6 receiver commits `25cde0b9..c55f0858`, 6 `ctx` commits `173cdef5..230a3621`, 6 `err` commits `084441b0..2650abb6`)
  - **Wave 29 — comments & tool fix:** `cd9391df^..0f6010c9` (3 commits: 120-col wrap `cd9391df`, exported doc comments & Chinese→English comment translation `ee2482ca`, `declarationdiff` fix + test `0f6010c9`)
  - **Wave 29 — test names & merges:** `b195e474^..cbdee992` (8 commits: `TEST-NAMES.md` `b195e474`, 16→7 table merges `69ab0f50`, 6 area test-rename commits `93d4bf98..cbdee992`)
  - **Report:** `57090309` (1 commit; total 40 commits in `ea6af723^..57090309`)
- **Reviewer:** Gemini (independent fresh session, different model from author)
- **Date:** 2026-12-28
- **PR #138 CI:**
  - `078b4453` (Wave 28 tip, run `52212652920`): **PASS**
  - `2650abb6` (Wave 29 receivers/`ctx`/`err`, run `52213180110`): **PASS**
  - `0f6010c9` (Wave 29 comments, run `52213885827`): **PASS**
  - `cbdee992` (Wave 29 test names, run `52214309611`): **PASS**
  - `57090309` (reviewed head, run `52214842176`): **PASS** (`lint` job `161466917030`, `unit` job `161466917263`, `vulnerabilities` job `161466917255`; `publish`/`prune`/`deploy` skipped). Verified in `lint` log `161466917030`: `singleuse` baseline `146 on main, 0 here`, `make mock` clean, and both renamed Linux script memory-cap proofs (`TestIndicatorScriptProxy_CompartmentStopsAScriptThatEatsPastTheMemoryCap` with all 4 subtests and `TestIndicatorScriptWorker_WorkerCapsItsMemoryBeforeServing`) ran and passed with 0 skips.
- **Ceiling:** Independent token-level and AST/binding verification across every non-mock Go file in all 40 commits (`go/scanner`, `go/parser`, `go/ast`), full diff audit on all money and auth production files (`autoorder`, `binancetradingkey`, `connectorauthorization`, `requestadmission`, `strategybot`, `telegramdelivery`, `user`, `infrastructure/security`, `infrastructure/binance` signed/order/key files), full line-by-line audit of `ea6af723`, `0f6010c9`, and all 7 merged test tables in `69ab0f50`, independent `declarationdiff -ignore-comments` execution, and full local gate on `57090309` (`go build ./...`, `go vet ./...`, `go vet -tags livecheck ./...`, `golangci-lint run --allow-serial-runners` = `0 issues`, `go run ./tools/singleuse` baseline = `0`, `make mock` = 0 diff, `go test -race ./...` = 44/44 tested packages green, `go test -list . ./...` = `2,807`). Storage and acceptance suites were intentionally removed by owner decision on 2026-12-28.

### Verification summary

| Area | Check | Result |
|---|---|---|
| **Unused code removal (`ea6af723`)** | Verified `postgres.NewDatabase`, `IndicatorCalculationDomain.Symbol`, and `LiveFollowRosterDomain.MarketOf` had zero callers at `ea6af723~1` | **Confirmed.** `git grep` across all `*.go` files at `ea6af723~1` found only declarations (`database.go:65`, `indicator/domain.go:216`, `tradingsymbol/live_roster_domain.go:73`); `NewDatabaseWithPool` kept the log-filtering doc note. |
| **Wave 28 token & golden integrity (`1cd261fb..078b4453`)** | Token-by-token scan (`go/scanner`, comments excluded) across all 647 non-mock `.go` file edits + full inspection of `random_opaque_identifier_proxy.go` → `opaque_identifier_proxy.go`; diff of all goldens and frozen names | **0 non-identifier token diffs** across all 647 files (no column, stored key, JSON tag, constraint name, log text, error text, or value changed). All `71` `XxxRequest` structs, `18` `*AssistantArgument*` structs, `6` script VO types (`KCandleVo`, `ContractKCandleVo`, `PriceLineVo`, `OrderFlowFootprintVo`, `OrderFlowPriceLevelVo`, `SignalVo`), and `3` GORM join-column entities (`ContractTradeRecord`, `SpotTradeRecord`, `TradeTag`) are untouched. Only `cmd/server/testdata/route_handlers.golden.txt` changed (`68` owner-column updates across `141` lines; `0` path, method, or order changes); `wire_type_names.golden.txt`, `route_guards.golden.txt`, and stored-JSON goldens are byte-identical. |
| **Wave 28 completeness** | Repo-wide grep at `57090309` for leftover old names | **Complete.** Remaining `KCandleContract` occurrences are solely frozen `KCandleContractRequest` and the four pinned GORM table names (`KCandleContracts`, `KCandleContractHistorySyncRuns`, `KCandleContractSummaries`, `KCandleContractSummaryDays`). `0` `FindAll`/`FindIn`/`FindPage`/`FindOne` methods remain in `repository.go` or `postgres/*.go`; `0` old technique-named proxies or `LiveStreamOccupancyDomain` remain; remaining `Require*` are permission checks (`RequireOwnership`), remaining `Admit*` spend/record or return bool (`Admits`), and `BacktestPositionDomain` stays because only replays hold one. |
| **Wave 29 receivers & `ctx` (`25cde0b9..230a3621`)** | Re-ran normalized-source proof (replacing every receiver, parameter, and local variable by declaration ordinal) across all 12 commits (`939` non-mock `.go` files); verified mock regeneration | **939 / 939 files identical** after normalizing receiver/param/local names (the only raw parser quirk was struct-field keys in composite literals like `closeStep{run: run}` → `closeStep{run: r}`). All 23 `repository.go` interface parameter updates (`executionContext` → `ctx`) have matching regenerated `repository_mock.go` files (`make mock` clean). |
| **Wave 29 `err` merges (`084441b0..2650abb6`)** | Token scan + parallel old/new AST binding, shadowing, closure/`defer`/`go` capture, named-return, and read-after-overwrite analysis across all 6 commits (`471` non-mock `.go` files), plus direct inspection of all 34 production `:=` → `=` hunks and full read of money/auth diffs | **0 unexpected token diffs** (only identifier renames and `59` `:=` → `=` merges). Across all **311 merged `err` groups** (both `:=` → `=` and same-block `y, err := ...` re-bindings): **0** shadowing/split alerts, **0** reads of a former error after an overwrite, **0** captures by an inner closure/`defer`/`go`. The single named-return merge (`internal/assistant/owned_conversation_usecase.go:52-66`, `Reserve`) has no `defer` and no naked `return`, and every return path explicitly supplies all three values, so behaviour is unchanged. |
| **Wave 29 comments & tool fix (`cd9391df..0f6010c9`)** | Re-ran `declarationdiff -ignore-comments` on `2650abb6..cd9391df`, `cd9391df..ee2482ca`, and `2650abb6..ee2482ca`; token-scanned all `648 + 147` files; scanned all Go comments at `0f6010c9` for Han characters; audited & ran `0f6010c9` | `declarationdiff -ignore-comments` printed **`0 differ, of 10385 names`** on all three ranges. Token scan confirmed **0 non-comment token diffs** across all `648` (`cd9391df`) and `147` (`ee2482ca`) files — zero user-facing Chinese text changed. Only `13` comments retain Han characters at `0f6010c9`, every one an English comment quoting a Traditional Chinese product term. `0f6010c9` fixes `tokenReader.Comment` when `ignoreComments` is set and adds a dedicated table test case (`go test ./tools/declarationdiff/...` PASS). |
| **Wave 29 test merges & test names (`b195e474..cbdee992`)** | Line-by-line comparison of all 7 merged tables (`16` old tests) in `69ab0f50`; automated comparison of `TEST-NAMES.md` against all `316` Go files in `93d4bf98..cbdee992`; test count and `.github/workflows/ci.yml` check | All `16` merged tests preserve every case, input, mock expectation, and expected value verbatim across the `7` tables (`2,816 → 2,807`, `-9` strictly from `69ab0f50`). All `2,793` `TEST-NAMES.md` entries match `93d4bf98..cbdee992` with `0` unused entries and `0` non-comment code diffs (only 120-column re-wrapping of doc comments in 10 files). Both memory-cap names in `.github/workflows/ci.yml:125` match the renamed tests in `internal/infrastructure/yaegi/` verbatim and passed in CI job `161466917030`. |
| **Commit hygiene (`ea6af723..57090309`)** | Author/committer and trailer check across all 40 commits | `40/40` commits authored and committed by `CodeMachine0121 <CodeMachine0121@gmail.com>`, `0` `Co-Authored-By` trailers, English Conventional Commits. |

### Review findings (Pass A: integration/bug + Pass B: security)

#### Important

None. No `.sdd/REVIEW.md` fail condition, behaviour change, shadowing regression, stale mock, broken golden, or security issue found across Waves 28 and 29.

- **Sensitive paths audited:** `internal/autoorder/**`, `internal/binancetradingkey/**`, `internal/connectorauthorization/**`, `internal/requestadmission/**`, `internal/strategybot/**`, `internal/telegramdelivery/**`, `internal/user/**`, `internal/infrastructure/security/**`, `internal/infrastructure/binance/binance_{signed_request,contract_order*,trading_key*}.go`, `internal/infrastructure/telegram/telegram_message_delivery_proxy.go`, `.github/workflows/ci.yml`. All auth, session rotation, secret sealing, real-money order execution, and CI memory-cap guard behaviour is preserved.

#### Nit

1. **`tools/singleuse/baseline_count_test.go:13` and `tools/singleuse/single_use_check_test.go:13,102`** (also `tools/declarationdiff/declaration_diff_test.go:67,190`, removed in Wave 35) — Test functions that already carried a single underscore in `TestType_Behaviour` form gained a second underscore (`TestBaselineCount__Run`, `TestSingleUseCheck__Run`, `TestSingleUseCheck__CodeThatCannotBeReadIsNotTakenForGood`), mirroring `TEST-NAMES.md:2681-2690`.
   - *Scenario:* Running `go test -run '^TestSingleUseCheck_Run$' ./tools/singleuse` matches zero tests (`testing: warning: no tests to run`) because of the extra underscore; all tests still execute and pass in full-package runs (`go test ./...`).

#### Pre-existing

None noted in this diff.

### Next

Wave 28 **PASS** (0 Important, 0 Nit) and Wave 29 **PASS** (0 Important, 1 Nit). Both waves are cleared for merge; Wave 35 (`f8fe0a98..786e1f35`) remains to be reviewed separately.
