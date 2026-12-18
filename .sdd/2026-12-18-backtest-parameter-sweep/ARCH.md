# 參數掃描 — Architecture Design

**Status:** Confirmed（autonomous run — decisions recorded in BRIEF.md）
**Source PRD:** `.sdd/2026-12-18-backtest-parameter-sweep/PRD.md`
**Tech context:** Go · Gin · GORM（Postgres）· Clean / Onion（`domain/models/{entities,domains,dto,vo}`、`domain/service`、`domain/interface`）· mockgen · 回測輪次（`.sdd/2026-10-10-background-backtest-runs/ARCH.md`）

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** 四個既有的回測送出路由多收一個選填的 `parameterSweep`；有它時 application 在送出前展開並驗證所有格子，把掃描定義放進 `BacktestRunRequestDto` 一起存成**一筆**回測輪次；`backtestRunner` 認出它是掃描就交給新的 `BacktestParameterSweepService.RunSweep`，後者一格接一格呼叫**原封不動**的 `BacktestService` / `ContractBacktestService`，把每格成績單的摘要收成矩陣寫進 `BacktestRunResult`。
- **Guiding principle:** **重演引擎不知道自己在被掃描，掃描不知道自己在輪次裡。** `BacktestService` / `ContractBacktestService` 一行不改；`BacktestParameterSweepService.RunSweep(ctx, ParameterSweepRequestDto, IReplayProgressSink)` 只吃「種類＋基礎要求（含期間）＋掃描軸」，回 `ParameterSweepResultDto`，不碰任何 repository——多段滾動驗證可以對任意期間直接呼叫它。「哪些欄位能掃、怎麼套到要求上」集中在 `ParameterSweepAxisDomain` 的一張欄位表。

---

## 2. Change Scope

| Area | Action | What / Why |
| :--- | :--- | :--- |
| `domain/models/dto` | **Add** `ParameterSweepDto`、`ParameterSweepAxisDto`、`ParameterSweepRequestDto`、`ParameterSweepResultDto`、`ParameterSweepAxisResultDto`、`ParameterSweepCellDto`、`ParameterSweepSummaryDto`、`ParameterSweepDescriptionDto`；**Modify** `BacktestRunRequestDto`、`BacktestRunDto`、`BacktestRunResultDto`、`BacktestResultDto`、`ContractBacktestResultDto` | 掃描的輸入、矩陣、列表描述；請求快照帶掃描；結果多一種；兩個成績單 DTO 加 `ToParameterSweepCellDto` |
| `domain/models/vo` | **Add** `ParameterSweepFieldVo` | 可掃欄位的列舉 |
| `domain/models/domains` | **Add** `ParameterSweepDomain`、`ParameterSweepAxisDomain`、`parameter_sweep_errors.go`；**Modify** `BacktestRunDomain` | 掃描軸驗證、取值展開、套值；列表描述、掃描不帶三個摘要數字 |
| `domain/service` | **Add** `BacktestParameterSweepService`；**Modify** `BacktestRunService`、`backtestRunner` | 驗證掃描、跑掃描；runner 分流 |
| `domain/models/entities` | **Modify** `BacktestRunResult` | 加 `ParameterSweepResult`（jsonb）；AutoMigrate 加一欄 |
| `application` | **Modify** `BacktestApplication`、`TradingStrategyBacktestApplication` | 四個 `Submit*` 多一個 `*dto.ParameterSweepDto` 參數 |
| `controller` | **Add** `models.ParameterSweepRequest`、`models.ParameterSweepAxisRequest`；**Modify** 四個回測請求 model、`BacktestController`、`TradingStrategyBacktestController` 的錯誤對映 | 綁定 `parameterSweep`；掃描錯誤 → 400 |
| `config` / `cmd/server` | **Modify** | `BacktestRunConfig` 加格數上限與掃描時間上限；組裝新 service |
| Postman / `UL-MAP` | **Modify** | 四個回測請求加一個掃描範例；輪次明細加矩陣範例；新詞彙 |
| `BacktestService`、`ContractBacktestService`、所有重演 domain、腳本 proxy | **Not touched** | 每一格就是一次普通重演 |
| 回測輪次的排隊、認領、取消、清掃、保留、每人上限、路由 | **Not touched** | 掃描就是一筆輪次 |
| 交易日誌實盤 vs 回測、行情助手當場回測 | **Not touched** | 不支援掃描 |

---

## 3. New Classes / Modules

