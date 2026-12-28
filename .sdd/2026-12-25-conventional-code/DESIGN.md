# Design: Conventional Code

Read [BRIEF.md](BRIEF.md) first. The inventories are in `works/2026-12-25-conventional-refactor/` of the project folder:
`BACKEND-FEATURE-MAP.md` with `FEATURE-MAP.csv` (**map** below), `BACKEND-DOMAIN.md` (**DOM**), `BACKEND-APP-DELIVERY.md`
(**APP**), `BACKEND-INFRA-TESTS.md` (**INF**). Where this file differs from them, this one holds.
"Tried" means it was run on `d97d9bc` with Go 1.27.5 on 2026-12-25, outside the repository.

## 1. Target

Tree, roles and import levels are in `.claude/rules/architecture/go-package-by-feature.md`. Each file's target is in the
`target_path` column of `FEATURE-MAP.csv`. This section holds only what differs.

### 1.1 The map, brought up to date

Checked with a type checker over today's code: all 1,067 rows still name an existing file.

| Change | Detail |
|---|---|
| Three new rows | `internal/domain/models/vo/{submitted_decimal,optional_submitted_decimal,submitted_decimals}_vo.go` → `internal/utilities/submitteddecimal/vo.go`, wave 2 |
| `chartdrawing`: level 3 → 5 | It reads a contract series through `KCandleContractService`, and `contractkcandle` is on level 4 |
| `watchlist`: level 4 → 5 | It starts the catch-up of `contractkcandle`, which is on the same level |
| Wave numbers | Section 5 of this file replaces the `wave` column |

### 1.2 Levels after the cuts

| Level | Features |
|---:|---|
| 0 | `market`, `user`, `requestadmission`, `replica` |
| 1 | `connectorauthorization`, `telegramdelivery`, `tradingsymbol` |
| 2 | `binancetradingkey`, `kcandle` |
| 3 | `contractmarketdata` |
| 4 | `contractkcandle` |
| 5 | `chartdrawing`, `contractorderflow`, `kcandlesummary`, `livefollow`, `position`, `watchlist` |
| 6 | `pendingmessage`, `strategyscript` |
| 7 | `autoorder`, `indicator`, `tradingstrategy` |
| 8 | `backtest`, `strategybot` |
| 9 | `assistant`, `symbolscreening`, `tradejournal` |

Every reference that points up or sideways today is covered by a cut (section 5, wave 1) or a consumer-side interface.
Freedom from cycles is derived from this graph; the compiler proves it feature by feature.

### 1.3 Interfaces

- An interface moves whole with the feature that owns the data. Old layers go on using it there.
- When a consumer moves, its own `repository.go` gets a small interface with only the methods it calls.
- An interface that points upwards uses only the consumer's own types. The ones in the map, section 4.3, plus one it missed:

| Consumer | Provider | Interface |
|---|---|---|
| `requestadmission` | access token proxy, owned by `user` | `IAccessTokenReader` with `UserIdentifiedBy` |

- `now func() time.Time` replaces `IClockProxy.Now`. `Sleep` is used by `kcandle`, `contractkcandle`, `backtest` and
  `symbolscreening`; they get a second function, `sleep func(time.Duration)`.

## 2. Names that leak out of the process

Phase 0 found that Go puts names of packages and types into error texts. Tried:

| Request | Answer today | After a plain move |
|---|---|---|
| `POST /k-candles` with `[]` | `json: cannot unmarshal array into Go value of type models.KCandleRequest` | `… of type kcandle.KCandleRequest` |
| `POST /backtests` with `{"recurringDeposit":1}` | `… Go struct field BacktestRequest.recurringDeposit of type models.RecurringDepositRequest` | `… of type backtest.…` |
| `POST /backtests` with `{"portfolio":{"weights":1}}` | `… of type vo.SubmittedDecimalsVo` | `… of type submitteddecimal.…` |
| A script that returns `k[0]` as a number | `算式無法解讀：3:90: cannot use type vo.KCandleVo as type float64 in map literal` | `… type kcandle.KCandleVo …` |

No test of today sees any of these, so the move would change answers while everything stays green.

| Source | Places |
|---|---|
| Handlers that answer with `bindError.Error()` | 48 of 58 binds |
| Assistant tools: `參數不是合法的 JSON: %w` | all decodes in `assistantqueries`; the assistant reads the text |
| Script errors, from the interpreter | `vo.KCandleVo`, `ContractKCandleVo`, `PriceLineVo`, `OrderFlowFootprintVo`, `OrderFlowPriceLevelVo`, `SignalVo` |
| Decoding an answer of Binance, Fugle or Telegram | the wrapped decode errors in `infrastructure`; 32 handlers send raw text with 502 |

**Solution:** `internal/utilities/wiretypename`, a stateless text formatter. It replaces the package name in the text with
the one of today and leaves the error chain as it is.

