# Brief: Conventional Code

**Status:** wave 0. Decisions 1 to 9 are the owner's, L1 and L2 the lead's (2026-12-25); the assumptions at the end are the
author's.

## Goal

The backend gets the structure, function shape, names and tests of the Cajex conventions in `.claude/rules/**`: one folder
per feature instead of one folder per layer. **Nothing anyone outside can see changes.** This covers phases 3 to 7 of the
refactor plan. Phases 0 (safety net) and 1 (bug fixes) are on `main`.

## Decisions of the owner

| # | Decision |
|---|---|
| 1 | The whole backend refactor is **one pull request** from `refactor/conventional-code`. A draft is opened with wave 1 so that CI runs. Many small commits, never squashed |
| 2 | Each wave is reviewed on its commit range before the next one starts |
| 3 | No feature is developed meanwhile |
| 4 | Behaviour never changes. The safety net of Phase 0 and all tests stay green, and no expected value is edited |
| 5 | External names stay: 141 routes, JSON fields, 153 environment variables, tables and columns, assistant tools |
| 6 | gomock becomes `testify/mock` + mockery in this pull request, in its last waves |
| 7 | Text people read stays Traditional Chinese |
| 8 | Market data is refactored like everything else |
| 9 | Defaults D3 to D15 of the plan apply, see below |

| Default | Meaning here |
|---|---|
| D3 | `XxxService` and `XxxApplication` become one `XxxUseCase` |
| D4 | Spot and contract twins stay two packages and share only rules that are truly the same |
| D7 | A feature may still import another feature's entities and domain models; no new pair is added |
| D8 | `now func() time.Time` replaces `IClockProxy` as each feature moves |
| D9 | A DTO at three or more values; `(viewerID, id)` stays two arguments |
| D10 | `autoorder` and `pendingmessage` are features of their own |
| D11 | Merge commit, every commit kept |
| D14 | Job intervals where 0 does not mean "off" stay as they are |
| D15 | Receivers are renamed by a tool, last |

## Decisions of the lead

| # | Decision |
|---|---|
| L1 | Go package and type names that show in the error texts of the API, the assistant and scripts are kept byte for byte. The names of the `XxxRequest` structs are frozen |
| L2 | `registerFeatures` and up to 11 methods that only frame a lock may stand in `tools/singleuse/exceptions.go`, from wave 17 on, each with its reason |

## Size, measured on `d97d9bc`

| | Files | Lines |
|---|---:|---:|
| Production code (`cmd`, `internal`) | 1,000 | 76,596 |
| Generated mocks | 70 | 7,104 |
| Tests | 458 | 124,056 |

| Measure | Count |
|---|---:|
| Tests, from `go test -list . ./cmd/... ./internal/...` | 3,160 |
| Test files that use gomock / `EXPECT()` calls | 190 / 3,841 |
| Baseline entries of `tools/singleuse` | 146 |
| Lines of `cmd/server/dependencies.go` | 1,324 |
| References that point up or sideways between features | 158, in 42 pairs of features |
| Unexported names used across a future feature border | 55 names, 120 places |

Since the inventory at `4065d8e`, three production files are new: `submitted_decimal_vo.go`,
`optional_submitted_decimal_vo.go`, `submitted_decimals_vo.go`. No production file was removed or renamed.

## Areas

| Area | Features |
|---|---|
| Shared vocabulary | `market`, `position` |
| People and access | `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey` |
| Market data | `tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`, `contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing` |
| Strategies | `strategyscript`, `indicator`, `tradingstrategy`, `backtest`, `symbolscreening` |
| Trading | `strategybot`, `pendingmessage`, `autoorder`, `tradejournal` |
| Assistant and operation | `assistant`, `replica`, `internal/job`, `internal/config`, `cmd` |
| Infrastructure | `postgres`, `binance`, `fugle`, `marketrouting`, `venuehttp`, `yaegi`, `claude`, `telegram`, `security` |

## Out of scope

- Any change of behaviour, except the fixes of wave 0 and bugs found on the way, each in its own `fix` commit.
- Read models that remove the remaining imports of entities between features (D7).
- The six `CREATE UNIQUE INDEX … WHERE` statements and the one-time data moves in `SchemaMigrator` (D12 is open).
- Bad external names, 502 answers that carry raw error text, job intervals (D14), merging the spot and contract products.

## Assumptions

| # | Assumption | Why |
|---|---|---|
| A1 | The branch was fast-forwarded from `4065d8e` to `d97d9bc` before anything was written | It held no commit of its own and lacked phases 0 and 1 |
| A2 | A small formatter keeps the Go package names in error texts | How L1 is carried out: the texts would otherwise change with every move |
| A3 | `chartdrawing` and `watchlist` sit on level 5, not 3 and 4 | They use `contractkcandle` (level 4). Only `assistant` uses `chartdrawing`, and nothing uses `watchlist` |
| A4 | `SubmittedDecimalVo` and its two companions go to `internal/utilities/submitteddecimal` | Seven features read requests with them and none owns them. They are a technical guard, not a trading rule |
| A5 | Wave 0 adds a small acceptance suite over HTTP | Every unit test changes its package and its mocks in this work. These tests do not |
| A6 | Test files move with the code they test. Only mocks and test names wait for the last waves | A moved package with tests elsewhere cannot use the mocks beside it |
| A7 | Private methods that only frame a lock may stay, within the limits of L2 | The architecture rules allow them; the tool still reports them |
| A8 | Only tests of the same method that differ in input are merged into tables | Turning all of them into tables adds risk and proves nothing |
| A9 | Sizes of waves 18 to 34 are guesses | They depend on what the earlier waves leave. Each is measured when it starts and split at a feature border if it is too large |
