# Design — Phase 0B: data safety net

**Status:** ready for the implementation agent. Read `BRIEF.md` first. Baseline: `4065d8e`.

Each guard follows one order: **record today's state with today's code, commit it, then pin, and see that the record did
not move.** A golden file that changes in a pin commit means the pin is wrong. Fix the pin, never the golden.

The central steps were tried on a throwaway PostgreSQL 17 with generated tags, without changing the repository:

| Tried | Result |
|---|---|
| New database, today's code against everything pinned | identical dump (56 entity tables, 2 join tables, 624 columns, 100 constraints, 153 indexes) |
| Database made by today's code, then migrated by code with columns, indexes and foreign keys pinned | identical dump |
| `User.BacktestRuns` removed, `BacktestRun.Owner` pinned, new database | identical dump |
| The same removal without a pin, existing database | a second foreign key appears |
| Whole storage suite with everything pinned | green, 55 s |

---

## 1. Schema golden

**Test:** `internal/infrastructure/persistence/tests/schema_golden_test.go`
**Golden:** `internal/infrastructure/persistence/tests/testdata/schema.golden.txt`

1. Open its own connection from `TEST_POSTGRES_DSN` with `MaxOpenConns: 1`, after the `_test` suffix check that
   `newTestDatabase` makes. Share that check; do not copy it.
2. Create the schema `schema_golden`, `SET search_path` to it, and drop it in `t.Cleanup`. The shared `public` schema is
   reshaped by other tests, so it cannot be the reference. One connection keeps the search path; `Migrate()` was tried
   this way and works.
3. Run `SchemaMigrator.Migrate()` and dump the catalog of `current_schema()`.
4. Compare with the golden. Run `Migrate()` again and compare again.

One line per item, sorted by name, so that column order in a table does not matter:

| Section | Content of a line |
|---|---|
| `table` | name |
| `column` | table, column, `format_type`, not null, default, identity |
| `constraint` | table, name, type, `pg_get_constraintdef`; only types p, f, u, c, x |
| `index` | table, name, `pg_get_indexdef`, with the schema name removed |

Reading the catalog needs SQL, which `persistence.md` allows in tests.

**Why this also covers existing databases.** The golden comes from the baseline code, so it is the schema an up-to-date
database has now. The second `Migrate()` runs the pinned code on exactly that schema and must change nothing.

**Runs in CI** in the `storage` job, against its `postgres:17-alpine`. That job already fails when a storage test skips.

**Updating:** `UPDATE_GOLDEN=1 go test …` rewrites the file. The test fails when `UPDATE_GOLDEN` is set together with
`CI`, so CI can never approve its own change.

The `pg_constraint` before/after check is the `constraint` section of this golden. A test of its own,
`TestForeignKeyNamesStayTheOnesInTheDatabase`, compares only the 42 foreign keys, so a failure names the key.

## 2. Pinning names

### 2.1 Where today's names come from

`persistence.NewDatabaseWithPool` sets no `NamingStrategy`, so GORM v1.31.2 uses its default, with a maximum length of 63:

| Name | Derived from | Example |
|---|---|---|
| Table | `TableName()`, on all 56 entities | `BacktestRuns` |
| Column | Go **field** name through `toDBName` | `OwnerID` → `owner_id` |
| Unnamed index | table + Go **field** name, not the column | `idx_Sessions_user_id` |
| Foreign key | table of the side that declares it + relation **field** name | `fk_Users_backtest_runs` |
| Join-table column | Go **struct** name + `ID` | `contract_trade_record_id` |
| Join-table foreign key | join table + Go **struct** name | `fk_spot_trade_record_tags_trade_tag` |

Do not type the names by hand. Generate the tags once with a throwaway script (not committed) that parses the entities and
calls `schema.NamingStrategy{IdentifierMaxLength: 63}`. `toDBName` treats `ID`, `URI`, `HTTP` and others specially, which
is where hand-written names go wrong. The golden is the proof, not the script.

### 2.2 Columns: 615 to pin, 5 already pinned

