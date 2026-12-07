# Trade Journal Query, Index & Batch-Fill Optimization — Architecture Design

**Status:** Confirmed (decisions S7-D1 / S7-D2 / S7-D3 signed off 2026-12-07)
**Tech context:** Go 1.26 · Gin · GORM/PostgreSQL 17 · Clean / Onion Architecture (`.claude/rules/`) · `gomock`
**Related slices:** `2026-09-27-contract-trade-journal`, `2026-09-27-spot-trade-journal`, `2026-09-28-trade-journal-soft-delete`

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** Make every trade-journal read and write cost a bounded, small number of
  queries — no per-symbol N+1 market reads, no full strategy-tree preloads to print a name, no unused
  note/tag preloads, no row-by-row child writes — and let a multi-fill submission land atomically in
  one request, without changing any existing request or response shape.
- **Guiding principles:**
  1. **Wire compatibility is absolute.** Every existing route, query parameter and response field
     keeps its shape. `go-trading-mcp` needs no change. New capability is additive only
     (`additionalFills`, `/fills/batch`).
  2. **Graceful degradation is preserved exactly.** A failed batch market read leaves the same facts
     unavailable that a failed per-symbol read leaves today — never reported as zero.
  3. **Code First.** Indexes live on entity tags; the only `schema_migrator.go` change is listing the
     superseded single-column indexes as retired (S7-D3).
  4. **Raw SQL only where GORM cannot express the plan,** parameterized, with a justifying comment
     (`persistence.md`): the latest-candle-per-symbol `CROSS JOIN LATERAL` lookup.

---

## 2. Scope & File-by-File Design

### 2.1 Composite indexes (Code First) and retiring single-column indexes

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/domain/models/entities/contract_trade_record.go` | Modify | Drop the plain `index` tag from `OwnerID`, `ClosedAt`, `IsDeleted`. Declare three composite indexes via tags (`index:<name>,priority:N[,sort:desc]`): `idx_contract_trade_records_owner_live_opened (owner_id, is_deleted, opened_at DESC, id DESC)`, `idx_contract_trade_records_owner_live_closed (owner_id, is_deleted, closed_at, id)`, `idx_contract_trade_records_owner_live_strategy (owner_id, is_deleted, trading_strategy_id)`. |
| `internal/domain/models/entities/spot_trade_record.go` | Modify | Same, names `idx_spot_trade_records_owner_live_opened`, `…_owner_live_closed`, `…_owner_live_strategy`. |
| `internal/infrastructure/persistence/schema_migrator.go` | Modify (**Sensitive path → High risk, accepted by S7-D3**) | Append six entries to `retiredIndexes`: the GORM-default names of the superseded single-column indexes — `idx_ContractTradeRecords_owner_id`, `idx_ContractTradeRecords_closed_at`, `idx_ContractTradeRecords_is_deleted`, and the three `idx_SpotTradeRecords_*` counterparts (GORM's `NamingStrategy.IndexName` keeps the table name's case; confirm against `pg_indexes` in the storage test). `dropRetiredIndexes` is already idempotent (`HasIndex` guard + `DROP INDEX IF EXISTS`). |

Why retiring is safe: every journal read starts from `owner_id = ? AND is_deleted = false`, so the
leading `(owner_id, is_deleted)` of each composite index serves every former single-column use,
including the `OwnerID` foreign key's `ON DELETE CASCADE` lookup. No query filters on `closed_at` or
`is_deleted` without `owner_id`. The partial unique "one live open" indexes are untouched.

### 2.2 Batch market-fact lookups (eliminate per-symbol N+1)

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/domain/models/vo/symbol_time_window_vo.go` | Add | `SymbolTimeWindowVo{Symbol string; StartTime, EndTime time.Time}` — one symbol's inclusive settlement window. |
| `internal/domain/interface/i_contract_trading_symbol_repository.go` | Modify | `FindBySymbols(ctx, symbols []string) ([]entities.ContractTradingSymbol, error)` — unregistered symbols are simply absent; empty input returns an empty slice without a query. |
| `internal/domain/interface/i_k_candle_contract_repository.go` | Modify | `FindLatestBySymbols(ctx, symbols []string) ([]entities.KCandleContract, error)` — the newest candle of each symbol that has any; empty/duplicate input handled before querying. |
| `internal/domain/interface/i_k_candle_repository.go` | Modify | `FindLatestBySymbols(ctx, symbols []string) ([]entities.KCandle, error)` — same contract for spot candles. |
| `internal/domain/interface/i_contract_funding_rate_settlement_repository.go` | Modify | `FindInSymbolWindows(ctx, windows []vo.SymbolTimeWindowVo) ([]entities.ContractFundingRateSettlement, error)` — every settlement inside each symbol's own window (both ends inclusive), ordered by symbol then settlement time, **no row cap** (≈3 rows/day/symbol). |
| `internal/infrastructure/persistence/contract_trading_symbol_repository.go` | Modify | Pure GORM `clause.IN` on `symbol`. |
| `internal/infrastructure/persistence/k_candle_contract_repository.go`, `k_candle_repository.go` | Modify | Input sorted and deduplicated; empty input returns without a query. Parameterized `Raw` `SELECT latest.* FROM jsonb_array_elements_text(?::jsonb) AS requested(symbol) CROSS JOIN LATERAL (SELECT * FROM ? WHERE symbol = requested.symbol ORDER BY open_time DESC LIMIT 1) AS latest ORDER BY latest.symbol ASC`, bound with the symbols encoded as one JSON array string and the table as `clause.Table{Name: <entity>.TableName()}`. Why JSON and not `unnest(?::text[])`: GORM expands a Go slice argument into a parenthesised row constructor `(?, ?, …)`, which PostgreSQL cannot cast to one array parameter. Why lateral: `DISTINCT ON`/`GROUP BY` would scan every 1-minute candle of each symbol because PostgreSQL has no index skip-scan; the lateral form is one round trip of `Index Scan Backward` probes on `idx_k_candle(_contract)s_symbol_open_time`. Both reasons are stated in code comments. |
| `internal/infrastructure/persistence/contract_funding_rate_settlement_repository.go` | Modify | Pure GORM: `clause.Or` of per-window `clause.And(Eq symbol, Gte settlement_time, Lte settlement_time)`, windows processed in chunks of 50 (one query per chunk) to bound parameter count; times passed in UTC. |

