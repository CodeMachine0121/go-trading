# 滾動驗證（Walk-Forward）— Architecture Design

**Status:** Confirmed（autonomous run — decisions recorded in BRIEF.md and §8）
**Source PRD:** `.sdd/2026-12-18-walk-forward-validation/PRD.md`
**Tech context:** Go · Gin · GORM（Postgres）· Clean / Onion（`domain/models/{entities,domains,dto,vo}`、`domain/service`、`domain/interface`）· mockgen · 回測輪次（`.sdd/2026-10-10-background-backtest-runs/ARCH.md`）· **建在參數掃描之上**（`.sdd/2026-12-18-backtest-parameter-sweep/ARCH.md`，須先合併進主線；本文件的類別名一律照它）

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** 四個回測送出路由在既有的 `parameterSweep` 之外多收一個選填的 `walkForwardValidation`（調參段天數、驗證段天數、選優指標）；application 送出前切好窗格並驗完上限，兩者一起存進 `BacktestRunRequestDto`，成為**一筆**回測輪次；`backtestRunner` 認出它就交給新的 `BacktestWalkForwardValidationService.RunWalkForwardValidation`，後者逐窗格呼叫**原封不動**的 `BacktestParameterSweepService.RunSweep`：調參段掃一次、挑一格，驗證段再以「每軸只有挑中那一個值」的一格掃描重演一次，最後算出驗證段合計報酬率與滾動驗證效率。
- **Guiding principle:** **滾動驗證只會切期間、挑格子、算總結；重演一律交給掃描。** 調參段與驗證段都經 `RunSweep` 跑——掃描已經處理好「依種類呼叫哪個重演」「單格失敗記原因」「取消／超時回 cause」，本功能不再寫第三份四種類的 switch。「窗格怎麼切、上限、總結算式」集中在 `WalkForwardValidationDomain`，「哪一格最好」集中在 `WalkForwardTuningDomain`；兩者都只吃 DTO，不認識輪次與 repository。

---

## 2. Change Scope

| Area | Action | What / Why |
| :--- | :--- | :--- |
| `domain/models/dto` | **Add** `WalkForwardValidationDto`、`WalkForwardValidationRequestDto`、`WalkForwardValidationResultDto`、`WalkForwardWindowDto`、`WalkForwardValidationDescriptionDto`；**Modify** `BacktestRunRequestDto`、`BacktestRunDto`、`BacktestRunResultDto`、`BacktestRunSummaryDto`、`ParameterSweepSummaryDto` | 滾動驗證的輸入、結果、列表描述；請求快照多一種；兩個總結數字進列表 |
| `domain/models/vo` | **Add** `WalkForwardSelectionMetricVo`、`WalkForwardWindowVo`、`BacktestSummaryFiguresVo` | 選優指標列舉；一個窗格的四個時間點；成績單上選優與總結要讀的四個數字 |
| `domain/models/domains` | **Add** `WalkForwardValidationDomain`、`WalkForwardTuningDomain`、`walk_forward_validation_errors.go`；**Modify** `BacktestRunDomain` | 切窗格、上限、總結；選優；列表描述 |
| `domain/service` | **Add** `BacktestWalkForwardValidationService`；**Modify** `BacktestRunService`、`backtestRunner` | 驗證與執行滾動驗證；runner 分流 |
| `domain/models/entities` | **Modify** `BacktestRun`、`BacktestRunResult` | 兩個可空的總結數字欄；結果多一個 jsonb 欄；AutoMigrate 加三欄 |
| `application` | **Modify** `BacktestApplication`、`TradingStrategyBacktestApplication` | 四個 `Submit*` 多一個 `*dto.WalkForwardValidationDto` 參數 |
| `controller` | **Add** `models.WalkForwardValidationRequest`；**Modify** 四個回測請求 model、`BacktestController`、`TradingStrategyBacktestController` 的錯誤對映 | 綁定 `walkForwardValidation`；錯誤 → 400 |
| `cmd/server/dependencies.go` | **Modify** | 組 `BacktestWalkForwardValidationService`，交給兩個 application 與 `BacktestRunService` |
| Postman / `UL-MAP` | **Modify** | 四個回測請求各加一個滾動驗證範例；輪次明細加結果範例；新詞彙 |
| `BacktestParameterSweepService`、`ParameterSweepDomain`、`ParameterSweepAxisDomain`、`BacktestService`、`ContractBacktestService`、所有重演 domain | **Not touched** | 每窗格就是兩次普通掃描 |
| `config` | **Not touched** | PRD：不新增營運者設定。試算上限讀既有 `ParameterSweepMaximumCellCount`、時間上限讀既有 `ParameterSweepTimeAllowance`；窗格上限 24 是 domain 內的常數 |
| 回測輪次的排隊、認領、取消、清掃、保留、每人上限、路由 | **Not touched** | 一次滾動驗證就是一筆輪次 |
| 「每一格重讀 K 線」 | **Not touched** | 參數掃描已記的債，見 §6、§8 |