```go
// Keep returns err with the package names an answer has always shown. label is the package the type stood in.
func Keep(err error, label string) error
```

- For a `*json.UnmarshalTypeError` whose type is one of ours: a name that ends in `Vo` gets `vo`, any other gets `label`
  (`models`, `assistantqueries`, `marketdata`, `exchange`, `messaging`). `[]` and `*` in front stay.
- For scripts, a second function replaces the qualifier of exactly the six types above, where the worker builds its message.
- **The type names are shown too, so they are frozen:** every `XxxRequest`, every assistant argument struct, the six types
  above and any venue wire type a pin names. No wave renames them, not even for `KCandleContract` → `ContractKCandle`.

## 3. How "nothing changed" is proved

### 3.1 Every commit

```bash
go build ./... && go vet ./... && go vet -tags livecheck ./...
golangci-lint run && go run ./tools/singleuse
go test ./...          # affected packages while working, everything before the push
```

At the end of a wave also: `go test ./... -race`; `make mock` followed by a clean `git status`; the list of tests before and
after; green CI on the draft pull request. Since 2026-12-28 there are no storage or acceptance tests (owner decision, recorded
in `REVIEW-REPORT.md`), so `schema.golden.txt`, the foreign key names and the acceptance suite below no longer guard anything.

### 3.2 What each guard sees

| Guard | Sees | May its record change? |
|---|---|---|
| `schema.golden.txt`, foreign key names | tables, columns, indexes, constraints | never |
| Stored-JSON samples and tag check | keys of everything stored as JSON | never |
| `route_guards.golden.txt` | the 141 routes and their guards, in order | never. `guardLabels` in the test follows a moved middleware |
| `route_handlers.golden.txt` | which handler answers a route | only names, in a commit that renames a handler |
| Refusal texts | wording, sentinel, status code | never. A call in a test may follow a method that moved |
| **New:** wire type names | section 2 | never |
| **New:** acceptance suite | the program from outside: HTTP, PostgreSQL, script compartment, shutdown | never |
| **New:** `tools/declarationdiff` | whether a move edited any declaration | – |
| **New:** import levels | a feature that imports an old layer, its own level or a higher one | shrinks to nothing |
| `backendanswers -check` in `go-trading-mcp`, until it was removed (section 6) | recorded answers the connector relies on | never |

### 3.3 `tools/declarationdiff`

`go run ./tools/declarationdiff <base> <head>` reads both commits and compares every top-level declaration, with its comments
and tags, by name and text. It ignores the file a declaration is in, white space and the names of our own packages in front of
a name. It prints what is added, gone or changed.

Tried with a prototype, over 10,203 names, in 0.7 seconds:

| Change | Result |
|---|---|
| None | 0 differ |
| `market_domain.go` moved to another package, qualifiers dropped | 0 differ |
| One `return true` turned into `return false` after the move | `changed method MarketDomain.IsOpen` |

So the reviewer of a move reads the printed list instead of thousands of moved lines. `-rename Old=New` takes the type renames
of a commit into account. **It does not see** a qualifier exchanged for another package's type of the same name; the compiler
and the tests do. Package clauses, imports and comments outside declarations are for the reader.

### 3.4 The same binary

A commit that renames only receivers, parameters or local variables must build the same program:

```bash
go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o out ./cmd/server && shasum -a 256 out
```

Tried: renaming one receiver through a whole file keeps the hash; changing one letter of a text changes it. Do it for
`cmd/server` and `cmd/migrate`. It works only while line numbers stay the same, so comments are wrapped in another commit,
which `declarationdiff -ignore-comments` checks.

### 3.5 Numbers that move one way

| Number | Start | Rule |
|---|---:|---|
| Tests in `cmd` and `internal` | 3,160 | Never fewer. Only the last waves merge tests, listed by name in the commit |
| `singleuse` baseline | 146 | Never more; targets in section 5. CI compares it with `main` only, so each review checks the wave's target |
| `EXPECT()` on gomock | 3,841 | 0 after wave 34 |

### 3.6 Prove that the guards bite

At the end of wave 0, on a scratch commit that is thrown away. The results go into `REVIEW-REPORT.md`.

| Break | Must fail |
|---|---|
| Move `KCandleRequest` without `Keep` | wire type names |
| Take the sign-in guard off one route | route guards |
| Move an entity with a JSON column out of `entities/` and leave it out of the list | stored-JSON tag check |
| Change one line inside a moved function | `declarationdiff` prints it |
| Give a request field the type `[]decimal.Decimal` through an import alias | amount guard |

## 4. Rules for all waves

- **One wave, one commit range, one review.** The review names `<last commit before>..<last commit>` and adds a round to
  `REVIEW-REPORT.md` here, by another model than the author. The next wave starts after PASS and green CI. Findings are
  fixed in new commits, at most three rounds.