Add `column:<today's name>` as the first setting and leave the rest of the tag as it is. Fields without a gorm tag, such as
`BacktestRun.TradeCount`, get one. The fields marked `gorm:"-"` and the relation fields get none.

### 2.3 Indexes: 17 to name

A pinned column does not help here: with the column pinned and the field renamed, a second index appeared.

`BacktestRuns`: `idx_BacktestRuns_finished_at`, `idx_BacktestRuns_strategy_script_id`, `idx_BacktestRuns_trading_strategy_id`
· `ConnectorAuthorizationCodes`: `idx_ConnectorAuthorizationCodes_connector_client_identifier`,
`idx_ConnectorAuthorizationCodes_user_id` · `ConnectorAuthorizationRequests`:
`idx_ConnectorAuthorizationRequests_connector_client_identifier` · `ContractTradeFills`:
`idx_ContractTradeFills_contract_trade_record_id` · `ContractTradeNotes`: `idx_ContractTradeNotes_contract_trade_record_id`
· `Sessions`: `idx_Sessions_chain_id`, `idx_Sessions_user_id` · `SpotTradeFills`: `idx_SpotTradeFills_spot_trade_record_id`
· `SpotTradeNotes`: `idx_SpotTradeNotes_spot_trade_record_id` · `StrategyBotRunRecords`:
`idx_StrategyBotRunRecords_journal_link_identifier` · `SymbolScreeningFundingRateSettlements`:
`idx_SymbolScreeningFundingRateSettlements_fetched_at` · `SymbolScreeningKCandles`:
`idx_SymbolScreeningKCandles_fetched_at` · `SymbolScreeningRuns`: `idx_SymbolScreeningRuns_finished_at`,
`idx_SymbolScreeningRuns_profile_id`

### 2.4 Foreign keys: 42 in the database

Form: `constraint:<name>,OnDelete:CASCADE`. The name comes first, before the comma, or GORM ignores it.

- **38** belong to a relation field and are pinned there.
- **3 relations are inactive**, because the other side already declares the key. Pin them to the **name in the database**:

  | Field | Pin | GORM alone would use |
  |---|---|---|
  | `BacktestRun.Owner` | `fk_Users_backtest_runs` | `fk_BacktestRuns_owner` |
  | `PublishedStrategyScript.StrategyScript` | `fk_Strategies_publication` | `fk_PublishedStrategies_strategy_script` |
  | `TradingStrategyConditionNode.Parent` | `fk_TradingStrategyConditionNodes_children` | `fk_TradingStrategyConditionNodes_parent` |

- **`StrategyBot.TradingStrategy`** keeps `constraint:-`: it has no foreign key on purpose.
- **4 belong to the join tables and cannot be pinned by a tag**: a name in the `many2many` tag goes to both keys and
  `CREATE TABLE` fails. Pin only their columns: `joinForeignKey:contract_trade_record_id;joinReferences:trade_tag_id`, and
  the same with `spot_trade_record_id`. Put a comment on both `Tags` fields: renaming `ContractTradeRecord`,
  `SpotTradeRecord` or `TradeTag` first needs an explicit join entity. The golden fails if someone forgets.

`TelegramDelivery`, `BinanceTradingKey` and `ConnectorAuthorizationCode` have no relation back to `User`. They need one,
with the pinned name, when `User` loses its fields. That is a later cut (U1), not this package.

<details><summary>All 42 foreign keys, read from the migrated database</summary>

