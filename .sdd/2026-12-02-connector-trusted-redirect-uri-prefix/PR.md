<!-- Title (one line, Conventional Commit style, English):
feat(connector-authorization): support trusted HTTPS redirect URI prefixes
-->

## Risk: High

- Touches Sensitive paths — `internal/config/application_config.go`, `internal/config/tests/application_config_test.go`, `.env.example`
- Changes runtime configuration and exceeds 300 changed lines outside Ignore paths (428 lines total: +418 / −10, including +312 test lines) — `internal/config/application_config.go`, `.env.example`, `internal/domain/models/domains/connector_redirect_uri_domain.go`, `internal/domain/models/domains/tests/connector_authorization_domain_test.go`
- Owners required: none found
- Warning: Sensitive paths (`internal/config/**`, `.env.example`) have no `CODEOWNERS` rule, so the platform will not automatically require a specific human reviewer.
- Override: User explicitly proceeded despite 2 Jev low-confidence `diverges` flags (`BR-1` at 0.31, `NFR-5` at 0.15) and 1 low-confidence `shallow` flag (`BR-5` at 0.31) in `CONTRACT.md`, all manually verified to conform with zero actual code divergence.

## Summary

Hosted AI assistants such as Gemini Desktop assign each connector a dynamic callback path under a shared HTTPS prefix rather than a single static callback URL, causing dynamic connector registration to be rejected under exact-match-only rules. Operators can now configure HTTPS path-prefix rules (ending with `/*`) alongside exact HTTPS addresses in the trusted redirect address list, and the default list includes Google's Gemini callback prefix (`https://oauth-redirect.googleusercontent.com/r/*`) alongside Claude's exact callbacks so Gemini works out of the box. Prefix rules reject root-domain wildcards, non-HTTPS schemes, query strings, empty segments, backslashes, relative path traversal, and percent-encoded path delimiters or dots; once registered, authorization requests and token exchanges still require an exact match against the specific callback address that connector registered.

## Changes

| Area | What changed | Lines |
|---|---|---|
| Connector redirect address domain (`connector_redirect_uri_domain.go`, `connector_authorization_policy_vo.go`) | Support `/*` HTTPS path-prefix rules with strict raw-path validation against traversal and encoding bypasses; update policy comment | +100 / −5 |
| Connector redirect address tests (`connector_authorization_domain_test.go`) | Cover prefix registration, boundary/traversal/encoding rejections, invalid prefix rules, exact post-registration matching, and prefix removal | +306 / −0 |
| Trusted redirect address configuration (`application_config.go`, `application_config_test.go`) | Add `https://oauth-redirect.googleusercontent.com/r/*` to default `CONNECTOR_TRUSTED_REDIRECT_URIS` | +7 / −2 |
| Documentation (`.env.example`, `README.md`) | Document `/*` prefix syntax and updated default trusted redirect URIs | +5 / −3 |

*(Ignored paths per `.sdd/REVIEW.md`: `.sdd/**` workflow documents and review policy.)*

## Testing

- `go test ./... && go vet ./...` on `55c0ba3`: 18/18 test packages passed, 0 failures; `go vet ./...` exited 0 (storage tests skip without `TEST_POSTGRES_DSN`).
- Spec conformance (`CONTRACT.md`): 26/30 clauses conform (`0` gaps, `0` orphans); `NFR-1` partial (in-memory only, no DB/network imports); `BR-1`, `NFR-5`, `BR-5` flagged by Jev at low confidence (0.15–0.31) and manually confirmed conforming (user override recorded in Risk).
- Independent review: 2 rounds, reviewer Gemini (Google, fresh context); 1 Important security finding (`R1-1`) found, 1 fixed and verified in round 2 (`PASS` on `5db1d7e`; only `.sdd/**` commits follow), 0 dismissed.

## How to revert

- Immediate runtime mitigation: override `CONNECTOR_TRUSTED_REDIRECT_URIS` with exact HTTPS callbacks only (removing any `/*` entries) and restart the service.
- Full revert: no database schema or data migration is included, so reverting the merge commit is safe.

## Where to look first

1. `internal/domain/models/domains/connector_redirect_uri_domain.go:92-169` (~78 lines) — Core prefix-matching logic and Round 1 security fix (`R1-1`): verify that `rawUrlPath` + equality against `EscapedPath()` prevents `net/url` fallback re-encoding bypasses and that `hasCleanPathSegments` rejects empty segments, `.`, `..`, `%2f`, `%5c`, and `%2e`.
2. `internal/domain/models/domains/connector_redirect_uri_domain.go:33-46` (~14 lines) — Check how `NewConnectorRedirectUriDomain` dispatches exact entries vs `/*` prefix rules while leaving exact-match and loopback behavior unchanged.
3. `internal/config/application_config.go:603-607` (~5 lines, Sensitive path) — Verify the default `https://oauth-redirect.googleusercontent.com/r/*` entry in `CONNECTOR_TRUSTED_REDIRECT_URIS` (note: deployments overriding this env var manually must add the prefix explicitly).

## Known issues (not introduced here)

- Pre-existing HTTP mapping at `internal/controller/connector_authorization_controller.go:216-227`: when a pending authorization request's redirect prefix is removed before the user approves/denies, the domain/service correctly refuses with `ErrConnectorRedirectUriInvalid`, but `respondWithDecisionError` maps non-404 errors to HTTP 500 instead of HTTP 400.