| Name | Kind | Responsibility (purpose) | Collaborators | Satisfies (PRD scenario) |
| :--- | :--- | :--- | :--- | :--- |
| `ParameterSweepFieldVo` | VO | `stopLossPercentage`／`takeProfitPercentage`／`entryCostPercentage`／`exitCostPercentage`／`leverage`／`slippagePercentage`／`strategyScriptParameter` | — | US-02 |
| `ParameterSweepDto` / `ParameterSweepAxisDto` | DTO（輸入，jsonb 快照的一部分） | `Axes`；一軸：`Field`、`StrategyScriptParameterName`、`SignalSourceLabel`、`From`／`To`／`Step *decimal.Decimal`、`Values []decimal.Decimal` | — | US-01 |
| `ParameterSweepAxisDomain` | Domain Model | 建構子驗證一軸：欄位認得、該種類可掃（槓桿與滑價只限兩種合約；腳本參數須有名字，交易策略須有信號來源且該來源宣告了那個名字，腳本則須宣告）、兩種寫法恰好一種、起點 ≤ 終點、間距 > 0、列出值不重複且非空；以 `decimal` 展開取值。`Values()`、`Label()`（給矩陣與列表用的名字）、`AppliedTo(kind, request dto.BacktestRunRequestDto, value decimal.Decimal) dto.BacktestRunRequestDto`：**欄位表**——依 `Field` 設定那個種類的要求欄位，或覆寫腳本（或指定信號來源）的 `ParameterValues` 中同名的值（沒有就加一筆）。複製切片，不動基礎要求 | `ParameterSweepFieldVo` | US-01 展開／拒絕、US-02 全部 |
| `ParameterSweepDomain` | Domain Model | 建構子 `NewParameterSweepDomain(kind, request, sweepDto, maximumCellCount)`：1–2 軸、兩軸不同參數、各軸以 `ParameterSweepAxisDomain` 建立、格數 ≤ 上限（拒絕句帶上限與格數）。`CellCount()`、`Cells() [][]decimal.Decimal`（第一軸為列、第二軸為欄，列優先）、`CellRequest(coordinates) dto.BacktestRunRequestDto`、`AxisValueCells() [][]decimal.Decimal`（每軸每個值各一格，另一軸取它的第一個值——都是真的會跑的格子，不拿基礎要求裡被掃掉的值去配，所以跨欄位規則不會被假組合誤判）、`ToDescriptionDto()`、`ToResultDto(cells)` | `ParameterSweepAxisDomain` | US-01、US-03、US-04 列表、US-05 |
| `parameter_sweep_errors.go` | Sentinel | `ErrParameterSweepInvalid`（以 `fmt.Errorf("%w: …")` 帶出具體句子：起點大於終點、間距、寫法擇一、重複、最多兩軸、同一參數、不能掃、沒宣告、要指明信號來源、上限 N 格這次 M 格） | — | US-01～03 |
| `ParameterSweepRequestDto` | DTO | `Kind`、`Request dto.BacktestRunRequestDto`（含期間）、`Sweep ParameterSweepDto`、`TimeAllowance time.Duration`——**`RunSweep` 唯一的輸入**；多段滾動驗證日後自己組這一份 | — | US-04、US-05 |
| `ParameterSweepResultDto` / `ParameterSweepAxisResultDto` / `ParameterSweepCellDto` / `ParameterSweepSummaryDto` | DTO | 矩陣：`axes[{label, field, strategyScriptParameterName, signalSourceLabel, values}]`、`cells[{values, summary, inSampleSummary, validationSummary, failureReason}]`；`ParameterSweepSummaryDto{Spot *BacktestSummaryDto; Contract *ContractBacktestSummaryDto}`，`MarshalJSON` 只寫出存在的那一張（同 `BacktestRunResultDto` 的做法）——**成績單整張原樣放進去，日後多的數字自動出現** | — | US-05 |
| `ParameterSweepDescriptionDto` | DTO | 列表用：`axes[{label, values}]`、`cellCount` | — | US-04 列表 |
| `BacktestParameterSweepService` | Domain Service | `ValidateSweep(ctx, kind, request, sweepDto) error`：`NewParameterSweepDomain` → 對 `AxisValueCells()` 的 `CellRequest` 逐一呼叫該種類既有的驗證（`ValidateBacktest`／`ValidateTradingStrategyBacktest`／合約一次讀交易規則的 `ValidateContractBacktests`／`ValidateContractTradingStrategyBacktests`），第一個錯包成 `ErrParameterSweepInvalid` 並寫出「哪個參數的哪個值」（兩軸時附上它搭配的另一軸值）→ 格數上限 → 兩軸且未超上限時再驗每一整格，寫出「哪一格」。只有 `ErrBacktestValidation` 會被包；讀不到交易規則等錯原樣回傳。`RunSweep(ctx, requestDto, progress) (ParameterSweepResultDto, error)`：`NewReplayAllowanceDomain(requestDto.TimeAllowance).Bound(ctx)` → 依 `Cells()` **依序**：`CellRequest` → 依種類呼叫對應的 `Run*Backtest`（每格 `TimeAllowance = 0`，只受整次 ctx 約束；`DefaultWarmupBarCount` 沿用基礎要求）→ 成功 `resultDto.ToParameterSweepCellDto(coordinates)`；失敗時若 `ctx.Err() != nil` 直接回 `context.Cause(ctx)`（取消、超時、打斷整次結束），否則該格記 `failureReason`、繼續；整次結束的錯誤一律經 `ReplayAllowanceDomain.RefusalFor` 換成 `ErrBacktestTimeAllowanceSpent`，`BacktestRunDomain.FailedFor` 因此寫出「超過時間上限」。進度：包一層 `sweepProgressSink{cellIndex, cellCount, inner}`（nil sink 時不包），回報 `(cellIndex×total + completed, cellCount×total)` | `BacktestService`、`ContractBacktestService`、`ParameterSweepDomain` | US-03 每格值、US-04 進度／超時／一格接一格、US-05 全部 |

