# 現貨回測的滑點 — Architecture Design

**切片**：`2026-12-18-spot-backtest-slippage`
**規格來源**：[PRD.md](PRD.md)（Acceptance Criteria 為 oracle）
**共識來源**：[BRIEF.md](BRIEF.md)
**範本切片**：`2026-09-20-backtest-transaction-costs`（一格可選參數走三個入口、匯流進現貨位置條件）、
`2026-09-23-contract-backtest`（`BacktestSlippageDomain` 與它在合約倉位上的用法）

---

## 1. Design Goal & Guiding Principle

### 一句話

**`BacktestSlippageDomain` 從合約獨有搬進現貨的位置條件（`BacktestPositionTermsDomain`），
由 `BacktestDomain` 驗證一次；現貨倉位照合約倉位的同一套規則偏價；合約改從現貨條件繼承它。**

### 三個支配這一刀的決定

#### 決定一：不新增任何 model——`BacktestSlippageDomain` 原封重用

它已經是「驗證 ＋ `BuyingAt` / `SellingAt`」的純算術 model，零值即不計，拒絕訊息就是 PRD 要的那兩句。
現貨與合約共用**同一個型別**，「規則與拒絕一字不差」因此是結構上的事實，不是抄兩遍的結果。

#### 決定二：滑點住在 `BacktestPositionTermsDomain`，與成本、出場距離並列

那個 model 的註解早就寫明：「new terms belong here and in OpenFor」。滑點正是一條新的開倉條件。

- `OpenFor` 先把成交價偏成進場價，再交給 `newBacktestPositionDomain`——
  單位數、止損止盈價自然從偏過的價算起（AC-02.1、AC-02.4），**不需要另一份程式碼知道這件事**。
- 倉位帶著滑點，出場時用同一個值偏（與它帶著 `transactionCosts` 同一個理由：照開倉時的條件出場）。

#### 決定三：「與現貨共有的條件由 `BacktestDomain` 驗證」——合約跟著這條既有規則走

`ContractBacktestDomain` 的註解：*everything shared with spot is validated by BacktestDomain so both give identical messages*。
滑點從這一刀起是共有的，所以：

- `ContractBacktestRequestDto.ToBacktestRequestDto()` 多帶 `SlippagePercentage`；
- `ContractBacktestDomain` **刪掉**自己那段滑點驗證；
- `NewContractPositionTermsDomain` 改從 `positionTerms.slippage` 取，與它取 `sizing`／`exitLevels`／`transactionCosts` 一樣，**少一個參數**。

合約的行為不變（同一個 model、同一個值、同一句話）。唯一可觀察的差別見 §8 風險一。

---

## 2. Change Scope

路徑前綴：`D/` = `internal/domain/models/domains/`、`T/` = `D/tests/`。

| 檔案 | Action | 改什麼 |
|:---|:---|:---|
| `D/backtest_slippage_domain.go` | **Modify** | 只改型別註解：「every contract fill」→「every replay fill」 |
| `D/backtest_position_terms_domain.go` | **Modify** | 多 `slippage` 欄位；建構子多一個參數；`OpenFor` 先偏進場價 |
| `D/backtest_position_domain.go` | **Modify** | 多 `slippage` 欄位；`ExitOn` 兩條出場偏價；新增 `ClosedBySignalAt` |
| `D/backtest_account_domain.go` | **Modify** | 信號平倉改呼叫 `ClosedBySignalAt` |
| `D/backtest_domain.go` | **Modify** | 在交易成本之後驗證滑點、傳進位置條件 |
| `D/contract_backtest_domain.go` | **Modify** | 刪掉自己的滑點驗證；`NewContractPositionTermsDomain` 少傳一個參數 |
| `D/contract_position_terms_domain.go` | **Modify** | 建構子去掉 `slippage` 參數，改讀 `positionTerms.slippage` |
| `D/position_plan_domain.go` | **Modify** | `PlanOnContractVenue` 那一個巢狀建構跟著改簽章：零值 `BacktestSlippageDomain{}` 從合約條件的參數移到現貨條件的參數。行為不變 |
| `dto/backtest_request_dto.go` | **Modify** | 多 `SlippagePercentage` |
| `dto/trading_strategy_backtest_request_dto.go` | **Modify** | 多 `SlippagePercentage`，`ToBacktestRequestDto` 帶過去 |
| `dto/contract_backtest_request_dto.go` | **Modify** | `ToBacktestRequestDto` 多帶 `SlippagePercentage` |
| `controller/models/backtest_request.go` | **Modify** | 多 `slippagePercentage` |
| `controller/models/trading_strategy_backtest_request.go` | **Modify** | 多 `slippagePercentage` |
| `application/assistantqueries/trading_strategy_backtest_assistant_query.go` | **Modify** | 參數多 `slippagePercentage`；`ArgumentSchema` 多一格；說明多一句 |
| `postman/go-trading.postman_collection.json` | **Modify** | 兩個現貨重演請求各補一格，加一個「滑點為負 → 指向 slippage」 |
| `T/backtest_slippage_simulation_test.go` | **Add** | 走完整條現貨模擬路徑的數字表（比照 `backtest_transaction_cost_simulation_test.go`） |
| 既有測試 | **Modify** | 只因簽章變更而調整呼叫（`NewBacktestPositionTermsDomain`、`NewContractPositionTermsDomain`）；**斷言一條都不改**，那就是 AC-01.2 / AC-01.4 的迴歸網 |