- **A commit does one kind of thing:** move, rename, or change shape. Never two.
- **Size:** at most about 3,000 changed lines that are not a pure move. Larger: split at a feature border.
- Old layers may import moved features; a moved feature never imports an old layer.
- Author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, no `Co-Authored-By`. English Conventional Commits that
  say what changed, without wave numbers. No squash, no force-push, no rebase of a reviewed commit. A fix that reaches
  `main` meanwhile is merged into the branch.
- A bug found on the way is a `fix` commit of its own with a test that fails before it.

### 4.1 Things that follow a moved file

In the **same commit** as the file:

| Names a path | What to do |
|---|---|
| `.sdd/REVIEW.md`, Sensitive paths | check the new path, delete the old one |
| `tools/singleuse/exceptions.go` | the entry gets the new package path; the count stays |
| `.github/workflows/ci.yml`, script memory cap: `./internal/infrastructure/script/...` | wave 16. It then runs `./internal/infrastructure/yaegi/...`; both proofs are still asked for by name |
| `.github/scripts/storage-packages.sh` | finds the storage tests by what they read; nothing to do. Compare the number that ran |
| CI step for stale mocks | finds gomock files anywhere; nothing to do until wave 30 |
| `guardLabels` in `cmd/server/route_guards_test.go` | the key follows the middleware, the label stays |
| `testdata/` | moves with its test, bytes unchanged |
| README sections that name a folder | wave 35, except commands somebody runs; those at once |

### 4.2 The commits of a move

Four steps per feature, each a commit, or a few for a large feature:

| Step | Commit | Content | Proof |
|---|---|---|---|
| a | `refactor(<feature>): move it to its feature folder` | `git mv`, **one old file to one new file**, with tests, `testdata` and interfaces; package clauses, qualifiers, imports; mocks regenerated as `repository_mock.go` | `git diff -M --stat`; `declarationdiff` prints nothing outside interfaces and test helpers |
| b | `refactor(<feature>): gather it into role files` | files joined into `domain.go`, `dto.go` … as `target_path` says | `declarationdiff` prints **nothing** |
| c | `refactor(<feature>): register its own routes` | `XxxController` → `XxxHandler`; the registrar of wave 1 becomes `Register(router, Deps)` | route goldens; `declarationdiff -rename` |
| d | `refactor(<feature>): take the time from a function` | `IClockProxy` → `now`; small interfaces for what it uses of other features | tests; assertions untouched |

**A feature that asks for the time or has mocks takes the steps in the order d, a, b, c.** A feature folder may not import
`domain/interface`, where `IClockProxy` is, and a test inside the package cannot use `domain/interface/mocks`, which
imports the feature again. So the clock goes before the move.

**Names in `route_handlers.golden.txt`** change in the commit that renames the handler, and only there: the owner column of
the types renamed in that commit, never a path, a method, the order or a guard. The commit message lists the lines.
`route_guards.golden.txt` stays byte-identical.

Step b is separate because git cannot follow several files that become one. `Service` and `Application` keep their names
until the shape waves. Files over about 600 lines are split by duty in the shape waves, not here.

**Tests** join the package of the code. 48 test files use a feature on the same or a higher level (`strategyscript` 8,
`autoorder` 5, and others). Inside the package that would be an import cycle, so they stay in the feature folder as
`<feature>_test` until the test waves. A helper copied into several folders (`unregistered_trading_symbols_test.go` five
times, `no_order_flow_service_test.go`, `contract_auto_order_bystander_test.go` four times each) becomes one in
`internal/testsupport`.

## 5. Waves

"Edits" are lines outside pure moves: references that get another qualifier, measured on `d97d9bc`, production and tests.