---

## 3. New Classes / Modules

| Name | Kind | Responsibility (purpose) | Collaborators | Satisfies (PRD scenario) |
| :--- | :--- | :--- | :--- | :--- |
| `WalkForwardSelectionMetricVo` | VO | `totalReturnRate`（預設）／`maximumDrawdown`／`winRate` | — | US-02 三種選優、不在清單 |
| `WalkForwardWindowVo` | VO | 一個窗格：`TuningStartTime`、`TuningEndTime`、`ValidationStartTime`、`ValidationEndTime`（兩端都含，結束＝下一段起點前 1 奈秒，UTC） | — | US-01 切窗格 |
| `BacktestSummaryFiguresVo` | VO | `TotalReturnRate float64`、`MaximumDrawdown float64`、`WinRate *float64`、`PositionOpenCount int`——現貨與合約成績單共有的四個數字 | — | US-02、US-03 |
| `WalkForwardValidationDto` | DTO（輸入，jsonb 快照的一部分） | `TuningStretchDays int`、`ValidationStretchDays int`、`SelectionMetric string`；JSON `tuningStretchDays`／`validationStretchDays`／`selectionMetric` | — | US-01 |
| `WalkForwardValidationRequestDto` | DTO | `Kind`、`Request dto.BacktestRunRequestDto`（帶 `ParameterSweep` 與 `WalkForwardValidation`）、`SubmittedAt time.Time`、`TimeAllowance time.Duration`——**`RunWalkForwardValidation` 唯一的輸入**，同 `ParameterSweepRequestDto` 的做法 | — | US-05 |
| `WalkForwardValidationDomain` | Domain Model | 建構子 `NewWalkForwardValidationDomain(kind vo.BacktestRunKindVo, request dto.BacktestRunRequestDto, cellCount int, maximumTrialCount int, cutAt time.Time)`，**依 PRD 流程的順序**判：有掃描軸、兩段長度正整數、選優指標（空白 → 總報酬率）、請求沒有驗證起點、切得出至少一個窗格（拒絕句帶「這段期間 N 天、調參段＋驗證段 M 天」）、窗格 ≤ 24、`窗格數 × cellCount` ≤ `maximumTrialCount`（`0`＝不檢查，讀已存的輪次用）。切法：期間以 **UTC 日**計——第一天＝`StartTime` 的 UTC 日、最後一天＝`EndTime`（未來的終點視為 `cutAt`，同 `effectiveEndTime`）的 UTC 日、兩端都含；第 k 格調參段起於第一天 + (k−1)×驗證段天數。方法：`WindowCount()`、`Windows() []vo.WalkForwardWindowVo`、`SelectionMetric()`、`TuningSweepRequest(window) dto.ParameterSweepRequestDto`（基礎要求換成調參段期間、原掃描軸、`TimeAllowance = 0`）、`ValidationSweepRequest(window, chosenValues) dto.ParameterSweepRequestDto`（換成驗證段期間；每軸改成只列出挑中的那一個值）、`ToResultDto(axes, windowDtos) dto.WalkForwardValidationResultDto`（算兩個總結數字，見下）、`ToDescriptionDto(efficiency, combinedReturnRate *float64)` | `WalkForwardWindowVo`、`WalkForwardSelectionMetricVo` | US-01 全部、US-03 兩個總結、US-04 全部 |
| `WalkForwardTuningDomain` | Domain Model | 建構子 `NewWalkForwardTuningDomain(sweepResult dto.ParameterSweepResultDto, metric vo.WalkForwardSelectionMetricVo)`。`ChosenCell() (dto.ParameterSweepCellDto, bool)`：依 `Cells` 順序走，跳過 `FailureReason != ""`、沒有 `Summary`、`PositionOpenCount == 0`、以及選勝率時 `WinRate == nil`（只開倉沒平倉）的格子；總報酬率與勝率取最大、最大回撤取最小；**只有嚴格更好才換人**，所以平手留矩陣裡較前者。`ToWindowDto(window, validationCell *dto.ParameterSweepCellDto) dto.WalkForwardWindowDto`：沒挑到 → `NoSelectableValues = true`、其餘空；挑到 → 帶挑中的值、調參段選優數字、調參段成績單、驗證段那一格的 `Summary` 或 `FailureReason` | `BacktestSummaryFiguresVo` | US-02 全部、US-03 每窗格一列 |
| `walk_forward_validation_errors.go` | Sentinel | `ErrWalkForwardValidationInvalid`（`fmt.Errorf("%w: …")` 帶句子：要有掃描軸、長度要是正整數天、選優指標（列出三種）、不能再指定驗證起點、放不下任何窗格、最多 24 個窗格這次 N 個、試算最多 M 次這次 N 次） | — | US-01、US-02、US-04 拒絕 |
| `WalkForwardWindowDto` | DTO | `TuningStartTime`、`TuningEndTime`、`ValidationStartTime`、`ValidationEndTime`、`ChosenValues []decimal.Decimal`（沒挑到為 null）、`TuningSelectionFigure *float64`、`TuningSummary *ParameterSweepSummaryDto`、`ValidationSummary *ParameterSweepSummaryDto`、`NoSelectableValues bool`、`FailureReason string`（驗證段重演失敗的原話） | — | US-02、US-03 |
| `WalkForwardValidationResultDto` | DTO | `SelectionMetric`、`Axes []ParameterSweepAxisResultDto`（沿用掃描的軸描述，讓 `ChosenValues` 有名字）、`Windows []WalkForwardWindowDto`、`CombinedValidationReturnRate *float64`、`WalkForwardEfficiency *float64`（nil＝無法計算）。JSON 以 `windows` 鍵與掃描矩陣（`cells`）區分 | — | US-03 |
| `WalkForwardValidationDescriptionDto` | DTO | 列表用：`tuningStretchDays`、`validationStretchDays`、`selectionMetric`、`windowCount`、`walkForwardEfficiency`、`combinedValidationReturnRate` | — | US-05 列表 |
| `BacktestWalkForwardValidationService` | Domain Service | 依賴 `*BacktestParameterSweepService`、`maximumTrialCount`（＝掃描格數上限）。`ValidateWalkForwardValidation(kind string, request dto.BacktestRunRequestDto, submittedAt time.Time) error`：`NewParameterSweepDomain(..., 0).CellCount()` → `NewWalkForwardValidationDomain(...)`。`RunWalkForwardValidation(ctx, requestDto, progress) (dto.WalkForwardValidationResultDto, error)`：`NewReplayAllowanceDomain(requestDto.TimeAllowance).Bound(ctx)` → 對每個窗格**依序**：`RunSweep(TuningSweepRequest(window), nil)` → `NewWalkForwardTuningDomain(...).ChosenCell()` → 有挑到才 `RunSweep(ValidationSweepRequest(window, values), nil)` 取唯一那一格 → `ToWindowDto` → `progress.ReplayAdvanced(k, windowCount)`（progress 為 nil 時不報）。任一 `RunSweep` 回錯 → 若 ctx 已結束，回 `allowance.RefusalFor(ctx, context.Cause(ctx))`（取消、超時、打斷整次結束，沒有結果）；否則原錯回傳。最後 `ToResultDto` | `BacktestParameterSweepService`、`WalkForwardValidationDomain`、`WalkForwardTuningDomain` | US-02、US-03 進度、US-05 取消／超時 |

