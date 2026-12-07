# Binance Multiplexed Live Stream — Architecture Design

**Status:** Confirmed
**Tech context:** Go 1.26 · `github.com/coder/websocket` · `golang.org/x/time/rate` (via `RequestPacer`) · Clean / Onion Architecture (`.claude/rules/`)
**Amends:** `2026-09-03-live-k-candle-stream`, `2026-09-08-shared-live-follow-channel`, `2026-12-07-live-k-candle-sse-performance`
**PRD:** [PRD.md](PRD.md)

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** Carry many crypto follows (spot and USDⓈ-M perpetual) over a few shared Binance
  websocket connections, adding and removing symbols with `SUBSCRIBE` / `UNSUBSCRIBE` on the open
  connection, so that one viewer opening or closing a symbol never interrupts another viewer — with no
  change to `ILiveMarketDataProxy`, the domain, the services, the composition root or configuration.
- **Guiding principles:**
  1. **The channel is a plan rule; the connection is transport.** "One symbol per crypto channel" stays a
     domain plan limit (`LiveFollowChannelVo`, UL-MAP "每條通道跟盤檔數上限"). Sharing happens strictly
     below `FollowKCandles`, so the domain still sees "one call, one channel, closed channel = feed ended".
  2. **A follow is handed back only once the venue said yes.** Every control request carries an `id`; the
     follow's channel is returned only after its `SUBSCRIBE` is acknowledged. A refused or unanswered
     subscription fails that follow alone — the domain's existing retry/backoff takes it from there.
  3. **The wire order is the state order.** Control messages are queued while the connection's state is
     changed (under its mutex) and written by one goroutine in queue order, so a late `UNSUBSCRIBE` can
     never overtake the `SUBSCRIBE` that follows it.
  4. **Mechanism is not domain.** Every new type is a goroutine-lifecycle object in infrastructure, one
     type per file, no `Domain` / `Vo` / `Dto` suffix.

## 2. Venue limits respected

| Limit (Binance) | Design value | Where |
| :--- | :--- | :--- |
| 5 incoming messages / s / connection (control messages **and** pong frames) | control messages paced at **4 / s, burst 1** per socket (`NewRequestPacer(240)`) | `binanceLiveStreamSocket` |
| 1024 streams / connection | **200** streams / connection (`maxStreamsPerConnection`) | proxy picks a connection |
| connection cut at 24 h | proactive rotation at **23 h** (`connectionRotationAge`), make-before-break | `binanceLiveStreamConnection` |
| 300 new connections / 5 min / IP | growth and rotation are orders of magnitude below | — |

Other constants: `subscribeAckTimeout = 10 * time.Second`, `idleConnectionGrace = time.Minute`,
`rotationRetryDelay = time.Minute` (a failed rotation is retried after the smaller of this and the rotation
age), subscriber buffer `liveKCandleBufferSize` (16, existing).

## 3. Components

### 3.1 Files

| File | Action | Type | Responsibility |
| :--- | :--- | :--- | :--- |
| `internal/infrastructure/marketdata/binance_live_market_data_proxy.go` | Modify | `BinanceLiveMarketDataProxy`, `BinanceLiveMarketDataProxyOption`, `With…` options | Validates the channel, picks or dials a connection, asks it to subscribe, hands back the subscriber's channel. |
| `internal/infrastructure/marketdata/binance_live_stream_connection.go` | Add | `binanceLiveStreamConnection` | One **logical** connection: the stream registry, pending replies, idle close, rotation. Survives socket swaps. |
| `internal/infrastructure/marketdata/binance_live_stream_socket.go` | Add | `binanceLiveStreamSocket` | One **physical** websocket: its pacer, its ordered outbox and writer goroutine, its generation number. |
| `internal/infrastructure/marketdata/binance_live_stream_subscription.go` | Add | `binanceLiveStreamSubscription` | One stream (`btcusdt@kline_1m`) on a connection: its subscribers, the id of its outstanding `SUBSCRIBE`, its acknowledged signal / refusal. |
| `internal/infrastructure/marketdata/binance_live_stream_subscriber.go` | Add | `binanceLiveStreamSubscriber` | One follow: its channel and context; delivers candles and closes the channel exactly once. |
| `internal/infrastructure/marketdata/binance_live_wire.go` | Modify | `binanceLiveStreamMessage` (replaces `binanceLiveKLineMessage`), `binanceStreamControlRequest`, `binanceStreamControlError` | Wire shapes for kline events, control requests and control replies. |

