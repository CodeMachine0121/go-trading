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

## Round 2 — PASS

- Date: 2026-12-07
- Reviewer: Claude Opus 5.5 (Anthropic), agent `s5-review-be` — fresh context: yes (new session; did not write the code)
- Reviewed: `de427c5..3dd3b3e` · working tree clean
- Files reviewed: 2 (ignored: 2 under `.sdd/**`)
- Scanners: none configured or installed (no SARIF scanner ran) · built-in secret checks on added lines ran (0 candidates) · KEV data: 2026-12-07
- Ceiling: no SAST or dependency scanner ran; the security pass is manual only. 0 outside-diff candidates. `go build ./...`, `go vet ./internal/domain/...`, `gofmt -l` (clean), and `go test -race -count=1` on `internal/domain/service/tests`, `internal/controller/tests`, `internal/infrastructure/marketdata/tests` all pass.
- Actively exploited (KEV), anywhere in the repo: none reported

Scope check against ARCH.md: unchanged since round 1. The fix stays inside
`k_candle_follow_persistence.go` and its relay test. The Binance combined stream
(S5-D4) is still absent, as `_swarm/decisions.md` requires (separate third PR).
The whole `main...HEAD` diff was skimmed again; nothing outside the fix changed and no
new finding came up.

### Re-check of earlier findings

- **R1-1 — fixed.** `internal/domain/service/k_candle_follow_persistence.go:103-112`:
  when a pending sighting is replaced, its key is now removed from `pendingOrder` and
  appended at the end, so the batch is written in the order the sightings were seen.
  Checked the cases:
  - forming replaced by newer forming → moves to the end; order stays monotonic.
  - closed pending, late forming arrives → ignored, key keeps its place; nothing newer
    is written for it, so order stays monotonic.
  - closed replaced by a newer closed → moves to the end; fine.
  - sightings that arrive while a batch is being written go into a fresh map and are
    written in the next batch, after every older one.
  - `ObservedAt` is read from the clock in `report` (`k_candle_follow_service.go:402-409`)
    on the channel's own consumer goroutine, and the relay cursor `passedUntil` is per
    channel (`k_candle_snapshot_relay.go:55-64, 101-106`). So per channel, commit order
    now follows `ObservedAt`. Sightings of different channels may interleave, but they
    never share a cursor.
  - The round-1 scenario (`2330 01:59` forming, `2317 01:58` closed, `2330 01:59`
    re-sighted) is now covered by
    `TestSnapshotsAreWrittenInTheOrderTheyWereSeenSoARelayMissesNoClose`, which checks
    both monotonic write order and that an off-duty relay passes on every write,
    including the `2317` close. It passes under `-race`.
  - `slices.DeleteFunc` on `pendingOrder` is O(n) per replacement under the mutex; n is
    at most one entry per rostered symbol-minute in the backlog, so it is small.
- **R1-2 — fixed** (by R1-1). Write order is now monotonic in `ObservedAt` per channel,
  so the trim spacing in `saveSnapshots` (`:192-199`) is no longer skipped or bunched.

### Findings

None new.

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Important | concurrency | internal/domain/service/k_candle_follow_persistence.go:103-112 | see Round 1 | fixed in round 2 |
| R1-2 | Nit | | internal/domain/service/k_candle_follow_persistence.go:192-199 | see Round 1 | fixed in round 2 |

### Security pass (manual)

No finding. The round-2 change is an in-memory reorder plus a test helper. No new
route, input, query, outbound request, log content, dependency, CI change or secret.

### Spec gaps

- Unchanged from round 1: an off-duty replica's viewers must receive every minute's
  closing update for every symbol on a shared roster channel, even when the on-duty
  replica's storage falls behind. Worth a PRD scenario if it is not already there.

---

## Dismissals

Human-only. A dismissed `Important` finding no longer blocks.

| ID | Dismissed by | Date | Reason |
|----|--------------|------|--------|
| | | | |

---

## Summary

- Current verdict: PASS (round 2 of max 3)
- Open Important: none (R1-1 fixed in round 2)
- Security findings, all rounds: 0 found · 0 fixed · 0 dismissed
- Pre-existing recorded: 0