> `sweepProgressSink` 是 service 旁邊的小型轉接型別（實作 `IReplayProgressSink`、一檔一型別），不是 model。

---

## 4. Modified Components

| Component | Current role | Change needed |
| :--- | :--- | :--- |
| `BacktestRunRequestDto` | 四種要求恰好一個 | 加 `ParameterSweep *ParameterSweepDto \`json:"parameterSweep,omitempty"\``；舊列沒有這個鍵 → nil → 一般回測 |
| `BacktestResultDto` / `ContractBacktestResultDto` | 成績單 | 加 `ToParameterSweepCellDto(values []decimal.Decimal) ParameterSweepCellDto`：`Summary`、`InSample.Summary`、`Validation.Summary`（有的話），不帶交易與曲線 |
| `BacktestRunResult`（entity） | 存一份成績單 | 加 `ParameterSweepResult *dto.ParameterSweepResultDto`（`serializer:json;type:jsonb`）；`ToDto` 帶過去 |
| `BacktestRunResultDto` | 一份成績單 | 加 `ParameterSweep *ParameterSweepResultDto`；`MarshalJSON` 有它就寫它 |
| `BacktestRunDto` | 列表一列 | 加 `ParameterSweep *ParameterSweepDescriptionDto \`json:"parameterSweep"\``（一般回測為 null） |
| `BacktestRunDomain.ToDto` | 組列表一列 | 請求帶掃描時：以 `NewParameterSweepDomain(...)` 組 `ParameterSweepDescriptionDto`（格數上限傳 0＝不檢查，已存的掃描不重判）；`TotalReturnRate`／`MaximumDrawdown`／`TradeCount` 留 nil |
| `backtestRunner.run` | 依種類跑一次重演 | 最前面：`request.ParameterSweep != nil` → `service.backtestParameterSweepService.RunSweep(replayContext, ParameterSweepRequestDto{Kind, Request, *ParameterSweep, service.parameterSweepTimeAllowance}, backtestRunner)` → `end(err, dto.BacktestRunSummaryDto{}, &BacktestRunResult{ParameterSweepResult: &result})`；其餘不變 |
| `BacktestRunService` | 輪次 | 建構子多收 `*BacktestParameterSweepService`、`parameterSweepTimeAllowance`；`Submit` 不變（掃描已在 application 驗過） |
| `BacktestApplication.SubmitBacktest` / `SubmitContractBacktest` | 解析、驗證、送出 | 多收 `parameterSweep *dto.ParameterSweepDto`；基礎驗證通過後，非 nil 時 `ValidateSweep` 並把它放進 `Request.ParameterSweep` |
| `TradingStrategyBacktestApplication.Submit*` | 同上 | 同上（錯誤同樣經 `authorship.AttributeFailure`）；`Run*`（助手當場算）不變 |
| `models.BacktestRequest` / `ContractBacktestRequest` / 兩個交易策略回測請求 | 綁定 body | 加 `ParameterSweep *ParameterSweepRequest \`json:"parameterSweep"\``；`ParameterSweepRequest.ToDto()` |
| `BacktestController` / `TradingStrategyBacktestController` | 202 + 錯誤對映 | 把 `parameterSweep` 交給 application；`ErrParameterSweepInvalid` → 400 |
| `config.BacktestRunConfig` | 回測輪次設定 | `ParameterSweepMaximumCellCount`（`BACKTEST_PARAMETER_SWEEP_MAXIMUM_CELL_COUNT`=100）、`ParameterSweepTimeAllowance`（`BACKTEST_PARAMETER_SWEEP_TIME_ALLOWANCE_MINUTES`=120）；`positiveIntWithDefault` |
| `cmd/server/dependencies.go` | 組裝 | 組 `BacktestParameterSweepService(backtestService, contractBacktestService, maximumCellCount)`，交給兩個 application 與 `BacktestRunService` |

