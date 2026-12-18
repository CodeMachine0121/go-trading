# Contract Traceability Matrix — backtest-risk-adjusted-returns (go-trading)

Contract: PRD.md
Design map: ARCH.md
Implementation: `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go` and the call sites ARCH names
Oracle: Acceptance Criteria (21 scenarios) + Core Business Rules (8) + NFR (4)

## Clauses

`Test audit` / `Code audit` are Claude's shadow verdict. `Jev test` / `Jev code` are Jev's pick with confidence. Status and Route are as returned by `jev_audit.py`.
Abbreviations: DT = `internal/domain/models/domains/tests/backtest_risk_adjusted_return_domain_test.go`, DC = `internal/domain/models/domains/backtest_risk_adjusted_return_domain.go`, ST = `internal/domain/service/tests/backtest_risk_adjusted_return_test.go`, SC = `internal/domain/service/backtest_service.go`.

| ID | Clause | Spec-expected (oracle) | Impl | Test | Test audit | Code audit | Jev test | Jev code | Status | Route |
|----|--------|------------------------|------|------|------------|------------|----------|----------|--------|-------|
| AC-01.a | 加密貨幣的夏普比率與索提諾比率 | +10%,−10%,+10% crypto → Sharpe 5.52, Sortino 11.03 | DC:41-81 | DT:93 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.33 | ✅ conforms | escalate (low confidence) |
| AC-01.b | 台股用一年 252 天年化 | same returns, Taiwan → Sharpe 4.58, Sortino 9.17 | config:758, market_domain.go:314, SC:193 | DT:99, ST:153 | asserts-oracle | produces-oracle | asserts-oracle 1.00 | produces-oracle 0.25 | ✅ conforms | escalate (low confidence) |
| AC-01.c | 虧錢的策略是負值 | −10%,+10%,−10% → Sharpe −5.52 | DC:41-59 | DT:105 | asserts-oracle | produces-oracle | asserts-oracle 0.97 | produces-oracle 0.63 | ✅ conforms | recheck |
| AC-01.d | 沒登記市場的現貨標的當加密貨幣 | unregistered spot → Sharpe 5.52 | SC:193, market_catalog_domain.go:30 | ST:155 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.27 | ✅ conforms | escalate (low confidence) |
| AC-01.e | 合約重演一律一年 365 天 | contract → Sharpe 5.52, Sortino 11.03 | contract_backtest_simulation_domain.go:112 | DT:307 | asserts-oracle | produces-oracle | asserts-oracle 0.96 | produces-oracle 0.35 | ✅ conforms | escalate (low confidence) |
| AC-01.f | 四種重演都有這幾格 | all four reports show the three ratios | backtest_simulation_domain.go:82, contract_backtest_simulation_domain.go:112 | ST:124, DT:303, backtest_run_result_test.go:50 | asserts-oracle | produces-oracle | asserts-oracle 0.84 | produces-oracle 0.41 | ✅ conforms | escalate (low confidence) |
| AC-02.a | 第一天從初始資金算起 | first day return +10% from initial 100 | DC:126 | DT:93 | asserts-oracle | produces-oracle | asserts-oracle 0.09 | produces-oracle 0.89 | ✅ conforms | escalate (low confidence) |
| AC-02.b | 盤中的起伏不算進每日報酬 | day 1 up to 130, closes 105 → first day +5% | DC:116-124 | DT:118 | asserts-oracle | produces-oracle | asserts-oracle 0.63 | produces-oracle 0.85 | ✅ conforms | recheck |
| AC-02.c | 盤中的回落仍然算進最大回撤 | maximum drawdown ≥ 19.23% | backtest_equity_curve_domain.go:28 | DT:206 | asserts-oracle | produces-oracle | asserts-oracle 0.88 | produces-oracle 0.75 | ✅ conforms | recheck |
| AC-02.d | 台股週末不算一天 | Monday measured from Friday; no weekend returns | DC:116-124 | DT:129 | asserts-oracle | produces-oracle | asserts-oracle 0.83 | produces-oracle 0.83 | ✅ conforms | recheck |
| AC-03.a | 加密貨幣兩年 | 730 days, 100→121, MDD 5% → Calmar 2.00 | DC:84-100 | DT:137 | asserts-oracle | produces-oracle | asserts-oracle 0.95 | produces-oracle 0.49 | ✅ conforms | escalate (low confidence) |
| AC-03.b | 台股半年用 252 天年化 | 126 days, 100→110, MDD 7% → Calmar 3.00 | DC:84-100 | DT:143 | asserts-oracle | produces-oracle | asserts-oracle 0.92 | produces-oracle 0.43 | ✅ conforms | escalate (low confidence) |
| AC-03.c | 帳戶被打到零 | final 0, MDD 100% → Calmar −1.00 | DC:91-95 | DT:149 | asserts-oracle | produces-oracle | asserts-oracle 0.83 | produces-oracle 0.75 | ✅ conforms | recheck |
| AC-04.a | 只有一天 | all three not applicable | DC:42-44, 63-65, 86-88 | DT:155 | asserts-oracle | produces-oracle | asserts-oracle 0.79 | produces-oracle 0.99 | ✅ conforms | recheck |
| AC-04.b | 一天都沒跌 | Sharpe 40.53, Sortino n/a, Calmar has value | DC:41-100 | DT:162 | asserts-oracle | produces-oracle | asserts-oracle 0.60 | produces-oracle 0.17 | ✅ conforms | escalate (low confidence) |
| AC-04.c | 一筆都沒交易 | all three n/a, not 0 | DC:41-100 | DT:168 | asserts-oracle | produces-oracle | asserts-oracle 0.79 | produces-oracle 0.68 | ✅ conforms | recheck |
| AC-04.d | 從沒回落過 | Calmar n/a | DC:86 | DT:174 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.92 | ✅ conforms | accept |
| AC-05.a | 三段各有自己的三格 | each part has its own three; validation day 1 from initial capital | backtest_domain.go:334-390 | DT:252 | asserts-oracle | produces-oracle | asserts-oracle 0.85 | produces-oracle 0.73 | ✅ conforms | recheck |
| AC-05.b | 驗證段太短 | validation all n/a; whole and in-sample have values | backtest_domain.go:334-390 | DT:270 | asserts-oracle | produces-oracle | asserts-oracle 0.88 | produces-oracle 0.49 | ✅ conforms | escalate (low confidence) |
| AC-06.a | 照舊發動就有 | no extra input; three ratios shown; other figures unchanged | backtest_summary_dto.go:5-6, SC:63-115 | ST:124 + unchanged pre-existing summary tests | asserts-oracle | produces-oracle | asserts-oracle 0.53 | produces-oracle 0.55 | ✅ conforms | escalate (low confidence) |
| AC-06.b | 舊的回測輪次不重算 | old report: three n/a, other figures as stored | backtest_risk_adjusted_return_dto.go, backtest_run_result.go | backtest_run_result_test.go:13 | asserts-oracle | produces-oracle | asserts-oracle 0.95 | produces-oracle 0.28 | ✅ conforms | escalate (low confidence) |
| BR-1 | 一天＝UTC 日曆日；日終權益＝那天最後一根 | covered by AC-02.b/AC-02.d | DC:116-124 | DT:118, DT:129 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-2 | 第一天從初始資金；沒 K 線的日子不算一天 | covered by AC-02.a/AC-02.d/AC-05.a | DC:126 | DT:93, DT:129, DT:252 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-3 | 台股 252、加密 365、未登記當加密、合約 365 | covered by AC-01.b/d/e | as AC-01.b/d/e | ST:124, DT:303, ingestion_config_test.go | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-4 | 無風險 0；目標 0；樣本標準差 | covered by AC-01.a (5.52 needs n−1, 11.03 needs ÷ all days) | DC:41-81 | DT:93 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-5 | 卡瑪＝複利年化 ÷ 最大回撤；歸零 −100% | covered by AC-03.* | DC:84-100 | DT:137-153 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-6 | < 2 個 → 三個不適用；分母 0 → 那一個不適用 | covered by AC-04.* | DC:41-100 | DT:155-178 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-7 | 三段各算一次 | covered by AC-05.* | backtest_domain.go:334-390 | DT:251-281 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| BR-8 | 舊成績單不補算 | covered by AC-06.b | — | backtest_run_result_test.go:13 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| NFR-1 | 正確性：完整、未抽樣的曲線 | ratios read `BacktestEquityCurveDomain.points` (every candle), not the sampled assistant curve | backtest_equity_curve_domain.go:84-95 | DT:118 (intraday points) | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| NFR-2 | 相容性：不新增請求欄位、既有數字不變 | request DTOs untouched; pre-existing suite green unchanged | — | full suite | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| NFR-3 | 效能：每段多走一次曲線，不多讀資料 | one extra symbol lookup per spot replay (ARCH-accepted); no extra candle reads | SC:193 | ST:170 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |
| NFR-4 | 誠實性：不給無限大、不給 0 | overflow → null | DC:155-161 | DT:180 | asserts-oracle | produces-oracle | not run | not run | ✅ conforms | — |

