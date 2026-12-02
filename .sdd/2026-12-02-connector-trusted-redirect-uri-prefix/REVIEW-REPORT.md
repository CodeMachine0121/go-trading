# Review Report — 2026-12-02-connector-trusted-redirect-uri-prefix

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: origin/main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — BLOCKED

- Date: 2026-12-02
- Reviewer: Gemini (Google) — fresh context: yes
- Reviewed: `c7a5886753b25eee07d65232b506d3f0ef6d737a..a797c2016691f72b10914109bd72a5aa5872aee4` · working tree dirty (`.sdd/` only; all 7 reviewed files clean in HEAD)
- Files reviewed: 7 (ignored: 1 tracked diff file `.sdd/UL-MAP.md`)
- Scanners: built-in secret check ran (0) · external SARIF scanners missing (none installed) · KEV data: 2026-12-02
- Ceiling: no external SAST, dependency, or secret SARIF scanner installed (Pass B relied on built-in secret checks and manual security review); 0 outside-diff candidates not reviewed
- Actively exploited (KEV), anywhere in the repo: none

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | security | `internal/domain/models/domains/connector_redirect_uri_domain.go:109-113,131-154` | Both `newTrustedRedirectUriPrefix` (`:109`) and `trustedRedirectUriPrefix.matches` (`:131`) inspect only `url.URL.EscapedPath()` instead of checking the raw URL/path (`rawAddress` / `RawPath`). In Go's `net/url`, whenever `RawPath` contains any unencoded character disallowed in `encodePath` (such as space, `\|`, `{`, `}`, `<`, `>`, `"`, or non-ASCII UTF-8), `EscapedPath()` silently discards `RawPath` and re-escapes the already-decoded `Path`, turning `%2f` into `/` and `%2e` into `.`. Given `trustedRedirectUris = ["https://oauth-redirect.googleusercontent.com/r/*"]`: (1) `rawAddress = "https://oauth-redirect.googleusercontent.com/r%2fother\|x"` (or `"https://oauth-redirect.googleusercontent.com/r/a%2fb c"` or `"https://oauth-redirect.googleusercontent.com/r/foo%2e\|x"`) produces `EscapedPath() = "/r/other%7Cx"` (or `"/r/a/b%20c"`, `"/r/foo.%7Cx"`), bypassing `%2f`/`%2e` rejection and even matching a raw path that does not start with `/r/`, so `NewConnectorRedirectUriDomain` accepts it instead of returning `ErrConnectorRedirectUriInvalid`; (2) `rawRule = "https://example.com/r%2fa\|b/*"` similarly passes `newTrustedRedirectUriPrefix` despite containing `%2f`; (3) because `ConnectorClientRegistrationDomain` stores `rawAddress` verbatim while `ConnectorRedirectUriDomain.Matches` compares `address.String()`, a client registered with `"https://oauth-redirect.googleusercontent.com/r%2fother\|x"` matches an authorization request for the different string `"https://oauth-redirect.googleusercontent.com/r/other%7Cx"`. | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| — | — | — | Round 1 (no earlier findings) |

### Spec gaps

Business rules a finding revealed that the PRD does not state. Add them to `PRD.md` as
scenarios.

- none

---

## Round 2 — PASS

- Date: 2026-12-02
- Reviewer: Gemini (Google) — fresh context: yes
- Reviewed: `a797c2016691f72b10914109bd72a5aa5872aee4..5db1d7e9c9de3261c263f736146af9e48e87d157` · working tree dirty (`.sdd/` only; both reviewed files clean in HEAD)
- Files reviewed: 2 (ignored: 1 tracked diff file `.sdd/UL-MAP.md`)
- Scanners: built-in secret check ran (0) · external SARIF scanners missing (none installed) · KEV data: 2026-12-02
- Ceiling: no external SAST, dependency, or secret SARIF scanner installed (Pass B relied on built-in secret checks and manual security review); 0 outside-diff candidates not reviewed
- Actively exploited (KEV), anywhere in the repo: none

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| — | — | — | — | No new findings in Round 2 | — |

### Earlier findings re-checked this round

| ID | Was | Now | Evidence |
|----|-----|-----|----------|
| R1-1 | open | fixed | `rawUrlPath` (`internal/domain/models/domains/connector_redirect_uri_domain.go:144-152`) and exact equality checks against `EscapedPath()` in `newTrustedRedirectUriPrefix` (`:109-113`) and `trustedRedirectUriPrefix.matches` (`:131-134`) reject any path containing unencoded characters that would trigger `net/url.URL.EscapedPath()` fallback re-encoding; prefix and suffix checks now operate on the verified raw path, preventing disguised `%2f`/`%2e` bypasses and rejecting raw-encoded stored addresses during `RegisteredRedirectUri` re-validation (regression tests added at `internal/domain/models/domains/tests/connector_authorization_domain_test.go:91,108-111,242-247,286,297`) |

### Spec gaps

Business rules a finding revealed that the PRD does not state. Add them to `PRD.md` as
scenarios.

- none

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: PASS (round 2 of max 3)
- Open Important: none
- Security findings, all rounds: 1 found · 1 fixed · 0 dismissed
- Pre-existing recorded: 0