| Wave | Content | Moved lines, code / tests | Edits | `singleuse` baseline after |
|---:|---|---:|---:|---:|
| 0 | Pins, guards, two open nits | – | ~2,000 new | 146 |
| 1a | The cuts | – | ~1,500 | 146 |
| 1b | One registrar per feature | ~1,000 in `cmd/server` | ~1,000 | ≤ 146 |
| 2 | `market`, shared utilities | 1,081 / 1,447 | 1,389 | |
| 3 | `user`, `requestadmission` | 2,647 / 5,201 | 1,253 | |
| 4 | `connectorauthorization`, `telegramdelivery`, `binancetradingkey` | 2,891 / 4,749 | 1,111 | |
| 5 | `tradingsymbol` | 1,038 / 1,619 | 1,087 | |
| 6 | `kcandle` | 3,454 / 8,787 | 1,871 | |
| 7 | `contractmarketdata`, `contractkcandle`, `kcandlesummary` | 4,467 / 5,611 | 1,782 | |
| 8 | `position`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing` | 6,230 / 8,660 | 2,555 | |
| 9 | `strategyscript`, `indicator` | 3,668 / 8,782 | 2,142 | |
| 10 | `tradingstrategy`, `pendingmessage` | 2,202 / 3,214 | 994 | |
| 11 | `autoorder`, alone: it moves real money | 1,869 / 2,526 | 682 | |
| 12 | `backtest`, reviewed as a move | 9,520 / 18,206 | 2,251 | |
| 13 | `strategybot` | 4,729 / 10,258 | 1,535 | |
| 14 | `tradejournal` | 7,232 / 7,026 | 1,909 | |
| 15 | `symbolscreening`, `assistant`, `replica` | 7,270 / 8,185 | 1,631 | |
| 16 | Infrastructure folders | 14,346 / 29,544 | ~2,000 | |
| 17 | `job`, `registerFeatures`, empty layers | ~3,000 / ~2,700 | ~1,500 | ≤ 146 |
| 18–27 | Shape, by area | | ≤ 3,000 each | 136 → 0 |
| 28 | Names | | ~3,000, two ranges if more | 0 |
| 29 | Receivers, `ctx`, `err`, comments, by tool | | mechanical | 0 |
| 30–34 | testify, mockery, test names | | ≤ 3,000 each | 0 |
| 35 | Rules and documents | | docs | 0 |

### Wave 0: pins and guards

No production code moves. Pins come first and are green on today's code.

| # | Commit | Content |
|---|---|---|
| 1 | `test(controller): pin the type names a malformed body is answered with` | For each request type: `[]` as body, and a wrong kind in every field whose type is ours. The test takes the types from the handlers and requires all 66, so a forgotten one fails |
| 2 | `test(assistant): pin the type names a malformed argument is answered with` | The same for every assistant tool that takes arguments |
| 3 | `test(script): pin the type names a broken script is answered with` | Assignment, map literal, operation, call and conversion, for each of the six types that a script can name |
| 4 | `test(infrastructure): pin the decode errors of a venue's answer` | Those that name one of our types and reach an answer |
| 5 | `feat(wire-type-name): keep the package names an answer shows` | `internal/utilities/wiretypename` with its tests; nothing uses it yet |
| 6 | `refactor(controller): answer a malformed body through the kept names` | 48 handlers; then the assistant, the script worker and the venues, one commit each. All pins unchanged |
| 7 | `fix(domain): tell text that is no number from a number too long` | **Nit R1-1.** Over 40 bytes, a mantissa with anything but digits, sign and point is refused as unreadable, in today's words (`can't convert … to decimal`), before the length check and without parsing it. Cases: 15 Chinese characters, 41 letters, 41 digits, 41 digits with a letter at the end. All limits stay |
| 8 | `test(controller): find plain decimals by type, wherever they hide` | **Nit R1-2.** The guard reads types instead of source text: from every `XxxRequest` and assistant argument struct it walks fields, slices, maps, pointers and named types, and fails on `decimal.Decimal` or `NullDecimal` outside the `SubmittedDecimal` types. An alias or a wrapper no longer hides one. It searches all of `internal` and requires at least the number of types there are today |
| 9 | `test(entities): find every JSON column wherever its entity lives` | `declaredJsonColumnCount` reads one folder; after a move it would count less. It reads all of `internal`; the 11 stays |
| 10 | `build: add declarationdiff` | Section 3.3, with a test for each row of its table |
| 11 | `test(acceptance): drive the server from outside` | `test/acceptance`, tag `acceptance`: `cmd/migrate` and `cmd/server` as programs, a real PostgreSQL, `httptest` servers for the third parties through the URL settings. One journey per feature with routes, comparing status and whole body. No request may reach a real host |
| 12 | `ci: run the acceptance tests` | A step of the `storage` job after the storage tests, on the same database, failing on a skip. `storage-packages.sh` leaves `test/acceptance` out, because without the tag `go list` finds no files there |

**Done when:** every pin was green before commit 5 and is unedited after commit 6; section 3.6 is recorded; the MCP check
(section 6) is green on `d97d9bc`, so that later differences come from this branch.

### Wave 1a: the cuts

In today's folders, one commit per row. **A moved call may change in a test; its expected text, sentinel and status may
not.** The pins of Phase 0 (`refusal_texts_test.go`, `refusal_answers_test.go`) hold M1 to M4, P1 and B4.

| # | Cut | Commit |
|---|---|---|
| 1 | M5 | `refactor(market): own the shortest candle interval` |
| 2 | M1 | `refactor(strategy-script): word its own refusals about the kind of market data`. `MarketDataKindDomain` says whether kinds match and returns the plain refusal; the caller wraps it: `Retaining`, `RequireRunnableAs`, `RequireReplayableAs` |
| 3 | M2 | the same for the trading strategy |
| 4 | M3 | the same for the bot, with `RequireFollowableByStrategyBotOf` |
| 5 | M4 | `refactor(strategy-bot): decide the leverage of a bot`; `SpotOnlyReplayDomain` keeps no reference to a backtest |
| 6 | K1 | `refactor(backtest): check the reach of the order flow`; with it `ErrBacktestValidation` leaves the candle query |
| 7 | K2 | `refactor(contract-k-candle): build its own series from a query` |
| 8 | K3 | `refactor(chart-drawing): build the anchor from a candle`; both candle DTOs lose their conversion |
| 9 | K4 | `refactor(indicator): count candles by their open times` |
| 10 | O1 | `refactor(contract-order-flow): take the reach instead of the script's parameters` |
| 11 | P1 | `refactor(position): refuse missing trading rules without naming a backtest`; `backtest` adds its sentinel |
| 12 | P2 | `refactor(backtest): build buy and hold itself` |
| 13 | P3 | `refactor(indicator): turn its values into a signal` |
| 14 | S1 | `refactor(backtest): resolve the signal sources of a strategy` |
| 15 | S2 | `refactor(strategy-script): declare the two script failures it recognises` |
| 16 | U1 | `refactor(user): drop the relations to other features`, below |
| 17 | U2, U3 | `refactor(connector-authorization): convert tokens and claims itself` |
| 18 | U4 | `refactor(connector-authorization): renew a connector's session`; `user` keeps the rotation and names no connector sentinel |
| 19 | U5, new | `refactor(request-admission): read the token's user through its own interface`; the shared `accessTokenOf` becomes a method on a bearer value in `user`, copied where `requestadmission` needs it: it may not import `user` |
| 20 | B2 | `refactor(pending-message): name its own delivery failures`; the bot maps them to a halt reason. **The stored value stays** |
| 21 | B3 | `refactor(auto-order): take only the bot's facts it uses` (`AutoOrderBotVo`) |
| 22 | B4 | `refactor(trading-key): refuse a market without naming the bot` |
| 23 | B5 | `refactor(trade-journal): read a round into a link itself` |
| 24 | B6 | `refactor(pending-message): halt a bot through one call`: find locked, check and update stay inside the open transaction; forgetting the signal (expired messages only, which never halt a bot) stays a separate call behind its own interface. Test first: a failure inside the halt leaves nothing changed |
| 25 | seal | `refactor(domain-error): keep the sealing failure in one place`: `internal/domainerror` with `ErrSecretSealUnavailable`; `telegramdelivery` gets its own `ISecretSealProxy` |
| 26–28 | X | 55 unexported names, by kind: plain numbers (`oneWhole`, `oneHundredPercent`, `nulCharacter`, …) repeated where used; fields (`duration`, `value`, …) read through a method; shared objects (`kCandleSummarizedSeriesReader`, its twin) exported |