---

## 5. Component Relationships

```mermaid
flowchart TD
    BC[BacktestController / TradingStrategyBacktestController] -->|parameterSweep 選填| App[BacktestApplication / TradingStrategyBacktestApplication]
    App -->|ValidateSweep| PS[BacktestParameterSweepService]
    App -->|Submit 一筆輪次| RS[BacktestRunService]
    RS -- go --> Runner[backtestRunner]
    Runner -->|ParameterSweep != nil| PS
    Runner -->|一般回測| BS[BacktestService / ContractBacktestService]
    PS --> Sweep[ParameterSweepDomain] --> Axis[ParameterSweepAxisDomain]
    PS -->|每一格依序| BS
    BS -. ReplayAdvanced .-> PSink[sweepProgressSink] -.-> Runner
    Runner -->|矩陣| ResultRepo[(IBacktestRunResultRepository)]
    WF[日後：多段滾動驗證] -.->|RunSweep 任意期間| PS
```

**一次掃描的時序**：送出（解析＋基礎驗證 → `ValidateSweep`：展開、每軸每值驗證、格數上限 → `Submit`：每人上限、存 queued）→ worker 認領 → runner 呼叫 `RunSweep`（兩小時上限）→ 每格普通重演、進度累加 → 成功 `Atomically{ 存矩陣；FinishIfRunning(succeeded) }`。取消／超時／打斷沿用 runner 既有路徑，`RunSweep` 回 ctx 的 cause，矩陣不寫。

---

## 6. Extensibility & Handoff Notes

- **Most likely next requirement:** 多段滾動驗證（`walk-forward-validation`）：每一段調參期掃一次、依某個成績單數字挑一格、在下一段驗證。
- **Where it lands:** `BacktestParameterSweepService.RunSweep` 吃 `ParameterSweepRequestDto`（期間就在 `Request` 裡），不認識輪次與 repository；walk-forward 為每段組一份、直接呼叫，拿回 `ParameterSweepResultDto`。「依某數字挑一格」加在新的 Domain Model（吃 `ParameterSweepResultDto`），不加在本功能的型別上。改期間需要一個「把 `BacktestRunRequestDto` 換成另一段期間」的轉換——到時加在 `BacktestRunRequestDto` 上（`WithinStretch(start, end)`）。
- **How to add a sweepable field:** `ParameterSweepFieldVo` 加一個值、`ParameterSweepAxisDomain` 欄位表加一列（哪些種類可掃、設定哪個欄位）。同時進行中的「現貨滑價」合併後，`slippagePercentage` 對兩種現貨也開放即是一列。
- **Patterns applied & why:** 掃描定義放在請求快照裡（同一筆輪次可重跑、舊列不受影響）；欄位表集中在一個 Domain Model，避免四個 DTO 各長一份 setter；成績單整張放進格子，新數字零改動出現。
- **Do not hardcode:** 格數上限、掃描時間上限；可掃欄位清單只在欄位表。
- **Known debt / deferred:**
  - 每一格重新讀 K 線與交易規則；大格數長區間會慢。要快時在 `RunSweep` 內按期間快取讀取結果（需要先讓兩個 backtest service 接受預讀的 K 線）。
  - 超時或取消時不保留已跑完的格子。
  - 驗證以「每軸每值」代替「每一格」——目前所有欄位規則彼此獨立；若日後出現跨欄位規則（例如止損必須小於止盈），改為驗每一格。

