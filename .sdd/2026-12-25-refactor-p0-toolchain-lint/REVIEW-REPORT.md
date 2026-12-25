# Review Report — 2026-12-25-refactor-p0-toolchain-lint

Rules: `.sdd/REVIEW.md` (last updated 2026-12-02)
Design: `.sdd/2026-12-25-refactor-p0-toolchain-lint/DESIGN.md`
Base branch: `main`

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-25
- Reviewer: Antigravity (Gemini) — fresh context: yes
- Reviewed: `4065d8e4134204f4dba7d909e0142aba7688d4b7..5c8733568d8fee5c53195039a7a4fc83e1593cc8` · working tree clean
- Files reviewed: 682 (ignored: 3 — `go.sum`, `.sdd/2026-12-25-refactor-p0-toolchain-lint/BRIEF.md`, `.sdd/2026-12-25-refactor-p0-toolchain-lint/DESIGN.md`)
  - Of the 682 reviewed files, 643 were touched solely for import grouping in `e993fa2` (verified 0 non-import line changes).
- Scanners: `sec_scan.py` built-in secret scan ran (0 candidates) · external SARIF scanners (semgrep/gosec/trivy) not installed · CI `govulncheck@v1.10.0 ./...` ran in run `51713707867` (0 vulnerabilities) · KEV data: `2026-12-24`
- Ceiling: no external SARIF scanner installed locally (manual security pass + `sec_scan.py` secret checks + CI `govulncheck` covered the diff); 0 outside-diff scanner candidates
- Actively exploited (KEV), anywhere in the repo: none

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | `.github/workflows/ci.yml:93-94` | A contributor adds a new `tools/singleuse/exceptions.go` entry formatted across multiple lines (`{\n\tfunction: "...",\n\treason:   baseline,\n},`) → `gofmt`, `golangci-lint`, and `go run ./tools/singleuse` all accept it, while `grep -c 'reason: baseline}'` counts it as `0`, allowing the baseline to grow past the PR guard (matching `reason:[[:space:]]+baseline[,}]` or counting inside `tools/singleuse` avoids this formatting fragility) | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Verification notes across required focus areas

1. **No behaviour change (production `.go`, `errorlint`, existing `*_test.go`):**
   - Verified `e993fa2` (`style: group imports with goimports`) modified 0 non-import lines.
   - Audited all 33 production `.go` files with non-import changes:
     - `cmd/server/main.go:68-107`: moving `stopListeningForSignals()` from `defer` to immediately after `serve(...)` and before `log.Fatalf(...)` has no early-exit paths in between and keeps exit code and log output identical.
     - `internal/domain/models/domains/connector_resource_domain.go:27`: exact De Morgan equivalence (`!(A && B)` → `!A || !B`).
     - `internal/domain/models/domains/contract_trade_record_domain.go:354`, `spot_trade_record_domain.go:305`, `internal/infrastructure/marketdata/binance_live_market_data_proxy.go:143`: `slices.Concat` returns `nil` when all inputs are empty; both trade record repositories normalize `nil` to `[]entities.TradeTag{}` before GORM `Association("Tags").Replace(tags)` (`contract_trade_record_repository.go:162-165`, `spot_trade_record_repository.go:162-165`) and `ToDto()` ranges safely over `nil`; `binance_live_market_data_proxy.go:143` appends a non-empty 1-element slice under `mutex.Lock()`.
     - `internal/domain/models/domains/parameter_sweep_axis_domain.go:85,98`, `walk_forward_validation_domain.go:73`, `internal/domain/service/backtest_portfolio_service.go:87`: `var` zero-value declarations are assigned on every path before use.
     - `internal/domain/models/domains/aggregation_interval_domain.go:123`, `internal/domain/models/dto/strategy_script_parameter_dto.go:11`, `internal/infrastructure/assistant/claude_assistant_proxy.go:116`: identical struct/type conversions.
     - `internal/infrastructure/marketdata/binance_live_stream_connection.go:104`: single `//nolint:bodyclose` verified against `go doc github.com/coder/websocket.Dial` ("You never need to close resp.Body yourself").
     - `internal/infrastructure/script/indicator_script_compartment.go:129`: `defer func() { _ = requestPipe.Close() }()` preserves runtime behaviour.
     - All 29 `errorlint` `%s`/`%v` → `%w` sites (`assistantqueries` 13, `domains` 5, `script` 11): verified via full-repo `errors.Is`/`errors.As` audit that no controller or service branches on newly exposed inner errors (`json.*`, `io.EOF`, `positionSizingFailure`, `ErrSpotOnlyTradingMode`, `ErrLeverageMultiplierBelowOne`, `os.*`/`exec.*`); 10 of 11 script sites stringify inside the child worker before gob IPC; all 29 sites are covered by pin tests asserting exact text, outer sentinel, and HTTP status/body (400 / 422).
   - Audited all 24 modified existing `*_test.go` files: only error variable renames (`errXxx`), `errcheck` checks, `errors.Is`/`errors.AsType`, `strings.Index >= 0` guard, `QF1006`/`QF1008`/`QF1012`, `ineffassign`, and `unconvert` — zero expected values edited.
