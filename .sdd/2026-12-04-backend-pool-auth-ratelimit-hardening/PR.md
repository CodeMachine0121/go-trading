<!-- Title (one line, Conventional Commit style, English):
perf: harden PostgreSQL pool, HTTP transports, auth caching and rate limits
-->

## Risk: High

- **Touches Sensitive paths** (`.sdd/REVIEW.md`) — `internal/infrastructure/persistence/database.go`, `internal/infrastructure/security/caching_access_token_proxy.go`, `internal/domain/service/user_service.go`, `internal/domain/service/connector_authorization_service.go`, `internal/controller/middlewares/request_rate_limit_middleware.go`, `internal/config/application_config.go`, `.env.example`
- **Exceeds 800 changed lines outside Ignore paths** — 48 files changed, `+2,263 / −226` (2,489 changed lines; includes comprehensive unit & race tests)
- **Owners required:** none found (`CODEOWNERS` / `.github/CODEOWNERS` not present)
- **Warning:** Sensitive paths above have no repository CODEOWNERS rule; human reviewer attention is explicitly directed to the security-sensitive files in "Where to look first" below.

## Summary

Eliminates P0/P1 backend bottlenecks across database pooling, outbound HTTP connection reuse, per-request authentication overhead, and rate-limit contention:

- Configures explicit PostgreSQL pool limits (`MaxOpenConns=25`, `MaxIdleConns=10`, `ConnMaxLifetime=30m`, `ConnMaxIdleTime=5m`, env-configurable) and replaces `http.DefaultTransport` (2 idle conns/host) with tuned pooled `*http.Transport`s (`MaxIdleConns=100`, `MaxIdleConnsPerHost=32`, `MaxConnsPerHost=64`, `IdleConnTimeout=90s`) across all external proxies.
- Eliminates 2–3× redundant per-request JWT verification via a shared bounded `CachingAccessTokenProxy` and single-parse `IdentifyActivatedWebUser`, and reduces repeated User DB lookups via a shared short-TTL `UserIdentityMemory` (`AUTH_USER_CACHE_TTL_SECONDS`, default `30s`) that never caches pending (`IsEnabled == false`) or missing users and is bypassed by all credential/lockout/password-change paths.
- Replaces the global mutex O(N) rate-limit sweep in `RequestAllowanceLedgerDomain` with a 64-shard bounded incremental O(1) ledger, isolates `POST /oauth/introspection` onto a dedicated per-verified-user ledger (falling back to client IP for invalid tokens so MCP users no longer collide in one IP bucket), and gives `POST /oauth/token` its own per-IP allowance (`60/min, burst 20`) without weakening `10/min` brute-force protection on password endpoints.

## Changes

| Area | What changed | Lines |
|---|---|---|
| PostgreSQL pool (`persistence`, `config`, `cmd/server`, `cmd/migrate`, `.env.example`) | Add `DatabaseConfig` pool settings + `consistent()` clamp, `DatabasePoolSettings` / `NewDatabaseWithPool`, and pool tests | +299 / −19 |
| Outbound HTTP transports (`cmd/server`, `assistant`, `marketdata`) | Add shared pooled `*http.Transport` for exchange/messaging/assistant and bulkhead-isolated pooled transport for all 11 `marketdata` HTTP proxies | +141 / −16 |
| Auth caching (`security`, `domain/service`, `config`, `cmd/server`, `tests`) | Add `CachingAccessTokenProxy`, `UserIdentityMemory` (typed in-flight coalescing, no `any`), single-parse `IdentifyActivatedWebUser`, and invalidation on `ChangePassword` | +1,111 / −26 |
| Rate-limit sharding & OAuth isolation (`domains`, `service`, `application`, `middlewares`, `config`, `cmd/server`, `tests`) | 64-shard bounded O(1) `RequestAllowanceLedgerDomain`, dedicated `connectorTokenRequest` (`/oauth/token`) & `introspectionRequest` (`/oauth/introspection`) budgets and middleware | +712 / −165 |

## Testing

- `gofmt -l ./cmd ./internal`, `go vet ./...`, `go build ./...`, and `go test ./internal/config/tests ./internal/infrastructure/persistence/tests ./internal/infrastructure/security/tests ./internal/domain/models/domains/tests ./internal/domain/service/tests ./internal/application/tests ./internal/controller/middlewares/tests -count=1 -race` on `b4b2fd3`: **7/7 packages passed** (0 formatting/vet/build/race issues; full suite including loopback `cmd/server` & `marketdata`/`exchange`/`messaging` `httptest` packages verified green by implementer prior to review).
- Spec conformance: not formally audited via `/contract`; behavior aligns with updated `.sdd/2026-12-04-backend-pool-auth-ratelimit-hardening/ARCH.md` and updated `.sdd/` feature specs (`2026-09-05-user-authentication`, `2026-09-19-account-activation-gate`, `2026-09-25-request-rate-limiting`, `2026-09-27-connector-authorization`).
- Independent review: **1 round** (`s1-review`), **VERDICT: PASS** — 0 Important, 0 security findings, 1 Nit left open (noted below).

## How to revert

- **Runtime kill-switch (no deploy needed):** Set `AUTH_USER_CACHE_TTL_SECONDS=0` to disable user identity caching immediately; pool and rate-limit thresholds can be tuned via `POSTGRES_MAX_*` and `RATE_LIMIT_*` env vars.
- **Full rollback:** No database schema or data migrations are included, so reverting the merge commit is completely safe and lossless.

## Where to look first

1. `internal/infrastructure/security/caching_access_token_proxy.go:1-137` (~137 lines) — Verify SHA-256 keying outside the lock, strict `now.Before(entry.claims.ExpiresAt)` enforcement on every hit, non-caching of invalid/expired tokens, and bounded eviction.
2. `internal/domain/service/user_identity_memory.go:1-210` & `internal/domain/service/user_service.go:388-488` (~100 lines) — Verify only `{ID, Email, IsEnabled, IsAdmin}` for activated users is cached, `IsEnabled == false` / `ErrUserNotFound` are never cached, typed in-flight coalescing cannot leak goroutines or fail sibling waiters on cancel, and `SignIn`/`countFailedSignIn`/`ChangePassword`/`RenewSession` bypass the cache (`ChangePassword` calls `Forget`).
3. `internal/domain/models/domains/request_allowance_ledger_domain.go:1-180` & `internal/controller/middlewares/request_rate_limit_middleware.go:25-70` (~120 lines) — Verify 64-shard locking never holds two locks (`TryLock` peer sweep), `sweepCursor` stays valid on unlink/move, and `POST /oauth/introspection` isolates valid users by `userID` while keeping invalid tokens on `address:<ip>` isolated from general routes.

## Known issues (not introduced here)

- **Open Nit** (`internal/controller/middlewares/request_rate_limit_middleware.go:56-67`): `HandleIntrospectionRequest` checks `Authorization: Bearer` before `PostForm("token")`, whereas `ConnectorAuthorizationController.IntrospectAccessToken` binds `form:"token"`. If a caller sends both a Bearer header for user A and a form `token` for user B, rate-limit metering keys on user A rather than user B (acceptable for current MCP RFC 7662 form-only calls; can be reversed in a follow-up if desired).