**總結算式（`WalkForwardValidationDomain.ToResultDto`）**：只計「有挑中、且驗證段有成績單」的窗格。年化 = (1 + r)^(365 ÷ 該段天數) − 1（`1 + r < 0` 時以 0 代入，即 −100%）；驗證段合計報酬率 = Π(1 + 各窗格驗證段 r) − 1；滾動驗證效率 = 各窗格驗證段年化的平均 ÷ 各窗格挑中格調參段年化的平均。沒有可計入的窗格 → 兩者皆 nil；分母 ≤ 0 → 效率 nil。報酬率沿用成績單的比例形式（0.1 = 10%）。

---

## 4. Modified Components

| Component | Current role | Change needed |
| :--- | :--- | :--- |
| `BacktestRunRequestDto` | 四種要求恰好一個＋選填掃描 | 加 `WalkForwardValidation *WalkForwardValidationDto \`json:"walkForwardValidation,omitempty"\``；加 `WithinStretch(start, end time.Time) BacktestRunRequestDto`：複製，把那一種要求的 `StartTime`／`EndTime` 換掉、`ValidationStartTime` 清零（參數掃描 ARCH 預留的轉換） |
| `ParameterSweepSummaryDto` | 現貨或合約成績單 | 加 `ToSummaryFiguresVo() vo.BacktestSummaryFiguresVo`（資料形狀轉換，讀存在的那一張） |
| `BacktestRunSummaryDto` | 三個摘要數字 | 加 `CombinedValidationReturnRate *float64`、`WalkForwardEfficiency *float64` |
| `BacktestRun`（entity） | 輪次 | 加 `CombinedValidationReturnRate *float64`、`WalkForwardEfficiency *float64`（`double precision`，可空） |
| `BacktestRunResult`（entity） | 成績單或掃描矩陣 | 加 `WalkForwardValidationResult *dto.WalkForwardValidationResultDto`（`serializer:json;type:jsonb`）；`ToDto` 帶過去 |
| `BacktestRunResultDto` | 成績單或矩陣 | 加 `WalkForwardValidation *WalkForwardValidationResultDto`；`MarshalJSON` 有它就寫它（優先於掃描） |
| `BacktestRunDto` | 列表一列 | 加 `WalkForwardValidation *WalkForwardValidationDescriptionDto \`json:"walkForwardValidation"\``（其他輪次為 null）。滾動驗證列的 `parameterSweep` 照樣帶軸與**每窗格**格數；**用戶端先看 `walkForwardValidation`** |
| `BacktestRunDomain.Succeeded` / `ToDto` | 記結果、組列表一列 | `Succeeded` 一併寫兩個新欄；`ToDto`：請求帶滾動驗證時以 `NewWalkForwardValidationDomain(kind, request, cellCount, 0, SubmittedAt)` 組描述，兩個數字取自 entity；`TotalReturnRate`／`MaximumDrawdown`／`TradeCount` 留 nil（同掃描） |
| `backtestRunner.run` | 依種類跑重演，或跑掃描 | **在掃描分支之前**：`request.WalkForwardValidation != nil` → `RunWalkForwardValidation(replayContext, WalkForwardValidationRequestDto{Kind, Request, SubmittedAt, service.parameterSweepTimeAllowance}, backtestRunner)` → `end(err, BacktestRunSummaryDto{CombinedValidationReturnRate, WalkForwardEfficiency}, &BacktestRunResult{WalkForwardValidationResult: &result})` |
| `BacktestRunService` | 輪次 | 建構子多收 `*BacktestWalkForwardValidationService`；`Submit` 不變 |
| `BacktestApplication.SubmitBacktest` / `SubmitContractBacktest`、`TradingStrategyBacktestApplication.Submit*` | 解析、驗證、掃描驗證、送出 | 多收 `walkForwardValidation *dto.WalkForwardValidationDto`；掃描區塊之後，非 nil 時放進 `runRequest.WalkForwardValidation` 並呼叫 `ValidateWalkForwardValidation(kind, runRequest, clock.Now())`（沒有掃描軸由它拒絕）；交易策略那邊錯誤同樣經 `authorship.AttributeFailure` |
| 四個回測請求 model | 綁定 body | 加 `WalkForwardValidation *WalkForwardValidationRequest \`json:"walkForwardValidation"\``；`WalkForwardValidationRequest.ToDto()`（nil 安全，同 `ParameterSweepRequest`） |
| `BacktestController` / `TradingStrategyBacktestController` | 202 + 錯誤對映 | 交給 application；`ErrWalkForwardValidationInvalid` → 400 |
| `cmd/server/dependencies.go` | 組裝 | `NewBacktestWalkForwardValidationService(parameterSweepService, cfg.BacktestRun.ParameterSweepMaximumCellCount)` |