**U1 changes the database if done carelessly.** Order inside the commit: `TelegramDelivery`, `BinanceTradingKey` and
`ConnectorAuthorizationCode` get an `Owner` like `BacktestRun` has, with today's constraint name
(`fk_Users_telegram_delivery`, `fk_Users_binance_trading_key`, `fk_Users_connector_authorization_codes`) and
`OnDelete:CASCADE`; then `User` loses the four fields. The new `Owner` is never filled when saving. Proof: schema golden and
foreign key test unchanged on a new database **and** on one migrated by `d97d9bc`; a storage test that deleting a user still
deletes all four.

**Done when:** the type checker used for section 1.1 finds upward references only in the consumer-side interface pairs; no
golden or expected value changed.

### Wave 1b: one registrar per feature

`registerRoutes` is about 1,000 lines and returns eight values. Everything stays in `cmd/server`, on the old types.

| # | Commit | Content |
|---|---|---|
| 1 | `test(server): pin which objects routes and jobs share` | One object each: both summary flights, order flow memory, venue pacers, contract symbol lookup, user identity memory, the ingestion and follow use cases |
| 2 | `refactor(server): return a refusal to start instead of ending the program` | The two `log.Fatal` calls inside helpers become errors that `main` prints. Text and exit code stay |
| 3 | `refactor(server): build repositories and proxies once` | `newRepositories`, `newProxies`; the stateless system clock may be one object |
| 4–12 | `refactor(server): register <area> in its own function` | `<feature>_registration.go`, one function per feature, a `<feature>Deps` struct in, a small struct out. Bottom-up, one commit per area |
| 13 | `refactor(server): assemble the jobs from what the features return` | `backgroundJobsFor` takes one struct |
| 14 | `docs(rules): put the features on the levels they really have` | Section 1.2 in the architecture rules, and `utilities/` in the tree |

Must survive: the order CORS → limits → routes, the three script isolations, `RegisterOnShutdown`, and the shutdown order in
`serve.go`. **Done when:** `registerRoutes` is one statement or block per feature. **Then the draft pull request is opened.**
It publishes and deploys nothing: those jobs run on `main` only.

