# Backend Connection Pool, Auth Caching & Rate-Limit Hardening — Architecture Design

**Status:** Confirmed
**Tech context:** Go 1.26 · Gin · GORM/PostgreSQL · Clean / Onion Architecture (`.claude/rules/`) · `golang.org/x/time/rate` · `gomock`

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** Eliminate the shared backend's P0/P1 connection, authentication, and rate-limit bottlenecks—unbounded DB pool, `http.DefaultTransport` 2-conn-per-host bottleneck, 2–3× per-request JWT verification & uncached User DB lookups, single-IP `/oauth/introspection` & shared-IP `/oauth/token` collisions, and O(N) global rate-limit lock stalls—without breaking Clean Architecture boundaries, existing API contracts, or authentication/lockout security invariants.
- **Guiding principles:**
  1. **Zero domain-layer leakage:** Caching and connection pooling stay behind existing interfaces (`IAccessTokenProxy` decorator in `internal/infrastructure/security/`) or as pure mechanism helpers beside domain services (`UserIdentityMemory` in `internal/domain/service/`, matching `ContractOrderFlowMemory`). No `any` / `interface{}` in `internal/domain/`.
  2. **Security invariants first:** Never cache invalid/expired JWTs, never cache pending (`IsEnabled == false`) or missing (`ErrUserNotFound`) users, never cache `PasswordProof` or lockout counters, and never weaken `POST /sessions` / `POST /users` / `POST /users/me/password` brute-force protection.
  3. **Minimal parallel merge surface:** Keep `NewDatabase(dsn)` signature intact (adding `NewDatabaseWithPool`) and keep all `marketdata` proxy constructor signatures intact so parallel work in `go-trading` merges cleanly.

---

## 2. Scope & File-by-File Design

