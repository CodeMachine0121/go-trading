# Test Plan — 滾動驗證 (go-trading)

Mode: code-first. Jev oracle check run: 33 PRD-titled rows, 19 sent to review; weaker rows C8/C27/C29/C33/C2 strengthened, C14/C35 keep ARCH-decided detail, C32 is existing behaviour. Expected outcomes pinned from PRD.md before tests were written. Returns are ratios (0.1 = 10%), as the summary already reports them.

| ID | Scenario (PRD) | Expected outcome | Owner | Status |
|---|---|---|---|---|
| C1 | 一年切出六個窗格 | 2025-01-01..2025-12-31, 180/30 → 6 windows; w1 tuning 2025-01-01T00:00Z..2025-06-29T23:59:59.999999999Z, validation 2025-06-30..2025-07-29 (end 23:59:59.999999999); w2 tuning 2025-01-31..2025-07-29, validation 2025-07-30..2025-08-28; w6 validation 2025-11-27..2025-12-26 | WalkForwardValidationDomain | done |
| C2 | 期間尾巴不足一段驗證段即捨棄 | same request → last window's validation ends 2025-12-26T23:59:59.999999999Z, still 6 windows (2025-12-27..2025-12-31 in none) | WalkForwardValidationDomain | done |
| C3 | 期間正好容得下一個窗格 | 210 days, 180/30 → exactly 1 window | WalkForwardValidationDomain | done |
| C4 | 一個窗格都切不出來 | 200 days, 180/30 → ErrWalkForwardValidationInvalid, message says 放不下任何一個窗格; no run saved | domain / application | done |
| C5 | 長度不是正整數天 | validation 0 → ErrWalkForwardValidationInvalid, 驗證段長度要是正整數天; tuning 0 → 調參段長度要是正整數天; no run saved | domain / application | done |
| C6 | 不能同時指定驗證起點 | validationStartTime set → ErrWalkForwardValidationInvalid, 不能再指定驗證起點; no run saved | domain / application | done |
| C7 | 回測要求與掃描軸照既有規則先判 | end before start → ErrBacktestValidation (the plain backtest refusal), not ErrWalkForwardValidationInvalid; no run saved | application | done |
| C8 | 預設以總報酬率挑 | no metric; 10 → 0.12, 20 → 0.18 → chooses [20], tuning figure 0.18; metric reads totalReturnRate; the validation sweep lists only [20] over the validation stretch, no validation start (a fresh replay from initial capital) | WalkForwardTuningDomain / WalkForwardValidationDomain | done |
| C9 | 以最大回撤挑 | drawdown 10 → 0.08, 20 → 0.15 → chooses [10] | WalkForwardTuningDomain | done |
| C10 | 以勝率挑 | win rate 10 → 0.40, 20 → 0.55 → chooses [20] | WalkForwardTuningDomain | done |
| C11 | 平手挑矩陣裡較前者 | both 0.18, 10 first → chooses [10], again [10] | WalkForwardTuningDomain | done |
| C12 | 重演失敗的格子不參與挑選 | 20 failed, 10 → 0.05 → chooses [10] | WalkForwardTuningDomain | done |
| C13 | 一筆都沒做的格子不參與挑選 | drawdown metric; 30 opens 0 with drawdown 0, 10 drawdown 0.08 → chooses [10] | WalkForwardTuningDomain | done |
| C14 | 整個窗格沒有可選的旋鈕值 | every cell failed or opened 0 → no choice; window dto noSelectableValues true, chosenValues nil, no validation summary; validation stretch never replayed | WalkForwardTuningDomain / service | done |
| C15 | 勝率選優時只開倉沒平倉的格子不參與（ARCH 決定） | win rate metric; 10 winRate nil, 20 → 0.3 → chooses [20] | WalkForwardTuningDomain | done |
| C16 | 驗證段看得到之前的歷史但不帶倉位 | validation replay gets the chosen value, its stretch is the validation stretch, starts from initial capital with no position (summary of a fresh replay), candles read before the validation start reach the script | service | done |
| C17 | 驗證段重演失敗只影響那個窗格 | window's failureReason is the script's words, no validation summary; other windows normal; no error from the run | service / WalkForwardTuningDomain | done |
| C18 | 選優指標不在清單裡 | sharpeRatio → ErrWalkForwardValidationInvalid listing totalReturnRate、maximumDrawdown、winRate; no run saved | domain / application | done |
| C19 | 每窗格一列 | window dto carries the four times, chosen values, tuning figure, tuning summary, validation summary with totalReturnRate/maximumDrawdown/winRate/positionOpenCount | WalkForwardTuningDomain | done |
| C20 | 驗證段合計報酬率依序連乘 | validation 0.10 and −0.05 → combined 0.045 | WalkForwardValidationDomain | done |
| C21 | 滾動驗證效率 | 365-day stretches: validation 0.1, 0.3 (mean 0.2); tuning 0.3, 0.5 (mean 0.4) → efficiency 0.5 | WalkForwardValidationDomain | done |
| C22 | 年化依該段天數 | tuning 730 days r 0.21 → annualised 0.1; validation 365 days r 0.05 → 0.05; efficiency 0.5 | WalkForwardValidationDomain | done |
| C23 | 調參段平均沒賺時效率無法計算 | tuning mean 0 → efficiency nil; tuning mean −0.1 → nil | WalkForwardValidationDomain | done |
| C24 | 沒有可選旋鈕值的窗格不計入總結 | 3 windows, one noSelectableValues → combined and efficiency from the other 2 only | WalkForwardValidationDomain | done |
| C25 | 每個窗格都沒有可選的旋鈕值 | run succeeded; combined nil, efficiency nil | domain / runner | done |
| C26 | 進度以完成的窗格數計 | 6 windows, 3 done → stored progress 50% | service / runner | done |
| C27 | 上限內照常記下 | cells 4, 24 windows, max 100 → accepted; the application records exactly one run | domain / application | done |
| C28 | 窗格超過 24 個 | cells 4, 25 windows → refused, 最多 24 個窗格、這次是 25 個; no run saved | domain / application | done |
| C29 | 試算總數正好到上限 | cells 25, 4 windows, max 100 → accepted (no refusal, so the submit goes on to record the run) | domain | done |
| C30 | 試算總數超過上限 | cells 25, 5 windows, max 100 → refused, 試算最多 100 次、這次是 125 次; no run saved | domain / application | done |
| C31 | 計入每人同時上限 | 3 active, limit 3 → ErrBacktestRunLimitReached as a plain backtest; no run saved | application | done |
| C32 | 看別人的「找不到」 | unchanged FindOneOwned path — covered by the existing backtest run tests | existing | done |
| C33 | 取消進行中的滾動驗證 | cancel while running → RunWalkForwardValidation returns the cancel cause, no result; the runner saves no result for a cancelled run (existing path) | service | done |
| C34 | 沿用參數掃描的時間上限 | allowance spent → ErrBacktestTimeAllowanceSpent → run failed with 超過時間上限 | service / runner | done |
| C35 | 列表上看得出是滾動驗證 | succeeded run dto has walkForwardValidation with windowCount, walkForwardEfficiency, combinedValidationReturnRate; headline figures nil | BacktestRunDomain / runner | done |
| C36 | 送出立刻回輪次並標明滾動驗證 | submit → queued run dto whose walkForwardValidation has windowCount 6, tuning 180, validation 30, metric totalReturnRate | application | done |
| C37 | 結果 JSON 以 windows 區分 | BacktestRunResultDto with a walk-forward result marshals selectionMetric/axes/windows/combinedValidationReturnRate/walkForwardEfficiency, preferred over a sweep matrix | dto | done |
| C38 | 控制器綁定與 400 | body walkForwardValidation reaches the application; ErrWalkForwardValidationInvalid → 400 | controller | done |

## Result

- Falsify: 36 hand mutations over the changed production code, all killed. One equivalent mutant (dropping the failed-cell check, since a failed cell never carries a summary) was removed by simplifying the condition.
- Gate: 100% of changed production statements covered (go test -coverpkg=./internal/... with a throwaway Postgres 17 for the storage tests; diff-scoped).
