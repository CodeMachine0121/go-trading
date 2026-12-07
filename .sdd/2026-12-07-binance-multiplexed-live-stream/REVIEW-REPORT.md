# Review Report — 2026-12-07-binance-multiplexed-live-stream

Rules: .sdd/REVIEW.md (last updated 2026-12-02)
Design: ARCH.md
Base branch: main (merge base `4e260c9`)

Rounds are appended in order. Never edit a past round; record fixes and dismissals in
later rounds and in the Dismissals table.

---

## Round 1 — PASS

- Date: 2026-12-07
- Reviewer: Claude Opus 5.5 (Anthropic), agent `s5b-review` — fresh context: yes
- Reviewed: `4e260c90dda20b85ba628237a638655d61fc0489..ac31fdf6f1f657be57585f7024fcfe6463aae2c2` · working tree clean
- Files reviewed: 7 (ignored: 6 under `.sdd/**`)
- Scanners: no SARIF scanner configured or installed (defaults) · built-in secret check on added lines ran (0 candidates) · KEV data: 2026-12-07
- Ceiling: no dependency / SAST scanner ran; Pass B is manual only. 0 outside-diff candidates.
- Actively exploited (KEV), anywhere in the repo: none
- Dynamic check: `go test -race -count=10 ./internal/infrastructure/marketdata/tests/` (loopback websockets, sandbox off) — all 10 runs green, no race reports (79 s).

### What was checked and held

- **Lock order** proxy → connection → (subscriber / socket outbox) is respected everywhere. The connection never calls the proxy; `isEnded`/`streamCount` are non-blocking or short. `subscriber.end()` and `socket.close()` are always called outside the connection mutex; `send()` only takes the outbox mutex and never blocks. `Timer.Stop` inside `end()` does not wait for the idle callback, so no mutex cycle with the idle timer.
- **Send on closed channel:** `binanceLiveStreamSubscriber` holds its mutex across `deliver` and checks `isEnded`; a blocking closed-candle send always unblocks via `followContext.Done()` or `connection.ended`, which are exactly the two triggers of `end()`. `rotationAnswer` is buffered (1) and nilled after its single send under the mutex.
- **Goroutine lifetime:** writer exits on socket context; reader exits after `CloseNow`; per-follow watcher exits on follow context or `ended`; failed-rotation replacements are closed; socket contexts derive from the connection context, which `end()` cancels.
- **Idle timer vs subscribe:** `idleRound` is bumped under the mutex by `subscribe`, so a stale idle callback is a no-op; the unlock-then-`end()` window is covered by the proxy's single retry on `errBinanceLiveConnectionEnded`.
- **Refusal / timeout / late answer:** refused streams are removed without `UNSUBSCRIBE`; timed-out streams are removed with one, and their pending id is forgotten so a late "yes" is ignored. Waiter counting keeps a stream alive while anyone waits. Code `0` replies are refusals (pointer field).
- **Rotation reconcile:** streams added, dropped, or re-added during the replacement's answer window are reconciled on the replacement; unanswered subscriptions move their pending id; stale-generation frames are dropped; a stale socket ending does not end the connection.
- **S5-D4 hard requirement:** adding/removing a symbol only queues one paced control message on the shared socket; no path from another viewer's subscribe/unsubscribe/refusal/timeout ends the connection or closes an existing subscriber's channel. Joining an existing stream sends nothing.
- **Pacing:** one writer per socket, `RequestPacer(240)` = 4 msg/s, burst 1; rotation subscribes all streams in a single message.
- **`ILiveMarketDataProxy` contract:** signature unchanged; still "one call → one channel, closed channel = feed ended"; validation messages unchanged; dial errors still immediate. The only behavioural change is that the call now waits for the venue's ack (≤ 10 s); the sole caller `kCandleFollowFeed.keep` (`internal/domain/service/k_candle_follow_feed.go:58`) holds no lock across the call and already treats an error as "stalled, back off, retry".
- **Untrusted venue input:** frames are JSON-decoded into fixed typed structs (coder/websocket's default 32 KiB read limit applies); control params are JSON-marshalled, so a user symbol cannot inject into the request; unknown ids/events are ignored; replies with unknown ids add nothing to state. `pendingReplies` nil entries are cleared on reply or at rotation, so growth is bounded by follow churn.
- **Fail conditions in REVIEW.md:** no domain import change, no entity change, no float money, no SQL, no `any`, no interface in implementation files, no hand-written fake of a domain interface (the test's `scriptedVenue` is a loopback websocket server, not an interface implementation); boundary errors are wrapped with context.

### Findings

| ID | Grade | Tags | Location | Failing scenario | Status |
|----|-------|------|----------|------------------|--------|
| R1-1 | Nit | | internal/infrastructure/marketdata/binance_live_stream_connection.go:317, :469-470 | At the rotation swap both sockets carry the stream. If a closed candle is read on the replacement just before `current` is swapped (dropped: not current) and the same event is read on the retired socket just after (dropped: stale generation), that closed candle reaches no follow. Same for a stream acknowledged on the old socket during the ≤ 10 s answer window: it is re-subscribed on the replacement only after the old socket is closed, paced at 4/s, so a candle close inside that gap is lost. Window is milliseconds-to-seconds once per 23 h per connection; the follow is not ended (no `stalled`), only one closed candle is missed. A short overlap (accept both generations for one interval, de-dupe by open time + closed) would close it. | open |
| R1-2 | Nit | | internal/infrastructure/marketdata/binance_live_stream_connection.go:177-189 | The 10 s ack timer starts when the `SUBSCRIBE` is queued, but the queue drains at 4/s. When a socket drop ends a connection carrying more than ~40 streams, every follow re-follows after the same un-jittered first retry delay (`live_channel_health_domain.go:42`); subscriptions queued beyond ~40th time out, enqueue an `UNSUBSCRIBE` behind their still-queued `SUBSCRIBE` (2 wasted slots each), report `stalled` again and back off. It converges through doubling backoff, but recovery for large connections takes several rounds. Below ARCH's stated revisit trigger (20–30 follows/replica), so not blocking; a timer started on write, or jitter on the first retry, would remove it. | open |
| R1-3 | Nit | | internal/infrastructure/marketdata/binance_live_market_data_proxy.go:130-134 | `streamCount()` is read under the proxy mutex but the stream is added later in `subscribe`, outside it, so N concurrent follows can all pick the same connection at 199 streams and overshoot `streamsPerConnection`. Bounded by concurrency and far below the venue's 1024, so only the documented cap is soft. | open |

No Important findings.

### Spec gaps

- None blocking. Worth stating in the PRD if the team cares: whether a closed candle may be missed at a connection rotation (R1-1), and the expected recovery time after a shared socket drop with many follows (R1-2).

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