| Table | Constraint | Column → table | On delete |
|---|---|---|---|
| `AssistantCreatedSubjects` | `fk_AssistantCreatedSubjects_conversation` | `conversation_id` → `Conversations` | CASCADE |
| `AssistantPendingRevisions` | `fk_AssistantTurns_pending_revisions` | `assistant_turn_id` → `AssistantTurns` | CASCADE |
| `AssistantQueryRecords` | `fk_AssistantTurns_queries` | `assistant_turn_id` → `AssistantTurns` | CASCADE |
| `AssistantTurns` | `fk_Conversations_turns` | `conversation_id` → `Conversations` | CASCADE |
| `BacktestRunResults` | `fk_BacktestRuns_result` | `backtest_run_id` → `BacktestRuns` | CASCADE |
| `BacktestRuns` | `fk_Users_backtest_runs` | `owner_id` → `Users` | CASCADE |
| `BinanceTradingKeys` | `fk_Users_binance_trading_key` | `user_id` → `Users` | CASCADE |
| `ChartDrawingBoards` | `fk_ChartDrawingBoards_owner` | `owner_id` → `Users` | CASCADE |
| `ConnectorAuthorizationCodes` | `fk_ConnectorClients_authorization_codes` | `connector_client_identifier` → `ConnectorClients` | CASCADE |
| `ConnectorAuthorizationCodes` | `fk_Users_connector_authorization_codes` | `user_id` → `Users` | CASCADE |
| `ConnectorAuthorizationRequests` | `fk_ConnectorClients_authorization_requests` | `connector_client_identifier` → `ConnectorClients` | CASCADE |
| `ContractAutoOrders` | `fk_StrategyBots_contract_auto_orders` | `strategy_bot_id` → `StrategyBots` | CASCADE |
| `ContractTradeFills` | `fk_ContractTradeRecords_fills` | `contract_trade_record_id` → `ContractTradeRecords` | CASCADE |
| `ContractTradeNotes` | `fk_ContractTradeRecords_notes` | `contract_trade_record_id` → `ContractTradeRecords` | CASCADE |
| `ContractTradeRecords` | `fk_ContractTradeRecords_owner` | `owner_id` → `Users` | CASCADE |
| `PendingMessages` | `fk_StrategyBots_pending_messages` | `strategy_bot_id` → `StrategyBots` | CASCADE |
| `PublishedStrategies` | `fk_Strategies_publication` | `strategy_id` → `Strategies` | CASCADE |
| `Sessions` | `fk_Users_sessions` | `user_id` → `Users` | CASCADE |
| `SpotTradeFills` | `fk_SpotTradeRecords_fills` | `spot_trade_record_id` → `SpotTradeRecords` | CASCADE |
| `SpotTradeNotes` | `fk_SpotTradeRecords_notes` | `spot_trade_record_id` → `SpotTradeRecords` | CASCADE |
| `SpotTradeRecords` | `fk_SpotTradeRecords_owner` | `owner_id` → `Users` | CASCADE |
| `Strategies` | `fk_Strategies_owner` | `owner_id` → `Users` | CASCADE |
| `StrategyBotRunRecords` | `fk_StrategyBots_run_records` | `strategy_bot_id` → `StrategyBots` | CASCADE |
| `StrategyBotWatchedSymbols` | `fk_StrategyBots_watched_symbols` | `strategy_bot_id` → `StrategyBots` | CASCADE |
| `StrategyBots` | `fk_StrategyBots_owner` | `owner_id` → `Users` | CASCADE |
| `StrategyParameters` | `fk_Strategies_parameters` | `strategy_id` → `Strategies` | CASCADE |
| `SymbolScreeningCandidates` | `fk_SymbolScreeningRuns_candidates` | `run_id` → `SymbolScreeningRuns` | CASCADE |
| `SymbolScreeningProfiles` | `fk_SymbolScreeningProfiles_owner` | `owner_id` → `Users` | CASCADE |
| `SymbolScreeningRuns` | `fk_SymbolScreeningRuns_owner` | `owner_id` → `Users` | CASCADE |
| `SymbolScreeningRuns` | `fk_SymbolScreeningRuns_profile` | `profile_id` → `SymbolScreeningProfiles` | SET NULL |
| `TelegramDeliveries` | `fk_Users_telegram_delivery` | `user_id` → `Users` | CASCADE |
| `TradeJournalSettings` | `fk_TradeJournalSettings_user` | `user_id` → `Users` | CASCADE |
| `TradeTags` | `fk_TradeTags_owner` | `owner_id` → `Users` | CASCADE |
| `TradingStrategies` | `fk_TradingStrategies_owner` | `owner_id` → `Users` | CASCADE |
| `TradingStrategyConditionNodes` | `fk_TradingStrategies_condition_nodes` | `trading_strategy_id` → `TradingStrategies` | CASCADE |
| `TradingStrategyConditionNodes` | `fk_TradingStrategyConditionNodes_children` | `parent_id` → `TradingStrategyConditionNodes` | CASCADE |
| `TradingStrategySignalSourceParameterValues` | `fk_TradingStrategySignalSources_parameter_values` | `trading_strategy_signal_source_id` → `TradingStrategySignalSources` | CASCADE |
| `TradingStrategySignalSources` | `fk_TradingStrategies_signal_sources` | `trading_strategy_id` → `TradingStrategies` | CASCADE |
| `contract_trade_record_tags` | `fk_contract_trade_record_tags_contract_trade_record` | `contract_trade_record_id` → `ContractTradeRecords` | CASCADE |
| `contract_trade_record_tags` | `fk_contract_trade_record_tags_trade_tag` | `trade_tag_id` → `TradeTags` | CASCADE |
| `spot_trade_record_tags` | `fk_spot_trade_record_tags_spot_trade_record` | `spot_trade_record_id` → `SpotTradeRecords` | CASCADE |
| `spot_trade_record_tags` | `fk_spot_trade_record_tags_trade_tag` | `trade_tag_id` → `TradeTags` | CASCADE |

