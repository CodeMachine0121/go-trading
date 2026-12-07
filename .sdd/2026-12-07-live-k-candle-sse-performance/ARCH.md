# Live K-Candle SSE Hot-Path Performance (Backend) — Architecture Design

**Status:** Confirmed
**Tech context:** Go 1.26 · Gin · GORM/PostgreSQL · Clean / Onion Architecture (`.claude/rules/`) · `gomock`
**Amends:** `2026-09-03-live-k-candle-stream`, `2026-09-24-contract-live-follow`, `2026-10-02-multi-replica-background-work`

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** Keep every live SSE stream alive through Cloudflare's idle cut-off, encode each
  broadcast update once instead of once per viewer, take database writes off the feed consumer's path,
  and stop a Fugle single-candle rollover from crashing the process — without changing the SSE wire
  format, any domain interface, any configuration, or any viewer-visible behaviour.
- **Guiding principles:**
  1. **Viewers first, storage second.** A live update reaches viewers before anything is written; a slow
     database can delay storage, never a chart. The scheduled ingestion round stays the authoritative
     store (US-05 fallback), so live storage may be best-effort under backlog.
  2. **Nothing new to configure.** The heartbeat interval is a controller constant with a test-only
     option (decision S5-D1); `internal/config/**` (a Sensitive Path) is not touched.
  3. **Mechanism is not domain.** The asynchronous writer is a goroutine-lifecycle object, so it lives
     beside `KCandleFollowService` with no `Domain` / `Vo` / `Dto` suffix (architecture rule:
     "goroutine lifecycle objects are not Domain Models").

## 2. Scope & File-by-File Design

### 2.1 SSE heartbeat (`: ping`)

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/controller/k_candle_follow_controller.go` | Modify | `defaultSseHeartbeatInterval = 25 * time.Second`; field `heartbeatInterval`; `type KCandleFollowControllerOption func(*KCandleFollowController)` and `WithHeartbeatInterval(interval)` (values `<= 0` keep the default). `NewKCandleFollowController(spot, contract, options ...KCandleFollowControllerOption)` — variadic, so `cmd/server/dependencies.go` is unchanged. `stream()` owns one `time.Ticker`; every write (event or ping) happens on the handler goroutine only. A delivered event resets the ticker; a tick writes `ssePingFrame` (`[]byte(": ping\n\n")`) and flushes; a write error ends the stream. No ping is written before the first tick. |

Why 25 s: Cloudflare closes an HTTP/1.1 stream after ~100 s without bytes; Traefik/nginx defaults are
longer. 25 s leaves four chances inside the shortest window and costs ~0.3 bytes/s per viewer.

### 2.2 One JSON encoding per broadcast

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/domain/models/dto/k_candle_follow_update_dto.go` | Modify | Add `EncodedJson []byte \`json:"-"\`` — the update's own JSON, filled once by the publisher and never mutated afterwards, so every viewer goroutine may read it concurrently. Zero value means "not encoded yet". |
| `internal/domain/service/k_candle_follow_symbol.go` | Modify | `publish(update)` encodes with `json.Marshal` **before** taking `followSymbol.mutex` (when `EncodedJson` is empty) and stores the encoded update both in `latestUpdate` and on every viewer channel. Encoding failure leaves `EncodedJson` empty (the controller falls back). |
| `internal/controller/k_candle_follow_controller.go` | Modify | Write `"data: "`, `update.EncodedJson` (or a fallback `json.Marshal(update)` when empty — e.g. `noLivePlaceUpdates`, the stalled catch-up built in `join`), `"\n\n"`; then `Flush()`. `fmt.Fprintf` goes away. |

Wire bytes are identical to today's (`json:"-"` keeps the new field out of the payload).

