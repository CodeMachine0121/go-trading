# 買進持有對照 — Architecture Design

**Status:** Confirmed（非互動：依 BRIEF／PRD 決定與既有慣例）
**Source PRD:** `.sdd/2026-12-18-backtest-buy-and-hold-benchmark/PRD.md`
**Tech context:** Go · Gin · GORM · Clean / Onion（行為住在 `domains/`）
**建立在：** `2026-12-18-backtest-risk-adjusted-returns`（已合併後才開工）——它把「一條資金曲線」的算法收進
`BacktestEquityCurveDomain`，本切片的對照線就是**另一條** `BacktestEquityCurveDomain`。

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** 兩種逐格走在**同一次走訪**裡多養一條「第一個成交時刻全押做多、抱到最後」的對照線，
  交出成績單時讀它的總報酬率與最大回撤，並以策略最後值多少減它最後值多少算超額報酬。
- **Guiding principle:** **對照線跟著策略的成交點走，付錢的規則跟著倉位規則走。**
  - 「第一個成交時刻」不另外推算：逐格走在**策略本來就要成交的那一行**（`account.Apply(..., 成交價)` 旁邊）
    把同一個成交價交給對照線，對照線只在第一次拿到時買。收盤成交／下一格開盤成交、某一段沒有成交時刻，全部自動對齊（US-02、US-06）。
  - 「付多少錢」由**倉位規則**決定：`BacktestPositionTermsDomain` 與 `ContractPositionTermsDomain` 已經擁有進場成本與滑點，
    由它們各自 `BuyAndHold(initialCapital)` 產生對照線——現貨不帶滑點、合約帶自己的滑點，對照線本身不知道是哪一種重演（US-04、US-05）。
  - 曲線算法零重寫：對照線內部持有一條 `BacktestEquityCurveDomain`，`TotalReturnRate()`／`MaximumDrawdown()`
    與策略同一個類別、同一個定義（初始資金算第一個高點，US-03）。

### 三個支配這一刀的決定

1. **單位與總報酬率相同（比例，不是百分點）。** `excessReturn = −0.05` 表示 −5 個百分點；「百分點」是顯示層的事，
   與 `totalReturnRate = 0.15` 表示 +15% 同一個慣例。
2. **超額報酬用金額算一次，不用兩個 float 相減。** `(策略最後值多少 − 對照線最後值多少) ÷ 初始資金`，在 `decimal` 裡算、最後才轉 `float64`。
   數學上等於兩個總報酬率相減，但平手時正好是 0（不會出現 `-0.0000000000000002` 讓網頁塗成紅色）。
3. **舊成績單是「沒有」，不是 `null` 也不是 0。** 三格是 `*float64` 加 `omitempty`：新的成績單一律三格都有值（含 0），
   舊的存檔（`BacktestRunResult` 的 jsonb）解出來是 `nil`、再編碼時**整個鍵不出現**——連接器與網頁看到的就是「沒有」（US-07）。
   這與風險調整後報酬的 `null`＝「不適用」刻意分開：那三格是「算過但不適用」，這三格不會有不適用。

---

## 2. Change Scope

### 新增（4 個檔案）

| 檔案 | 內容 |
|:---|:---|
| `internal/domain/models/domains/backtest_buy_and_hold_domain.go` | `BacktestBuyAndHoldDomain` |
| `internal/domain/models/dto/backtest_buy_and_hold_benchmark_dto.go` | `BacktestBuyAndHoldBenchmarkDto`（三個 `*float64`，`omitempty`） |
| `internal/domain/models/domains/tests/backtest_buy_and_hold_domain_test.go` | 該 model 的數字表（PRD 每一個數字情境一列，含成本、滑點、沒有成交時刻） |
| `internal/domain/service/tests/backtest_buy_and_hold_benchmark_test.go` | 服務層：四種重演都帶三格、兩種成交時點、三段各自一條、只押一成／只做空／十倍＋資金費率仍是一倍做多 |

### 修改

