# Review Rules

Project policy for `/review` and `/pr-prep`. Every reviewer reads this file, whichever
model or AI provider runs the review. Keep it short and concrete; add a rule when a
human finds a class of bug the review missed, or when the review keeps raising the same
false alarm.

**Last updated:** 2026-12-02

---

## Fail conditions

A hit on any of these is always `Important`, even if the code otherwise works.

- **Dependency direction broken:** `internal/domain/` imports HTTP, ORM, external SDK, or any outer layer (`controller`, `application`, `infrastructure`, `config`, `job`).
- **Entity / Domain boundary broken:** Business logic or calculation methods placed on an entity (`internal/domain/models/entities/`), or an entity / domain model returned across the domain → application boundary instead of a DTO.
- **Floating-point money:** Prices, amounts, or stop-loss monetary fields computed or stored with `float32`/`float64` instead of `shopspring/decimal`.
- **Raw / concatenated SQL in production code:** Production persistence code uses string-concatenated SQL or bypasses the ORM type-safe API without parameterized queries and documented justification.
- **Untyped polymorphic data:** `any` / `interface{}` used for domain/application data polymorphism outside generic type parameters or third-party SDK boundaries confined to `internal/infrastructure/`.
- **Raw boundary errors leaked:** External API or database errors returned directly without wrapping/mapping into domain-recognizable sentinel errors.
- **Concurrency / race hazards:** Unsynchronized shared mutable state across goroutines, leaked goroutines, or locks/transactions not safely released on all exit paths.
- **Invalid test doubles or stale mocks:** Hand-written fake/stub repository or proxy types instead of `mockgen`-generated mocks, or mocks under `internal/domain/interface/mocks/` out of sync with `internal/domain/interface/`.
- **Interface / abstraction violations:** `interface` declared inside an implementation file or used to abstract pure data instead of behavior; external service interface named after a provider rather than a capability (`I{Capability}Proxy`).

## Do not report

Never raised, at any grade. Usually what linters and formatters already enforce.

- Formatting issues covered by `gofmt -l ./cmd ./internal` (enforced by CI).
- Diagnostics already enforced by `go vet ./...` (enforced by CI).
- Missing comments or docstrings on self-explanatory code.
- Naming taste or import ordering that does not violate `.claude/rules/naming.md` or `.sdd/UL-MAP.md`.

## Ignore paths

Excluded from the reviewed diff and from the size count in `/pr-prep`.

- `internal/domain/interface/mocks/**`
- `go.sum`
- `.sdd/**`

## Evidence

- Every finding cites `file:line` and one concrete failing scenario (given this input or state → this wrong result).

## Sensitive paths

Any change under these paths makes the pull request `High` risk in `/pr-prep` and should
be covered by CODEOWNERS (or the platform's equivalent).

- `internal/infrastructure/security/**`
- `internal/controller/middlewares/**`
- `internal/controller/user_controller.go`
- `internal/application/user_application.go`
- `internal/domain/service/user_service.go`
- `internal/controller/connector_authorization_controller.go`
- `internal/application/connector_authorization_application.go`
- `internal/domain/service/connector_authorization_service.go`
- `internal/controller/binance_trading_key_controller.go`
- `internal/application/binance_trading_key_application.go`
- `internal/domain/service/binance_trading_key_service.go`
- `internal/infrastructure/exchange/**`
- `internal/application/contract_auto_order_execution_application.go`
- `internal/domain/service/contract_auto_order_*.go`
- `internal/infrastructure/script/**`
- `internal/config/**`
- `.env.example`
- `cmd/migrate/**`
- `internal/infrastructure/persistence/schema_migrator.go`
- `internal/infrastructure/persistence/database.go`
- `.github/workflows/**`
- `Dockerfile`

## Security scanners

Scanners are configured in `.sdd/security-scanners.json` (see the review skill's
`references/security-scanners.example.json`). Without it, `/review` uses the common
scanners it finds installed plus built-in secret checks on added lines.

## Risk thresholds

Used by `/pr-prep`. Counted on changed lines outside Ignore paths.

| Level | Rule |
|---|---|
| High | Touches a Sensitive path, **or** more than 800 changed lines |
| Medium | Changes an entity schema (`internal/domain/models/entities/**`), a domain interface (`internal/domain/interface/**`), `go.mod`, or configuration, **or** more than 300 changed lines |
| Low | Everything else |

---

## Lessons

One line per rule added after an escaped bug or a recurring false alarm, so the reason
survives.

| Date | Rule added or changed | Why |
|---|---|---|
| 2026-12-02 | Initial rules | Derived from `CLAUDE.md`, `.claude/rules/`, `Makefile`, and `.github/workflows/ci.yml` |