### 一個字都不改

| 元件 | 為什麼 |
|:---|:---|
| `BacktestPositionDomain.ValueAt` / `ProfitAt` | 估值照當時價格，不偏（AC-04） |
| `BacktestSimulationDomain`、兩種成交時點 | 它把「那一次成交用的價」交給帳戶；偏價發生在下游 |
| `BacktestTransactionCostsDomain` | 成本照它收到的金額收；偏過的出場價自然讓出場成本照偏過的成交金額收（AC-03.1） |
| `SpotTradeLiveComparisonDomain` | 合約的對照也不帶滑點（BRIEF D-5） |
| `ContractBacktestPositionDomain`、`ContractBacktestSimulationDomain` | 合約怎麼用滑點不變 |
| `BacktestRunRequestDto` / `BacktestRun` entity | 請求以 JSON 原樣存；舊的 run 讀回來 `SlippagePercentage` 為零 ＝ 不計，與當時一致，**不需 migration** |
| `BacktestErrors` | `BacktestSlippageField = "slippage"` 已存在，現貨直接用 |
| 成績單 DTO | 不多任何數字 |

---

## 3. New Classes / Modules

**無。** 唯一新增的是一個公開方法：

| Name | Kind | Responsibility | Satisfies |
|:---|:---|:---|:---|
| `BacktestPositionDomain.ClosedBySignalAt(exitTime, fillPrice)` | Method | 信號出場：把成交價往下偏再交給 `ClosedAt` | AC-02.2、AC-02.3 |

與 `ContractBacktestPositionDomain.ClosedBySignalAt` 同名同義。
不抽 `exitFillFor` 這種 private helper：現貨只做多，偏價就是一句 `slippage.SellingAt(price)`，沒有方向分支可以收。

---

## 4. Modified Components

### `BacktestPositionTermsDomain`

```
多持有  slippage BacktestSlippageDomain

NewBacktestPositionTermsDomain(sizing, exitLevels, transactionCosts, slippage)

OpenFor(entryTime, fillPrice, availableCash)
  stake, canStake = sizing.StakeFor(availableCash, transactionCosts)   ← 不變
  if !canStake → false
  entryPrice = slippage.BuyingAt(fillPrice)                             ← 新
  return newBacktestPositionDomain(entryTime, entryPrice, stake, exitLevels, transactionCosts, slippage)
```

參數名從 `entryPrice` 改成 `fillPrice`，因為偏過之後的那個才是進場價。
`NeverOpensAnything` 不變：滑點不影響押得起與否（押的金額不變，只是買到的單位少一點）。

### `BacktestPositionDomain`

```
多持有  slippage（與 transactionCosts 同理：照開倉時的條件出場）

ExitOn(kCandle, exitTime)
  止損：ClosedAt(exitTime, slippage.SellingAt(Min(open, stopLossPrice)), StopLoss)   ← 先取較差價再偏
  止盈：ClosedAt(exitTime, slippage.SellingAt(takeProfitPrice), TakeProfit)
  判斷「有沒有碰到」仍用未偏的止損止盈價                                          ← 不變

ClosedBySignalAt(exitTime, fillPrice)                                              ← 新
  = ClosedAt(exitTime, slippage.SellingAt(fillPrice), Signal)

ClosedAt(exitTime, exitPrice, exitReason)                                          ← 不變，收的是已偏過的價
```

