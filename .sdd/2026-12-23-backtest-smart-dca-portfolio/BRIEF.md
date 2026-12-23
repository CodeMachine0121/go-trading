# Smart DCA & Portfolio Backtest — Requirements Brief

## Goal

Today a backtest puts one lump sum to work, all in or all out, and may only open when flat. That cannot answer whether a Smart DCA works: a fixed amount arrives every month, is bought in tranches when the strategy says buy, and whatever is left is bought before the month ends. This feature lets a backtest replay exactly that, judges it with returns that do not mistake deposits for profit, compares it with buying blindly on the first trading day, stops stock splits from distorting any figure, and lets several symbols be replayed together as one weighted portfolio in a single backtest run.

## Requirements

### 1. Recurring deposits and accumulation (P0)

- A backtest is either **single position** (as today, and the default) or **DCA accumulation**.
- In DCA accumulation the account starts empty. A fixed amount is deposited on the first trading day of every month (or every week).
- Each deposit raises the available cash and the total deposited capital, and resets the period's remaining budget to one deposit.
- A buy signal buys one tranche: a fixed amount, or half of the remaining budget. Holding a position does not prevent it unless scale-in is switched off.
- Trading fee and slippage come out of the amount being spent, so cash never goes below zero.
- When the last N trading days of the period begin, the whole remaining budget is bought and the order says it was a forced period-end purchase.

### 2. Cash-flow-adjusted performance (P0)

- Report the total deposited capital, the time-weighted return, the annualised money-weighted return, one line per complete trading month, and the share of those months that gained.
- Replay a baseline beside the strategy that spends every deposit in full on the day it arrives. Compare average costs and shares accumulated.

### 3. One adjusted price series (P1)

- Signals, fills, the equity curve and both comparisons (buy-and-hold and first-day DCA) read the same prices, restored for splits. Dividends are not restored (see A28).

### 4. Portfolio backtest (P2)

- Several symbols with weights are replayed as one backtest run, which counts once against the owner's limit.
- The report combines the equity curve, the total trade count, the Sharpe and Calmar ratios, and shows how the symbols correlate.

### 5. Compatibility

- A backtest that asks for nothing new behaves and reports exactly as before.
- Weights that do not add up to 1, and a negative forced-purchase day count, are refused on the spot and leave no backtest run behind.

## Examples (Specification by Example)

### Rule: a deposit lands on the first trading day of each period
| # | Given (only relevant data) | When | Then |
|---|---|---|---|
| 1 (happy) | Monthly deposit 10,000; cash 0 | The first trading day of a month arrives | Cash +10,000; remaining budget 10,000; total deposited +10,000 |
| 2 (boundary) | The 1st is a holiday | The month's first actual trading day arrives | The deposit lands that day, once |
| 3 (boundary) | Last month left 3,000 unspent, no forced purchase | The next deposit lands | Remaining budget is 10,000, not 13,000; the 3,000 stays as cash |
| 4 (boundary) | The backtest starts on 15 January | The first replayed trading day arrives | January's deposit lands on that day |

### Rule: a buy signal buys one tranche
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | Holding; scale-in on; budget 10,000; tranche 5,000 | Buy signal | 5,000 is spent at the next open; budget 5,000; average cost is recalculated |
| 2 (happy) | Half-of-budget tranches; budget 10,000 | Two buy signals | 5,000 then 2,500 are spent |
| 3 (boundary) | Budget 3,000; tranche 5,000 | Buy signal | The remaining 3,000 is spent |
| 4 (exception) | Budget 0 | Buy signal | Nothing is bought |
| 5 (exception) | Holding; scale-in off | Buy signal | Nothing is bought |
| 6 (exception) | Holding | Sell signal | Nothing is sold |

### Rule: costs come out of the amount spent
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | Fee 0.0855%, slippage 0.05%, price 100, spend 10,000 | The purchase fills | Paid price 100.05; fee about 8.54; about 99.86 shares; cash falls by exactly 10,000 |
| 2 (boundary) | Cash 10,000, spend 10,000 | The purchase fills | Cash is 0, never negative |