---

## 5. Component Relationships

```mermaid
flowchart TD
    BC[BacktestController / TradingStrategyBacktestController] -->|parameterSweep + walkForwardValidation| App[BacktestApplication / TradingStrategyBacktestApplication]
    App -->|ValidateSweep| PS[BacktestParameterSweepService]
    App -->|ValidateWalkForwardValidation| WF[BacktestWalkForwardValidationService]
    App -->|Submit 一筆輪次| RS[BacktestRunService]
    RS -- go --> Runner[backtestRunner]
    Runner -->|WalkForwardValidation != nil| WF
    Runner -->|ParameterSweep != nil| PS
    WF --> WFD[WalkForwardValidationDomain]
    WF --> TD[WalkForwardTuningDomain]
    WF -->|每窗格：調參段掃描、驗證段一格掃描| PS
    PS --> BS[BacktestService / ContractBacktestService]
    Runner -->|窗格結果與總結| ResultRepo[(IBacktestRunResultRepository)]
```

**一次滾動驗證的時序**：送出（解析＋基礎驗證 → `ValidateSweep` → `ValidateWalkForwardValidation`：長度、指標、驗證起點、切窗格、24、試算上限 → `Submit`：每人上限、存 queued）→ 認領 → runner 呼叫 `RunWalkForwardValidation`（掃描時間上限）→ 每窗格：調參段 `RunSweep` → 選優 → 驗證段 `RunSweep`（一格）→ 進度 k / 窗格數 → `ToResultDto` → `Atomically{ 存結果；FinishIfRunning(succeeded) }`。取消／超時／打斷沿用 runner 既有路徑，不寫結果。

