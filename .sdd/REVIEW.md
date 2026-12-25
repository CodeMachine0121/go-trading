# Review Rules

Project policy for `/review` and `/pr-prep`. Every reviewer reads this file, whichever
model or AI provider runs the review. Keep it short and concrete; add a rule when a
human finds a class of bug the review missed, or when the review keeps raising the same
false alarm.

**Last updated:** 2026-12-26

> The code is moving from layers to one folder per feature (`.claude/rules/architecture/go-package-by-feature.md`,
> 「遷移狀態」). That section lists what has moved. Rules below that name a path give both places; each one counts for whichever
> of them exists.

---

## Fail conditions

A hit on any of these is always `Important`, even if the code otherwise works.

- **Dependency direction broken:** `internal/domain/` imports HTTP, ORM, external SDK, or any outer layer (`controller`, `application`, `infrastructure`, `config`, `job`). In a moved feature (`internal/<feature>/`): it imports `internal/infrastructure/**`, any of the old layers, or a feature on the same or a higher level; or Gin / GORM types leak into a UseCase or Domain Model.
- **Entity / Domain boundary broken:** Business logic or calculation methods placed on an entity (`internal/domain/models/entities/`, or `entity.go` / `*_entity.go` of a feature), or an entity / domain model returned across the domain → application boundary (to a Handler, in a moved feature) instead of a DTO. Features importing each other's entities and domain models is a known exception, during the move and until the follow-up work removes the remaining pairs; a new import of that kind is still a finding.
- **Floating-point money:** Prices, amounts, or stop-loss monetary fields computed or stored with `float32`/`float64` instead of `shopspring/decimal`.
- **Raw / concatenated SQL in production code:** Production persistence code uses string-concatenated SQL or bypasses the ORM type-safe API without parameterized queries and documented justification. The accepted statements are listed in the architecture rules under 「GORM 做不到的 SQL」.
- **Untyped polymorphic data:** `any` / `interface{}` used for domain/application data polymorphism outside generic type parameters or third-party SDK boundaries confined to `internal/infrastructure/`.
- **Raw boundary errors leaked:** External API or database errors returned directly without wrapping/mapping into domain-recognizable sentinel errors.
- **Concurrency / race hazards:** Unsynchronized shared mutable state across goroutines, leaked goroutines, or locks/transactions not safely released on all exit paths.
- **Invalid test doubles or stale mocks:** Hand-written fake/stub repository or proxy types instead of `mockgen`-generated mocks, or mocks out of sync with their interfaces (`internal/domain/interface/mocks/`, or `repository_mock.go` of a feature).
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

- `internal/domain/interface/mocks/**`
- `internal/**/repository_mock.go`
- `go.sum`
- `.sdd/**`

## Evidence

- Every finding cites `file:line` and one concrete failing scenario (given this input or state → this wrong result).

## Sensitive paths

Any change under these paths makes the pull request `High` risk in `/pr-prep` and should
be covered by CODEOWNERS (or the platform's equivalent).

Both columns are Sensitive. The left one is where the code is today; the right one matches nothing until the code
arrives there.

| Today | After the move | Moves with |
|---|---|---|
| `internal/infrastructure/security/**` | the same path | infrastructure |
| `internal/controller/middlewares/**`<br>`internal/domain/models/domains/bearer_authorization_domain.go`<br>`internal/domain/models/domains/requester_authorization_domain.go` | `internal/user/authentication_delivery.go`, `internal/requestadmission/**`, `cmd/server/cors_middleware.go` | `user`, `requestadmission`; CORS last |
| `internal/controller/user_controller.go`<br>`internal/application/user_application.go`<br>`internal/domain/service/user_service.go` | `internal/user/**` | `user` |
| `internal/controller/connector_authorization_controller.go`<br>`internal/application/connector_authorization_application.go`<br>`internal/domain/service/connector_authorization_service.go`<br>`internal/domain/models/domains/connector_tokens_domain.go` | `internal/connectorauthorization/**` | `connectorauthorization` |
| `internal/controller/binance_trading_key_controller.go`<br>`internal/application/binance_trading_key_application.go`<br>`internal/domain/service/binance_trading_key_service.go` | `internal/binancetradingkey/**` | `binancetradingkey` |
| `internal/application/contract_auto_order_execution_application.go`<br>`internal/domain/service/contract_auto_order_*.go` | `internal/autoorder/**` | `autoorder` |
| `internal/infrastructure/exchange/**` | `internal/infrastructure/binance/binance_contract_order_*.go`, `internal/infrastructure/binance/binance_trading_key_*.go` | infrastructure |
| `internal/infrastructure/script/**` | `internal/infrastructure/yaegi/**` | infrastructure |
| `internal/infrastructure/persistence/schema_migrator.go`<br>`internal/infrastructure/persistence/database.go` | `internal/infrastructure/postgres/schema_migrator.go`, `internal/infrastructure/postgres/database.go` | infrastructure |
| `internal/config/**` | the same path | does not move |
| `cmd/migrate/**` | the same path | does not move |
| `.env.example` | the same path | does not move |
| `.github/workflows/**` | the same path | does not move |
| `Dockerfile` | the same path | does not move |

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
| Medium | Changes an entity schema (`internal/domain/models/entities/**`; `entity.go` / `*_entity.go` of a feature), an interface (`internal/domain/interface/**`; `repository.go` of a feature), `go.mod`, or configuration, **or** more than 300 changed lines |
| Low | Everything else |

---

## Lessons

One line per rule added after an escaped bug or a recurring false alarm, so the reason
survives.

| Date | Rule added or changed | Why |
|---|---|---|
| 2026-12-02 | Initial rules | Derived from `CLAUDE.md`, `.claude/rules/`, `Makefile`, and `.github/workflows/ci.yml` |
| 2026-12-25 | Paths name both the layered and the per-feature place; fail conditions for refactors that change behaviour and for tests that stop running | The code moves to one folder per feature; a stale path or a skipped guard looks exactly like a passing one |
