# Brief — Phase 0B: data safety net

**Status:** design ready, 2026-12-25. Baseline: `4065d8e`.

## Goal

Make every name that lives outside the Go code (columns, indexes, constraints, stored JSON keys, routes, guards, refusal
texts) independent of Go names, or watched by a test that fails when it changes. This lands **before** any code moves, so
that a later rename is either harmless or red in CI, never silent.

**No behaviour change.** The schema, the stored bytes, the HTTP answers and the texts are the same before and after.

## Why it is needed

Checked on the baseline against PostgreSQL 17:

- 615 of 620 entity columns take their name from the Go field. Rename a field and `AutoMigrate` adds an empty column and
  leaves the data in the old one.
- 17 index names also come from the Go **field** name, even when the column is pinned. The inventory did not list this.
- Foreign key names come from the relation field. Removing `User.BacktestRuns` without a pin adds a second foreign key,
  `fk_BacktestRuns_owner`, to an existing database (reproduced).
- The two tag join tables take columns and foreign key names from the Go **struct** names (reproduced).
- 97 fields in 6 DTOs inside `BacktestRuns.request` have no json tag, so the Go field name is the stored key.
- A decode-only test misses a change of letter case, because `encoding/json` matches keys without regard to case.

## Scope

1. A golden file of the whole migrated schema, compared in the CI storage job.
2. `column:` on every persisted field, a name on every index, a constraint name on every relation that has one.
3. Explicit json tags on the 97 fields, equal to today's keys, and golden samples of everything stored as JSON.
4. A snapshot of all 141 routes with their ordered middleware, and a sweep that proves the sign-in guards refuse.
5. Exact-text tests for the refusals whose wrapping moves in later phases.
6. Rule tests that fail when a new field arrives without a pin or a tag.

## Out of scope

- Any rename, move or merge of code; any change of a bad external name.
- Moving the six partial indexes from raw SQL to `where:` tags. The golden file covers them as they are.
- Removing or changing the data moves in `SchemaMigrator` (D12, open).
- `ci.yml`, the Go version and lint (0A); `.claude/rules` (0C); go-trading-mcp (0D).
- Mock conversion (Phase 7).
- The full HTTP response bodies. Only routes, guards and the named refusals are pinned here.

## Owner decisions that apply

| Decision | Effect here |
|---|---|
| gomock stays until Phase 7 | New tests that need a mock use the existing gomock mocks |
| D5: Chinese user-facing text stays | Refusals are pinned in Chinese, byte for byte; comments and case names are English |
| D6: no bad external name is renamed | `strategy_id`, `position_plan_contract_leverage`, `Name`/`Kind`/`DefaultValue` are pinned as they are |
| D11: keep every commit | The goldens are committed before the pins, so history shows they did not change |

## Assumptions (judgement calls)

| # | Assumption | Why |
|---|---|---|
| A1 | The goldens are made from the baseline code and committed **before** any pin | Otherwise they would only prove that the new code equals itself |
| A2 | The migrated CI database is the reference for "today's names" | I had no access to production. The pins equal the names GORM derives today, so the migrator gets the same input on any database |
| A3 | Leftovers that may exist only in production are not in the golden | They are untouched by this package |
| A4 | Stored samples are synthetic, encoded by the baseline code | Production rows hold users' own scripts and must not enter the repository |
| A5 | Join-table foreign key names are guarded, not pinned | GORM gives both keys the one name in the tag, and creating the table then fails (reproduced) |
| A6 | An inactive `belongs to` side is pinned to the name in the database, not to the one GORM would derive | It takes over when the other side is removed, and the name must not change then |
| A7 | Handler names go into a second golden file that rename commits may edit; routes and guards go into one they may not | Phase 5 renames every handler. One file would make a guard change easy to overlook |
| A8 | Primary key and `NOT NULL` changes are covered by the schema golden; constraint rows are limited to types p, f, u, c, x | PostgreSQL 18 also lists `NOT NULL` as constraints, which would break the golden on an upgrade |
| A9 | New tests follow today's layout (`tests/` folders, external package; `cmd/server` stays `package main`) | The move to Cajex's layout comes later; the assertions move with it |

## For the lead

- **0A** also touches CI and formatting. This package does not edit `ci.yml`, but the schema tests rely on the storage
  job's path, so 0A's guard that this job really ran matters here. Merge 0A first if both are ready.
- **0C** should state the lasting rule: a new persisted field carries `column:`, a new stored DTO field carries `json:`.
- **Three struct names stay frozen** until someone writes an explicit join entity: `ContractTradeRecord`,
  `SpotTradeRecord`, `TradeTag` (see DESIGN section 2.4).
- Optional, before the deploy: run the read-only catalog query of the schema test on production and compare. Differences
  are leftovers to know about, not a reason to stop.