`cmd/server/dependencies.go`, `internal/config/**`, `internal/domain/**`, `internal/application/**` and the
mocks do not change. `NewBinanceLiveMarketDataProxy(baseUrl string, options ...BinanceLiveMarketDataProxyOption)`
is variadic, so both existing call sites (`dependencies.go:696` contract, `:1269` spot) compile unchanged.

### 3.2 Options (test seams)

Mirroring `controller.WithHeartbeatInterval`: `type BinanceLiveMarketDataProxyOption func(*BinanceLiveMarketDataProxy)`,
each ignoring non-positive values. Only tests pass them.

- `WithConnectionRotationAge(time.Duration)`
- `WithIdleConnectionGrace(time.Duration)`
- `WithStreamsPerConnection(int)`

### 3.3 Wire

- **Control request:** `{"method":"SUBSCRIBE"|"UNSUBSCRIBE","params":["btcusdt@kline_1m",…],"id":N}`.
  Ids come from one `atomic.Int64` per logical connection, so they stay unique across socket swaps.
- **Inbound frame** — decoded **once** into `binanceLiveStreamMessage`:
  `EventType string "e"`, `EventTimeMilliseconds int64 "E"` (**declared but unread**: without it the number
  in `"E"` is matched case-insensitively into the string `"e"` and fails every kline decode — the same trap
  as the existing `"T"`/`"L"` fields), `KLine binanceLiveKLine "k"`, `Id *int64 "id"`,
  `Result json.RawMessage "result"`, `Error *binanceStreamControlError "error"`, `Code *int "code"`,
  `Message string "msg"`.
  - `Id != nil` → a control reply; refused when `Error != nil` or `Code != nil` (both shapes are accepted
    because the spot and futures documents show both).
  - `EventType == "kline"` → a candle, routed by `strings.ToLower(KLine.Symbol) + "@kline_" + kCandleInterval`.
  - anything else → ignored.
- `binanceLiveKLine` and `toLiveKCandleVo` are unchanged.

### 3.4 Proxy — `FollowKCandles(ctx, channel)`

1. Refuse `len(channel.Symbols) != 1` (existing message "one symbol to a channel"), a blank symbol (existing
   "請指定交易標的") and an unparsable `baseUrl` (existing) — all before any dial.
2. Under the proxy mutex: drop ended connections; pick the first live connection with fewer than
   `streamsPerConnection` streams; otherwise dial a new one with the **caller's** context (it bounds the
   handshake only — a dial error is returned at once, as today).
3. Release the proxy mutex, then `connection.subscribe(ctx, streamName)`. If it fails only because the
   connection ended between pick and subscribe (`errBinanceLiveConnectionEnded`, unexported sentinel), go
   back to step 2 **once**. Any other error is returned.
4. Return the subscriber's channel.

Lock order is always proxy → connection; a connection never calls back into the proxy (the proxy notices
ended connections lazily through a non-blocking read of `ended`).

### 3.5 Connection — subscribe / unsubscribe

`subscribe(followContext, streamName)`:

1. Under the connection mutex: if ended → `errBinanceLiveConnectionEnded`. Stop the idle timer. Find or
   create the stream's subscription. A new subscription registers a pending reply under a fresh id and
   **enqueues** `SUBSCRIBE [stream]` on the current socket. Increment the subscription's waiter count.
2. Wait for the subscription's acknowledged signal, `followContext.Done()`, the connection's `ended`, or
   `subscribeAckTimeout`.
3. **Acknowledged:** under the mutex, add the subscriber to the subscription (only now can it receive
   candles), decrement waiters, and start one goroutine: `followContext.Done()` or `ended` →
   `unsubscribe(subscriber)`.
4. **Failed** (refusal → error naming the venue's code and message; timeout; follow context done;
   connection ended): under the mutex decrement waiters and, if the subscription now has neither waiters
   nor subscribers, remove it (see removal rule). Return the error.