Service usage:

- `ContractTradeJournalService.marketFactsOf` builds the per-symbol windows exactly as today
  (earliest `OpenedAt` → latest holding end of that symbol's trades, so a trade opened before the
  statistics period still gets its full holding window), then issues **one** `FindBySymbols`, **one**
  `FindInSymbolWindows`, and — only if any trade is open — **one** `FindLatestBySymbols` over the
  symbols with open trades. A failed read degrades exactly as the per-symbol read did: symbol rows →
  zero-value `ContractTradingSymbol` (schedule unknown), settlements → empty, latest price → absent.
- `detailOf` reuses the `ContractTradingSymbol` already read for the market facts when computing
  `tradingRulesOf` (no second `FindBySymbol` for an open trade).
- `SpotTradeJournalService.latestPricesOf` issues one `FindLatestBySymbols` over the distinct open
  symbols (zero queries when nothing is open).
- `settlementsBetween` (paged single-symbol reader) is deleted once nothing calls it.

### 2.3 Strategy names without the condition tree

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/domain/interface/i_trading_strategy_repository.go` | Modify | `FindSummariesByOwnerAndIDs(ctx, ownerID uint, ids []uint) ([]entities.TradingStrategy, error)` — only `id, owner_id, name, market_data_kind`, **no preloads**; empty `ids` → empty slice, no query. |
| `internal/infrastructure/persistence/trading_strategy_repository.go` | Modify | `Select(...)` + `clause.Eq owner_id` + `clause.IN id`. |

The owner filter keeps today's list semantics (`FindAllByOwner` only ever named the viewer's own
strategies) and lets `RecordTrade` answer "not found" for a missing or foreign strategy with one call.
Usage: `ListTrades` collects the page's distinct non-nil `TradingStrategyID`s (none → no query,
names readable); `detailOf` and `RecordTrade` read one id. `FindOne` / `FindAllByOwner` stay for
their other callers.

### 2.4 Narrower preloads

| Reader | Preloads after the change |
| :--- | :--- |
| `FindOne` (detail, every edit) | Fills, Notes, Tags — unchanged |
| `FindPageByOwner` (list) | Fills, Tags — **Notes dropped (S7-D2)**; the list keeps sending `notes: []` |
| `FindClosedByOwner` (statistics) | Fills, Tags filtered to `kind = 'mistake'` |
| `FindClosedByOwnerAndTradingStrategy` (live comparison) | Fills only |
| `FindOpenByOwnerSymbolDirection` / `FindOpenByOwnerSymbol` (open-position check, link prefill) | Fills only |

`go-trading-mcp` was checked (2026-12-07, `main` @ `9fa1756`): no tool, response trimmer or test
reads `notes` from a list response; notes are only described on the single-trade tool.

### 2.5 Batched child writes

`writeChildren` (both record repositories) replaces the per-fill `Save` loop and per-note `Create`
loop with at most three statements: one `ON CONFLICT (id) DO UPDATE` upsert of surviving fills
(explicit column list), one batch `Create` of new fills, one batch `Create` of new notes, each with
`Omit(clause.Associations)`; the tag `Association("Tags").Replace` is unchanged. Surviving fill IDs
are preserved; removed fills are still deleted by `Save` beforehand.

### 2.6 Atomic multi-fill submission (S7-D1)

| Layer | Contract trade journal | Spot trade journal |
| :--- | :--- | :--- |
| Request | `ContractTradeRecordRequest.AdditionalFills []ContractTradeFillRequest` (`json:"additionalFills"`, optional); new `ContractTradeFillBatchRequest{Fills []ContractTradeFillRequest}` | `SpotTradeRecordRequest.AdditionalFills`; `SpotTradeFillBatchRequest` |
| DTO | `ContractTradeRecordWriteDto.AdditionalFills []ContractTradeFillWriteDto` | `SpotTradeRecordWriteDto.AdditionalFills` |
| Service | `RecordTrade` applies each additional fill through `ContractTradeRecordDomain.AddFill` before `Create`; new `AddFills(ctx, viewerID, id, []ContractTradeFillWriteDto)` runs every fill through `changeTrade` once | same, `SpotTradeRecordDomain.AddFill`; `AddFills` |
| Route | `POST /contract-trade-records/:id/fills/batch` | `POST /spot-trade-records/:id/fills/batch` |

- All fills are validated in order against the in-memory domain; the first rejection rejects the
  whole submission and **nothing is stored** (a new trade is not created). Persistence is the
  existing single `Create` / `Save` transaction, so `detailOf` runs once.
- `fills` empty → 400; more than 100 fills (`additionalFills` or `fills`) → 400.
- `POST /*-trade-records/:id/fills` and the record request without `additionalFills` behave exactly as
  before.
- Ordering for deploy: the backend must be merged **and deployed** before the frontend that calls the
  new routes is merged.

---

## 3. Component Relationships

```
Controller ─▶ Application ─▶ Contract/SpotTradeJournalService
                               ├─ IContract/SpotTradeRecordRepository   (narrowed preloads, batched writeChildren)
                               ├─ ITradingStrategyRepository.FindSummariesByOwnerAndIDs
                               ├─ IContractTradingSymbolRepository.FindBySymbols
                               ├─ IContractFundingRateSettlementRepository.FindInSymbolWindows
                               └─ IKCandle(Contract)Repository.FindLatestBySymbols
```

## 4. Risks & Open Decisions

- **High PR risk** (Sensitive path `schema_migrator.go`), accepted. Retirement is idempotent; if the
  composite indexes failed to build, AutoMigrate fails before the retirement step runs.
- `FindLatestBySymbols` is the one new raw query; covered by storage tests on real PostgreSQL 17.
- Storage tests cannot run on a developer laptop without PostgreSQL; `CI/storage` is the gate.
- No open decisions remain.
