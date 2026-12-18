# Review Report — 2026-12-18-spot-backtest-slippage

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: origin/main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-18
- Reviewer: Gemini 4 Neon (High) / Google Antigravity — fresh context: yes
- Reviewed: `866db68..5fb3393` · working tree clean
- Files reviewed: 26 (ignored: 6)
- Scanners: built-in secret checks ran (0) · semgrep missing · osv-scanner missing · trivy missing · gitleaks missing · KEV data: fresh 2026-12-17
- Ceiling: no external SARIF code/dependency scanner installed; 0 outside-diff candidates not reviewed
- Actively exploited (KEV), anywhere in the repo: none

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | internal/application/assistantqueries/trading_strategy_backtest_assistant_query.go:50 | Assistant passes `"slippagePercentage": "0.05%"` (or any non-numeric string) → `decimalOrZero` silently converts it to `0` and replays without slippage instead of returning an argument error (same pre-existing pattern used on lines 46–49 for exit distances and transaction costs) | open |
| R1-2 | Pre-existing | | internal/domain/models/domains/backtest_position_domain.go:134-138 | When a spot position closes at `exitPrice = 0` (previously reachable with `stopLossPercentage = 100`, now also with `slippagePercentage = 100`) and `stake / entryPrice` rounds up at the 16th decimal place (e.g., `stake = 200`, `entryPrice = 3`), `ValueAt(0)` evaluates to `-0.0000000000000001`, leaving `availableCash` slightly negative instead of `0` | recorded |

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
- Pre-existing recorded: 1