### Waves 2 to 15: the moves

The four commits of section 4.2 per feature, in the order of the table in this section. Besides that:

| Wave | Watch |
|---:|---|
| 2 | First commit: `test(server): refuse an import that goes up`. A test in `cmd/server` reads the imports of each feature folder and compares them with section 1.2. An unknown folder fails, and so does finding no feature. This wave settles the pattern: the review covers the procedure as well as the code |
| 3 | `authentication_middleware.go` → `user/authentication_delivery.go`. `bearerScheme` exists twice in `user`; keep one. Sensitive |
| 4 | Protocol errors keep `error` and `error_description`. Sensitive |
| 5 | Its two interfaces for "which symbols have candles" point up to `kcandle` and `contractkcandle` |
| 6, 7 | Ingestion use cases stay one object for routes and jobs; `sleep` beside `now` |
| 8 | `position` first: 885 of the edits are in tests of others |
| 9 | The proxy interfaces for scripts move to `indicator`; the six script types keep their names |
| 11 | Its own review, by a model that has not reviewed the moves around it. No other change in the range |
| 12 | Review with `git diff -M`, then the output of `declarationdiff`. Move in five commits: spot, contract, recurring deposit and portfolio, sweep and walk-forward, runs. The stored-JSON samples move with it, bytes unchanged. Splitting long files waits for wave 23 |
| 13 | `IJournalLinkOfferer` points up to `tradejournal`; the composition root sets it |
| 14 | `ContractTradeRecord`, `SpotTradeRecord` and `TradeTag` keep their names for ever: GORM names join columns after them |
| 15 | `replica` gets `IInterruptedWorkFailer`, one signature with five providers. `assistantqueries` becomes `assistant/<subject>_query_delivery.go` |

**Done when, each wave:** nothing of the feature is left in the old layers except its repository and proxy implementations;
`declarationdiff` prints only what steps c and d explain; tests before = after; goldens unchanged.

### Wave 16: infrastructure folders

One commit per package: `persistence` → `postgres`; `marketdata` and `exchange` → `binance`, `fugle`, `marketrouting`,
`venuehttp`; `script` → `yaegi`; `assistant` → `claude`; `messaging` → `telegram`; `security` stays. `clock` goes once no one
uses it.

- `script` → `yaegi` and the CI path are one commit. Look into the log: both memory-cap proofs must have **run**.
- `persistence` → `postgres` takes `schema.golden.txt` along. All storage tests stay in this one package, because they empty
  one shared database. The number of storage tests that ran must be the same as before.
- `signedRequestWindow` exists in both parents of `binance`: keep one if the values are equal, else name both.
- Decode errors keep the labels `marketdata`, `exchange` and `messaging` (section 2).

### Wave 17: jobs and the composition root

| # | Commit | Content |
|---|---|---|
| 1 | `refactor(job): declare what the jobs need of the features` | `job/repository.go`; the jobs stop naming concrete use cases |
| 2 | `refactor(job): call the scheduler a scheduler` | `BackgroundJobManager` → `JobScheduler`, `scheduler.go` |
| 3 | `refactor(server): register every feature in one place` | `registerFeatures(engine, database, settings)`, in the order of section 1.2. The services a lower feature asks something of are built first and passed to constructors; `SetXxx` only where a construction cycle leaves no other way. It enters `exceptions.go` |
| 4 | `refactor: remove the empty layers` | `internal/{application,controller,domain}` are gone |
| 5 | `docs(rules): say that the code has moved` | 「遷移狀態」 shrinks to what still differs: old suffixes until the shape waves, gomock until wave 34. Also the Medium paths of `REVIEW.md` |

**Done when:** `internal/` holds only what the tree in the rules shows; the import test has no exceptions; every path in
`REVIEW.md` exists; the MCP check is green. This is the first point where the whole suite is worth a second look: compare
all goldens with `d97d9bc` byte by byte.

### Waves 18 to 27: shape

| Wave | Features | Main work | Baseline |
|---:|---|---|---:|
| 18 | `market`, `position`, `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica` | lockout and lookup parts of `UserService`; grant-type switch (APP 2.7); `RequestAllowanceLedgerDomain` is a running object, not a Domain Model (DOM A8) | 136 |
| 19 | `tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary` | one summarised reader and one history sync with the entity as type parameter: at least 95 % alike (DOM A4) | 125 |
| 20 | `contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing` | one object for the lock, follows and channels of `KCandleFollowService`; `relayed bool` → a named source; the event stream writer | 114 |
| 21 | `strategyscript`, `indicator`, `tradingstrategy`, `symbolscreening` | `StrategyScriptParameterDomain`; `symbolScreeningRunner.run` (135 lines) | 104 |
| 22 | `pendingmessage`, `autoorder` | `DispatchPendingMessages` (146 lines); one type per auto order step behind one interface | 96 |
| 23 | `backtest` | four submissions → DTOs; rules out of DTOs; `BacktestPortfolioResultDomain.ToDto`; `readReplayBars`; long files by duty | 93 |
| 24 | `strategybot` | `StrategyBotRoundDomain`; `RecordRound`; rules out of the entity | 83 |
| 25 | `tradejournal` | shared notes, review, plan and fills of both records; statistics and outcome | 82 |
| 26 | `assistant`, `job`, `config`, `cmd` | one decode for all tools; all jobs on `repeatingRound`; settings read in smaller parts | 50 |
| 27 | infrastructure | one Binance request that builds, signs and sends; the rest of the baseline. `SchemaMigrator`: only its private methods, no data move removed | 0 |

