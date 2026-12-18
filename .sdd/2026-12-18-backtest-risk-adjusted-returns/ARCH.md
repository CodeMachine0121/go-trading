# 風險調整後報酬指標 — Architecture Design

**Status:** Confirmed（非互動：依指定預設與業界慣例決定，見 BRIEF「Decisions & assumptions」）
**Source PRD:** `.sdd/2026-12-18-backtest-risk-adjusted-returns/PRD.md`
**Tech context:** Go · Gin · GORM · Clean / Onion（行為住在 `domains/`）
**範本切片**：`2026-09-24-short-term-backtest`（五格交易統計：一個新 Domain Model、一個內嵌在兩種成績單的 DTO）

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** 一個只認得「一條資金曲線」的 Domain Model 算出三個數字，兩種逐格走在交出成績單時各問一次；
  唯一需要從外面帶進來的事實是**年化天數**，它屬於市場。
- **Guiding principle:** **算法掛在資金曲線上，不掛在重演上。**
  `BacktestEquityCurveDomain` 已經是「一條曲線」的主人（記點、最大回撤、總報酬率），
  三個指標讀的正是它手上的點、初始資金與最大回撤。所以入口是
  `equityCurve.RiskAdjustedReturnDto(tradingDaysPerYear)`——
  下一刀（買進持有對照）只要把買進持有的每一點也記進一條 `BacktestEquityCurveDomain`，
  呼叫同一個方法，就拿到同一套算法的三個數字，**不必認識帳戶、倉位或訊號**。

### 三個支配這一刀的決定

1. **年化天數是市場規則，不是回測參數。** `MarketRulesVo` 多一格 `TradingDaysPerYear`，零值＝365。
   零值的意義與 `MarketRulesVo{}` 既有的「永不收盤、沒有追蹤上限」同一個立場：
   後備市場（加密貨幣）什麼都不設就是對的。台股在 `config.marketRules` 設 252。
2. **合約重演不查市場。** 合約一律是全天候市場，`ContractBacktestSimulationDomain` 直接用
   `roundTheClockTradingDaysPerYear`（與 `MarketDomain` 零值後備共用同一個常數），合約那條路徑零改線。
3. **不適用＝`nil`。** 三格是 `*float64`，與 `BacktestTradeStatisticsDto` 同一個慣例
   （「null rather than zero for figures that do not apply」）。這也讓舊的存檔成績單自然讀成 `null`——
   不補算、不遷移（AC-06.2）。

---

## 2. Change Scope

### 新增（4 個檔案）

| 檔案 | 內容 |
|:---|:---|
| `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go` | `BacktestRiskAdjustedReturnDomain` |
| `internal/domain/models/dto/backtest_risk_adjusted_return_dto.go` | `BacktestRiskAdjustedReturnDto`（三個 `*float64`） |
| `internal/domain/models/domains/tests/backtest_risk_adjusted_return_domain_test.go` | 該 model 的數字表（PRD 每一個數字情境一列） |
| `internal/domain/service/tests/backtest_risk_adjusted_return_test.go` | 服務層：台股／未登記標的的年化天數、四種重演與三段都帶三格 |

### 修改

| 檔案 | 改什麼 |
|:---|:---|
| `vo/market_rules_vo.go` | `MarketRulesVo` 多 `TradingDaysPerYear int`（零＝全天候市場的 365） |
| `domains/market_domain.go` | `TradingDaysPerYear()`；常數 `roundTheClockTradingDaysPerYear = 365` |
| `config/application_config.go` | `marketRules()` 的台股多 `TradingDaysPerYear: 252` |
| `domains/backtest_equity_curve_domain.go` | 多 `RiskAdjustedReturnDto(tradingDaysPerYear int)` |
| `dto/backtest_summary_dto.go` · `dto/contract_backtest_summary_dto.go` | 內嵌 `BacktestRiskAdjustedReturnDto` |
| `domains/backtest_simulation_domain.go` | 建構子多 `tradingDaysPerYear`；成績單填三格 |
| `domains/contract_backtest_simulation_domain.go` | 成績單填三格（`roundTheClockTradingDaysPerYear`） |
| `domains/backtest_domain.go` | `ReplayOver(..., market MarketDomain)`，把 `market.TradingDaysPerYear()` 交給每一段的逐格走 |
| `domains/trading_strategy_backtest_domain.go` | `ReplayOver(..., market MarketDomain)` 原樣轉交 |
| `service/backtest_service.go` | 建構子多 `ITradingSymbolRepository` 與 `MarketCatalogDomain`；兩個重演方法查標的的市場再重演 |
| `cmd/server/dependencies.go` | 傳入既有的 `persistence.NewTradingSymbolRepository(database)` 與 `domains.NewMarketCatalogDomain(applicationConfig.MarketRules)` |
| 既有測試中 `NewBacktestService(...)` 的呼叫端（controller / application / job / assistantqueries tests） | 多兩個參數（mock 的 `ITradingSymbolRepository` 回「未登記」即維持既有行為） |
| `README.md` · `postman/go-trading.postman_collection.json` | 成績單欄位說明多三格 |