---

## 6. Extensibility & Handoff Notes

- **Most likely next requirement:** (a) 錨定窗格（調參段從起點一路拉長）；(b) 新的選優指標（例如風險調整後報酬）；(c) 多標的。
- **Where it lands:**
  - (a) 只動 `WalkForwardValidationDomain` 的切法：`WalkForwardValidationDto` 加一個窗格形狀欄位、`Windows()` 依它算第 k 格的調參段起點；service 與 runner 不動。
  - (b) `WalkForwardSelectionMetricVo` 加一個值、`BacktestSummaryFiguresVo` 加那個數字、`WalkForwardTuningDomain` 的比較表加一列（越大或越小越好）。
  - (c) 不在本設計的軸上；`RunSweep` 只吃一個要求。
- **Patterns applied & why:** 滾動驗證定義放在請求快照（同掃描：可重跑、舊列不受影響）；驗證段以「一格掃描」重演，重用掃描的種類分派、失敗記錄與 ctx 處理；窗格以送出時刻（`SubmittedAt`）切，列表、執行、送出三處切出來的一定相同。
- **Do not hardcode:** 試算上限與時間上限一律讀掃描的設定（不可另寫 100 或兩小時）；窗格上限 24 只寫在 `WalkForwardValidationDomain` 一處。
- **Known debt / deferred:**
  - **每一格重讀 K 線**（參數掃描的債）：一次滿額滾動驗證最多 100 次調參段重演＋24 次驗證段重演，每次各讀一次 K 線與交易規則。PRD 非功能需求寫「不應每一格重讀」，本次**不修**——修法需要先讓兩個 backtest service 接受預讀的 K 線，屬於掃描的範圍。該修的訊號：滿額滾動驗證接近兩小時上限。修的位置：`RunSweep` 內按期間快取讀取結果，本功能自動受惠。
  - 超時或取消時不保留已完成的窗格（PRD 決定）。
  - 窗格進度只在窗格完成時前進（PRD：以完成的窗格數計）；長窗格時進度條會停一陣子。

---

## 7. Traceability

