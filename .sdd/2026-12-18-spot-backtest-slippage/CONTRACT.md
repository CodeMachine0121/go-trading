# Contract Traceability Matrix — spot-backtest-slippage (go-trading)

Contract: PRD.md
Design map: ARCH.md
Implementation: `git diff 5551399..HEAD` on `feat/spot-backtest-slippage` (dd59934, 34e9568, b245acb, e47982f)
Oracle: Acceptance Criteria (33 clauses: 24 Gherkin scenarios `AC-`, 7 business rules `BR-`, 2 NFRs `NFR-`)

Path prefixes: `D/` = `internal/domain/models/domains/`, `T/` = `D/tests/`, `S` = `T/backtest_slippage_simulation_test.go`.

## Clauses

The `Spec-expected` column holds the business-observable oracle from Phase 2; the
concrete artifact it bridges to (via UL-MAP/ARCH) is what the audit columns check.

`Test audit` / `Code audit` are Claude's shadow verdict. `Jev test` / `Jev code` are
Jev's pick with its confidence (`not run` when skipped). `Status` and `Route` come
from `jev_audit.py` when Jev ran, else from the shadow verdict.

Jev run note: the first pass gave code refs that omitted the helpers the arithmetic
depends on (`portionOf`, `BacktestExitLevelsDomain.PricesFrom`, `ExitCostFor`, the account's
settle path). Clauses marked `²` were re-run once with those definitions added; the
second run's result is recorded. Shadow verdicts were fixed before either run and not revised.