</details>

### 2.5 Rule test: nothing new without a pin

`internal/infrastructure/persistence/tests/schema_pins_test.go`, no database needed. It parses every entity with
`schema.Parse` and fails, naming `Entity.Field`, when:

- a field with a column has no `column:` setting;
- an index has no name in its tag;
- a relation has no constraint name (`constraint:-` is accepted), or a `many2many` lacks `joinForeignKey` or `joinReferences`.

The entity list lives in the test. A second test, with the database, compares its tables with what `Migrate()` returns, so
an entity missing from the list fails too.

## 3. DTOs stored as JSON

### 3.1 What is stored

11 columns use `serializer:json`. 46 project types are reachable from them.

| Column | Go type | State today |
|---|---|---|
| `BacktestRuns.request` | `BacktestRunRequestDto` | **97 untagged fields** in 6 types, below |
| `BacktestRunResults.spot_result` | `BacktestResultDto` | tagged; embeds `DcaReportDto`, `PortfolioReportDto` |
| `BacktestRunResults.contract_result` | `ContractBacktestResultDto` | tagged |
| `BacktestRunResults.parameter_sweep_result` | `ParameterSweepResultDto` | tagged; its summary has its own marshaler |
| `BacktestRunResults.walk_forward_validation_result` | `WalkForwardValidationResultDto` | tagged |
| `SymbolScreeningRuns.snapshot` | `SymbolScreeningSnapshotDto` | tagged, but `parameters` holds the untagged `StrategyScriptParameterWriteDto` |
| `SymbolScreeningCandidates.findings` | `SymbolScreeningFindingsDto` | tagged |
| `SymbolScreeningProfiles.parameter_values` | `[]StrategyScriptParameterValueDto` | tagged |
| `SymbolScreeningProfiles.baseline_symbols` | `[]string` | no keys |
| `ChartDrawingBoards.drawings` | `[]ChartDrawingDto` | tagged |
| `ConnectorClients.redirect_uris` | `[]string` | no keys |

Stored as text, not through the serializer: `AssistantPendingRevisions.content` holds the assistant's arguments word for
word. They are read back later into `strategyScriptWriteAssistantArguments` and `tradingStrategyWriteAssistantArguments`,
which refuse unknown fields. All tagged, so they need samples but no tags. `AssistantQueryRecords.arguments` is a log.

### 3.2 Tags to add

The key is the Go field name, capital letter included: `json:"Symbol"`, never `json:"symbol"`.

