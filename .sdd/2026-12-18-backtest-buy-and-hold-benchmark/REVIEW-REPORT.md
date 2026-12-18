# Review Report — backtest-buy-and-hold-benchmark

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: origin/main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-18
- Reviewer: Google Gemini (Antigravity) — fresh context: yes
- Reviewed: `ecd6c039209fab4a0a9b2d9ce46aa3be21759453..2f00b7e6629e483b7ec1a76700408db93ae6db63` · working tree clean
- Files reviewed: 12 (ignored: 5)
- Scanners: built-in secret checks ran (0) · semgrep missing · osv-scanner missing · trivy missing · gitleaks missing · KEV data: 2026-12-17
- Ceiling: no external SARIF/dependency scanner installed on PATH; manual integration/bug and security review performed on all 12 diff files; 0 outside-diff scanner candidates
- Actively exploited (KEV), anywhere in the repo: none (no dependency scanner installed)

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | internal/domain/models/domains/backtest_buy_and_hold_domain.go:66-67 | Spot replay on a high-price asset (e.g. `initialCapital = 10000`, `entryPrice = 67432.15`, `closePrice = 50000`) where the strategy buys all-in at bar 0 and holds to the end: `BacktestPositionDomain` pre-rounds `unitCount = stake.Div(entryPrice)` to 16 decimal places while `BacktestBuyAndHoldDomain.Record` computes `stake.Mul(closePrice).Div(entryPrice)`, leaving `ExcessReturn = -1e-16` instead of exact `0` (minor; formula is deliberate per ARCH.md to avoid unit-count truncation on the benchmark itself) | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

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
- Pre-existing recorded: 0