| ID | Clause | Spec-expected (oracle) | Impl | Test | Test audit | Code audit | Jev test | Jev code | Status | Route |
|----|--------|------------------------|------|------|------------|------------|----------|----------|--------|-------|
| AC-1 ² | US-01 填了滑點：Given 滑點填 1 When 發動現貨重演 Then 每一次成交都往不利方向偏 1% | 進場買貴 1%、每一種出場賣便宜 1% | D/backtest_position_terms_domain.go:53; D/backtest_position_domain.go:86-101,104-109 | S:36-166 | asserts-oracle | produces-oracle | asserts-oracle 0.89 | produces-oracle 0.67 | ✅ conforms | recheck |
| AC-2 | US-01 留白就完全不計：Given 滑點留白 When 發動現貨重演 Then 成績單的每一個數字與這一刀之前逐字相同 | 留白時每個數字與先前相同 | D/backtest_slippage_domain.go:26-32 (zero = identity); D/backtest_domain.go:103 | S:53-58; pre-existing spot tests (T/short_term_backtest_domain_test.go, T/backtest_simulation_domain_test.go, …) assertions untouched by diff | asserts-oracle | produces-oracle | asserts-oracle 0.93 | produces-oracle 0.69 | ✅ conforms | recheck |
| AC-3 | US-01 滑點為負整次拒絕：Then 整次重演被拒絕，訊息說出「滑點不得為負」，並指向滑點那一格；不回傳任何部分結果 | 拒絕、訊息「滑點不得為負」、指向滑點格、無部分結果 | D/backtest_slippage_domain.go:15-17; D/backtest_domain.go:103-107 | S:202-207; internal/controller/tests/backtest_controller_test.go:196-201 (400 before queueing) | asserts-oracle | produces-oracle | asserts-oracle 0.95 | produces-oracle 0.87 | ✅ conforms | accept |
| AC-4 | US-01 滑點超過一百整次拒絕：Then 整次重演被拒絕，訊息說出「滑點不得超過 100%」，並指向滑點那一格 | 拒絕、訊息「滑點不得超過 100%」、指向滑點格，與合約同一句 | D/backtest_slippage_domain.go:19-21; D/backtest_domain.go:103-107 | S:209-235; internal/controller/tests/trading_strategy_backtest_controller_test.go:299-318 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.81 | ✅ conforms | recheck |
| AC-5 | US-01 滑點正好一百送得出去：Then 重演照常執行，進場價是收盤價的兩倍 | 100 不被拒；進場價 = 2 × 收盤價 | D/backtest_slippage_domain.go:19 (GreaterThan) | S:216-224 (equity 5050 ⇒ 50.5 units at 200) | asserts-oracle | produces-oracle | asserts-oracle 0.85 | produces-oracle 0.75 | ✅ conforms | recheck |
| AC-6 ² | US-01 重演一份交易策略與重演一支策略腳本一字不差（滑點都填 1） | 兩張成績單每個數字相同 | internal/domain/models/dto/trading_strategy_backtest_request_dto.go:83 | S:238-261 | asserts-oracle | produces-oracle | asserts-oracle 0.85 | produces-oracle 0.33 | ✅ conforms | escalate (low confidence) |
| AC-7 ² | US-01 助手發動與使用者發動一字不差（滑點都填 1） | 助手與使用者的成績單每個數字相同 | internal/application/assistantqueries/trading_strategy_backtest_assistant_query.go:33,50,150 | internal/application/assistantqueries/tests/trading_strategy_backtest_assistant_query_test.go:475-522 | asserts-oracle | produces-oracle | asserts-oracle 0.79 | produces-oracle 0.51 | ✅ conforms | escalate (low confidence) |
| AC-8 | US-01 合約重演不受影響：Given 一次合約重演，滑點填 1 Then 成績單與這一刀之前逐字相同 | 合約重演成績單不變 | internal/domain/models/dto/contract_backtest_request_dto.go:58; D/contract_position_terms_domain.go:31 | T/contract_backtest_domain_test.go:443-480, 925-935, 1060-1092 (pre-existing, assertions unchanged); internal/controller/tests/contract_backtest_controller_test.go:246 | asserts-oracle | produces-oracle | asserts-oracle 0.61 | produces-oracle 0.77 | ✅ conforms | recheck |
| AC-9 ² | US-02 信號進場往上偏：Then 進場價 101、買到 100 單位、可用資金 0 | 進場 101、100 單位、現金 0 | D/backtest_position_terms_domain.go:53; D/backtest_position_domain.go:43 | S:47-52 (entry 101; units/cash pinned through profit 790 and final 10890) | asserts-oracle | produces-oracle | asserts-oracle 0.67 | produces-oracle 0.24 | ✅ conforms | escalate (low confidence) |
| AC-10 ² | US-02 信號出場往下偏：第三棒收 110 說賣出 Then 出場價 108.9、損益 790、最後剩 10890 | 出場 108.9、損益 790、最終 10890 | D/backtest_position_domain.go:104-109; D/backtest_account_domain.go:67 | S:47-52 | asserts-oracle | produces-oracle | asserts-oracle 0.96 | unclear 0.47 | ❔ unclear | escalate (disagree) |
| AC-11 ² | US-02 留白時同一段行情不偏：Then 進場價 100、買到 101 單位、出場價 110、最後剩 11110 | 進場 100、101 單位、出場 110、最終 11110 | D/backtest_slippage_domain.go:26-32 | S:53-58 | asserts-oracle | produces-oracle | asserts-oracle 0.96 | produces-oracle 0.24 | ✅ conforms | escalate (low confidence) |
| AC-12 ² | US-02 原地打平變成虧損：第三棒收 100 說賣出 Then 出場價 99、損益 -200，不算贏 | 出場 99、損益 -200、非勝 | D/backtest_position_domain.go:104-109, 112-131 | S:59-64 (win rate 0) | asserts-oracle | produces-oracle | asserts-oracle 0.96 | unclear 0.28 | ❔ unclear | escalate (disagree) |
| AC-13 ² | US-02 下一根開盤成交偏的是開盤價：第二棒開盤 100 Then 進場價 101 | 進場 101 | D/backtest_position_terms_domain.go:53 | S:85-95 | asserts-oracle | produces-oracle | asserts-oracle 0.97 | produces-oracle 0.35 | ✅ conforms | escalate (low confidence) |
| AC-14 ² | US-02 止損價從偏過的進場價量起：止損距離 10 Then 止損價 90.9 | 止損價 90.9 | D/backtest_position_domain.go:44; D/backtest_exit_levels_domain.go:31-44 | S:108-114 (low 90.91 does not stop) + S:116-122 (fill 89.991 = 90.9 × 0.99) | asserts-oracle | produces-oracle | asserts-oracle 0.89 | produces-oracle 0.68 | ✅ conforms | recheck |
| AC-15 ² | US-02 止損出場往下偏：開盤 95、最低 85 Then 以止損出場，出場價 89.991、損益 -1100.9 | 止損出場、89.991、-1100.9 | D/backtest_position_domain.go:86-92 | S:116-122 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | unclear 0.53 | ❔ unclear | escalate (disagree) |
| AC-16 | US-02 跳空止損先取開盤價再偏：開盤 80 Then 以止損出場，出場價 79.2 | 止損出場、79.2 | D/backtest_position_domain.go:86-92 | S:124-130 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.72 | ✅ conforms | recheck |
| AC-17 ² | US-02 止盈出場往下偏：止盈距離 10、最高 115 Then 止盈價 111.1、出場價 109.989、損益 898.9 | 止盈出場、止盈價 111.1、109.989、898.9 | D/backtest_position_domain.go:95-100 | S:132-146 | asserts-oracle | produces-oracle | asserts-oracle 0.87 | produces-oracle 0.13 | ✅ conforms | escalate (low confidence) |
| AC-18 ² | US-03 開倉同時扣成本、價位往上偏：資金 10201、成本各 1、滑點 1 Then 押 10100、進場成本 101、進場價 101、100 單位、可用資金 0 | 押 10100、成本 101、進場 101、100 單位、現金 0 | D/backtest_position_terms_domain.go:46-56 | S:168-189 | asserts-oracle | produces-oracle | asserts-oracle 0.67 | produces-oracle 0.23 | ✅ conforms | escalate (low confidence) |
| AC-19 ² | US-03 平倉的出場成本照偏過的成交金額收：Then 出場價 108.9、成交金額 10890、出場成本 108.9、損益 580.1、最後剩 10781.1、累計成本 209.9 | 如左列數字 | D/backtest_position_domain.go:112-131 | S:168-189 | asserts-oracle | produces-oracle | asserts-oracle 0.97 | unclear 0.43 | ❔ unclear | escalate (disagree) |
| AC-20 | US-03 只填成本不填滑點 Then 成績單與只計交易成本時逐字相同 | 與交易成本那一刀相同 | D/backtest_slippage_domain.go:26-32 | T/backtest_transaction_cost_simulation_test.go (pre-existing, assertions unchanged; only constructor gained zero slippage) | asserts-oracle | produces-oracle | asserts-oracle 0.61 | produces-oracle 0.76 | ✅ conforms | recheck |
| AC-21 ² | US-04 開倉那一刻資金曲線立刻反映買貴的部分 Then 那一點是 10000 | 第一棒資金曲線 10000 | D/backtest_position_domain.go:68-72 (ValueAt unslipped) | S:191-199, S:187-188 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | diverges 0.31 | 🔴 violation | escalate (violation) |
| AC-22 ² | US-04 還開著的那一注不預先偏：最後一棒收 110 Then 最後剩 11000 | 最終 11000 | D/backtest_position_domain.go:68-72 | S:191-199 | asserts-oracle | produces-oracle | asserts-oracle 0.89 | produces-oracle 0.40 | ✅ conforms | escalate (low confidence) |
| AC-23 | US-05 實盤與回測對照的回測那一側不計滑點 Then 數字與這一刀之前相同 | 對照的回測側數字不變 | D/spot_trade_live_comparison_domain.go:57-63 (no SlippagePercentage) | internal/application/tests/spot_trade_journal_application_test.go:745-780 (pre-existing; pins closedTradeCount and winRate, the only backtest-side figures) | asserts-oracle | produces-oracle | asserts-oracle 0.65 | produces-oracle 0.67 | ✅ conforms | recheck |
| AC-24 | US-05 機器人建議部位不變 Then 建議與這一刀之前相同 | 現貨機器人建議不變 | D/position_plan_domain.go:116 (PlanFor untouched), :208-213 (contract path passes zero slippage) | T/position_plan_domain_test.go:42-58 (pre-existing) | asserts-oracle | produces-oracle | no-test 0.47 | produces-oracle 0.83 | 🟡 partial | escalate (disagree) |
| BR-1 | 成交價 ＝ 價 ×（1 ＋ 滑點%）買進；×（1 − 滑點%）賣出 | 買 ×(1+s)、賣 ×(1−s) | D/backtest_slippage_domain.go:26-32 | S:36-166 | asserts-oracle | produces-oracle | asserts-oracle 0.92 | produces-oracle 0.87 | ✅ conforms | accept |
| BR-2 | 買到的單位數 ＝ 押的金額 ÷ 偏過之後的進場價 | 單位 = 押注 ÷ 偏過進場價 | D/backtest_position_domain.go:43 | S:47-52 | asserts-oracle | produces-oracle | asserts-oracle 0.92 | produces-oracle 0.69 | ✅ conforms | recheck |
| BR-3 ² | 止損止盈價從偏過之後的進場價量起 | 止損/止盈從偏過進場價量 | D/backtest_position_domain.go:44 | S:97-166 | asserts-oracle | produces-oracle | asserts-oracle 0.88 | produces-oracle 0.73 | ✅ conforms | recheck |
| BR-4 | 跳空止損：較差價（開盤與止損價取低）再往下偏 | SellingAt(min(open, stop)) | D/backtest_position_domain.go:86-92 | S:124-130 | asserts-oracle | produces-oracle | asserts-oracle 0.91 | produces-oracle 0.92 | ✅ conforms | accept |
| BR-5 ² | 出場成本 ＝ 單位數 × 偏過之後的出場價 × 出場成本率；進場成本不變 | 出場成本照偏過成交金額，進場成本照押注 | D/backtest_position_domain.go:115-116, 47 | S:168-189 | asserts-oracle | produces-oracle | asserts-oracle 0.91 | produces-oracle 0.61 | ✅ conforms | recheck |
| BR-6 | 估值照當時價格，不偏 | 估值用未偏價 | D/backtest_position_domain.go:68-72 | S:187-199 | asserts-oracle | produces-oracle | asserts-oracle 0.92 | produces-oracle 0.68 | ✅ conforms | recheck |
| BR-7 | Edge：滑點 100 → 賣出價為零，那一趟賠光押的金額 | 100% 時賣在 0、該趟虧掉整筆押注，重演不中斷 | D/backtest_slippage_domain.go:30-32; D/backtest_position_domain.go:112-131 | — (S:216-224 only buys and holds at 100%; no sell) | no-test | produces-oracle | no-test 1.00 | produces-oracle 0.67 | 🟡 partial | recheck |
| NFR-1 ² | 金額與價位一律精確小數 | 無浮點誤差 | D/backtest_slippage_domain.go:26-32 (shopspring decimal) | S:97-189 (exact 89.991, 109.989, 10781.1 via assertDecimalEqual) | asserts-oracle | produces-oracle | asserts-oracle 0.95 | produces-oracle 0.79 | ✅ conforms | recheck |
| NFR-2 | 不改既有成績單的任何數字（留白時） | 留白時既有數字不變 | D/backtest_slippage_domain.go:26-32 | S:53-58; pre-existing tests with assertions untouched | asserts-oracle | produces-oracle | asserts-oracle 0.91 | produces-oracle 0.81 | ✅ conforms | recheck |