`unsubscribe(subscriber)`: under the mutex remove the subscriber from its subscription; if that was the
last subscriber and there are no waiters, remove the subscription. Then `subscriber.end()` (outside the
connection mutex).

**Removal rule:** removing a subscription that the venue did not refuse enqueues `UNSUBSCRIBE [stream]`
(fire-and-forget; an error reply is only logged) and forgets its pending id. A subscription removed after a
timeout is therefore unsubscribed too, so an answer that arrives late cannot leave an orphan stream.
When the registry becomes empty, start the idle timer (`idleConnectionGrace`); when it fires and the
registry is still empty, end the connection. A viewer switching symbols inside the grace reuses the socket.

A retry that re-follows a symbol whose old attempt has not cleaned up yet simply joins the existing
subscription (ref count), and because the queue is ordered, `UNSUBSCRIBE` then `SUBSCRIBE` reach the venue
in the order the registry changed.

### 3.6 Socket — writer and reader

- **Writer:** `send(request)` appends to a mutex-guarded slice and signals a `chan struct{}` (cap 1) — it
  never blocks the caller, so it is safe under the connection mutex. One writer goroutine drains the slice
  in order: `pacer.WaitForTurn(socketContext)`, then `conn.Write(socketContext, MessageText, json)`. A
  write error ends the socket.
- **Reader:** one goroutine per socket, reading with the **socket's own** context (never a follow's
  context: `coder/websocket` closes the connection when a `Read` context is cancelled). It reports each
  decoded frame to the connection together with the socket's generation. Read error, undecodable frame or
  unconvertible kline → the socket ends.
- `coder/websocket` answers pings while `Read` is being called, so pongs need no code.

### 3.7 Connection — routing frames

- **Reply:** look up the pending id; resolve it (acknowledge or refuse the subscription; for rotation, signal
  the rotation waiter). Unknown ids are ignored.
- **Kline from a stale generation:** discarded (the socket was rotated out).
- **Kline from the current socket:** copy the stream's subscribers under the mutex, deliver outside it:
  - **forming** candle → non-blocking send, dropped if the subscriber's buffer is full (the next tick
    supersedes it);
  - **closed** candle → blocking send until delivered, the subscriber's context ends, or the connection ends.
- `binanceLiveStreamSubscriber` guards its channel with its own mutex + `isEnded`: `deliver` holds it during
  the send and `end` takes it before closing, so a send can never hit a closed channel. `end` waits at most
  for a blocking send, which itself returns as soon as the follow context (the reason for `end`) is done.
- **Current socket ends** → end the connection: mark `ended`, fail every pending wait, `end()` every
  subscriber (the domain reports `stalled` and re-follows through the proxy, which dials a fresh
  connection), stop the timers. A **stale** socket ending changes nothing.

### 3.8 Rotation (make-before-break)

A timer started when the connection opens fires at `rotationAge`:

1. Dial a replacement socket (connection context, bounded by `subscribeAckTimeout`).
2. Under the mutex: register one pending id and enqueue on the **replacement** a single
   `SUBSCRIBE [every stream in the registry]` (empty registry → skip to 4).
3. Wait for that reply (`subscribeAckTimeout`).
4. **Success:** under the mutex reconcile what changed while waiting — streams added since step 2 get a
   `SUBSCRIBE` on the replacement (a subscription still waiting for its first answer moves its pending id to
   the new request, so its waiters are answered by the replacement), streams removed since step 2 get an
   `UNSUBSCRIBE` on the replacement — then make the replacement current (generation + 1), close the old
   socket, and re-arm the timer. No subscriber channel is closed.
5. **Failure:** close the replacement, log, keep the old socket, retry after
   `min(rotationRetryDelay, rotationAge)`. At worst the venue cuts the old socket at 24 h, which degrades to
   today's behaviour (`stalled`, then reconnect).

### 3.9 Shutdown

No proxy-level `Close`: follows end through their contexts (`KCandleFollowService.Stop` → channel end), the
registry empties, and the idle timer closes the connection; process exit closes the rest. No goroutine may
outlive its connection: writer, reader, rotation timer and per-subscriber watchers all select on the
connection's `ended`.

## 4. Component Relationships