Per feature, in this order, one commit per object that takes over behaviour:

1. **Test first** where nothing covers it. 45 functions of `ContractAutoOrderDomain` and 18 of `ContractAutoOrderService`
   have no test in their own layer (DOM D): wave 22 begins with characterisation tests for close before open, protection,
   withdrawal, and what is sent when a step fails.
2. Merge `Service` and `Application` into `XxxUseCase`. A forwarding method goes; one that does something keeps it.
3. Conversions on their source: `NewSessionDomain(session)` → `session.ToDomain()`, for the 16 constructors that take exactly
   one entity.
4. Rules out of entities, DTOs and use cases into Domain Models.
5. Functions to at most five things, five parameters and three results; nesting of three; no single-use private function.
6. DTOs for three or more values; `RunSubjectDto` in place of a Domain Model built in a handler.
7. Errors get what was being done and `%w`, **only where neither text nor status reaches a client**. Else they stay.

Exceptions left at the end, each with its reason in `exceptions.go`: `registerFeatures` and methods that only frame a lock
(at most the 11 of DOM A2). A handler's order of error checks is behaviour: a shared mapping keeps it, or is not made.

**Done when, each wave:** baseline at its target; the author lists in the review report the functions with more than five
outermost statements and why each may stay; goldens, pins and the acceptance suite are unchanged.

### Wave 28: names

`docs(ul-map)` first, then one commit per name or family, with every use, comment and test.

| Family | From → to |
|---|---|
| Contract candles | `KCandleContract…` → `ContractKCandle…`, except the frozen names of section 2 |
| Repositories | a list: `FindAll…`, `FindIn…`, `FindPage…` → `List…`; one: `FindOne` → `FindByID`, `FindOneByEmail` → `FindByEmail` |
| Checks | `Require…` that is no permission → `Check…`; `Admit` that only judges → `Check…` |
| Yes or no | `Expired`, `Redeemed`, `Open`, `Offered` … → a question; fields that are misread alone |
| Repeated feature names | `StrategyBotUseCase.StartStrategyBot` → `Start` |
| Infrastructure | the eight proxies named after a technique (INF 2.1), `YaegiIndicatorScriptProxy` → `IndicatorScriptProxy` |
| Position | `Backtest` prefix on types that the bot and the journal use too |

Columns, stored keys, JSON tags, constraint names, log texts and values never follow. If a rename changes a golden, the pin is
missing: add the pin, not the golden.

### Wave 29: receivers and comments, by tool

| # | Commit | Proof |
|---|---|---|
| 1 | `refactor: give receivers a short name`, one commit per area | the same binary (section 3.4) |
| 2 | `refactor: call the context ctx and an error err`, one per area | the same binary. Interface parameter names count too; mocks are regenerated |
| 3 | `docs(code): wrap comments at 120 columns` | `declarationdiff -ignore-comments` prints nothing |
| 4 | `docs(code): say what the exported names cannot` | the same; the few Chinese comments become English |

The renamer uses `go/types`, refuses a name that shadows another, and is not committed. The diff is large and is not read line
by line: the reviewer reruns the proof and reads a sample from each area.

### Waves 30 to 34: tests

| Wave | Features | `EXPECT()` |
|---:|---|---:|
| 30 | tooling, then `user`, `requestadmission`, `connectorauthorization`, `telegramdelivery`, `binancetradingkey`, `replica` | 562 |
| 31 | `tradingsymbol`, `kcandle`, `contractkcandle`, `kcandlesummary`, `contractmarketdata`, `contractorderflow`, `livefollow`, `watchlist`, `chartdrawing` | 999 |
| 32 | `strategyscript`, `indicator`, `tradingstrategy`, `backtest`, `symbolscreening` | 920 |
| 33 | `pendingmessage`, `autoorder`, `strategybot`, `tradejournal` | 994 |
| 34 | `assistant`, `job`, infrastructure, `cmd`; drop gomock | 366 and `job` |

