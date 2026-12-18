# Contract Traceability Matrix — backtest-buy-and-hold-benchmark (go-trading)

Contract: PRD.md
Design map: ARCH.md
Implementation: `internal/domain/models/domains/backtest_buy_and_hold_domain.go`, the two position terms' `BuyAndHold`, the two simulations' `ToDto`, `dto/backtest_buy_and_hold_benchmark_dto.go`
Oracle: Acceptance Criteria (19 scenarios) + 1 business rule (20 clauses)

Abbreviations: `BH` = `internal/domain/models/domains/backtest_buy_and_hold_domain.go`, `SS` = `…/backtest_simulation_domain.go`,
`CS` = `…/contract_backtest_simulation_domain.go`, `PT` = `…/backtest_position_terms_domain.go`, `CT` = `…/contract_position_terms_domain.go`,
`T` = `internal/domain/models/domains/tests/backtest_buy_and_hold_domain_test.go`, `ST` = `internal/domain/service/tests/backtest_buy_and_hold_benchmark_test.go`.

## Deviation from ARCH (recorded, not a product change)

ARCH (written before `spot-backtest-slippage` merged) gave the spot benchmark **zero slippage**. Spot replays now carry slippage in
`BacktestPositionTermsDomain`, and the PRD says the benchmark pays "the same entry cost and slippage as this replay". So
`BacktestPositionTermsDomain.BuyAndHold` passes its own `slippage` (`PT:60-66`), exactly like the contract terms. Covered by
`T:100` ("a spot replay's slippage moves the buy", +19.88%) and falsified (zero-slippage mutant killed).

## Clauses

`Test audit` / `Code audit` are Claude's shadow verdict. `Jev test` / `Jev code` are Jev's pick and confidence. `Status` and `Route` come from `jev_audit.py` as returned.

| ID | Clause | Spec-expected (oracle) | Impl | Test | Test audit | Code audit | Jev test | Jev code | Status | Route |
|----|--------|------------------------|------|------|------------|------------|----------|----------|--------|-------|
| AC-1 | 策略輸給買進持有 | 100→120, strategy +15%: benchmark +20%, excess −5 pts | BH:72-93 | T:62 | asserts-oracle | produces-oracle | asserts-oracle 0.95 | produces-oracle 0.53 | ✅ conforms | escalate (low confidence) |
| AC-2 | 策略在下跌行情裡贏過買進持有 | 100→75, strategy −3%: benchmark −25%, excess +22 pts | BH:72-93 | T:63 | asserts-oracle | produces-oracle | asserts-oracle 0.97 | unclear 0.27 | ❔ unclear | escalate (disagree) |
| AC-3 | 行情原地不動 | 100→100, strategy 0%: benchmark 0%, excess 0 | BH:72-93 | T:64, T:81 | asserts-oracle | produces-oracle | asserts-oracle 0.97 | produces-oracle 0.60 | ✅ conforms | recheck (mid confidence) |
| AC-4 | 策略只押一成，對照線仍然全押 | 10% sizing, 100→120: benchmark +20% | PT:60-66, BH:40-56 | T:172 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.45 | ✅ conforms | escalate (low confidence) |
| AC-5 | 只做空的合約策略，對照線仍然做多 | contract short-only, 100→120: benchmark +20% | CT:90-92, CS:54-118 | T:234 | asserts-oracle | produces-oracle | asserts-oracle 1.00 | unclear 0.36 | ❔ unclear | escalate (disagree) |
| AC-6 | 收盤成交時以第一格收盤買進 | close fill: buys at 100, +20% | SS:73 | T:155 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.56 | ✅ conforms | escalate (low confidence) |
| AC-7 | 下一格開盤成交時以第二格開盤買進 | next-open fill: buys at 102, ≈ +17.65% | SS:58-62, CS:92 | T:165, T:257 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.60 | ✅ conforms | recheck (mid confidence) |
| AC-8 | 中途下跌 | 100,80,120: benchmark drawdown 20%, return +20% | BH:58-71 + equity curve | T:65 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.25 | ✅ conforms | escalate (low confidence) |
| AC-9 | 一路上漲 | 100,110,120: benchmark drawdown 0% | BH:58-71 | T:66 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | unclear 0.45 | ❔ unclear | escalate (disagree) |
| AC-10 | 付進場成本 | entry 0.1%: stake ≈ 9,990.01, stake + cost = 10,000; ≈ +19.88% | BH:50-55 | T:98 | asserts-oracle | produces-oracle | asserts-oracle 0.92 | produces-oracle 0.52 | ✅ conforms | escalate (low confidence) |
| AC-11 | 出場成本不預扣 | entry 0.1%, exit 0.3%: ≈ +19.88% | BH:58-71 | T:99 | asserts-oracle | produces-oracle | asserts-oracle 0.81 | diverges 0.35 | 🔴 violation | escalate (violation) |
| AC-12 | 合約重演套滑點 | contract slippage 0.1%: buys at 100.1, ≈ +19.88% | CT:90-92, BH:44-47 | T:240 | asserts-oracle | produces-oracle | asserts-oracle 0.91 | produces-oracle 0.12 | ✅ conforms | escalate (low confidence) |
| AC-13 | 不跟槓桿、不收付資金費率 | 10x + funding settlement, 100→120: +20% | CT:90-92, CS:54-118 | T:275 | asserts-oracle | produces-oracle | asserts-oracle 0.96 | unclear 0.57 | ❔ unclear | escalate (disagree) |
| AC-14 | 深跌也不會被強平 | contract 100, low 5, close 60: −40%, drawdown 95% | BH:58-71, CS:97,109 | T:250 | asserts-oracle | produces-oracle | asserts-oracle 0.97 | unclear 0.39 | ❔ unclear | escalate (disagree) |
| AC-15 | 三張成績單各自從自己的第一個成交時刻買進 | 100,110,120,90 split at bar 3: −10% / +10% / −25% | SS:48, CS:54 (one per segment walk) | T:186, T:289 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | unclear 0.76 | ❔ unclear | escalate (disagree) |
| AC-16 | 沒有驗證起點 | only the whole card, carrying the benchmark | SS:90 | T:197 | asserts-oracle | produces-oracle | asserts-oracle 0.99 | produces-oracle 0.65 | ✅ conforms | recheck (mid confidence) |
| AC-17 | 某一段沒有任何成交時刻 | next-open, one-bar validation: 0% / 0% | SS:58-65, BH:61-71 | T:205 | asserts-oracle | produces-oracle | asserts-oracle 1.00 | unclear 0.16 | ❔ unclear | escalate (disagree) |
| AC-18 | 這一刀之前完成的回測輪次 | old run: no three figures; other figures unchanged | dto/backtest_buy_and_hold_benchmark_dto.go:5-11 (`omitempty` pointers), entities/backtest_run_result.go:8-9 | T:305 | asserts-oracle | produces-oracle | asserts-oracle 0.91 | produces-oracle 0.32 | ✅ conforms | escalate (low confidence) |
| AC-19 | 同一份要求再送一次 | a new run carries the three figures | SS:90, CS:118 | ST:17 (all four replays) | asserts-oracle | produces-oracle | asserts-oracle 0.88 | produces-oracle 0.52 | ✅ conforms | escalate (low confidence) |
| BR-1 | 超額報酬 ＝ 策略總報酬率 − 買進持有總報酬率；策略一筆交易都沒有時 ＝ 0% − 買進持有 | excess in points; no trades → −benchmark | BH:74-93 | T:67, T:62-64 | asserts-oracle | produces-oracle | asserts-oracle 0.53 | produces-oracle 0.67 | ✅ conforms | escalate (low confidence) |

