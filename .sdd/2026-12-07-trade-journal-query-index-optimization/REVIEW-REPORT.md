# Review Report — 2026-12-07-trade-journal-query-index-optimization

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-07
- Reviewer: Claude Opus 5.5 (Anthropic), agent `s7-review-be` — fresh context: yes
- Reviewed: `7b10789..2bf55dd` · working tree clean
- Files reviewed: 46 (ignored: 12 — `.sdd/**`, `internal/domain/interface/mocks/**`)
- Scanners: none installed (sec_scan defaults found no SARIF scanner) · built-in secret checks ran (0 candidates) · KEV data: 2026-12-07
- Ceiling: no SAST / dependency scanner installed; 0 outside-diff candidates. No PostgreSQL locally, so storage tests (raw lateral query, retired-index names, batch upsert, composite indexes) were skipped here and were reasoned about from code; `CI/storage` is the gate for them. `go build ./...`, `go vet ./...`, `go test ./...` all green locally.
- Actively exploited (KEV), anywhere in the repo: none

### What was checked (no finding)

- **Raw SQL in `FindLatestBySymbols`** (`k_candle_repository.go:433`, `k_candle_contract_repository.go:381`): symbols bound as one parameter (`$1::jsonb`, JSON-encoded via `json.Marshal`; pgx encodes a Go string to `jsonb` verbatim, simple protocol yields a quoted literal) — no concatenation of input; table name is a constant passed as `clause.Table` (identifier-quoted by GORM). Input is deduplicated and an empty list returns without a query. Inner `WHERE symbol = requested.symbol ORDER BY open_time DESC LIMIT 1` matches the unique `(symbol, open_time)` index (`varchar` relabels to `text_ops`), so each probe is an index scan backward. Semantics equal the old per-symbol `FindLatest(symbol, 1)` (no interval/market filter in either). Justifying comment present → no Fail-condition hit.
- **Retired indexes** (`schema_migrator.go:57-64`): GORM `NamingStrategy.IndexName` = `idx_<TableName()>_<column>`, and `TableName()` returns `ContractTradeRecords` / `SpotTradeRecords`, so the six names match what the old `index` tags created. Drop runs after `AutoMigrate` (which would fail first if the composites could not be built), is guarded by `HasIndex` + `DROP INDEX IF EXISTS` with identifier quoting (case preserved) → idempotent on fresh and existing DBs. Every trade-record query in both repositories filters `owner_id` (or `id`), so the leading `(owner_id, is_deleted)` columns cover all former single-column uses including the `OwnerID` FK cascade; partial unique "one live open" indexes untouched.
- **`writeChildren` batch upsert** (`contract_trade_record_repository.go:114`, `spot_trade_record_repository.go:114`): `DoUpdates` lists every non-key column of `ContractTradeFill` (8) and `SpotTradeFill` (6); FK set on every fill before split; surviving fills keep their IDs (explicit `id` insert + `ON CONFLICT (id)`); removed fills still deleted in `Save` inside the same transaction; `FeeRateMissing default:false` equals its zero value, so the GORM default handling cannot flip it. Fill IDs only ever come from the owner's loaded record, so the upsert cannot reassign another tenant's fill.
- **Owner scoping of strategy summaries** (`trading_strategy_repository.go:616`): `owner_id = ? AND id IN (...)`, empty IDs → no query. `RecordTrade` (viewer), `ListTrades` (viewer), `detailOf` (`record.OwnerID`, which was owner-checked by `findOwnedTrade` / creation) — no cross-tenant name leak.
- **Batch-fills atomicity** (`*_trade_record_domain.go` `AddFills`, `*_trade_journal_service.go` `AddFills`/`RecordTrade`): all fills validated in memory on a value copy before any write; first rejection returns before `Create`/`Save`; one transaction persists; 0 or >100 fills → validation error (400); routes behind `requiresSignIn`; `changeTrade` → `findOwnedTrade` enforces ownership; body size capped by `RequestBodyLimitMiddleware`.
- **Preload changes vs consumers**: list keeps `notes: []` (`ToDto` builds a non-nil slice); statistics only read `MistakeTags`; live comparison and open-position checks read fills only; detail still preloads Fills/Notes/Tags.
- **Funding window / period semantics**: per-symbol window still spans earliest `OpenedAt` → latest holding end, independent of the statistics `closedSince`; per-record filtering unchanged; a failed batch read leaves settlements empty / latest price absent / schedule unknown, as before.

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | internal/infrastructure/persistence/k_candle_repository.go:434, k_candle_contract_repository.go:382 | ARCH.md §2.2 specifies `unnest(?::text[])` bound as `[]string`; the code uses `jsonb_array_elements_text(?::jsonb)` with a JSON string. Behaviour is equivalent and the code comment explains why, but the next reader following ARCH.md will look for an `unnest` query that does not exist. Update ARCH.md to match. | open |

### Earlier findings re-checked this round

None (first round).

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