| Type | Fields to tag | Keys |
|---|---:|---|
| `BacktestRequestDto` | 22 | `Symbol`, `AggregationInterval`, `StartTime`, `EndTime`, `Script`, `Parameters`, `ParameterValues`, `InitialCapital`, `PositionSizingMode`, `PositionSizingValue`, `TradingMode`, `StopLossPercentage`, `TakeProfitPercentage`, `Leverage`, `MaintenanceMarginRate`, `EntryCostPercentage`, `ExitCostPercentage`, `SlippagePercentage`, `FillTiming`, `ValidationStartTime`, `TimeAllowance`, `DefaultWarmupBarCount` |
| `ContractBacktestRequestDto` | 22 | the same 22 |
| `TradingStrategyBacktestRequestDto` | 22 | the same without `AggregationInterval`, `Script`, `Parameters`, `ParameterValues`; plus `SignalSources`, `TradingStrategyMarketDataKind`, `BuyCondition`, `SellCondition` |
| `ContractTradingStrategyBacktestRequestDto` | 22 | the same 22 as the row above |
| `ResolvedSignalSourceDto` | 6 | `Label`, `AggregationInterval`, `Script`, `MarketDataKind`, `Parameters`, `ParameterValues` |
| `StrategyScriptParameterWriteDto` | 3 | `Name`, `Kind`, `DefaultValue`; also sent over HTTP in the screening run's `snapshot.parameters` |

Traps:

- **No `omitempty` or `omitzero` on a new tag.** Zero values are written today and must still be.
- **Existing tags stay**: `Execution,omitzero`, `Portfolio,omitempty`, and `LegacyTradingStrategyTradingMode` stored as
  `TradingStrategyTradingMode`.
- **Never tag an embedded struct.** A tag would nest its keys instead of keeping them on the same level. This concerns
  `DcaReportDto` and `PortfolioReportDto` in `BacktestResultDto`, and the three embedded in both summaries.
- **`ParameterSweepSummaryDto` needs no tags**: its marshaler writes one of the two summaries. Its reader recognises a
  contract summary by the key `liquidationExitCount`, so that key also decides behaviour.

### 3.3 Golden samples

**Tests:** `internal/domain/models/dto/tests/stored_json_golden_test.go`
**Samples:** `internal/domain/models/dto/tests/testdata/stored/`

| File | Covers |
|---|---|
| `request_spot_script.json` | with execution, parameter sweep and walk-forward validation |
| `request_spot_portfolio.json` | with portfolio |
| `request_contract_script.json` | |
| `request_spot_trading_strategy.json` | nested conditions |
| `request_contract_trading_strategy.json` | |
| `request_contract_trading_strategy_legacy.json` | the mode under `TradingStrategyTradingMode` |
| `result_spot.json`, `result_spot_accumulation_portfolio.json`, `result_contract.json` | |
| `result_sweep_spot.json`, `result_sweep_contract.json`, `result_walk_forward.json` | the marshaler, both ways |
| `screening_snapshot.json`, `screening_findings.json`, `screening_parameter_values.json` | |
| `chart_drawings.json` | |

Fill the values in Go, encode them **with the untagged code** and commit the files before the tags. For each sample:

1. **Decode** it and compare with the Go value: old rows are still readable.
2. **Encode** the Go value and compare with the file by `assert.JSONEq`: the keys are the same, case included. This step is
   essential, because step 1 alone passes when `Symbol` becomes `symbol`.
3. **Coverage:** over all samples of a type, every field has a non-zero value somewhere. A new field without a sample fails.

Two more places:

- `internal/application/assistantqueries/tests`: one stored revision per kind is applied, and the write that reaches the
  mocked repository is compared.
- `internal/infrastructure/persistence/tests`: `request` and `snapshot` samples are inserted as raw `jsonb`, read through
  the repository, and compared. This proves the column and the serializer, not only `encoding/json`.

### 3.4 Rule test: nothing stored without a tag

