# Product Requirements Document (PRD)

**Status:** Finalized
**Version:** v1.0
**Owner:** James Hsueh
**Stakeholders:** Engineering

---

## 1. Background & Goal (Why & Goal)

- **Problem Statement:**
  加密貨幣（現貨與永續合約）的即時跟盤目前是**一檔交易標的開一條連線**。觀看者打開幾檔，系統就對行情來源開幾條連線。

  檔數少時這沒有問題；檔數一多，連線數就跟著觀看者的行為長大，而行情來源對**每個位址每五分鐘能開幾條新連線**有上限，對**每條連線每秒能收幾則訊息**也有上限，而且**每條連線最多只活二十四小時**就會被來源切斷——被切斷的那一刻，觀看者會看到「即時更新停止」。

  直接改成「把所有檔數寫進一個網址」也不行：每多一個觀看者打開一檔新的幣，整條連線就得重開一次，**其他正在看別檔的人會跟著閃一下「即時更新停止」**。

- **Expected Outcome:**
  1. 許多檔加密貨幣**共用少數幾條連線**；連線數不再隨觀看者打開的檔數增加。
  2. 有人開始或停止看某一檔時，**正在看其他檔的人完全感覺不到**——不閃「即時更新停止」、不漏一根 K 線。
  3. 系統**不會因為自己送出的訂閱要求太密而被行情來源踢掉**。
  4. 連線在來源的二十四小時期限到達**之前**就被換掉，觀看者感覺不到換線。
  5. 觀看者看到的內容一個字都不變。

- **Out of Scope:**
  - **改變「一條即時通道只跟一檔加密貨幣」這條方案規則。** 跟盤的單位與每條通道跟盤檔數上限都不變；共用的是底下的連線，不是通道。
  - **台股的即時跟盤。** 它走另一個來源，本次不動。
  - **新的設定值。** 所有新數字都是內建常數，不開環境變數。
  - **一條連線斷掉時，同一條連線上的其他檔一起停。** 這是共用連線的代價，靠既有的重連機制恢復（見 §5 風險）。

---

## 2. User Personas

- **Primary Role(s):**
  - **交易研究者**：同時開著幾檔加密貨幣的即時圖，隨時切換或新開一檔。
  - **系統本身**：在無人看顧時開連線、訂閱、取消訂閱、換線、在中斷後重新跟上。

- **Usage Context:**
  全天候。新開一檔、關掉一檔、切換標的隨時發生；來源端的切線只在二十四小時期限或網路中斷時發生。

---

## 3. User Stories & Acceptance Criteria

### US-01 — 別人新開一檔，我正在看的那一檔不受影響 [priority: P0]

**As a** 交易研究者，**I want** 別的觀看者（或我自己的另一個分頁）新開或關掉一檔加密貨幣時，我正在看的圖持續更新，**so that** 我不會因為別人的動作而看到「即時更新停止」。

```gherkin
Scenario: 新開一檔時共用既有的連線
  Given 系統正在即時跟盤 BTCUSDT
  When 有人開始跟盤 ETHUSDT
  Then 系統沒有為 ETHUSDT 另開一條連線
  And 系統在原本的連線上訂閱 ETHUSDT 的一分鐘 K 線

Scenario: 新開一檔時正在看的那一檔不中斷
  Given 系統正在即時跟盤 BTCUSDT
  When 有人開始跟盤 ETHUSDT
  Then BTCUSDT 的即時更新沒有結束
  And 之後來的 BTCUSDT K 線照常送到 BTCUSDT 的觀看者

Scenario: 關掉一檔時只取消那一檔
  Given 系統正在同一條連線上即時跟盤 BTCUSDT 與 ETHUSDT
  When ETHUSDT 的跟盤結束
  Then 系統在該連線上取消訂閱 ETHUSDT
  And ETHUSDT 的即時更新結束
  And BTCUSDT 的即時更新沒有結束

Scenario: 同一檔還有人在看時不取消訂閱
  Given 同一檔 BTCUSDT 有兩份跟盤都在進行
  When 其中一份結束
  Then 系統不取消訂閱 BTCUSDT
  And 另一份仍持續收到 BTCUSDT 的 K 線
```

### US-02 — 訂閱一定有回覆，沒回覆就當失敗 [priority: P0]

**As a** 系統本身，**I want** 每一次訂閱都等到來源明確答應才算數，**so that** 一檔沒真的訂到的幣不會看起來像「市場很安靜」。