### Rule: the remaining budget is bought before the period ends
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | Last 2 days; budget 5,000 | The second-to-last trading day arrives | 5,000 is spent as a forced period-end purchase; budget 0 at month end |
| 2 (boundary) | Last 1 day | The last trading day arrives | The purchase still happens within that month |
| 3 (boundary) | Last 0 days | The month ends | No forced purchase |
| 4 (exception) | Budget already 0 | The window arrives | No order |
| 5 (exception) | Last −1 days | The backtest is submitted | Refused, saying the count cannot be negative |
| 6 (exception) | The backtest stops mid-month | The last replayed day passes | No forced purchase for that unfinished month |

### Rule: returns ignore deposits
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | 10,000 grows to 11,000; 10,000 is deposited; 21,000 falls to 18,900 | The report is made | Time-weighted return −1% (1.10 × 0.90 − 1) |
| 2 (happy) | One deposit of 10,000; 365 days later the account is worth 11,000 | The report is made | Money-weighted annual return 10% |
| 3 (happy) | 12 deposits of 10,000; final value 132,000 | The report is made | Total deposited 120,000; the profit is 12,000, not 132,000 |
| 4 (exception) | All money arrived on the last replayed day | The report is made | Money-weighted annual return is "cannot be worked out" |

### Rule: compare with first-day DCA
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | Price 100 on the first day, 80 later; the strategy spends 5,000 at each; no costs | The report is made | Baseline cost 100; strategy cost 88.89; 11.11% cheaper; 12.5 more shares |
| 2 (boundary) | The strategy never bought | The report is made | The strategy's average cost and the reduction are "cannot be worked out" |
| 3 (boundary) | Backtest from 1 January to 31 December | The report is made | 12 monthly lines |
| 4 (boundary) | Backtest from 15 January to 31 March | The report is made | 2 monthly lines (February, March) |

### Rule: prices are restored for splits
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | 188 before a 1-for-4 split, 47 after | The backtest runs | Buy-and-hold shows about 0%, not −75% |
| 2 (boundary) | No split in the replayed prices | The backtest runs | Every figure is identical to before |
| 3 (exception) | A crypto pair halves overnight | The backtest runs | The fall is kept as a real loss |

### Rule: a portfolio is one run
| # | Given | When | Then |
|---|---|---|---|
| 1 (happy) | 0050, 2330, 2454 at 0.5, 0.3, 0.2 | Submitted | One run, one slot; a combined report |
| 2 (boundary) | Weights add up to 0.999 or 1.001 | Submitted | Accepted |
| 3 (exception) | Weights add up to 0.9 | Submitted | Refused, saying what they add up to |
| 4 (exception) | 3 symbols, 2 weights; or a repeated symbol | Submitted | Refused |
| 5 (happy) | Monthly deposit 10,000 at those weights | A month begins | 5,000, 3,000 and 2,000 are deposited |

## Assumptions and Decisions

There was nobody to ask, so every open question was settled with the conventional choice below.