### Recheck notes

- **Escalated code verdicts (AC-10, AC-12, AC-15, AC-19 `unclear`; AC-21 `diverges`)**: all at Jev confidence ≤ 0.53. Re-read by hand:
  AC-21 — entry 10100 all-in at 101 ⇒ 100 units, cash 0; `ValueAt(100)` = 10100 + 100 × (100 − 101) = 10000 (backtest_position_domain.go:68-72). AC-10 — `ClosedBySignalAt` sells at 110 × 0.99 = 108.9; profit 100 × 7.9 = 790. AC-12 — 100 × (99 − 101) = −200. AC-15 — stop 90.9 touched at low 85, min(95, 90.9) × 0.99 = 89.991; 100 × (89.991 − 101) = −1100.9. AC-19 — exit cost 1% × 100 × 108.9 = 108.9; 10890 − 10100 − 101 − 108.9 = 580.1.
  The mapped tests (`TestSpotReplay*` in S) assert these exact numbers and pass (`go test -run 'TestSpotReplay' -count=1` → ok). Claude reads them as conforming; per the skill the Jev status stands and they go to James.
- **AC-24**: Jev reads the position-plan test as not proving "unchanged". The spot bot path (`PlanFor`) is not in the diff; the pre-existing test's assertions (stake 5000, stop 62255.085, target 67389.525) are unchanged and pass. Only `PlanOnContractVenue` changed its constructor call, still passing zero slippage.
- **AC-6**: the test compares closed trades and final equity, not the equity curve — narrower than "每一個數字", but the regression it guards (the DTO dropping the field) would change both.
- Corroboration runs (single mapped tests, all ok): `TestSpotReplay*`, `TestContractBacktestSlippageAndCosts`, `TestPositionPlanDomainSizesAPosition`, `TestTradingStrategyBacktestAssistantQuerySlipsEveryFillItWasToldTo`, `TestSpotTradeLiveComparisonApplication`.