`internal/domain/models/entities/tests/stored_json_tags_test.go` starts from every `serializer:json` field and walks the
types by reflection. It fails when a field has no explicit json name, or when an embedded struct has one. A type with its
own `MarshalJSON` is skipped, but its fields are still walked. It also asserts that it found 11 columns, so it cannot pass
by finding nothing.

## 4. Route and guard snapshot

`TestMountedRoutesAreExactlyTheOnesIntended` already pins method and path, but not the guards. It stays.

**Test:** `cmd/server/route_guards_test.go`. Register a first global middleware that keeps `HandlerNames()` and
`FullPath()` and aborts, then call `registerRoutes(engine, nil, config.Load())` and send one request per route. No database
and no handler runs. Tried: all 141 routes answer with their own path and full chain.

**Frozen golden** `cmd/server/testdata/route_guards.golden.txt`, one line per route, in order of execution:

```
POST /users/me/password | cors > body-limit > request-rate > credential-rate > sign-in
```

| Label | Middleware today | Routes |
|---|---|---:|
| `cors`, `body-limit`, `request-rate` | `CorsMiddleware`, `RequestBodyLimitMiddleware`, `RequestRateLimitMiddleware.Handle` | 141 |
| `sign-in` | `AuthenticationMiddleware.Handle` | 112 |
| `web-sign-in` | `AuthenticationMiddleware.HandleWebSignIn` | 7 |
| `administrator` | `AuthenticationMiddleware.HandleAdministrator` | 9 |
| `credential-rate` | `RequestRateLimitMiddleware.HandleCredentialRequest` | 6 |
| `token-rate` | `RequestRateLimitMiddleware.HandleConnectorTokenRequest` | 1 |
| `introspection-rate` | `RequestRateLimitMiddleware.HandleIntrospectionRequest` | 1 |
| `live-stream` | `LiveStreamLimitMiddleware.Handle` | 2 |

Six routes have only the three global ones: `GET /health`, `GET /users/me`, `POST /sessions/revocation`,
`GET /.well-known/oauth-authorization-server`, `GET /oauth/authorization-requests/:requestId` and
`POST /oauth/authorization-requests/:requestId/denial`. The chain of an unknown path is pinned as well.

A table in the test turns function names into labels. **An unknown function fails the test**; it is never skipped. When a
middleware is moved or renamed, only this table changes and the golden stays.

**Editable golden** `cmd/server/testdata/route_handlers.golden.txt`: `METHOD path | Receiver.Method`, without the package.
It catches a route wired to the wrong handler. Rename commits edit it, and the reviewer reads the pairs.

**Sweep, so that a wrong label cannot hide a missing guard:** without a token, each of the 128 routes labelled `sign-in`,
`web-sign-in` or `administrator` answers 401. Use a different client address per request: from one address the rate limit
answers 429 after about 120 requests (seen).

## 5. Refusal texts

**Test:** `internal/domain/models/domains/tests/refusal_texts_test.go`. Exact `err.Error()` with `assert.EqualError`, plus
`errors.Is` on the sentinel, because the status code depends on it. Existing tests check only parts of these texts.

