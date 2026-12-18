# Test Plan — 現貨回測的滑點（go-trading）

**Mode:** code-first

Common setup unless stated: spot, all-in, initial capital 10100, first bar closes at 100 saying buy, slippage 1, no costs.
Tests live in `internal/domain/models/domains/tests/backtest_slippage_simulation_test.go` unless noted.

| ID | Story | Case | Expected outcome | Status |
|----|-------|------|------------------|--------|
| C1 | US-02 | Signal entry slips up | entry 101 (100 units — shown by C2's profit) | done |
| C2 | US-02 | Signal exit at 110 slips down | exit 108.9, profit 790, final 10890 | done |
| C3 | US-02 | Same bars, slippage blank | entry 100, exit 110, final 11110 | done |
| C4 | US-02 | Flat round trip at 100 | exit 99, profit -200, win rate 0 | done |
| C5 | US-02 | nextOpen fill, next open 100 | entry 101 (exit next open 110 → 108.9) | done |
| C6 | US-02 | Stop 10% measured from slipped entry | stop at 90.9: low 90.91 does not trigger, low 85 does | done |
| C7 | US-02 | Stop exit, open 95 low 85 | exit 89.991, profit -1100.9 | done |
| C8 | US-02 | Gapped stop, open 80 | exit 79.2 | done |
| C9 | US-02 | Take profit 10%, high 115 | take-profit level 111.1 (high 111.09 does not trigger), exit 109.989, profit 898.9 | done |
| C10 | US-03 | Costs 1/1 + slippage 1, capital 10201 | stake 10100, entry cost 101, entry 101, exit 108.9, exit cost 108.9, profit 580.1, final 10781.1, total cost 209.9 | done |
| C11 | US-03 | Costs only, slippage blank | transaction-cost simulation tests unchanged and green | done |
| C12 | US-04 | Equity curve on the entry bar | 10000 | done |
| C13 | US-04 | Still open at the end, last close 110 | final 11000 | done |
| C14 | US-01 | Slippage -1 | refused, field `slippage`, message contains 「滑點不得為負」 | done |
| C15 | US-01 | Slippage 101 | refused, field `slippage`, message contains 「滑點不得超過 100%」 | done |
| C16 | US-01 | Slippage exactly 100 | replays; entry at twice the close (equity 5050 at close 100) | done |
| C17 | US-01 | Contract refusal wording | contract and spot refusals for 101 have the same field and message | done |
| C18 | US-01 | Trading strategy vs script, slippage 1 | identical closed trades and final equity (entry 101, exit 108.9) | done |
| C19 | US-01 | Trading strategy slippage -1 | refused on field `slippage` | done |
| C20 | US-01 | Assistant names slippage 1 (closes 100→120) | entry 101, exit 118.8, profit 1780, final 11880; blank → 100/120/12120 (assistant query tests) | done |
| C21 | US-01 | HTTP `/backtests` slippage -1 | 400, field `slippage` (controller tests) | done |
| C22 | US-01 | HTTP `/trading-strategies/{id}/backtests` slippage 101 | 400, field `slippage` (controller tests) | done |
| C23 | US-01 | Contract replays unchanged | every existing contract backtest test green without assertion changes | done |
| C24 | US-05 | Live comparison and bot position plan unchanged | existing tests green without assertion changes | done |