## Orphans (code with no clause)

| Code | Description | Verdict |
|------|-------------|---------|
| D/contract_backtest_domain.go:60 (removed 5-line slippage check) + D/backtest_domain.go:103-107 | Contract replay now validates slippage inside `BacktestDomain`, before leverage / trading-mode / maintenance-margin checks. A request wrong in two boxes at once (e.g. slippage −1 and leverage 0.5) now names slippage first. Single-error messages and fields unchanged. | undocumented as a clause; acknowledged in PRD §7 Risk and ARCH §8 Risk 1 — no test pins the new order |
| internal/application/assistantqueries/trading_strategy_backtest_assistant_query.go:132-133 | Assistant description gains a sentence explaining slippage | supports AC-01.1 (assistant entrance); not separately specified |

Out-of-Scope check: nothing in the diff persists slippage on a strategy, adds a report-card number, varies slippage by volume, adds slippage to the live comparison, or touches the bot's spot plan. No scope violation.

## Summary

- Conforms: 26/33 clauses ✅ (78.8%)
- Violations: AC-21 (Jev `diverges 0.31`; Claude's hand trace and the passing mapped test say it conforms)
- Mis-asserted: none
- Partial: AC-24 (Jev reads the pre-existing position-plan test as no-test), BR-7 (no test sells at 100% slippage)
- Gaps: none
- Unclear: AC-10, AC-12, AC-15, AC-19 (Jev code `unclear`, conf ≤ 0.53)
- Orphans: 2 (contract multi-error refusal order; assistant description sentence)
- Jev: ran on 33 clauses (19 re-run once with complete helper references)
- Needs James:
  - AC-21 — violation (Jev diverges 0.31 vs Claude produces-oracle)
  - AC-10, AC-12, AC-15, AC-19 — disagree (Jev code unclear)
  - AC-24 — disagree (Jev test no-test 0.47)
  - AC-6, AC-7, AC-9, AC-11, AC-13, AC-17, AC-18, AC-22 — low confidence (Jev code ≤ 0.51), status conforms

Ceiling: static conformance audit against the PRD acceptance criteria. It judges test assertions and code paths against the spec's expected outcome; it does not execute invented scenarios. Only the single tests mapped to clauses were run, as corroboration.

## Re-run after fix

Test changes (production code unchanged):

- **BR-7** — `TestSpotReplayDeclaresSlippageAsContractReplaysDo/exactly a hundred sells at zero and loses the whole stake`
  (`backtest_slippage_simulation_test.go:226`): buys at 200, sells at 0, profit -10100, final equity 0.
- **AC-06 trading strategy vs script** — the comparison now also asserts the equity curve and maximum drawdown are identical.

Jev re-run with the whole code path in view (position, slippage, terms, account, `portionOf`, `PricesFrom`, transaction costs):

| ID | Jev test | Jev code | Status | Route |
|----|----------|----------|--------|-------|
| AC-10 | asserts-oracle 1.00 | produces-oracle 0.27 | ✅ conforms | escalate (low confidence) |
| AC-12 | asserts-oracle 0.97 | produces-oracle 0.35 | ✅ conforms | escalate (low confidence) |
| AC-15 | asserts-oracle 0.99 | produces-oracle 0.52 | ✅ conforms | escalate (low confidence) |
| AC-19 | asserts-oracle 0.96 | produces-oracle 0.21 | ✅ conforms | escalate (low confidence) |
| AC-21 | asserts-oracle 1.00 | produces-oracle 0.56 | ✅ conforms | escalate (low confidence) |
| BR-7 | asserts-oracle 0.99 | produces-oracle 0.47 | ✅ conforms | escalate (low confidence) |

Every one of these tests asserts the PRD's exact numbers and passes, which corroborates the code verdict that Jev holds with low confidence.

After the fix: **32/33 conform**, 0 violations. Still open: AC-24 (bot position plan unchanged) is 🟡 partial only because Jev reads the unchanged pre-existing test
(`position_plan_domain_test.go:42-58`) as not claiming the clause. Needs James: the low-confidence code verdicts above, and the known contract
refusal-order change (slippage is now checked before leverage/margin; only matters when one request has two errors — PRD §7 / ARCH §8).