`ClosedAt` 記下的 `ExitPrice` 就是偏過的成交價，出場成本 `ExitCostFor(unitCount × exitPrice)` 因此照偏過的成交金額收，
`CashReturnedFor` 也照它算——**這兩件事不用改一個字**。

### `BacktestAccountDomain.Apply`

```
settleOpenPosition(openPosition.ClosedAt(candleTime, fillPrice, Signal))
  →
settleOpenPosition(openPosition.ClosedBySignalAt(candleTime, fillPrice))
```

這是滑點唯一要碰帳戶的地方。忘了它，信號出場就不偏——而止損止盈有偏，兩條出場路徑會不一致。
`ClosedAt` 保持公開（測試與既有呼叫仍用它），但帳戶的信號路徑**只能**走 `ClosedBySignalAt`。

### `BacktestDomain`

```
transactionCosts, err = ...                                     ← 不變
slippage, slippageError = NewBacktestSlippageDomain(requestDto.SlippagePercentage)
if slippageError != nil → BacktestValidationFailure(BacktestSlippageField, slippageError.Error())
positionTerms = NewBacktestPositionTermsDomain(positionSizing, exitLevels, transactionCosts, slippage)
```

位置緊接在交易成本之後、`NeverOpensAnything` 之前：與表單由上往下同序，也與既有「一次只說一個理由」一致。

### `ContractBacktestDomain` / `ContractPositionTermsDomain`

```
ContractBacktestDomain：刪掉 NewBacktestSlippageDomain 那 5 行
  positionTerms := NewContractPositionTermsDomain(backtest.positionTerms, leverage, tradingRules)

NewContractPositionTermsDomain(positionTerms, leverage, tradingRules)
  slippage: positionTerms.slippage
```

`ContractPositionTermsDomain.OpenFor` 與 `ContractBacktestPositionDomain` 一個字都不改。

### 那一格怎麼走到模擬

```
重演一支策略腳本        BacktestRequest ─→ BacktestRequestDto ───────────────┐
重演一份交易策略        TradingStrategyBacktestRequest ─→ TradingStrategyBacktestRequestDto
                                                   └→ .ToBacktestRequestDto() ─┤
站內助手               tradingStrategyBacktestAssistantArguments ─→（同上）─────┤
合約（兩個入口）         ContractBacktestRequestDto.ToBacktestRequestDto() ─────┤
                                                                            ▼
                                     BacktestDomain → BacktestSlippageDomain → BacktestPositionTermsDomain
```

兩個 `ToBacktestRequestDto` 是**唯一會被遺忘而且不會編譯失敗**的地方——漏掉那一行，該入口會安靜地讀成「不計」。
它們各自要有一條測試釘住（交易策略重演一字不差、合約重演不變）。

站內助手：參數多 `SlippagePercentage string`（經 `decimalOrZero`），`ArgumentSchema` 多
`"slippagePercentage":{"type":"string","description":"每次成交往不利方向偏幾個百分點（買貴、賣便宜），以字串給（例如 \"0.05\"）。不給就不計；0 到 100"}`，
`Description` 在交易成本那句後多一句：滑點不給就當每一次都成交在那個價位本身，短線策略會偏樂觀。

---

## 5. Component Relationships

```mermaid
flowchart TD
    BD[BacktestDomain] -->|驗證| SLIP[BacktestSlippageDomain]
    BD --> TERMS[BacktestPositionTermsDomain]
    TERMS -->|持有| SLIP
    TERMS -->|OpenFor：偏進場價| POS[BacktestPositionDomain]
    POS -->|ExitOn / ClosedBySignalAt：偏出場價| SLIP
    ACC[BacktestAccountDomain] --> TERMS
    ACC -->|信號平倉| POS
    CBD[ContractBacktestDomain] --> BD
    CBD --> CTERMS[ContractPositionTermsDomain]
    CTERMS -->|繼承 slippage| TERMS
```

---

## 6. Extensibility & Handoff Notes

- **最可能的下一個需求**：依成交量或波動變動的滑點，或「累計滑點」成績單數字。
- **落點**：`BacktestSlippageDomain` 是唯一的偏價算術。變動滑點 → 讓它多吃一個參數（例如那一根的量），
  `BuyingAt` / `SellingAt` 的呼叫點不必增加；兩種重演會同時拿到。