---

## 7. Traceability

| PRD Scenario | Fulfilled by |
| :--- | :--- |
| US-01 起點終點間距展開／終點不在格點／直接列出／起點等於終點 | `ParameterSweepAxisDomain` 建構子與 `Values()`（`decimal`） |
| US-01 兩軸所有組合／一軸一列 | `ParameterSweepDomain.Cells()`、`CellCount()`；`ParameterSweepDescriptionDto.cellCount` |
| US-01 交易策略只變動指定信號來源 | `ParameterSweepAxisDomain.AppliedTo`（只覆寫 `SignalSourceLabel` 相符那一路的 `ParameterValues`） |
| US-01 起點大於終點／間距／寫法擇一／重複／超過兩軸／同一參數 被拒、不留輪次 | `ParameterSweepAxisDomain`、`ParameterSweepDomain` → `ErrParameterSweepInvalid` → 400；application 在 `Submit` 之前 `ValidateSweep` |
| US-02 沒宣告的腳本參數／現貨不能掃槓桿／不在清單（列出可掃）／沒指明信號來源 | `ParameterSweepAxisDomain` 欄位表與宣告檢查 |
| US-03 剛好到上限／超過上限（句子帶 100 與 110） | `ParameterSweepDomain`（`maximumCellCount` 由設定） |
| US-03 某格腳本參數值／槓桿不合法整次拒絕 | `BacktestParameterSweepService.ValidateSweep` 對 `AxisValueCells()` 與每一整格呼叫既有驗證 |
| US-03 基礎要求的錯照舊 | application 既有的解析與驗證先跑 |
| US-04 送出立刻回輪次並寫明參數掃描、軸、格數 | `Submit` 不變 → `BacktestRunDomain.ToDto` 組 `ParameterSweepDescriptionDto` |
| US-04 只佔一個名額／上限滿拒絕 | 既有 `BacktestRunAdmissionDomain`（一筆輪次） |
| US-04 進度 50% | `sweepProgressSink` → runner `ReplayAdvanced` → `ProgressPercent` |
| US-04 取消／超過時間上限／看別人的 | 既有 runner 與 `CancelIfActive`／`FindOneOwned`；`RunSweep` 以 `ReplayAllowanceDomain.Bound`／`RefusalFor` 帶出 `ErrBacktestTimeAllowanceSpent` |
| US-04 列表不帶三個數字 | `BacktestRunDomain.ToDto` 對掃描留 nil |
| US-04 一格接一格 | `RunSweep` 依序呼叫 |
| US-05 每格參數值與成績單／與單跑相同 | `CellRequest` 只換掃描欄位 → 普通 `Run*Backtest` → `ToParameterSweepCellDto` |
| US-05 調參段與驗證段 | `ToParameterSweepCellDto` 帶 `InSample`／`Validation` 的 `Summary` |
| US-05 不含交易明細與權益曲線 | `ParameterSweepCellDto` 沒有這兩欄 |
| US-05 一格失敗其他照跑、整次完成 | `RunSweep`：`ctx.Err() == nil` 時記 `failureReason` 繼續 |
| US-05 新數字自動出現 | `ParameterSweepSummaryDto` 放整張 `BacktestSummaryDto`／`ContractBacktestSummaryDto` |
| US-05 只交矩陣 | `ParameterSweepResultDto` 沒有最佳／高原欄位 |
| US-06 預設與不成立 | `BacktestRunConfig` 的 `positiveIntWithDefault` |

---

## 8. Risks & Open Decisions

- **Risks / trade-offs:**
  - **滾動部署**：舊版分身認領到掃描輪次時會忽略 `parameterSweep`、當一般回測跑完。後端先全部上線、外掛與操作台再開放掃描欄位即可避開（掃描只會從那兩處送出）。
  - 合約驗證會讀交易規則；「每軸每值」最多約 100 次，可接受。
  - 一次 100 格的矩陣 jsonb 約數百 KB（合約成績單 × 3 段），明細才讀、保留 30 天自動清。
- **Open decisions (for implementation):**
  - 每格的 `TimeAllowance` 設 0（`ReplayAllowanceDomain` 視為不另設上限），所以整次只有一個上限；不另造新的超時錯誤。
  - `ParameterSweepAxisDto` 的 JSON 名稱（`field`、`strategyScriptParameterName`、`signalSourceLabel`、`from`、`to`、`step`、`values`）以本表為準；外掛與操作台照此。