### 一個字都不改

| 元件 | 為什麼 |
|:---|:---|
| 請求 DTO、controller request、連接器查詢參數 | 不新增任何請求欄位（AC-06.1） |
| `BacktestAccountDomain` / `ContractBacktestAccountDomain` / 倉位 | 指標只讀資金曲線 |
| `BacktestEquityCurveDomain.Record` / `MaximumDrawdown` | 最大回撤照舊看每一根（AC-02.4） |
| `ContractBacktestService`、合約兩個請求模型 | 決定二 |
| `BacktestRunSummaryDto`（輪次清單摘要）、`BacktestRunResult` 實體與 schema | 清單不加；成績單存成 JSON，新欄位不需遷移，舊列讀成 `null` |
| `BacktestTradeStatisticsDomain` | 它只看已平倉交易；三個指標看曲線——兩個不同的事實來源，不合併 |

---

## 3. New Classes / Modules

| Name | Kind | Responsibility | Collaborators | Satisfies |
| :--- | :--- | :--- | :--- | :--- |
| `BacktestRiskAdjustedReturnDomain` | Domain Model | 從一條資金曲線（初始資金、每根一點、最大回撤）與年化天數算夏普、索提諾、卡瑪 | `vo.EquityPointVo` | US-01〜US-04 |
| `BacktestRiskAdjustedReturnDto` | DTO | 三格，`nil`＝不適用；內嵌在兩種成績單 | — | US-01、US-03、US-04、US-06 |

### `BacktestRiskAdjustedReturnDomain`

```
內部狀態
  initialCapital     decimal.Decimal
  points             []vo.EquityPointVo   每根一點、依時間排序（完整、未抽樣）
  maximumDrawdown    float64              成績單上的那一格，不重算
  tradingDaysPerYear int

建構
  NewBacktestRiskAdjustedReturnDomain(initialCapital, points, maximumDrawdown, tradingDaysPerYear)
    tradingDaysPerYear ≤ 0 → 正規化成 365（建構子內 clamp）

公開行為
  SharpeRatio()  *float64   每日報酬 < 2 或 樣本標準差 == 0 → nil
  SortinoRatio() *float64   每日報酬 < 2 或 下行偏差 == 0   → nil
  CalmarRatio()  *float64   每日報酬 < 2 或 最大回撤 == 0   → nil
  ToDto()        dto.BacktestRiskAdjustedReturnDto

私有（三個公開方法共用，符合「≥ 2 個使用者才留」）
  dailyReturns() []float64
    1. 依 point.OpenTime.UTC() 的日曆日分組，取每一天最後一點 ＝ 日終權益
    2. previous = initialCapital；每一天 r = 日終 ÷ previous − 1；previous = 日終
    3. 沒有點的日子自然不存在（不補 0）
```

**公式（float64：比例，不是金額；金額只在 `decimal` 換算一次）**

```
n      = len(dailyReturns)
mean   = Σr ÷ n
sd     = √(Σ(r − mean)² ÷ (n − 1))
dd     = √(Σ min(r, 0)² ÷ n)
Sharpe  = mean ÷ sd × √tradingDaysPerYear
Sortino = mean ÷ dd × √tradingDaysPerYear
growth  = finalEquity ÷ initialCapital          finalEquity ＝ 最後一點
annual  = growth ≤ 0 ? −1 : growth^(tradingDaysPerYear ÷ n) − 1
Calmar  = annual ÷ maximumDrawdown
```