| 檔案 | 改什麼 |
|:---|:---|
| `domains/backtest_position_terms_domain.go` | 多 `BuyAndHold(initialCapital) *BacktestBuyAndHoldDomain`：自己的進場成本、零滑點 |
| `domains/contract_position_terms_domain.go` | 多 `BuyAndHold(initialCapital) *BacktestBuyAndHoldDomain`：自己的進場成本與滑點；**不**用 `ForMarginAt`、不看槓桿與交易規格 |
| `domains/backtest_simulation_domain.go` | 走訪中在兩個成交點旁 `buyAndHold.FillAt(成交價)`、每格 `buyAndHold.Record(時間, 收盤)`；成績單內嵌 `buyAndHold.ToDto(equityCurve.FinalEquity())` |
| `domains/contract_backtest_simulation_domain.go` | 同上（成交價用 `bucket.Open`／`bucket.Close`） |
| `dto/backtest_summary_dto.go` · `dto/contract_backtest_summary_dto.go` | 內嵌 `BacktestBuyAndHoldBenchmarkDto` |
| `README.md` · `postman/go-trading.postman_collection.json` | 成績單欄位說明多三格（與前一刀同一處） |

### 一個字都不改

| 元件 | 為什麼 |
|:---|:---|
| 請求 DTO、controller request、`BacktestDomain`／`ContractBacktestDomain` 的驗證 | 沒有新選項（PRD：四種重演一律附上） |
| `BacktestDomain.ReplayOver`、`TradingStrategyBacktestDomain`、`ContractBacktestDomain` 的分段 | 每一段本來就新建一個逐格走，對照線跟著每段新建——三段各自一條自動成立 |
| `BacktestService`、`ContractBacktestService`、application、controller | 成績單形狀內嵌即帶出；不另讀行情（NFR：只走一次已讀進來的同一份行情） |
| `BacktestEquityCurveDomain` | 原樣重用；不加方法 |
| `BacktestAccountDomain`／`ContractBacktestAccountDomain`／倉位 | 對照線不是一注交易：不進交易明細、不算開倉次數、不進累計成本、不收資金費率、不判強平 |
| `BacktestRunResult` 實體與 schema、`BacktestRunSummaryDto`（輪次清單） | 成績單存 jsonb，新欄位不遷移；清單不加 |
| `BacktestRiskAdjustedReturnDomain` | 對照線不出三個風險指標（PRD Out of Scope） |
| `ResultDto` 的 `EquityCurve` | 不輸出對照線的資金曲線（PRD Out of Scope） |

---

## 3. New Classes / Modules

| Name | Kind | Responsibility | Collaborators | Satisfies |
| :--- | :--- | :--- | :--- | :--- |
| `BacktestBuyAndHoldDomain` | Domain Model（可變，與 `BacktestEquityCurveDomain` 同為指標接收者） | 第一次拿到成交價時全押做多，之後每格以收盤計值記進自己的曲線，最後交出三格 | `BacktestTransactionCostsDomain`、`BacktestSlippageDomain`、`BacktestEquityCurveDomain` | US-01〜US-06 |
| `BacktestBuyAndHoldBenchmarkDto` | DTO | 成績單上的三格；`nil`＝這張成績單沒有算（舊存檔） | — | US-01、US-03、US-07 |

### `BacktestBuyAndHoldDomain`

```
內部狀態
  initialCapital   decimal.Decimal
  transactionCosts BacktestTransactionCostsDomain   只用進場那一半；出場成本不預扣（BRIEF 決定 #3）
  slippage         BacktestSlippageDomain           現貨為零值
  isHolding        bool
  remainingCash    decimal.Decimal                  未買進前 ＝ initialCapital；買進後 ＝ 截斷留下的零頭
  stake            decimal.Decimal                  部位（不含進場成本）
  entryPrice       decimal.Decimal                  已套滑點
  equityCurve      *BacktestEquityCurveDomain

建構（不 export；只由兩種倉位規則的 BuyAndHold 產生）
  newBacktestBuyAndHoldDomain(initialCapital, transactionCosts, slippage)

公開行為
  FillAt(fillPrice decimal.Decimal)
    已持有 → 不做事
    entryPrice = slippage.BuyingAt(fillPrice)
    entryPrice ≤ 0 → 不做事（與 OpenFor 同一道防線；下一個成交時刻再試）
    stake      = transactionCosts.MaximumStakeFrom(initialCapital)     ← 與策略全押同一個算法
    remainingCash = initialCapital − stake − transactionCosts.EntryCostFor(stake)
    isHolding  = true

  Record(candleTime time.Time, closePrice decimal.Decimal)
    equity = isHolding ? remainingCash + stake × closePrice ÷ entryPrice : remainingCash
    equityCurve.Record(candleTime, equity)

  ToDto(strategyFinalEquity decimal.Decimal) dto.BacktestBuyAndHoldBenchmarkDto
    totalReturnRate  = equityCurve.TotalReturnRate()
    maximumDrawdown  = equityCurve.MaximumDrawdown()
    excessReturn     = (strategyFinalEquity − equityCurve.FinalEquity()) ÷ initialCapital   （decimal；initialCapital ≤ 0 → 0）
    三格都取址回傳（永遠非 nil）
```