| Later cut | Refusal | Exact text today |
|---|---|---|
| M1 | `Retaining`, spot script to contract | `strategy script validation failed: 行情種類建立後不得更換——這支策略腳本吃的是 K 線；要吃合約行情請另建一支` |
| M1 | `Retaining`, contract script to spot | `strategy script validation failed: 行情種類建立後不得更換——這支策略腳本吃的是合約行情；要吃 K 線請另建一支` |
| M2 | `RetainingForTradingStrategy`, spot to contract | `trading strategy validation failed: 行情種類建立後不得更換——這份交易策略吃的是 K 線；要吃合約行情請另建一份` |
| M2 | the same, contract to spot | `trading strategy validation failed: 行情種類建立後不得更換——這份交易策略吃的是合約行情；要吃 K 線請另建一份` |
| M3 | `RetainingForStrategyBot`, spot to contract | `strategy bot validation failed: 行情種類建立後不得更換——這台機器人吃的是 K 線；要吃合約行情請另建一台` |
| M3 | the same, contract to spot | `strategy bot validation failed: 行情種類建立後不得更換——這台機器人吃的是合約行情；要吃 K 線請另建一台` |
| M1–M3 | unknown kind, each with its own sentinel in front | `<sentinel>: 行情種類只能是 kCandle、contractKCandle 其中之一` |
| M1 | `RequireRunnableAs`, spot script | `strategy script market data kind mismatch: 這支策略腳本吃的是 K 線，不能拿來做這一種指標計算` |
| M1 | the same, contract script | `strategy script market data kind mismatch: 這支策略腳本吃的是合約行情，不能拿來做這一種指標計算` |
| M1 | `RequireReplayableAs`, spot script | `strategy script market data kind mismatch: 這支策略腳本吃的是 K 線，不能拿來做這一種重演` |
| M1 | the same, contract script | `strategy script market data kind mismatch: 這支策略腳本吃的是合約行情，不能拿來做這一種重演` |
| M3 | `RequireFollowableByStrategyBotOf`, spot bot | `strategy bot validation failed: 這台機器人吃的是 K 線，那份交易策略吃的是合約行情——機器人只能引用行情種類相同的交易策略` |
| M3 | the same, contract bot | `strategy bot validation failed: 這台機器人吃的是合約行情，那份交易策略吃的是 K 線——機器人只能引用行情種類相同的交易策略` |
| M4 | `LeverageForStrategyBot`, spot bot at 5 | `strategy bot validation failed: 這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你` |
| M4 | the same, contract bot at 0.5 | `strategy bot validation failed: 槓桿倍數不得小於 1 倍` |
| P1 | `NewContractTradingRulesDomain`, no specification | `backtest validation failed: 這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——請先把它加入合約追蹤名單，等規格刷新之後再重演` |
| B4 | `RequireCovering`, contract bot | `strategy bot auto order market not covered: 這組幣安交易金鑰沒有合約交易權限` |
| B4 | the same, spot bot | `strategy bot auto order market not covered: 這組幣安交易金鑰沒有現貨交易權限` |

The cuts move the wrapping to the callers, and these unit tests move with it. So one HTTP case per cut (M1, M2, M3, M4, P1,
B4) pins the status and the whole JSON body in `internal/controller/tests/refusal_answers_test.go`, B4 with its `reason`
`tradableMarketNotCovered`. Those cases must survive the cuts unchanged.

Every other cut that touches a refusal pins its own texts first, in its own package.

## 6. What makes a later rename fail loudly

| Later change | What happens |
|---|---|
| Rename an entity field, keep its tag | Nothing changes and everything stays green. This is the aim |
| Drop or mistype a `column:` | Rule test (missing); schema golden (wrong: one column more) |
| Add a field without `column:` | Rule test names it; the schema golden also asks for a reviewed update |
| Rename a field with an unnamed index | Cannot occur after 2.3; the rule test refuses new unnamed indexes |
| Rename a relation field, keep its tag | Name unchanged. `Preload("Fills")` and similar strings do break, at run time; the storage tests of that repository catch it |
| Remove `User.BacktestRuns` | `BacktestRun.Owner` keeps the same key: green |
| Remove `User.TelegramDelivery`, `BinanceTradingKey` or `ConnectorAuthorizationCodes` without a replacement | Schema golden: a foreign key is missing |
| Rename `ContractTradeRecord`, `SpotTradeRecord` or `TradeTag` | Schema golden: a join-table foreign key has another name |
| Change `TableName()` | Schema golden: a table has another name |
| Leave an entity out of `Migrate()` | Entity-list check of 2.5. The schema golden alone can miss it: GORM still creates a table that a relation needs, as tried with `TradeTag` |
| Rename a DTO field, keep its tag | Green |
| Drop, change or re-case a json tag | Golden sample, on encoding; a dropped tag also fails the rule test |
| Tag an embedded struct | Rule test and golden sample |
| Add a stored field without tag or sample | Rule test; coverage check |
| Lose, swap or reorder a guard, or add a route | Route golden; for sign-in guards also the 401 sweep |
| Move a middleware | "Unknown middleware" until the label table is updated |
| Change a refusal or its sentinel | Text tests and HTTP cases |
| The storage tests stop running | The storage job fails on a skip or on zero passes. That its path still matches is 0A's guard |

