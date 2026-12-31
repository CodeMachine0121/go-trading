<!-- Title: refactor: bring go-trading to the Cajex conventions -->

## Risk: High

- **Money paths moved and were reshaped:** `internal/autoorder/**` sends real orders, `internal/strategybot/**` decides them, `internal/binancetradingkey/**` holds the keys.
- **All wiring moved:** `cmd/server/dependencies.go`, with `repositories.go`, `proxies.go` and `background_jobs.go` cut out of it.
- Other Sensitive paths of `.sdd/REVIEW.md`: `internal/user`, `internal/infrastructure/security`, `internal/config`, `cmd/migrate`, `.github/workflows`.
- Far over 800 changed lines: more than 600 commits over some 2,500 files, most of them moves.
- **Merging deploys to production at once.**

## Summary

The backend had one folder per layer. Now it has one folder per feature, with the names, function shapes and tests of the Cajex conventions.

**No behaviour is meant to change:** same 141 routes and guards, JSON fields, refusal texts, environment variables, tables, columns and stored JSON. The few exceptions are the fixes listed below.

Plan and decisions: `.sdd/2026-12-25-conventional-code/` (`BRIEF.md`, `DESIGN.md`). Each wave was reviewed on its own commit range by another model than the author; the rounds are in `REVIEW-REPORT.md`.

## What changed

| Area | Change |
|---|---|
| Structure | `internal/{application,controller,domain}` are gone. Each feature holds its entity, rules, interfaces, use cases, routes and tests. A test fails when a feature imports one on its own or a higher level |
| Roles | `Application` and `Service` became `UseCase`, `Controller` became `Handler`; external resources are `Proxy` |
| Shape | Behaviour moved to the object that owns the data. The list of private functions used only once went from 146 entries to 0 |
| Wiring | One `registerFeatures` builds every feature once, from the lowest to the highest |
| Tests | gomock became `testify/mock` with mockery; every expected call says how often. Tests are named `TestType_Behaviour` |
| Removed | Every test that needs a PostgreSQL, and the acceptance tests (owner decision, 2026-12-28) |
| Documents | Rules, review policy, README and glossary describe the code as it stands |

Fixes, each in a commit of its own:

- A long submitted text that is no number is refused as "no number", not as "too long" (`556e4226`, `8d07c941`).
- A bot is not halted for a reason that halts none (`ab86b937`).
- Two repair what this work itself had changed: `7c8bae10` (order of the start checks), `2e1f11f1` (a boolean knob given as `-0`).

## Testing

What runs now, locally and in CI:

- `go build`, `go vet`, `golangci-lint`, `singleuse`, and `make mock` without a difference.
- `go test -race ./...`: 2,805 top-level tests, none of which needs a database or Docker.
- The memory cap of the script compartment, on Linux in CI.

**What guards "nothing changed" today:**

- Records of the 141 routes with their guards in order, of the refusal texts, and of the Go type names that show in error answers.
- Samples of stored JSON, and pinned names of columns, indexes and foreign keys.
- Recorded requests to Binance, Fugle, Claude and Telegram.
- The import level check, and the check that shared objects exist once.
- The independent reviews.

**What was checked while it still existed, and is not checked any more:** the storage tests, the acceptance tests and the schema record were green up to wave 34. The recorded backend answers in `go-trading-mcp` were equal up to wave 26. None of them ran on the commits after that.

## Known gaps

1. **No test talks to a database** (owner decision). SQL, migrations, unique indexes, locks and transactions are not checked by a green run; neither are the start and the shutdown of the built program.
2. ~~`persistedEntities` in `internal/infrastructure/postgres/schema_pins_test.go` is kept by hand. An entity left out is not checked for pinned names.~~ Closed afterwards: the schema pins test now reads the migrator's own `migratedEntities`.
3. The backend answers recorded in `go-trading-mcp` are kept by hand since `backendanswers` was removed (its pull request #56).
4. Three `InOrder` pairs in the `tradejournal` tests do not notice when the two answers are swapped. Older than this work.
5. An open contract trade with leverage 0 divides by zero (`internal/tradejournal/contract_outcome_domain.go:62`). Older than this work; the API refuses to store one.

## How to revert

`git revert -m 1 <merge commit>` on `main`. That deploys the old code. No data has to be restored: tables and stored JSON are meant to be the same, so old and new replicas can also run side by side during the rollout.

Merge with a merge commit, never squashed, so that this works and each commit stays readable.

## Where to look first

1. **Real orders:** `internal/autoorder/run.go`, then the steps `open_step.go`, `follow_entry_step.go`, `protect_step.go` and `close_step.go`. Is an order sent once, and only while this replica holds the claim? The claim itself is in `internal/infrastructure/postgres/contract_auto_order_repository.go` (`Claim`, `SaveProgress`), which no test checks any more.
2. **Wiring:** `cmd/server/dependencies.go` and `proxies.go`. Does each constructor get the right repository, key and timeout, and is what must exist once built once?
3. **Shutdown:** `cmd/server/serve.go`. Jobs stop, requests drain, and the job leadership is handed over last.

**Before the merge, by hand:** `docker build .`, then `cmd/migrate` against a copy of the production schema. It must change nothing.

**After the deployment:** `/health`, one candle series, one backtest run, the job leadership, the pending messages, and the auto orders.

🤖 Generated with [Claude Code](https://claude.com/claude-code)