- **計值寫成 `stake × close ÷ entryPrice`，不先算數量**：100→120 正好 +20%，不受 `stake ÷ entryPrice` 除不盡的截斷影響。
  合約一倍做多的計值（保證金＋數量×（收盤−進場））化簡後就是同一條式子，所以兩種重演共用。
- **永遠非 nil**：沒有成交時刻（下一格開盤成交、那一段只有一格）時對照線一直是現金，三格是 0／0／策略總報酬率——是真的數字。
- 驗算 US-04「付進場成本」：`stake = 10000×100÷100.1 = 9,990.00999…`、進場成本 `9.99001`，合計 10,000；
  `9,990.01 × 120 ÷ 100 = 11,988.01` → +19.88%。合約滑點 0.1%：`10000 × 120 ÷ 100.1` → +19.88%。

### 倉位規則上的工廠方法（行為住在擁有成本與滑點的那一方）

```go
// BacktestPositionTermsDomain
func (terms BacktestPositionTermsDomain) BuyAndHold(initialCapital decimal.Decimal) *BacktestBuyAndHoldDomain {
    return newBacktestBuyAndHoldDomain(initialCapital, terms.transactionCosts, BacktestSlippageDomain{})
}

// ContractPositionTermsDomain：一倍做多 → 不 ForMarginAt、不看 leverage／sizing／tradingRules
func (terms ContractPositionTermsDomain) BuyAndHold(initialCapital decimal.Decimal) *BacktestBuyAndHoldDomain {
    return newBacktestBuyAndHoldDomain(initialCapital, terms.transactionCosts, terms.slippage)
}
```

這不是 model 上的 `static`：是 instance method，讀的是 terms 自己的欄位（Feature Envy 的方向對）。

---

## 4. Modified Components

| Component | Current role | Change needed |
| :--- | :--- | :--- |
| `BacktestSimulationDomain.ToDto` | 現貨逐格走、交出成績單 | 開頭 `buyAndHold := positionTerms.BuyAndHold(initialCapital)`。下一格開盤成交：`candleIndex > 0` 時在 `account.Apply` 旁 `buyAndHold.FillAt(open)`；收盤成交：在 `account.Apply` 旁 `buyAndHold.FillAt(closePrice)`。兩條路徑都在 `equityCurve.Record` 旁 `buyAndHold.Record(candleTime, closePrice)`。成績單 `BacktestBuyAndHoldBenchmarkDto: buyAndHold.ToDto(equityCurve.FinalEquity())` |
| `ContractBacktestSimulationDomain.ToDto` | 合約逐格走 | 同上；成交價 `bucket.Open`（下一格開盤、`bucketIndex > 0`）／`bucket.Close`；計值用 `bucket.Close`。資金費率、出場價位、強平**不碰**對照線 |
| `BacktestSummaryDto`／`ContractBacktestSummaryDto` | 成績單 | 內嵌 `BacktestBuyAndHoldBenchmarkDto`（扁平到同一層 JSON） |

**為什麼不在逐格走以外另算一遍：** 另走一遍就得把「第一個成交時刻」的規則寫第二次，而它正是最容易與策略分岔的地方。
在同一行旁邊呼叫，兩者在結構上不可能分岔，也滿足「不另外讀行情、不明顯變慢」。

---

## 5. Component Relationships

```mermaid
flowchart TD
    Seg[BacktestDomain / ContractBacktestDomain：整段、調參段、驗證段各一次] --> Sim[BacktestSimulationDomain / ContractBacktestSimulationDomain]
    Sim -->|BuyAndHold initialCapital| Terms[BacktestPositionTermsDomain / ContractPositionTermsDomain]
    Terms --> BH[BacktestBuyAndHoldDomain]
    Sim -->|FillAt 成交價 / Record 收盤| BH
    BH --> Curve2[BacktestEquityCurveDomain：對照線]
    Sim --> Curve1[BacktestEquityCurveDomain：策略]
    Curve1 -->|FinalEquity| BH
    BH -->|ToDto| Dto[BacktestBuyAndHoldBenchmarkDto 內嵌於兩種成績單]
```

---

## 6. Extensibility & Handoff Notes