**Not caught here:** about 446 column names written as strings in repository clauses. They keep working because columns do
not change, and each repository's storage tests cover them. Production-only leftovers are not seen either.

## 7. Commit plan

Each commit is green on `go build ./... && go vet ./... && go test ./...` and on the storage tests. Author and committer
`CodeMachine0121 <CodeMachine0121@gmail.com>`, no `Co-Authored-By`.

**Record today's state (test files only)**

1. `test(persistence): record the migrated schema`
2. `test(persistence): record the foreign key names`
3. `test(server): record every route with its guards`
4. `test(server): prove guarded routes refuse a missing sign-in`
5. `test(backtest): record stored run requests`
6. `test(backtest): record stored run results`
7. `test(screening): record stored snapshots, findings and chart drawings`
8. `test(assistant): record stored pending revisions`
9. `test(domain): pin the refusals that later cuts rewrap`
10. `test(controller): pin the answers for those refusals`

**Pin (tags only; no golden may change)**

11. `refactor(entities): pin the columns of users and connectors`
12. `refactor(entities): pin the columns of market data`
13. `refactor(entities): pin the columns of scripts, strategies and bots`
14. `refactor(entities): pin the columns of backtests and screening`
15. `refactor(entities): pin the columns of trade journals, drawings and conversations`
16. `refactor(entities): name the indexes GORM derived`
17. `refactor(entities): pin the foreign key names`
18. `refactor(entities): pin the join table columns`
19. `refactor(dto): tag the stored backtest requests with their present keys`

**Keep it so**

20. `test(persistence): require a pinned name for every column, index and foreign key`
21. `test(entities): require a json tag on everything stored`

Commits 1 to 10 are independent of each other; 11 to 19 need 1, 2 and 5 to 7. To revert the package, revert its commits:
no data changes, and the schema is the same with and without it.

## 8. Done when

- [ ] `git diff <commit 10> HEAD -- '*.golden.txt' '*/testdata/stored/*'` is empty: no golden moved while pinning.
- [ ] The goldens made on `4065d8e` equal the committed ones. The reviewer repeats this by checking out commit 10, whose
      production code is the baseline.
- [ ] `git diff 4065d8e HEAD -- '*.go' ':!*_test.go'` shows only struct tags, their alignment and the two join-table
      comments.
- [ ] 620 of 620 columns, all indexes and 41 relations are pinned; 97 json tags are added.
- [ ] CI is green, and `storage.log` lists the schema and foreign key tests as passed.
- [ ] Every mutation below turns the named test red. Try each one locally, revert it, and list the results in the pull
      request.

| Mutation | Must fail |
|---|---|
| Remove `column:` from `Session.UserID` | rule test |
| `column:owner_id` → `column:owner` on `BacktestRun` | schema golden |
| Remove the name of `idx_Sessions_chain_id` | rule test |
| `fk_Users_sessions` → `fk_Users_session` | foreign key test |
| Remove `&entities.TradeTag{}` from `Migrate()` | entity-list check |
| `json:"Symbol"` → `json:"symbol"` on `BacktestRequestDto` | golden sample |
| Add `json:"dca"` to the embedded `DcaReportDto` | golden sample and rule test |
| Remove `requiresSignIn` from `GET /k-candles` | route golden (the frozen file) |
| Swap the two guards of `POST /users/me/password` | route golden |
| Change one character of a refusal | text test |

## 9. Size and risk

About 14 new test files, 16 samples, 3 golden text files, and tags in 56 entity files and 5 DTO files. No logic changes.

The risk is a wrong pin reaching production, where `AutoMigrate` would add a column or a key. The schema golden rules that
out for every name in the schema, which is why it is the first commit.