Notes:
- First Jev pass on AC-01.b, AC-01.d, AC-01.e and AC-06.a returned `violation` / `gap` / `unclear` / `unclear`. The code references I passed omitted the config entry (252), the catalog fallback and the contract summary line. Rerun with complete references: all four `conforms`. Both runs are kept in the agent log.
- Every `recheck` / `escalate (low confidence)` was rechecked by running the mapped test: all green, and each asserted value is the PRD's own number (5.52, 11.03, 4.58, 9.17, −5.52, 2.00, 3.00, −1.00, 40.53).
- AC-02.a, AC-02.b, AC-02.d: a daily return is not a public figure, so the tests read it through the ratios. Each case is built so that a wrong daily-return rule gives a different ratio (mutation-checked: "first day from initial capital", "last point of day" and "weekend" mutants all fail these tests).

## Orphans (code with no clause)

| Code | Description | Verdict |
|------|-------------|---------|
| DC:126-132 | A day after the account reached zero counts as a 0% return, not a division by zero | undocumented: needed so AC-03.c cannot crash when ruin is followed by more days |
| DC:112-114 | Non-positive initial capital → all three not applicable | from ARCH (the request already refuses it); defensive only |

## Summary

- Conforms: 33/33 clauses ✅ (100%)
- Violations: none
- Mis-asserted: none
- Partial: none
- Gaps: none
- Unclear: none
- Orphans: 2 (both defensive, neither out of scope)
- Jev: ran on 21 AC clauses (4 rerun with corrected code references); BR/NFR rows roll up from the AC rows
- Needs James: AC-01.a, AC-01.b, AC-01.d, AC-01.e, AC-01.f, AC-02.a, AC-03.a, AC-03.b, AC-04.b, AC-05.b, AC-06.a, AC-06.b: routed `escalate` only for Jev's low code confidence (arithmetic it cannot run); no disagreement after the corrected rerun

Ceiling: static conformance audit. Verdicts come from comparing tests and code against the PRD oracle, not from running the whole suite.

## Round 1 fixes

Verdicts unchanged; only evidence moved or grew.

- AC-01.b, AC-01.d, BR-3: SC:86 and SC:136 now look the market up by the normalised symbol. New evidence ST:182 — a lowercase registered Taiwan symbol (`00631l`) annualises over 252 in both the script and the trading-strategy replay.
- AC-01.*, AC-02.*, AC-04.*, BR-1, BR-2, BR-4: DC lines moved. Daily returns are now derived once in the constructor (DC:35-63); Sharpe DC:73-96, Sortino DC:99-121, Calmar DC:124-139.
- AC-04.c, BR-4: Sharpe is not applicable when every daily return is identical (DC:77-85), no longer decided by a float `== 0` on the deviation; Sortino is not applicable when no day loses (DC:107-115). New evidence DT:174 (three +10% days) and DT:180 (three −10% Taiwan days, Sortino −15.87).
- AC-04.d: Calmar is not applicable for any drawdown `<= 0` (DC:126); new evidence DT:186.