- **Most likely next requirement:** 對照線也要風險指標（夏普／索提諾／卡瑪）或輸出對照線的資金曲線（網頁畫兩條線）。
- **Where it lands:** 都在 `BacktestBuyAndHoldDomain` 裡那條 `equityCurve`：
  - 風險指標 → `equityCurve.RiskAdjustedReturnDto(tradingDaysPerYear)`；`ToDto` 多收那個 int（現貨由逐格走手上的 `tradingDaysPerYear`、合約 `roundTheClockTradingDaysPerYear`），DTO 多內嵌一組。
  - 曲線 → `equityCurve.PointDtos()` 放進 `ResultDto` 一個新欄位；連接器那邊要一起精簡。
- **自選對照標的／大盤對照：** 那要另讀一份行情，屬於 service 層（取 K 線）而不是逐格走；屆時對照線改由
  「另一份 K 線」驅動 `FillAt`／`Record`，`BacktestBuyAndHoldDomain` 本身不必改。
- **對照線的付費規則改了**（例如要預扣出場成本）：只改 `BacktestBuyAndHoldDomain.Record` 的計值式；**不要**改策略帳戶。
- **Do not:** 在 service 或 application 另算對照線；讓 `BacktestBuyAndHoldDomain` 認識訊號、交易模式或倉位大小模式；
  另寫一份最大回撤。
- **Known debt:** 台股整股（一張 1,000 股）不取整——與策略重演一致；若日後策略重演開始取整，對照線的 `FillAt` 要跟著取整。

---

## 7. Traceability

| PRD Scenario | Fulfilled by |
| :--- | :--- |
| US-01 策略輸給買進持有 | `BacktestBuyAndHoldDomain.ToDto`（總報酬率 + decimal 超額報酬） |
| US-01 策略在下跌行情裡贏過買進持有 | 同上（超額報酬為正） |
| US-01 行情原地不動 | 同上（decimal 相減正好 0） |
| US-01 策略只押一成，對照線仍然全押 | `BuyAndHold` 不讀 `sizing`；`FillAt` 用 `MaximumStakeFrom` |
| US-01 只做空的合約策略，對照線仍然做多 | `ContractPositionTermsDomain.BuyAndHold` 不讀 `tradingMode`；`FillAt` 一律 `BuyingAt` |
| US-02 收盤成交時以第一格收盤買進 | `BacktestSimulationDomain`／`ContractBacktestSimulationDomain` 收盤路徑的 `FillAt(close)` + 只買一次 |
| US-02 下一格開盤成交時以第二格開盤買進 | 下一格開盤路徑 `index > 0` 的 `FillAt(open)` |
| US-03 中途下跌 / 一路上漲 | 對照線內的 `BacktestEquityCurveDomain.MaximumDrawdown`（初始資金算第一個高點） |
| US-04 付進場成本 | `FillAt`：`MaximumStakeFrom` + `EntryCostFor` |
| US-04 出場成本不預扣 | `Record` 計值不含出場成本 |
| US-04 合約重演套滑點 | `ContractPositionTermsDomain.BuyAndHold` 帶 `slippage`；`FillAt` 的 `BuyingAt` |
| US-05 不跟槓桿、不收付資金費率 | `ContractPositionTermsDomain.BuyAndHold` 不讀 `leverage`；`SettleFundingWithin` 只作用於帳戶 |
| US-05 深跌也不會被強平 | 對照線沒有維持保證金判斷；`Record` 照收盤計值（測試以一格收盤 5 呈現「期間最低 5」——最大回撤與策略同樣以收盤計值） |
| US-06 三張成績單各自從自己的第一個成交時刻買進 | 每段新建逐格走 → 每段新建 `BuyAndHold` |
| US-06 沒有驗證起點 | 只有整段一次逐格走 |
| US-06 某一段沒有任何成交時刻 | `FillAt` 從未被呼叫 → 一直是現金 → 0%／0% |
| US-07 這一刀之前完成的回測輪次 | `BacktestRunResult` jsonb 缺鍵 → `nil` → `omitempty` 不輸出；其餘欄位不動 |
| US-07 同一份要求再送一次 | 新的重演走新的逐格走 → 三格都有 |

---

## 8. Risks & Open Decisions

- **US-05「期間最低 5」的讀法：** 資金曲線（策略與對照線）一律以每格收盤計值，盤中最低價不進曲線。
  測試資料讓某一格**收盤**為 5，最大回撤才是 95%——與策略最大回撤同一個定義，PRD「同一個定義、同一套算法」成立。
- **`omitempty` 與前一刀的 `null` 不同：** 刻意的（決定 3）。連接器原樣轉交；網頁把缺鍵與 `null` 都當「沒有」。
- **對照線不進 `TotalTransactionCost`：** 成績單的累計成本只屬於策略。
- **Open for implementation:** 無。