| # | Question | Decision | Why |
|---|---|---|---|
| A1 | What does a sell signal do in DCA accumulation? | Nothing; the mode only accumulates | The source describes no selling, and sale proceeds would have no budget to belong to |
| A2 | Stop-loss and take-profit in DCA accumulation? | Refused | Same reason; ignoring them silently would mislead |
| A3 | Initial capital in DCA accumulation? | Not needed; anything above zero is refused | The source's total principal is deposits only. An extra sum would sit idle and distort the returns |
| A4 | Existing "how much per position" setting in DCA accumulation? | Refused; the tranche setting replaces it | Two sizes for one order would contradict each other |
| A5 | Scale-in not stated? | On in DCA accumulation | Accumulating is the point of the mode |
| A6 | Fill timing not stated? | Next open in DCA accumulation; close, as today, in single position | The source's scale-in scenario fills at the next open |
| A7 | Tranche larger than the remaining budget? | Spend what remains | Normal for DCA; skipping would leave the budget unused |
| A8 | Unspent budget when a new period starts? | Stays as cash and no longer counts as budget | The source says the budget is *reset* |
| A9 | Forced-purchase days not stated, or 0? | No forced purchase | Zero days is an empty window |
| A10 | Window longer than the period? | Buy on the period's first trading day | The whole period is inside the window |
| A11 | Weekly deposits? | A period is a Monday–Sunday week; the forced purchase uses the week's last N trading days; monthly lines stay monthly | One rule for both intervals |
| A12 | First period starts part-way through? | Deposit on the first replayed trading day | Common backtest practice; otherwise money waits up to a month |
| A13 | What is a complete month? | The requested stretch covers all of its weekday sessions. Exchange holidays are not known in advance | The system has a weekday calendar only |
| A14 | Average cost? | Everything spent, fees and slippage included, ÷ shares | What the shares really cost, as brokers report it |
| A15 | Average cost on a monthly line? | That month's purchases only | It sits beside that month's spending |
| A16 | Whole shares or fractions? | Fractions, as every backtest here already does | The source's sample shows 14.2 shares |
| A17 | What do the existing return, drawdown and risk ratios mean in DCA accumulation? | They follow the time-weighted return | A deposit must not look like a gain or hide a drawdown |
| A18 | Buy-and-hold in DCA accumulation? | Unchanged: one lump sum at the first fill, as a rate | The existing definition; first-day DCA has its own comparison |
| A19 | Does price restoration also apply to single-position backtests? | Yes. Without a split nothing changes; with one, the figures are corrected | The −63% defect was seen there. This is the one intended exception to "unchanged" |
| A20 | Where do splits come from? | They are recognised from an overnight price jump that Taiwan's 10% daily limit makes impossible | No split record exists, and none is needed: works on the stored candles alone |
| A21 | Do portfolio weights get rebalanced? | No; each symbol keeps its own share | The bots' fixed capital allocation works the same way |
| A22 | Fixed money amounts in a portfolio? | They are for the whole portfolio and split by weight | Keeps the total equal to what was asked |
| A23 | Portfolio without DCA? | Allowed; initial capital is split by weight | The source offers it independently of the mode |
| A24 | How many symbols? | At most 10, all from one market | Bounds one run's work; markets differ in currency and calendar |
| A25 | One symbol cannot be replayed? | The whole run fails and names the symbol | A partial portfolio would be misleading |
| A26 | Combine with a validation start, parameter sweep or walk-forward validation? | Refused for DCA accumulation and for portfolios | Not requested; the meaning of deposits across windows is undefined |
| A27 | Contract backtests? | Refused | The source is about spot stocks |
| A28 | Are cash dividends restored? | **No.** Decided by the product owner on 23 December 2026: dividends are out of scope, and so is the outside source of recorded corporate events they would need | Only splits caused the reported distortion. A dividend is a small, ordinary-looking fall that cannot be told from a real one without outside records |

## Out of Scope

- Selling, rebalancing or withdrawing in DCA accumulation.
- Restoring cash dividends, and importing recorded corporate events (A28). An ex-dividend fall is reported as a price fall.
- Contract DCA or contract portfolios.
- Sweeps and walk-forward validation over DCA or portfolios.
- A minimum fee per order, and whole-share or board-lot rounding.
- Restoring prices on charts, indicator calculations or live strategy bots.
- Changes to the operator screens or the assistant's own backtest ability.

## Open Decisions

None. All are settled above; A3, A6, A19 and A20 are the ones most worth a second look.

## Context / Background

- Source: *Backtest Engine v2 Extension Spec*, 22 December 2026.
- Reused as is: buy-and-hold benchmark, risk-adjusted returns, trading costs, slippage, fill timing, background backtest runs.
- Stored candles are unadjusted prices, and no split record exists today.
- Recommended stages: clarify → prd → architecture → implement → contract.