### 2.3 Asynchronous persistence off the feed consumer

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/domain/service/k_candle_follow_persistence.go` | Add | `type kCandleFollowPersistence struct` — one worker goroutine started by its constructor. **Closed candles:** bounded FIFO `chan entities.KCandle` (capacity 256); full → log + drop (the scheduled round stores it). **Snapshots:** mutex-guarded `map[snapshotKey]entities.LiveKCandleSnapshot` keyed by `(symbol, openTime)` + FIFO key slice + 1-buffered `wake` channel; a newer sighting of the same minute replaces the pending one, except that a pending **closed** sighting is never replaced by a forming one. **Trim:** after saving a closed snapshot, `DeleteObservedBefore(observedAt - liveKCandleSnapshotRetention)` runs only if the last trim was ≥ 1 minute (by `ObservedAt`) earlier or never. **Each write** uses `context.WithTimeout(workerContext, 5s)`, never the channel attempt's context. **`stop(grace)`** signals the worker to drain everything queued, waits for it at most `grace`, then cancels the worker context; enqueues after `stop` are dropped. |
| `internal/domain/service/k_candle_follow_service.go` | Modify | Field `persistence *kCandleFollowPersistence` built in `NewKCandleFollowService` (signature unchanged). `report()` order: (1) `admitted := follow.pass(liveKCandle, now)`; (2) if `follow.isOnARoster` → `persistence.enqueueSnapshot(NewLiveKCandleSnapshotDomain(liveKCandle, now).ToEntity())` (still regardless of the throttle); (3) if `admitted && liveKCandle.Closed` → validate with `NewKCandleDomain` (same log line on failure) and `persistence.enqueueClosedCandle(...)`. `store()` is folded into `report()` (single caller). `Stop()`: end channels (no more `report()`), end follows, then `persistence.stop(5 * time.Second)`. |

`kCandleFollowChannel.end()` already waits on `finished`, so once `Stop()` has ended every channel no
`report()` can run; the drain therefore sees a closed set of work. 5 s fits inside
`cmd/server/serve.go`'s 15 s `shutdownGrace` because `stopLiveFollows()` runs before request draining.

The contract follow (`KCandleContractFollowService`) stores nothing and is not changed; it benefits from
2.1 and 2.2 through the shared controller and `kCandleFollowSymbol`.

### 2.4 Fugle intraday rollover guard

| File | Action | Design |
| :--- | :--- | :--- |
| `internal/infrastructure/marketdata/fugle_intraday_live_market_data_proxy.go` | Modify | `publish()` emits the finished previous minute only when `len(reportedKCandles) >= 2`. With one element after a rollover (new day / venue answered only the new minute) it emits just the forming minute; the missing closed minute is left to the scheduled ingestion round, as for any other gap. Previously `reportedKCandles[len-2]` panicked with index `-1` and took the process down. |

## 3. What Deliberately Does Not Change

- `ILiveMarketDataProxy`, `ILiveKCandleSnapshotRepository`, `IKCandleRepository`: no interface changes,
  no mock regeneration.
- SSE headers, event shape, statuses, and `go-trading-mcp` compatibility (`peekLiveUpdates` only reads
  `data:` lines, so `: ping` comments are skipped).
- `internal/config/**`, `cmd/server/**`.
- Binance per-symbol websocket: multiplexing is a separate follow-up PR (decision S5-D4, branch
  `perf/s5-binance-combined-stream`), designed in `2026-12-07-binance-multiplexed-live-stream` — shared
  connections with `SUBSCRIBE`/`UNSUBSCRIBE`, not a URL-based combined stream.

## 4. Component Relationships

```mermaid
flowchart LR
    Feed[kCandleFollowFeed.consume] -->|report| Svc[KCandleFollowService]
    Svc -->|pass: in-memory fan-out| Sym[kCandleFollowSymbol]
    Sym -->|encoded once| Viewers[(viewer channels)]
    Viewers --> Ctl[KCandleFollowController.stream]
    Ctl -->|data: ... / : ping| Browser
    Svc -->|enqueue| Persist[kCandleFollowPersistence]
    Persist -->|Save| KRepo[(IKCandleRepository)]
    Persist -->|Save, throttled DeleteObservedBefore| SRepo[(ILiveKCandleSnapshotRepository)]
```

## 5. Risks & Trade-offs

- **Best-effort live storage.** Under a database stall longer than 256 closed candles, live stores are
  dropped and logged; the 1-minute scheduled round stores them. Snapshot coalescing can skip
  intermediate forming sightings — relays only ever show the latest sighting anyway.
- **Shutdown window.** Work queued when the drain grace expires is lost; again the scheduled round (on the
  next replica on duty) covers closed candles.
- **`EncodedJson` in a domain DTO.** It is data (bytes of the DTO itself), not behaviour; `encoding/json`
  is already used in `internal/domain/models/dto`. Kept rather than a controller-side cache keyed by
  update identity, which would need its own lifecycle.
