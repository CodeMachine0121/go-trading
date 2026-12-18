# Test Plan — 參數掃描 (go-trading)

Mode: code-first. Expected outcomes pinned from PRD.md before tests were written.

| ID | Scenario (PRD) | Expected outcome | Owner | Status |
|---|---|---|---|---|
| C1 | 以起點、終點、間距展開取值 | from 10 to 30 step 10 → values [10, 20, 30] | ParameterSweepAxisDomain | done |
| C2 | 終點不在格點上時不取終點 | from 1 to 2 step 0.4 → [1, 1.4, 1.8] | ParameterSweepAxisDomain | done |
| C3 | 直接列出取值時照列出的順序 | values [3,5,8] → [3,5,8] in order | ParameterSweepAxisDomain | done |
| C4 | 起點等於終點只取一個值 | from 5 to 5 step 1 → [5] | ParameterSweepAxisDomain | done |
| C5 | 兩軸得到所有組合 | 3 values × 2 values → cellCount 6; cells row-major (first axis down) | ParameterSweepDomain / application | done |
| C6 | 只有一軸是一列 | contract leverage [2,3,5] → cellCount 3 | ParameterSweepDomain / application | done |
| C7 | 交易策略只變動指定信號來源的參數 | sweeping 趨勢/均線週期 10,20 → 趨勢's value is 10/20 per cell; 量能's stays the requested value | ParameterSweepAxisDomain | done |
| C8 | 起點大於終點被拒絕 | ErrParameterSweepInvalid, message says 起點不能大於終點; no run saved | domain / application | done |
| C9 | 間距不是正數被拒絕 | step 0 → ErrParameterSweepInvalid, 間距要大於零 | domain | done |
| C10 | 兩種寫法都填被拒絕 | ErrParameterSweepInvalid, 只能擇一 | domain | done |
| C11 | 列出的值重複被拒絕 | [3,5,3] → ErrParameterSweepInvalid, 重複 | domain | done |
| C12 | 超過兩軸被拒絕 | 3 axes → ErrParameterSweepInvalid, 最多兩個掃描軸 | domain | done |
| C13 | 兩軸是同一個參數被拒絕 | two stopLoss axes → ErrParameterSweepInvalid, 兩軸不能是同一個參數 | domain | done |
| C14 | 掃沒有宣告的腳本參數被拒絕 | message contains 布林寬度 | domain | done |
| C15 | 現貨回測不能掃槓桿 | ErrParameterSweepInvalid, 現貨回測不能掃槓桿 | domain | done |
| C16 | 不在可掃清單的參數被拒絕 | initialCapital → message names initialCapital and lists the sweepable fields | domain | done |
| C17 | 交易策略掃腳本參數沒指明信號來源被拒絕 | ErrParameterSweepInvalid, 要指明是哪一個信號來源 | domain | done |
| C18 | 剛好到上限被接受 | max 100, 10×10 → accepted, cellCount 100 | domain / application | done |
| C19 | 超過上限被拒絕 | max 100, 11×10 → refused, message has 100 and 110; no run saved | domain / application | done |
| C20 | 某一格的腳本參數值不合法整次拒絕 | lookback 均線週期 [0,10,20] → refused, message names 均線週期 and 0; no run saved | service / application | done |
| C21 | 某一格的槓桿超過上限整次拒絕 | max leverage 125, [10,50,200] → refused naming 槓桿 200 | service | done |
| C22 | 基礎要求本身的錯照今天的拒絕 | end before start → the base refusal with field timeRange, sweep never judged | application | done |
| C23 | 送出立刻回輪次 | 202-equivalent queued run whose parameterSweep describes axes and cellCount 6 | application / controller | done |
| C24 | 整次掃描只佔每人上限一個名額 | 2 active, limit 3, 100-cell sweep → accepted (one save) | application | done |
| C25 | 每人上限滿了被拒絕 | 3 active → owner-limit refusal | application | done |
| C26 | 進度是已跑完的部分佔全部格子的比例 | 6 cells, 3 done → 50% | service (progress sink) | done |
| C27 | 取消進行中的掃描 | cancelled → no matrix stored | runner | done |
| C28 | 超過掃描時間上限 | failed, reason 超過時間上限, no matrix | runner / service | done |
| C29 | 看別人的掃描 | existing FindOneOwned path — unchanged, not re-tested | (existing) | n/a |
| C30 | 列表上的參數掃描 | sweep row: parameterSweep set, totalReturnRate/maximumDrawdown/tradeCount nil; plain run keeps them | BacktestRunDomain | done |
| C31 | 格子一格接一格跑 | never two cells replaying at once | service | done |
| C32 | 每格寫出參數值與成績單 | 2×2 → 4 cells, each with its values and a summary | service | done |
| C33 | 一格的成績單與單跑同一組值相同 | cell summary == summary of RunBacktest on the same values | service | done |
| C34 | 有驗證起點時每格帶調參段與驗證段 | inSampleSummary and validationSummary present | dto / service | done |
| C35 | 矩陣不含交易明細與權益曲線 | serialized cell has no closedTrades / equityCurve | dto | done |
| C36 | 一格失敗其他格照跑 | failing cells carry failureReason, no summary; others summarised; result returned (run succeeds) | service / runner | done |
| C37 | 成績單新增的數字自動出現 | cell summary serializes the whole summary DTO (every summary key present) | dto | done |
| C38 | 只交矩陣不挑最佳 | result JSON has only axes and cells | dto | done |
| C39 | 沒有設定時用預設 | 100 cells, 2h | config | done |
| C40 | 設定不成立時用預設 | 0 → 100 | config | done |