```mermaid
flowchart LR
    Feed[kCandleFollowFeed.keep] -->|FollowKCandles per channel| Proxy[BinanceLiveMarketDataProxy]
    Proxy -->|pick or dial| Conn[binanceLiveStreamConnection]
    Conn -->|registry| Sub[binanceLiveStreamSubscription]
    Sub --> Subr[binanceLiveStreamSubscriber]
    Subr -->|chan LiveKCandleVo| Feed
    Conn -->|current + replacement| Sock[binanceLiveStreamSocket]
    Sock -->|paced SUBSCRIBE / UNSUBSCRIBE| Venue[(Binance websocket)]
    Venue -->|kline events + replies| Sock
```

## 5. Traceability

| PRD scenario | Component(s) | Test (plan §4) |
| :--- | :--- | :--- |
| US-01 新開一檔時共用既有的連線 | proxy pick (§3.4), connection subscribe (§3.5) | B1, B2 |
| US-01 新開一檔時正在看的那一檔不中斷 | connection subscribe (§3.5), routing (§3.7) | B2 |
| US-01 關掉一檔時只取消那一檔 | connection unsubscribe + removal rule (§3.5) | B3 |
| US-01 同一檔還有人在看時不取消訂閱 | `binanceLiveStreamSubscription` ref count (§3.5) | B4 |
| US-02 來源答應之後才開始跟盤 | connection subscribe step 2–3 (§3.5), reply routing (§3.7) | B1 |
| US-02 來源拒絕時只有這一檔失敗 | subscribe step 4 (§3.5), reply refusal (§3.3) | B5 |
| US-02 來源一直不回覆時放棄這一次 | subscribe step 4 + removal rule (§3.5) | B6 |
| US-03 一次開很多檔時訂閱被排隊送出 | `binanceLiveStreamSocket` writer + pacer (§3.6) | B7 |
| US-04 換線時觀看者不中斷 | rotation (§3.8) | B11 |
| US-04 新連線開不起來時保留舊連線 | rotation failure (§3.8) | B12 |
| US-05 連線斷掉時這條線上的每一檔都結束，下一次跟盤開新連線 | socket end → connection end (§3.7), proxy drops ended (§3.4) | B8 |
| US-05 讀不懂的訊息結束整條連線 | socket reader (§3.6) | B9 |
| US-05 走完的 K 線不會被還在跑的 K 線擠掉 | routing forming vs closed (§3.7), `binanceLiveStreamSubscriber` | B10 |
| US-06 現貨與永續合約的即時 K 線照舊正規化 | wire (§3.3), unchanged `toLiveKCandleVo` | existing normalisation tests |
| US-06 一條通道仍只跟一檔 | proxy step 1 (§3.4) | `TestThisSourceRefusesAChannelCarryingMoreThanOneSymbol` |
| US-06 連不上時立刻回報 | proxy step 1–2 (§3.4) | `TestASourceThatCannotBeReachedIsReportedImmediately` |
| NFR idle grace / 200 cap | idle timer (§3.5), proxy pick (§3.4) | B13, B14, B15 |

## 6. What Deliberately Does Not Change

- `ILiveMarketDataProxy`, every domain / application / controller file, the mocks.
- `LiveFollowChannelVo` and the "one symbol per crypto channel" plan rule (UL-MAP row "每條通道跟盤檔數上限").
- `internal/config/**`, `cmd/server/**`: all new numbers are package constants.
- The kline field mapping (`binanceLiveKLine`, `toLiveKCandleVo`).

## 7. Risks

- **Blast radius of one socket.** A dropped socket stalls every symbol on it at once (before: one). Mitigated
  by the domain's existing retry/backoff; the cap keeps a connection to ≤ 200 streams. Revisit trigger:
  > 20–30 concurrent crypto follows per replica, or Binance `429` / `1008`.
- **A slow consumer of a closed candle holds the reader** for every stream on that socket. After the S5
  backend PR `report()` no longer touches the database, so this is bounded by an in-memory hand-off.
- **Contract endpoint.** `wss://fstream.binance.com/market/ws` is assumed to accept the same
  `SUBSCRIBE`/`UNSUBSCRIBE` shape (futures allow 10 messages / s; 4 / s is safe for both). A refusal shows
  up as a named error on the first follow, never as silence.
- **PR risk:** infrastructure only; no Sensitive Path, interface, entity or config change.