```gherkin
Scenario: 來源答應之後才開始跟盤
  Given 系統送出訂閱 BTCUSDT
  When 來源回覆成功
  Then BTCUSDT 的跟盤開始

Scenario: 來源拒絕時只有這一檔失敗
  Given 系統正在即時跟盤 BTCUSDT
  When 系統訂閱 ETHUSDT 而來源回覆錯誤
  Then ETHUSDT 的跟盤以錯誤結束，錯誤說出來源給的錯誤代碼
  And BTCUSDT 的即時更新沒有結束

Scenario: 來源一直不回覆時放棄這一次
  Given 系統送出訂閱 BTCUSDT
  When 來源遲遲沒有回覆，直到這次跟盤被放棄
  Then 這次跟盤以錯誤結束
  And 下一次跟盤 BTCUSDT 時系統重新送出訂閱
```

### US-03 — 不因自己送太密而被踢 [priority: P0]

**As a** 系統本身，**I want** 送給來源的訂閱與取消訂閱保持在來源允許的速度以內，**so that** 一次打開很多檔時連線不會被來源切斷。

```gherkin
Scenario: 一次開很多檔時訂閱被排隊送出
  Given 同時有十檔加密貨幣開始跟盤
  When 系統送出這十檔的訂閱
  Then 任何一秒之內，來源從同一條連線收到的訊息不超過五則
```

### US-04 — 二十四小時期限之前先換線 [priority: P1]

**As a** 交易研究者，**I want** 連線在來源的二十四小時期限之前就被換掉，**so that** 我不會每天固定看到一次「即時更新停止」。

```gherkin
Scenario: 換線時觀看者不中斷
  Given 一條連線上正在即時跟盤 BTCUSDT 與 ETHUSDT
  When 這條連線到了換線的年紀
  Then 系統先開一條新連線，在新連線上一次訂閱 BTCUSDT 與 ETHUSDT
  And 來源答應之後才關掉舊連線
  And BTCUSDT 與 ETHUSDT 的即時更新都沒有結束
  And 之後來的 K 線從新連線送到觀看者

Scenario: 新連線開不起來時保留舊連線
  Given 一條連線到了換線的年紀
  When 新連線開不起來
  Then 舊連線繼續服務，稍後再試一次換線
```

### US-05 — 連線真的斷了，靠既有的重連恢復 [priority: P0]

```gherkin
Scenario: 連線斷掉時這條線上的每一檔都結束，下一次跟盤開新連線
  Given 一條連線上正在即時跟盤 BTCUSDT 與 ETHUSDT
  When 這條連線被來源切斷
  Then BTCUSDT 與 ETHUSDT 的即時更新都結束
  And 下一次跟盤時系統開一條新連線

Scenario: 讀不懂的訊息結束整條連線
  Given 一條連線上正在即時跟盤 BTCUSDT
  When 來源送來一則讀不懂的訊息
  Then BTCUSDT 的即時更新結束，而不是往下傳半根 K 線

Scenario: 走完的 K 線不會被還在跑的 K 線擠掉
  Given BTCUSDT 的觀看者暫時沒有在讀
  When 來源連續送來許多根還在跑的 K 線，再送來一根走完的
  Then 觀看者恢復讀取後一定收到那一根走完的 K 線
```

### US-06 — 既有的讀法不變 [priority: P0]

```gherkin
Scenario: 現貨與永續合約的即時 K 線照舊正規化
  Given 來源送來一則即時 K 線訊息
  Then 觀看者收到的開高低收量、成交額、主動買入量與額、是否走完，與今天完全相同

Scenario: 一條通道仍只跟一檔
  When 有人要求一條即時通道同時跟兩檔加密貨幣
  Then 系統拒絕

Scenario: 連不上時立刻回報
  When 來源連不上、位址讀不懂或沒有指定交易標的
  Then 這次跟盤立刻以錯誤結束
```

---

## 4. Non-functional Requirements

- 每條連線最多承載 **200** 檔（來源上限 1024，保守取值）。
- 訂閱／取消訂閱以**每秒 4 則**送出，保留餘裕給來源計入的 pong。
- 連線在開啟 **23 小時**後換線（來源期限 24 小時）。
- 一條連線沒有任何訂閱後，保留 **1 分鐘**再關閉，讓切換標的的觀看者沿用同一條。
- 訂閱等待回覆最多 **10 秒**。

## 5. Risks

- **一條連線斷掉的影響面變大。** 以前一次斷一檔，現在一次斷同一條連線上的每一檔；每一檔都走既有的「即時更新停止 → 重連」流程恢復。
- **重新檢視時機：** 單一副本同時跟盤的加密貨幣超過 20–30 檔，或來源回報連線限流（`429` / `1008`）。