2. **CI workflow (`.github/workflows/ci.yml`, `.github/scripts/storage-packages.sh`):**
   - Guard A (stale mocks): `set -euo pipefail` + `git grep -lz '^// Code generated by MockGen' -- '*.go' | xargs -0 rm` + `go generate ./...` + `git status --porcelain` fails on 0 mocks, edited mocks, lost `//go:generate`, or uncommitted mocks anywhere in the tree. Runs before `script.log` is written.
   - Guard B (storage tests): `storage-packages.sh` dynamically discovers packages via `TEST_POSTGRES_DSN` in `*_test.go`, exiting 1 if none match; `unit` excludes them with multi-line-safe `grep -vxF "$storage"` and sets unreachable `TEST_POSTGRES_DSN` (port 1); `storage` runs `-p 1` with SKIP/PASS checks. Verified CI run `51713707867` ran 43 unit packages + 1 storage package (44/44 total) and `storage tests that ran: 477`, matching `main` run `51344466045` (`477`).
   - Guard C (script memory cap): runs `./internal/infrastructure/script/...` without `-race`, fails on SKIP, and requires `--- PASS: TestCompartmentStopsAScriptThatEatsPastTheMemoryCap ` and `--- PASS: TestWorkerCapsItsMemoryBeforeServing `. Both passed in CI run `51713707867`.
   - `publish` (`needs: [lint, unit, storage]`), `prune` (`needs: publish`), and `deploy` (`needs: publish`) retain identical `push` + `refs/heads/main` gating; `vulnerabilities` is a standalone job that does not block `publish`/`deploy`.
   - Security: `golangci/golangci-lint-action` pinned to commit SHA (`ba0d7d2ec06a0ea1cb5fa41b2e4a3ab91d21278a`), `skip-save-cache` set for non-`main`, `$GITHUB_BASE_REF` passed quoted via env (no `${{ }}` shell injection).
3. **Module upgrades & Dockerfile:**
   - Direct upgraded imports: `golang.org/x/crypto/bcrypt` (`v0.48.0` → `v0.60.0`), `golang.org/x/sync/errgroup` and `singleflight` (`v0.19.0` → `v0.25.0`) — stable APIs with no breaking behaviour change; indirect upgrades (`x/net v0.64.0`, `x/text v0.44.0`, `quic-go v0.59.1`, `x/sys`, `x/mod`, `x/tools`) resolve all 8 `govulncheck` findings (`No vulnerabilities found.` in CI) with all unit, storage, and mock-generation checks green.
   - `Dockerfile` uses `FROM golang:1.27.5-alpine AS builder` (same Go 1.27.5 as `go.mod` `toolchain go1.27.5` and CI `setup-go@v6`) and keeps `FROM alpine:3.21` unchanged.
4. **`tools/singleuse` & `.golangci.yml`:**
   - `diff -ru` against Cajex confirms identical checker logic in `tools/singleuse/` (only `./tui/...` dropped in `main.go:11` and `"Cajex"` generalized to `"the service"` in `single_use_check.go:33`), 146 exact baseline entries (`go run ./tools/singleuse` exits 0; `go test ./tools/singleuse/...` passes).
   - `.golangci.yml` matches Cajex with only the 4 documented adaptations (`livecheck` tag, removed Cajex deprecation rule, `go-trading` `local-prefixes`, mockgen comment); `golangci-lint run ./...` exits with `0 issues.`.
5. **`.sdd/REVIEW.md` Fail conditions & Sensitive paths:**
   - All 9 Fail conditions checked explicitly against the diff: 0 hits.
   - Sensitive paths touched (`.github/workflows/ci.yml`, `Dockerfile`, `internal/infrastructure/script/**`, plus import-only reordering elsewhere): audited with 0 security findings.

### Earlier findings re-checked this round

None (round 1).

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
- Nit findings: 1 (`R1-1`)
- Pre-existing recorded: 0
