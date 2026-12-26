# Review Rules

Project policy for `/review` and `/pr-prep`. Every reviewer reads this file, whichever
model or AI provider runs the review. Keep it short and concrete; add a rule when a
human finds a class of bug the review missed, or when the review keeps raising the same
false alarm.

**Last updated:** 2026-12-27

> The code stands in one folder per feature (`.claude/rules/architecture/go-package-by-feature.md`). What does not follow
> those rules yet, such as the old suffixes, is listed there under 「遷移狀態」.

---

## Fail conditions

A hit on any of these is always `Important`, even if the code otherwise works.

- **Dependency direction broken:** a feature (`internal/<feature>/`) imports an outer folder (`internal/infrastructure/**`, `internal/config`, `internal/job`), an external SDK, or a feature on the same or a higher level; or Gin / GORM types leak into a UseCase or Domain Model.
- **Entity / Domain boundary broken:** Business logic or calculation methods placed on an entity (`entity.go` / `*_entity.go` of a feature), or an entity / domain model returned to a Handler instead of a DTO. Features importing each other's entities and domain models is a known exception until the follow-up work removes the remaining pairs; a new import of that kind is still a finding.
- **Floating-point money:** Prices, amounts, or stop-loss monetary fields computed or stored with `float32`/`float64` instead of `shopspring/decimal`.
- **Raw / concatenated SQL in production code:** Production persistence code uses string-concatenated SQL or bypasses the ORM type-safe API without parameterized queries and documented justification. The accepted statements are listed in the architecture rules under 「GORM 做不到的 SQL」.
- **Untyped polymorphic data:** `any` / `interface{}` used for domain/application data polymorphism outside generic type parameters or third-party SDK boundaries confined to `internal/infrastructure/`.
- **Raw boundary errors leaked:** External API or database errors returned directly without wrapping/mapping into domain-recognizable sentinel errors.
- **Concurrency / race hazards:** Unsynchronized shared mutable state across goroutines, leaked goroutines, or locks/transactions not safely released on all exit paths.
- **Invalid test doubles or stale mocks:** Hand-written fake/stub repository or proxy types instead of `mockgen`-generated mocks, or mocks out of sync with their interfaces (`repository_mock.go` beside them).
- **Interface / abstraction violations:** `interface` declared inside an implementation file or used to abstract pure data instead of behavior; external service interface named after a provider rather than a capability (`I{Capability}Proxy`).
- **A refactor that changes behaviour:** a route, its guard, a status code, a JSON field, a refusal text, an environment variable, or a table, column, index or constraint name differs after a change that claims to move or tidy code; or an expected value of a test was edited to make it pass.
- **A test that no longer runs:** a move leaves fewer tests than before (`go test -list . ./...`), or lets the storage or script memory-cap tests skip without failing CI.

## Do not report

Never raised, at any grade. Usually what linters and formatters already enforce.

- Anything `golangci-lint run` already enforces, formatting and import order (`gofmt`, `goimports`) included (enforced by CI).
- Private functions used in one place only, which `go run ./tools/singleuse` finds (enforced by CI). Its baseline may only shrink: a new entry in `tools/singleuse/exceptions.go` without the owner's agreement is still a finding.
- Diagnostics already enforced by `go vet ./...` (enforced by CI).
- Missing comments or docstrings on self-explanatory code.
- Naming taste or import ordering that does not violate `.claude/rules/naming.md` or `.sdd/UL-MAP.md`.

## Ignore paths

Excluded from the reviewed diff and from the size count in `/pr-prep`.

- `internal/**/repository_mock.go`
- `go.sum`
- `.sdd/**`

## Evidence

- Every finding cites `file:line` and one concrete failing scenario (given this input or state → this wrong result).

## Sensitive paths

Any change under these paths makes the pull request `High` risk in `/pr-prep` and should
be covered by CODEOWNERS (or the platform's equivalent).

| Path |
|---|
| `internal/infrastructure/security/**` |
| `cmd/server/cors_middleware.go` |
| `internal/user/**`<br>`internal/requestadmission/**`<br>`internal/connectorauthorization/**`<br>`internal/telegramdelivery/**`<br>`internal/binancetradingkey/**`<br>`internal/autoorder/**`<br>`internal/strategybot/**` |
| `internal/infrastructure/postgres/contract_auto_order_repository.go` |
| `cmd/server/dependencies.go` |
| `internal/infrastructure/binance/binance_contract_order_*.go`<br>`internal/infrastructure/binance/binance_trading_key_*.go`<br>`internal/infrastructure/binance/binance_contract_maintenance_margin_tier_proxy.go` |
| `internal/infrastructure/claude/**` |
| `internal/infrastructure/telegram/**` |
| `internal/infrastructure/yaegi/**` |
| `internal/infrastructure/postgres/schema_migrator.go`<br>`internal/infrastructure/postgres/database.go` |
| `internal/config/**` |
| `cmd/migrate/**` |
| `.env.example` |
| `.github/workflows/**` |
| `Dockerfile` |

**The pull request that moves the code also updates this table**: check that the new path matches the moved files, then
delete the old path. A row left behind silently lowers the risk of security changes. A pure move of a Sensitive path is
still `High`.

## Security scanners

Scanners are configured in `.sdd/security-scanners.json` (see the review skill's
`references/security-scanners.example.json`). Without it, `/review` uses the common
scanners it finds installed plus built-in secret checks on added lines.

## Risk thresholds

Used by `/pr-prep`. Counted on changed lines outside Ignore paths.

| Level | Rule |
|---|---|
| High | Touches a Sensitive path, **or** more than 800 changed lines |
| Medium | Changes an entity schema (`entity.go` / `*_entity.go` of a feature), an interface (`repository.go` of a feature or of `internal/job`), `go.mod`, or configuration, **or** more than 300 changed lines |
| Low | Everything else |

---

## Lessons

One line per rule added after an escaped bug or a recurring false alarm, so the reason
survives.

| Date | Rule added or changed | Why |
|---|---|---|
| 2026-12-02 | Initial rules | Derived from `CLAUDE.md`, `.claude/rules/`, `Makefile`, and `.github/workflows/ci.yml` |
| 2026-12-25 | Paths name both the layered and the per-feature place; fail conditions for refactors that change behaviour and for tests that stop running | The code moves to one folder per feature; a stale path or a skipped guard looks exactly like a passing one |
