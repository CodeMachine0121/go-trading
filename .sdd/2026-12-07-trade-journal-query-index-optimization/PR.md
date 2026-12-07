<!-- Title (one line, Conventional Commit style, English):
perf(trade-journal): batch journal reads and writes, add owner indexes and atomic multi-fill requests
-->

## Risk: High

- Touches a Sensitive path — `internal/infrastructure/persistence/schema_migrator.go` (six superseded single-column indexes added to `retiredIndexes`; dropping them was an accepted decision for this round)
- More than 800 changed lines — 2,554 changed lines outside Ignore paths (+2,326 / −228 over 46 files; about 1,600 of them are tests)
- Entity schema change — `internal/domain/models/entities/contract_trade_record.go`, `spot_trade_record.go` (composite index tags)
- Domain interface change — `internal/domain/interface/i_contract_trading_symbol_repository.go`, `i_k_candle_contract_repository.go`, `i_k_candle_repository.go`, `i_contract_funding_rate_settlement_repository.go`, `i_trading_strategy_repository.go` (new methods only)
- Owners required: none found (no CODEOWNERS file)
- **Warning:** `schema_migrator.go` is a Sensitive path with no owner rule — the platform will not force a human to look at it.
- **Storage tests did not run locally** (no PostgreSQL or Docker on the authoring machine; they skip without `TEST_POSTGRES_DSN`). **`CI/storage` on PostgreSQL 17 is the only proof** of the `FindLatestBySymbols` raw SQL, the six retired index names, the composite indexes, and the batched fill upsert. Do not merge until `CI/storage` is green and shows no skipped tests.
- **Merge order:** this backend must be **merged and deployed before** the frontend PR (`perf/s7-trade-journal-frontend`). An older backend silently ignores the unknown `additionalFills` field and has no `/fills/batch` route, so a multi-fill trade would be saved with only its first fill.
- Branch base is `7b10789`; `main` is now `4e260c9` (live K-candle backend merged). `git merge-tree` shows no conflicts.

## Summary

The trade journal list, statistics and trade detail now read the market data, strategy names and child records they need in a fixed, small number of queries instead of one or more per symbol, and the journal tables gain owner-scoped indexes for the list and statistics queries. Users can now save a new trade together with its later fills, or add several fills to an existing trade, in one request: every fill is checked in order and either all are saved or none is (1–100 fills per request). Lists no longer carry notes; notes are shown when one trade is opened. Every existing request and response keeps its shape, so the MCP connector needs no change.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Persistence (repositories, migrator) | Composite `(owner_id, is_deleted, …)` index tags; six single-column indexes retired; batch `FindBySymbols`, `FindLatestBySymbols` (lateral raw query), `FindInSymbolWindows`, `FindSummariesByOwnerAndIDs`; narrower preloads (no notes on list, mistake tags only for statistics, fills only for comparison and open-position checks); `writeChildren` as one upsert plus batch inserts | +265 / −38 |
| Domain services | 合約／現貨交易日誌 read market facts, latest prices and strategy names in one batch each; detail reuses the contract symbol for trading rules; `AddFills` and `additionalFills` on 記一筆 | +201 / −124 |
| Domain models, DTOs, VO, interfaces | `AddFills` (1–100, all-or-nothing) on both record domains; `SymbolTimeWindowVo`; write DTOs carry `AdditionalFills`; five interface methods | +95 / −12 |
| Controllers and routes | `additionalFills` on `POST /contract-trade-records` and `POST /spot-trade-records`; new `POST /{contract,spot}-trade-records/:id/fills/batch` | +72 / −0 |
| Tests | Domain, application, controller, route and storage tests (storage tests skip locally) | +1,558 / −54 |
| Postman collection | Batch-fill requests | +135 / −0 |

## Testing

All run now on `600745e`:

- `go generate ./...` then `git diff --quiet -- internal/domain/interface/mocks`: mocks up to date
- `gofmt -l ./cmd ./internal`: no output
- `go build ./...` and `go vet ./...`: pass
- `go test ./internal/infrastructure/script/tests/ -count=1`: ok
- `go test $(go list ./... | grep -v '/internal/infrastructure/persistence/tests$') -count=1 -race`: 6,783 passed, 0 failed, 3 skipped
- `go test ./internal/infrastructure/persistence/tests/`: package ok, **every storage test skipped** (no `TEST_POSTGRES_DSN`) — proven only by `CI/storage`
- Spec conformance: not audited (no conformance matrix was produced for this feature)
- Independent review: 1 round, reviewer Claude Opus 5.5 (Anthropic), fresh context; 0 Important found, 0 security findings, 1 Nit (fixed in docs after review)

## How to revert

Revert the merge commit and redeploy. This is safe in either order of steps: no data is changed or deleted, and the API changes are additive. After a revert the six composite indexes stay in the database (AutoMigrate never drops indexes) and the old single-column indexes are not recreated automatically — re-adding the old `index` tags recreates them on the next migration; queries stay correct either way. Revert the frontend PR first if it is already merged, or its multi-fill saves will keep only the first fill.

## Where to look first

1. `internal/infrastructure/persistence/schema_migrator.go:58-64` (~7 lines) — check the six retired names match the real index names in production (`idx_<TableName>_<column>`, case kept) and that nothing still relies on a single-column index; confirm against `CI/storage`.
2. `internal/infrastructure/persistence/k_candle_contract_repository.go:316-350` and `k_candle_repository.go:297-330` (~35 lines each) — the only new raw SQL: symbols bound as one JSON parameter, table as `clause.Table`, nothing concatenated; one index probe per symbol.
3. `internal/domain/service/contract_trade_journal_service.go:568-649` (~80 lines) — the batched market facts: each symbol's funding window still spans earliest entry to latest holding end, and a failed batch read leaves figures unavailable rather than zero.

## Known issues (not introduced here)

- None open. Review Nit (design document described `unnest(?::text[])` instead of the implemented `jsonb_array_elements_text(?::jsonb)`) was fixed in the design document after the review.