| PRD Scenario | Fulfilled by |
| :--- | :--- |
| US-01 一年切出六個窗格／尾巴捨棄／正好一個窗格 | `WalkForwardValidationDomain.Windows()`（UTC 日、兩端都含）；送出回覆照既有 `Submit` → `BacktestRunDomain.ToDto` 帶 `walkForwardValidation` |
| US-01 一個窗格都切不出來／長度不是正整數／同時給驗證起點 | `WalkForwardValidationDomain` 建構子 → `ErrWalkForwardValidationInvalid` → 400；application 在 `Submit` 之前判，不留輪次 |
| US-01 回測要求與掃描軸照既有規則先判 | application 既有驗證與 `ValidateSweep` 先跑 |
| US-02 預設總報酬率／最大回撤／勝率／平手取較前者 | `WalkForwardSelectionMetricVo`（空白 → 總報酬率）、`WalkForwardTuningDomain.ChosenCell()`（嚴格更好才換） |
| US-02 重演失敗／一筆都沒做的格子不參與 | `ChosenCell()` 跳過 `FailureReason`、`PositionOpenCount == 0` |
| US-02 整個窗格沒有可選的旋鈕值 | `ChosenCell()` 回 false → `ToWindowDto` 標 `NoSelectableValues`、不跑驗證段 |
| US-02 驗證段從初始資金、空手，看得到之前的歷史 | `ValidationSweepRequest` 以驗證段為期間的普通重演（既有暖機規則讀起點前的 K 線） |
| US-02 驗證段重演失敗只影響那個窗格 | `RunSweep` 單格失敗記 `failureReason` → `WalkForwardWindowDto.FailureReason`；`ToResultDto` 不計入 |
| US-02 選優指標不在清單 | `WalkForwardValidationDomain` 建構子（句子列出三種） |
| US-03 每窗格一列 | `WalkForwardWindowDto`（四個時間點、`ChosenValues`、`TuningSelectionFigure`、`ValidationSummary` 整張成績單） |
| US-03 合計連乘／效率／分母不大於零／排除沒挑到的窗格／全部沒挑到仍完成 | `WalkForwardValidationDomain.ToResultDto` |
| US-03 進度 50% | `RunWalkForwardValidation` 每窗格 `ReplayAdvanced(k, n)` → runner → `ProgressPercent` |
| US-04 上限內／窗格超過 24／試算剛好到上限／超過上限 | `WalkForwardValidationDomain` 建構子（`cellCount` 來自 `ParameterSweepDomain.CellCount()`、`maximumTrialCount` 來自掃描設定） |
| US-05 每人同時上限 | 既有 `BacktestRunAdmissionDomain`（一筆輪次） |
| US-05 看別人的「找不到」 | 既有 `FindOneOwned` |
| US-05 取消 | 既有 runner 取消路徑；`RunWalkForwardValidation` 回 ctx cause，不寫結果 |
| US-05 沿用掃描時間上限 | runner 傳 `parameterSweepTimeAllowance`；`ReplayAllowanceDomain.RefusalFor` → `ErrBacktestTimeAllowanceSpent` → 「超過時間上限」 |
| US-05 列表標明滾動驗證、帶窗格數與效率 | `BacktestRunDto.WalkForwardValidation`（`BacktestRunDomain.ToDto`，數字取自 entity 兩欄） |

---

## 8. Risks & Open Decisions

- **Risks / trade-offs:**
  - **滾動部署**：只認得掃描的舊分身認領到滾動驗證輪次時，會忽略 `walkForwardValidation`、當成整段期間的參數掃描跑完。與掃描相同的避法：後端全部上線後，外掛與操作台才開放滾動驗證。
  - **K 線重讀**：見 §6，PRD 非功能需求的「不應每一格重讀」本次未達成，是刻意延後。
  - 長度欄位是整數：送 `1.5` 會在綁定時被 Gin 擋下（400，但句子是通用的綁定錯誤）。PRD 的例子（0 天）會得到本功能自己的句子。
  - 調參段很短時年化會被放大（PRD 已知），算式照 PRD，不另修正。
- **Decisions made here (for implementation):**
  - 期間以 UTC 日切：第一天＝開始時間的 UTC 日，最後一天＝結束時間的 UTC 日、兩端都含；一個窗格調參段＋驗證段的天數不得超過期間天數。**窗格數 = ⌊(期間天數 − 調參段天數 − 驗證段天數) ÷ 驗證段天數⌋ + 1**（期間天數 < 兩段合計即 0）。例：2025-01-01～2025-12-31 是 365 天 → ⌊155 ÷ 30⌋ + 1 = 6；210 天 → 1；200 天 → 0。
  - 未來的結束時間視為「切窗格的時刻」：送出時是現在，之後一律是輪次的 `SubmittedAt`。
  - 選勝率時，有開倉但沒有平倉（`WinRate == nil`）的格子不參與挑選。
  - 驗證段的成績單以 `ParameterSweepSummaryDto` 原樣放進窗格（新的成績單數字自動出現）；不帶交易明細與權益曲線。
  - `WalkForwardWindowDto` 的 JSON 名稱：`tuningStartTime`、`tuningEndTime`、`validationStartTime`、`validationEndTime`、`chosenValues`、`tuningSelectionFigure`、`tuningSummary`、`validationSummary`、`noSelectableValues`、`failureReason`；結果頂層 `selectionMetric`、`axes`、`windows`、`combinedValidationReturnRate`、`walkForwardEfficiency`。外掛與操作台照此。