- 「標準差為 0」用 `== 0` 判斷：沒有交易時每一個 `r` 都正好是 0，`sd` 正好是 0。
- 任何結果若非有限數（`math.IsInf` / `math.IsNaN`）一律回 `nil`——防 `growth^(大指數)` 溢位，
  也確保 JSON 編碼永遠不會因 `+Inf` 失敗（AC-04.5）。
- 初始資金 ≤ 0 不可能發生（請求模型已拒絕），仍回 `nil` 而不是除以零。

### `BacktestEquityCurveDomain.RiskAdjustedReturnDto(tradingDaysPerYear)`

```go
return NewBacktestRiskAdjustedReturnDomain(
    curve.initialCapital, curve.points, curve.maximumDrawdown, tradingDaysPerYear).ToDto()
```

這是**重用的那一個縫**：任何一條曲線——策略的、買進持有的——只要記成 `BacktestEquityCurveDomain`，
就用同一套算法、同一個最大回撤定義。

---

## 4. Modified Components

| Component | Current role | Change needed |
| :--- | :--- | :--- |
| `MarketRulesVo` | 市場之間不同的一切 | 多 `TradingDaysPerYear`（零＝365） |
| `MarketDomain` | 回答市場行為問題 | `TradingDaysPerYear()`：零值回 `roundTheClockTradingDaysPerYear` |
| `BacktestSimulationDomain` | 現貨逐格走、交出成績單 | 多持有 `tradingDaysPerYear`；`backtestSummaryDto.BacktestRiskAdjustedReturnDto = equityCurve.RiskAdjustedReturnDto(...)` |
| `ContractBacktestSimulationDomain` | 合約逐格走 | `summaryDto.BacktestRiskAdjustedReturnDto = equityCurve.RiskAdjustedReturnDto(roundTheClockTradingDaysPerYear)` |
| `BacktestDomain.ReplayOver` | 整段＋兩段各走一次 | 多收 `market MarketDomain`，閉包 `replayed` 把 `market.TradingDaysPerYear()` 傳給每一段——三段各算各的（US-05）自動成立 |
| `TradingStrategyBacktestDomain.ReplayOver` | 合併信號後委派 | 多收 `market` 原樣轉交 |
| `BacktestService` | 現貨重演入口 | 新私有 `marketOf(ctx, symbol)`（`RunBacktest`、`RunTradingStrategyBacktest` 兩處用）：`tradingSymbolRepository.FindBySymbol` → `marketCatalogDomain.MarketOf(symbol.Market)`；未登記即空字串 → 加密貨幣；查詢錯誤經 `allowance.RefusalFor` 回傳（與讀 K 線同一處理） |

**查市場放在驗證之後、讀 K 線之前**：不合法的請求不碰資料庫（與既有順序一致）；
`ValidateBacktest` / `ValidateTradingStrategyBacktest` 不查——驗證不需要市場。

---

## 5. Component Relationships

```mermaid
flowchart TD
    Svc[BacktestService] -->|FindBySymbol| Repo[(ITradingSymbolRepository)]
    Svc --> Cat[MarketCatalogDomain] --> Mkt[MarketDomain.TradingDaysPerYear]
    Svc --> Req[BacktestDomain / TradingStrategyBacktestDomain.ReplayOver]
    Req -->|整段、調參段、驗證段各一次| Sim[BacktestSimulationDomain]
    CSim[ContractBacktestSimulationDomain] -->|365| Curve
    Sim --> Curve[BacktestEquityCurveDomain.RiskAdjustedReturnDto]
    Curve --> RAR[BacktestRiskAdjustedReturnDomain]
    BH[下一刀：買進持有曲線] -.-> Curve
```

---

## 6. Extensibility & Handoff Notes

- **Most likely next requirement:** `backtest-buy-and-hold-benchmark`（已有 BRIEF／PRD）——對照線的總報酬率、最大回撤與超額報酬，
  它明寫「拿本切片的共用規則算對照線的最大回撤，不另寫一份」。