### Rechecks (Status left as the script set it)

Jev confirmed every test (`asserts-oracle` on all 20); every `unclear`/`diverges` is on the **code** side, at confidence ≤ 0.76, with the code spread across
`BH` + `SS`/`CS` + the position terms + `BacktestEquityCurveDomain` (Jev sees only the cited ranges). Re-read and corroborated by running each mapped test:

- **AC-11 (Jev: diverges 0.35):** `Record` values `remainingCash + stake × close ÷ entryPrice` (`BH:61-71`); no exit cost appears anywhere on the benchmark path. Deducting 0.3% exit would give ≈ +19.52%, and `T:99` pins 0.1988 at 4 places. Mapped test green.
- **AC-2, AC-5, AC-9, AC-13, AC-14, AC-15, AC-17 (Jev: unclear):** each mapped test green; 15 hand-made mutants over `BH`, both `BuyAndHold` factories and both simulations were all killed during implementation (skip-if-holding, slippage, positive-price guard, stake, entry cost, excess sign, capital guard, both slippage sources, both fill sites per simulation, both `Record` sites).

## Orphans (code with no clause)

| Code | Description | Verdict |
|------|-------------|---------|
| BH:46-48 | A non-positive fill price does not buy; the next fill does | undocumented guard (mirrors `OpenFor`); harmless, tested at T:125 |
| BH:83-87 | Initial capital ≤ 0 → excess 0 | undocumented guard; such requests are refused upstream; tested at T:147 |

No out-of-scope item is implemented (no benchmark curve, no ratios for the benchmark, no back-fill of old runs).

## Summary

- Conforms: 12/20 clauses ✅ (60%) by the script; all 20 conform by Claude's shadow audit
- Violations: AC-11 (Jev code 0.35 — see recheck; Claude: produces-oracle)
- Mis-asserted: none
- Partial: none
- Gaps: none
- Unclear: AC-2, AC-5, AC-9, AC-13, AC-14, AC-15, AC-17 (Jev code only; tests confirmed)
- Orphans: 2 (defensive guards)
- Jev: ran on 20 clauses
- Needs James: AC-11 (violation, low-confidence), AC-2/5/9/13/14/15/17 (disagree), AC-1/4/6/8/10/12/18/19, BR-1 (low confidence)

Ceiling: static conformance audit against the PRD acceptance criteria; it judged test assertions and code paths against the spec's expected outcome and ran only the mapped tests as corroboration.