Setup, as tried in the MCP design: mockery v3.9.2, `.mockery.yml` with `template: testify`, `repository_mock.go` beside the
interface, types `MockXxx`. `make mock` and the CI step run it after deleting the files it generated. While both exist, the CI
step deletes and regenerates **both** kinds. A package has one kind only, so one feature is one commit.

**A plain translation would check less.** gomock expects exactly one call; testify accepts any number.

| gomock | testify |
|---|---|
| no `Times`, `Times(1)` | `.Once()` |
| `Times(n)` | `.Times(n)` |
| `Times(0)` | no expectation; the constructor's mock fails on a call nobody expects |
| `AnyTimes()` | `.Maybe()` |
| `DoAndReturn` | `.RunAndReturn` |
| `gomock.Any()` | `mock.Anything` |
| `InOrder` | `mock.InOrder`, or `NotBefore` |

- **Prove it per feature:** drop one expected call, add one unexpected call, swap two ordered calls; each must fail a test.
  For `autoorder` do this for every call that sends an order.
- The converter is a script that stops at what it does not know. Calls from other goroutines get a look under `-race`.
- The 48 external test files join their package where mocks remove the cycle. The others are listed with the reason.
- Then, in commits of their own: `TestType_Behaviour` names from a reviewed list; same-method tests merged into tables;
  `time.Sleep` in `job` tests → `testing/synctest`; the benchmark and the elapsed-time comparison go.
- Assertions and expected values stay. The commit names every merged test.

**Done when:** no `gomock` outside `.sdd/`, no `tests/` folder, `go test ./... -race -count=3` green, govulncheck green after
`go mod tidy`.

### Wave 35: rules and documents

1. `docs(rules): the code lives in feature folders`: 「遷移狀態」 and every "not moved" sentence go from the architecture and
   testing rules, `refactoring.md`, `rules/README.md` and `CLAUDE.md`; gomock → testify; the mock command. The exception for
   entities of other features (D7) stays in the differences table.
2. `docs(review): follow the code to its new places`: fail conditions, Ignore, Sensitive and Medium paths.
3. `docs: describe the new tree in the README`, with how to add an entity, an interface and a job.
4. `docs(ul-map): name the types as they are called now`.
5. `build: drop declarationdiff`: its work is done.
6. `docs(refactor): record the reviews and the pull request`: `REVIEW-REPORT.md`, `PR.md`.

Older `.sdd/` folders are history and stay as they are.
**Done when:** `git grep -nE 'internal/(application|controller|domain)/|gomock' -- ':!.sdd/2026-*'` finds nothing.

## 6. Together with `go-trading-mcp`

The connector reads this API as it is today. Until wave 26 its tool `backendanswers -check` compared real answers of this
server with the recorded ones: all 23 were equal, last on `49636d0a`.

**The tool is gone** (`go-trading-mcp` pull request #56, 2026-12-28): it needed Docker, which no test of ours may need any
more. The recorded answers stay there as fixtures that are kept by hand, so nothing compares them with this server. A change
of a route, a JSON field, a status code or a refusal text must be agreed with that repository and its fixtures edited.

The two pull requests do not depend on each other. Package names match its design; it has no reason to follow ours.

## 7. Merge

1. A last review over the whole range `d97d9bc..HEAD`: goldens and pins, guards, import levels, Sensitive paths.
2. By hand, because no test does it: `docker build .`, and a start of the image against a copy of the schema:
   `cmd/migrate` must change nothing.
3. The lead merges **with a merge commit**. That is one release: the deployment starts at once.
4. While it rolls out, old and new replicas run side by side. That is safe because schema, stored JSON and queue values are
   the same. Afterwards check `/health`, one series, one backtest run, the job leadership and the pending messages.
   Look at auto orders before leaving.
5. To go back: `git revert -m 1 <merge commit>`. No data has to be restored.

## 8. Risks

| Risk | Guard |
|---|---|
| Go names in answers change with a move | section 2; pins before the first move |
| A relation or field rename changes the schema | `column:` and `constraint:` pins; schema golden; U1 on old and new databases |
| An auto order is sent twice, or not | own waves (11, 22), characterisation tests first, another reviewer |
| An object that must exist once is built twice | the sharing test of wave 1b |
| A test stops running and nobody notices | counts per wave; the memory-cap step fails on a skip |
| The new mocks check less | the table above and three deliberate breaks per feature |
| A guard looks into an empty folder | each guard requires that it found something |
| One pull request of this size cannot be read on GitHub | a review per wave on a commit range; the report has one round per wave |
| A long-lived branch falls behind | no feature work meanwhile; a fix on `main` is merged in, then all guards run again |

## 9. For the lead

Both questions are answered; see "Decisions of the lead" in [BRIEF.md](BRIEF.md): the Go names in error texts are kept byte
for byte (L1), and `registerFeatures` and up to 11 methods that only frame a lock may stand in
`tools/singleuse/exceptions.go` from wave 17 on (L2).