- **Where it lands:** 為買進持有建一條 `NewBacktestEquityCurveDomain(initialCapital)`，每根 `Record(時間, 持有價值)`，
  讀 `TotalReturnRate()`／`MaximumDrawdown()`——與策略曲線**同一個類別、同一個定義**。
  日後若對照線也要三個指標，同一條曲線呼叫 `RiskAdjustedReturnDto(同一個年化天數)` 即可。
  **不要**另寫一份最大回撤或夏普；**不要**讓 `BacktestRiskAdjustedReturnDomain` 認識帳戶或訊號。
  合約那條用 `roundTheClockTradingDaysPerYear`，現貨用 `ReplayOver` 已經拿到的 `market`。
- **再下一個指標（波動率、回撤持續時間…）：** 在 `BacktestRiskAdjustedReturnDomain` 加一個公開方法與 DTO 一格；
  兩種成績單因內嵌自動帶上，連接器原樣轉交、網頁加一格。
- **新市場：** `config.marketRules()` 多一個條目並設 `TradingDaysPerYear`；全天候市場不設即 365。
- **Do not hardcode:** 252 只在 `config.marketRules()`；365 只在 `roundTheClockTradingDaysPerYear`。
- **Known debt:** 一天＝UTC 日曆日（BRIEF D3）。若日後接入交易時段跨 UTC 午夜的市場，
  分日界線改成 `MarketDomain` 的時區——那時 `RiskAdjustedReturnDto` 改收 `MarketDomain` 而不是一個 int，入口只有這一個。

---

## 7. Traceability

| PRD Scenario | Fulfilled by |
| :--- | :--- |
| US-01 加密貨幣的夏普比率與索提諾比率 | `BacktestRiskAdjustedReturnDomain.SharpeRatio/SortinoRatio` |
| US-01 台股用一年 252 天年化 | `config.marketRules` + `MarketDomain.TradingDaysPerYear` + `BacktestService.marketOf` |
| US-01 虧錢的策略是負值 | `SharpeRatio`（不截斷） |
| US-01 沒登記市場的現貨標的當加密貨幣 | `MarketCatalogDomain.MarketOf("")` 後備 + `MarketRulesVo` 零值 |
| US-01 合約重演一律一年 365 天 | `ContractBacktestSimulationDomain` + `roundTheClockTradingDaysPerYear` |
| US-01 四種重演都有這幾格 | 兩個 SimulationDomain + 兩種 summary DTO 內嵌 |
| US-02 第一天從初始資金算起 | `dailyReturns()` 的 `previous = initialCapital` |
| US-02 盤中的起伏不算進每日報酬 | `dailyReturns()` 取每日最後一點 |
| US-02 盤中的回落仍然算進最大回撤 | `BacktestEquityCurveDomain.Record`（未改動） |
| US-02 台股週末不算一天 | `dailyReturns()` 只對有點的日子分組 |
| US-03 加密貨幣兩年 / 台股半年 | `CalmarRatio` |
| US-03 帳戶被打到零 | `CalmarRatio` 的 `growth ≤ 0 → −1` |
| US-04 只有一天 | 三個方法的 `n < 2 → nil` |
| US-04 一天都沒跌 | `SortinoRatio` 的 `dd == 0 → nil` |
| US-04 一筆都沒交易 | `sd == 0`、`dd == 0`、`maximumDrawdown == 0` |
| US-04 從沒回落過 | `CalmarRatio` 的 `maximumDrawdown == 0 → nil` |
| US-05 三段各有自己的三格 / 驗證段太短 | `BacktestDomain.ReplayOver` 每段新建 SimulationDomain（各自一條曲線、各自從初始資金）；合約同理 |
| US-06 照舊發動就有 | 無請求欄位；既有成績單欄位不動 |
| US-06 舊的回測輪次不重算 | `BacktestRunResult` 存 JSON；舊列缺欄位解成 `nil` |

---

## 8. Risks & Open Decisions

- **短期間年化會很誇張**（幾天的報酬被放大成一年）：業界慣例照算；非有限數回 `nil`。說明寫在連接器與網頁。
- **未登記標的查詢**多一次資料庫讀取（一次重演一次）：可忽略。
- **舊存檔重新送出時三格是 `null`**：與「不適用」同義，PRD AC-06.2 已對齊。
- **Open for implementation:** 無。
