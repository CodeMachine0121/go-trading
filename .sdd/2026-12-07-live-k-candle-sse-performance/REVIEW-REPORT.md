# Review Report — 2026-12-07-live-k-candle-sse-performance

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: .sdd/2026-12-07-live-k-candle-sse-performance/ARCH.md
Base branch: main

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — BLOCKED

- Date: 2026-12-07
- Reviewer: Claude Opus 5.5 (Anthropic), agent `s5-review-be` — fresh context: yes
- Reviewed: `7b10789..de427c5` · working tree clean
- Files reviewed: 10 (ignored: 6 under `.sdd/**`)
- Scanners: none configured or installed (no SARIF scanner ran) · built-in secret checks on added lines ran (0 candidates) · KEV data: 2026-12-07
- Ceiling: no SAST or dependency scanner ran; the security pass is manual only. 0 outside-diff candidates. `go build ./...`, `go vet` on the touched packages, and `go test -race` on `internal/domain/service/tests`, `internal/controller/tests`, `internal/infrastructure/marketdata/tests` all pass.
- Actively exploited (KEV), anywhere in the repo: none reported

Scope check against ARCH.md: the diff matches §2.1–§2.4 file by file. `internal/config/**`, `cmd/server/**` and the domain interfaces are untouched, and the Binance combined stream (S5-D4) is correctly absent. No Fail condition from `REVIEW.md` is hit: `encoding/json` in the domain is standard library, `EncodedJson` is `json:"-"` data on a DTO, the persistence worker is a lifecycle object beside the service with no model suffix, and no mocks were changed.

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | concurrency | internal/domain/service/k_candle_follow_persistence.go:563-568, 637-646 (read by internal/domain/service/k_candle_snapshot_relay.go:55-63) | When a key that is already pending is replaced, the newer sighting (with a newer `ObservedAt`) keeps the key's *first-arrival* slot in `pendingOrder`. Snapshots are then written in an order whose `ObservedAt` is not monotonic. The relay on an off-duty replica keeps one cursor per channel (`passedUntil`), and that cursor jumps to the highest `ObservedAt` it has seen. So any sighting committed *later* with a *lower* `ObservedAt` is skipped for good. Concrete case, reproduced in a scratch copy with the existing relay test bed and two rostered Taiwan symbols on one channel, while the worker is busy with one write: queue `2330 01:59 forming` (first sighting), then `2317 01:58 CLOSED` (obs 02:00:00.010), then re-sight `2330 01:59` (obs 02:00:00.012). Observed write order: `2330 01:59 obs 02:00:00.012`, then `2317 01:58 closed obs 02:00:00.010`. A relay poll between those two writes moves its cursor to `.012`, and the next `FindObservedAfter(since=.012)` never returns the `2317` close. Viewers on the off-duty replica never get `2317`'s closing update for 01:58. Their chart keeps the last forming value for that minute. This happens whenever the snapshot writer falls behind the feed, which is exactly the slow-database case this change is built for, and Fugle publishes every symbol of a round in one burst. Before this diff, writes were synchronous in report order, so `ObservedAt` was monotonic in commit order. It also defeats what `TestAFormingMinuteNeverReplacesTheClosedMinuteBeforeIt` is meant to protect (a relay must see each minute close). Fix direction: on replacement, move the key to the end of `pendingOrder` (or write the batch sorted by `ObservedAt`), so commit order follows `ObservedAt`. | open |
| R1-2 | Nit | | internal/domain/service/k_candle_follow_persistence.go:649-655 | `lastTrimmedAt` compares against each snapshot's `ObservedAt` in write order. With the non-monotonic order from R1-1, a trim can be skipped or bunched by a few ms. That has no visible effect (the 10-minute retention dwarfs it), and it goes away when R1-1 is fixed. | open |

Status values: `open` · `fixed in round {k}` · `dismissed (see Dismissals)` · `recorded` (Pre-existing).

### Security pass (manual)

No finding. No new route, no change to authentication or middleware, no new external
input reaches a query, path, command or outbound request. `: ping` frames carry no data.
New log lines contain only symbol, minute and error text. No new dependency, no CI change,
no secret in added lines.

### Spec gaps

- An off-duty replica's viewers must receive every minute's closing update for every
  symbol on a shared roster channel, even when the on-duty replica's storage falls behind.
  The ARCH accepts dropping *intermediate forming* sightings, but not a skipped close.

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: BLOCKED (round 1 of max 3)
- Open Important: R1-1
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 0