- **累計滑點**：在 `ClosedTradeVo` 多記「偏掉的金額」由帳戶從清單上加總，比照 `TotalTransactionCost`——**不要**另開計數器。
- **實盤對照要計滑點**：`SpotTradeLiveComparisonDomain` 與合約那一份的 `BacktestRequest` 各補一行；兩邊要一起改。
- **不要做**：把滑點與交易成本併進同一個 model。一個改「成交在什麼價位」、一個改「成交之後付多少」，
  併起來兩件事就共用一個零值（交易成本那一刀的 ARCH §7 已寫明）。

---

## 7. Traceability

| PRD Scenario | Fulfilled by |
|:---|:---|
| US-01 填了滑點 | `BacktestDomain` → `BacktestPositionTermsDomain.OpenFor` / `BacktestPositionDomain` |
| US-01 留白就完全不計 | `BacktestSlippageDomain` 零值；既有測試斷言不改 |
| US-01 滑點為負／超過一百整次拒絕 | `NewBacktestSlippageDomain` ＋ `BacktestDomain` 的 `BacktestSlippageField` |
| US-01 滑點正好一百送得出去 | `NewBacktestSlippageDomain`（100 放行） |
| US-01 交易策略與腳本一字不差 | `TradingStrategyBacktestRequestDto.ToBacktestRequestDto` |
| US-01 助手發動與使用者發動一字不差 | `tradingStrategyBacktestAssistantArguments.ToRequestDto`（連接器那條見 `go-trading-mcp` 同名切片） |
| US-01 合約重演不受影響 | `ContractBacktestRequestDto.ToBacktestRequestDto` ＋ `ContractPositionTermsDomain` 繼承；既有合約測試斷言不改 |
| US-02 信號進場往上偏 | `BacktestPositionTermsDomain.OpenFor` |
| US-02 信號出場往下偏 | `BacktestPositionDomain.ClosedBySignalAt` ＋ `BacktestAccountDomain.Apply` |
| US-02 留白時同一段行情不偏 | 零值 `BacktestSlippageDomain` |
| US-02 原地打平變成虧損 | `ClosedBySignalAt` → `ClosedAt` 的損益與 `IsWin` |
| US-02 下一根開盤成交偏的是開盤價 | `BacktestSimulationDomain` 傳開盤價 → `OpenFor` |
| US-02 止損價從偏過的進場價量起 | `OpenFor` 把偏過的價交給 `newBacktestPositionDomain` → `exitLevels.PricesFrom` |
| US-02 止損出場往下偏 / 跳空止損 | `BacktestPositionDomain.ExitOn`（`SellingAt(Min(open, stop))`） |
| US-02 止盈出場往下偏 | `BacktestPositionDomain.ExitOn`（`SellingAt(takeProfit)`） |
| US-03 開倉同時扣成本、價位往上偏 | `StakeFor` 不變 ＋ `OpenFor` 偏價 |
| US-03 出場成本照偏過的成交金額收 | `ClosedAt` 的 `ExitCostFor(unitCount × exitPrice)`，`exitPrice` 已偏 |
| US-03 只填成本不填滑點 | 零值 `BacktestSlippageDomain`；交易成本模擬測試斷言不改 |
| US-04 資金曲線、還開著的那一注 | `ValueAt` 未改動 |
| US-05 實盤對照不計滑點 | `SpotTradeLiveComparisonDomain` 未改動 |
| US-05 機器人建議部位不變 | `PositionPlanDomain`：現貨建議不經過重演的開倉條件（未改動）；合約那條仍傳零值 `BacktestSlippageDomain{}` |

---

## 8. Risks & Open Decisions

- **風險一：合約重演的拒絕順序。** 滑點驗證移進 `BacktestDomain` 後，在合約那邊它會比維持保證金率、
  交易模式、槓桿的檢查**先**跑。只有一個請求同時錯兩格（例如滑點 -1 又槓桿 0.5）時，先說出口的那一句會換。
  單一錯誤的訊息與欄位完全不變。可接受：「一次只說一個理由」從來沒有承諾是哪一個。
- **風險二：兩個 `ToBacktestRequestDto` 漏帶。** 見 §4，靠測試釘住。
- **詞彙表**：「滑點」那一列目前寫「合約重演每一次成交…」、程式名稱寫「尚未實作」。本切片依指示**不改** UL-MAP
  （沒有新詞）；實作時若要更新，範圍改成「現貨與合約重演」、程式名稱填 `BacktestSlippageDomain`。
- **Open decisions**：無。