### 2.1 PostgreSQL Connection Pool Tuning

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/config/application_config.go` | Modify | Extend `DatabaseConfig` with `MaxOpenConns` (`POSTGRES_MAX_OPEN_CONNS`, default `25`), `MaxIdleConns` (`POSTGRES_MAX_IDLE_CONNS`, default `10`), `ConnMaxLifetime` (`POSTGRES_CONN_MAX_LIFETIME_MINUTES`, default `30m`), `ConnMaxIdleTime` (`POSTGRES_CONN_MAX_IDLE_TIME_MINUTES`, default `5m`). Add `(DatabaseConfig).consistent()` called in `Load()` to clamp `MaxIdleConns <= MaxOpenConns`. |
| `internal/infrastructure/persistence/database.go` | Modify | Add `DatabasePoolSettings` struct (`MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime`, `ConnMaxIdleTime`), `DefaultDatabasePoolSettings()`, `(DatabasePoolSettings).Normalized()`, and `NewDatabaseWithPool(dataSourceName string, poolSettings DatabasePoolSettings) (*gorm.DB, error)`. Apply `SetMaxOpenConns`, `SetMaxIdleConns`, `SetConnMaxLifetime`, `SetConnMaxIdleTime` on `database.DB()`. Keep `NewDatabase(dataSourceName string)` delegating to `NewDatabaseWithPool(dataSourceName, DefaultDatabasePoolSettings())` so existing storage tests need no edits. |
| `cmd/server/main.go` | Modify | Call `persistence.NewDatabaseWithPool(applicationConfig.Database.DataSourceName(), ...)` with `applicationConfig.Database` pool settings. |
| `cmd/migrate/main.go` | Modify | Call `persistence.NewDatabaseWithPool(applicationConfig.Database.DataSourceName(), ...)` with `applicationConfig.Database` pool settings. |
| `.env.example` | Modify | Document `POSTGRES_MAX_OPEN_CONNS`, `POSTGRES_MAX_IDLE_CONNS`, `POSTGRES_CONN_MAX_LIFETIME_MINUTES`, `POSTGRES_CONN_MAX_IDLE_TIME_MINUTES`. |

### 2.2 External HTTP Client Transport Pooling

| File | Action | Design |
| :--- | :--- | :--- |
| `cmd/server/http_transport.go` | Add | `newOutboundHttpTransport() *http.Transport`: clones `http.DefaultTransport.(*http.Transport).Clone()` (preserving `ProxyFromEnvironment`, `ForceAttemptHTTP2`, `DialContext` keep-alive, `TLSHandshakeTimeout: 10s`, `ExpectContinueTimeout: 1s`) and tunes `MaxIdleConns: 100`, `MaxIdleConnsPerHost: 32`, `MaxConnsPerHost: 64`, `IdleConnTimeout: 90 * time.Second`. Leaves `ResponseHeaderTimeout: 0` so long Claude turns and archive downloads are never cut off; per-client `Timeout` and request `context.Context` deadlines remain in force. |
| `cmd/server/dependencies.go` | Modify | Construct one shared `outboundTransport := newOutboundHttpTransport()` in `registerRoutes` and inject `&http.Client{Timeout: ..., Transport: outboundTransport}` into `TelegramMessageDeliveryProxy`, both `BinanceTradingKeyVerificationProxy` instances, `BinanceContractOrderProxy`, and `&http.Client{Transport: outboundTransport}` (no client-level timeout; `Reply` enforces `context.WithTimeout`) into `ClaudeAssistantProxy`. |
| `internal/infrastructure/assistant/claude_assistant_proxy.go` | Modify | Accept `httpClient *http.Client` in `NewClaudeAssistantProxy` (when non-nil, pass `option.WithHTTPClient(httpClient)`). |
| `internal/infrastructure/marketdata/http_client.go` | Add | Package-level pooled `*http.Transport` (same tuned parameters: `MaxIdleConns: 100`, `MaxIdleConnsPerHost: 32`, `MaxConnsPerHost: 64`, `IdleConnTimeout: 90s`, bulkhead-isolated from auto-order/exchange traffic) and `newHttpClient(timeout time.Duration) *http.Client`. |
| `internal/infrastructure/marketdata/*_proxy.go` (11 HTTP proxy files) | Modify | Replace `&http.Client{Timeout: ...}` with `newHttpClient(...)` inside constructors without changing any constructor signature (`binance_market_data_proxy.go`, `binance_symbol_lookup_proxy.go`, `binance_contract_market_data_proxy.go`, `binance_contract_symbol_lookup_proxy.go`, `binance_contract_funding_rate_proxy.go`, `binance_contract_maintenance_margin_tier_proxy.go`, `binance_contract_position_statistic_proxy.go`, `binance_contract_position_statistic_archive_proxy.go`, `binance_contract_trade_history_proxy.go`, `fugle_market_data_proxy.go`, `fugle_symbol_lookup_proxy.go`, `fugle_intraday_live_market_data_proxy.go`). |

### 2.3 Eliminate Per-Request Redundant JWT Verification & Uncached User DB Lookups

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/infrastructure/security/caching_access_token_proxy.go` | Add | `CachingAccessTokenProxy` implementing `domaininterface.IAccessTokenProxy` (decorator over `JwtAccessTokenProxy`). Keyed by `sha256.Sum256([]byte(accessToken))` computed **outside** the `sync.RWMutex`. Checks `now.Before(entry.cachedUntil) && now.Before(entry.claims.ExpiresAt)` on every read. Never caches invalid/expired tokens or errors. Bounded capacity (`maxEntries`, default `10000`) with expired-first sweep then eviction when full. `UserIdentifiedBy` delegates to `ClaimsOf` so verifying in rate-limit middleware immediately warms the cache for auth middleware, live stream middleware, and introspection. `Issue` passes directly through. `ttl <= 0` disables caching. |
| `internal/domain/service/user_identity_memory.go` | Add | `UserIdentityMemory` (pure mechanism helper beside domain services, matching `ContractOrderFlowMemory`, no `Domain`/`Vo`/`Dto` suffix, no `any`). Caches only non-sensitive identity fields (`ID`, `Email`, `IsEnabled`, `IsAdmin`) for **activated** users (`IsEnabled == true`) for a short TTL (`AUTH_USER_CACHE_TTL_SECONDS`, default `30s`; `0` disables). Bounded capacity (`maxEntries`, default `10000`). Uses typed per-`userID` in-flight waiter (`userLookupFlight` with `done chan struct{}`, `user entities.User`, `err error` — zero `any`) with detached bounded context (`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`) so one caller canceling never fails coalesced waiters, and each waiter honors its own `executionContext.Done()`. Exposes `RecallOrFetch(ctx, userID, fetch)` and `Forget(userID)`. |
| `internal/domain/service/user_service.go` | Modify | Accept `userIdentityMemory *UserIdentityMemory` in `NewUserService` (`nil` disables cache). (1) Fix `IdentifyActivatedWebUser` to verify the JWT once via `ClaimsOf(accessToken)` and look up `claims.UserID` via `activatedUserByID` instead of calling both `ClaimsOf` and `UserIdentifiedBy`. (2) Use `userIdentityMemory.RecallOrFetch` ONLY in `identifiedUserByID` (shared by `IdentifyUser`, `IdentifyActivatedUser`, `IdentifyActivatedWebUser`, `IdentifyActivatedAdministrator`). (3) `SignIn`, `countFailedSignIn`, `renewedSessionTokens`, and `ChangePassword` ALWAYS bypass `UserIdentityMemory` and read fresh from `userRepository`. (4) `ChangePassword` calls `userIdentityMemory.Forget(userID)` after `ChangePasswordProof` succeeds. |
| `internal/domain/service/connector_authorization_service.go` | Modify | Accept `userIdentityMemory *UserIdentityMemory` in `NewConnectorAuthorizationService` (`nil` disables cache). Use `userIdentityMemory.RecallOrFetch` in `IntrospectAccessToken` so MCP introspection shares the exact same short-TTL user cache as `UserService` (eliminating double DB lookups on introspection + immediate tool call). `ExchangeAuthorizationCode` continues reading `userRepository.FindOne` directly. |
| `internal/config/application_config.go` & `.env.example` | Modify | Add `AuthenticationConfig.UserCacheTtl` (`AUTH_USER_CACHE_TTL_SECONDS`, default `30s`, `0` disables caching via `nonNegativeDuration` / `jobIntervalWithDefault`-style helper). |
| `cmd/server/dependencies.go` & `cmd/server/request_limits.go` | Modify | Construct ONE shared `accessTokenProxy` (`CachingAccessTokenProxy` wrapping `JwtAccessTokenProxy`, TTL `30s`, max `10000`) and ONE shared `userIdentityMemory` (`NewUserIdentityMemory(clock, applicationConfig.Authentication.UserCacheTtl, 10000)`), injecting the shared `accessTokenProxy` into `guardRequests` (`RequestAdmissionService`), `UserService`, and `ConnectorAuthorizationService`, and injecting the shared `userIdentityMemory` into `UserService` and `ConnectorAuthorizationService`. |

### 2.4 `/oauth/introspection` Independent Key, `/oauth/token` Tuning & Sharded Rate-Limit Ledger

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/domain/models/domains/request_allowance_ledger_domain.go` | Modify | Replace single `sync.Mutex` + O(N) full-map sweep with **64 shards** (`allowanceShardCount = 64`, FNV-1a key hash & 63), each with its own `sync.Mutex`, `map[string]*allowanceEntry`, doubly-linked list (`oldest`/`newest`), and per-shard round-robin `sweepCursor *allowanceEntry`. On `Admit(key, now)`: (1) acquire target shard lock, update/create entry & move to `newest` (advancing `sweepCursor` if it pointed to `entry`), run `ReserveN(now, 1)`, sweep up to `maxEvictionsPerAdmit = 64` refilled (`TokensAt(now) >= burst`) entries from `sweepCursor` (skipping `entry`), release lock via `defer`. (2) Opportunistically pick one peer shard via `atomic.Uint32` round-robin cursor; if `otherShard.mutex.TryLock()` succeeds, sweep up to `64` refilled entries and unlock via `defer` (never blocks active shards, never holds two locks at once). `TrackedRequesterCount()` sums shard lengths locking one shard at a time. Result: O(1) bounded per-request latency, 64× lower contention, lossless eviction, zero background goroutines. |
| `internal/domain/service/request_admission_service.go` | Modify | Add two dedicated ledgers alongside `requestAllowances` and `credentialRequestAllowances`: `connectorTokenAllowances` (for `POST /oauth/token`, keyed by client address only) and `introspectionAllowances` (for `POST /oauth/introspection`, keyed by verified `userID` from `requesterDto.AccessToken` via `requesterOf`, falling back to `address:<ip>` when token is missing/invalid). Add `AdmitConnectorTokenRequest(dto.RequesterDto) error` and `AdmitIntrospectionRequest(dto.RequesterDto) error`. |
| `internal/application/request_admission_application.go` | Modify | Expose `AdmitConnectorTokenRequest` and `AdmitIntrospectionRequest` delegating to `RequestAdmissionService`. |
| `internal/controller/middlewares/request_rate_limit_middleware.go` | Modify | Add `HandleConnectorTokenRequest` and `HandleIntrospectionRequest`. Allow configuring an introspection path (or checking `ginContext.Request.Method == http.MethodPost && ginContext.FullPath() == introspectionPath` passed from composition root) so global `Handle` defers `/oauth/introspection` to `HandleIntrospectionRequest` instead of charging `address:<mcp-ip>` on the general ledger. `HandleIntrospectionRequest` reads `accessTokenOf(ginContext)` first and, if empty and `ginContext.ContentType() == "application/x-www-form-urlencoded"`, reads `ginContext.PostForm("token")` (safe: Go caches `r.PostForm` so controller `ShouldBind` still receives `token`, and `RequestBodyLimitMiddleware` already caps body at 1 MB). |
| `internal/config/application_config.go` & `.env.example` | Modify | Add to `RequestLimitConfig`: `OAuthTokenRequestsPerMinute` (`RATE_LIMIT_OAUTH_TOKEN_REQUESTS_PER_MINUTE`, default `60`), `OAuthTokenRequestBurst` (`RATE_LIMIT_OAUTH_TOKEN_BURST`, default `20`), `IntrospectionRequestsPerMinute` (`RATE_LIMIT_INTROSPECTION_REQUESTS_PER_MINUTE`, default `600`), `IntrospectionRequestBurst` (`RATE_LIMIT_INTROSPECTION_BURST`, default `120`). |
| `cmd/server/request_limits.go` & `cmd/server/dependencies.go` | Modify | Wire the two new budgets into `NewRequestAdmissionService`; expose `connectorTokenRequest` and `introspectionRequest` in `requestGuards`; mount `requestGuards.connectorTokenRequest` on `POST /oauth/token` (replacing `requestGuards.credentialRequest`) and `requestGuards.introspectionRequest` on `POST /oauth/introspection`. Password endpoints (`POST /users`, `POST /sessions`, `POST /sessions/renewal`, `POST /users/me/password`, `POST /oauth/register`, `GET /oauth/authorize`) remain strictly on `requestGuards.credentialRequest` (10/min, burst 10). |

---

## 3. Security & Concurrency Invariants

1. **JWT Cache (`CachingAccessTokenProxy`):**
   - Keys are `SHA-256(rawToken)` (never storing raw bearer tokens as map keys).
   - Invalid, malformed, tampered, or already-expired tokens are NEVER cached.
   - Every cache hit verifies `now.Before(entry.claims.ExpiresAt) && now.Before(entry.cachedUntil)`.
   - Hard capacity cap (`10000`) prevents unbounded memory growth.
2. **User Identity Cache (`UserIdentityMemory`):**
   - Stores ONLY `{ID, Email, IsEnabled, IsAdmin}` — `PasswordProof`, `FailedSignInCount`, and `LockedUntil` are NEVER stored in memory.
   - Only caches `IsEnabled == true` users; pending users (`IsEnabled == false`) and `ErrUserNotFound` / DB errors are NEVER cached (so operator activation takes effect immediately on the very next request).
   - `SignIn`, `countFailedSignIn`, `RenewSession`, `RenewConnectorSession`, `ExchangeAuthorizationCode`, and `ChangePassword` NEVER read from `UserIdentityMemory`.
   - `ChangePassword` explicitly calls `Forget(userID)` after write.
   - Deactivation/deletion/admin-demotion via direct SQL takes effect within `AUTH_USER_CACHE_TTL_SECONDS` (default `30s`, strictly shorter than MCP's 60s introspection cache and 15m stateless access token lifetime).
3. **Rate-Limit Isolation:**
   - Invalid tokens on `POST /oauth/introspection` NEVER create per-token buckets (which would allow infinite rate-limit bypass & map flooding); they fall back to `address:<clientIP>` on the isolated `introspectionAllowances` ledger, leaving valid users (`userID` buckets) and all other routes (`requestAllowances`) unaffected.
   - `POST /oauth/token` (256-bit random codes/refresh tokens, no bcrypt) uses its own `60/min, burst 20` per-IP ledger, isolated from `credentialRequest` (`10/min, burst 10`) so password brute-force protection on login is unchanged.
4. **Lock Safety (`RequestAllowanceLedgerDomain`):**
   - Never acquires two shard locks simultaneously (`TryLock` used for cross-shard opportunistic sweep after releasing the primary shard lock).
   - Every lock release uses `defer` via a scoped method.
   - `sweepCursor` is updated whenever the pointed node is moved or unlinked.

---

## 4. Cross-Service Contract Note (Squad 2 — `go-trading-mcp`)

- Standard RFC 7662 `POST /oauth/introspection` (`Content-Type: application/x-www-form-urlencoded`, body `token=<jwt>`, no `Authorization` header required) automatically keys rate limiting by verified `userID` on the dedicated introspection ledger; sending `Authorization: Bearer <jwt>` also works identically.
- Invalid/unparseable tokens fall back to `address:<mcp-ip>` on the isolated introspection ledger and cannot starve valid users' introspection or other endpoints.
- On `429 Too Many Requests`, `go-trading` returns `Retry-After` (integer seconds). Squad 2's `singleflight` + bounded negative cache remains complementary to avoid sending bursts of repeated/invalid tokens.
