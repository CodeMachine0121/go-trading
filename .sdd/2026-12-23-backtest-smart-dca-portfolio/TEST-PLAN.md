# Test Plan — Smart DCA & Portfolio Backtest

**Mode:** code-first. Expected outcomes were pinned from the PRD, the brief's examples and the ARCH contract before the code was written.

| ID | Story | Case | Expected outcome | Status |
|----|-------|------|------------------|--------|
| C1 | US-05 | No execution mode | report JSON equals the one captured before this feature | done |
| C2 | US-05 | `singlePosition` named | same JSON as C1 | done |
| C3 | US-05 | Single position with a recurring deposit, an order sizing or scale-in on | 400, field `recurringDeposit` / `orderSizing` / `allowScaleIn` | done |
| C4 | US-05 | Unknown execution mode | 400, field `executionMode` | done |
| C5 | US-05 | Contract submit with any new field, both routes | 400, says only spot backtests support it; no run saved | done |
| C6 | US-01 | Monthly deposit 10000 on the first trading day | cash +10000, remaining budget 10000, total deposited +10000 | done |
| C7 | US-01 | Unspent 3000 when the next deposit lands | budget 10000, cash 13000 | done |
| C8 | US-01 | Stretch starts 15 January | January's deposit lands on 15 January; February's on its first replayed day, once | done |
| C9 | US-01 | Weekly deposit 2500 | lands on the first replayed day of every Monday–Sunday week | done |
| C10 | US-01 | Scale-in: holding, budget 10000, fixed 5000, next open | 5000 spent at the next open, budget 5000, average cost recalculated (spent ÷ units) | done |
| C11 | US-01 | Half of remaining budget, two signals | 5000 then 2500 | done |
| C12 | US-01 | Budget 3000, tranche 5000 | 3000 spent, budget 0 | done |
| C13 | US-01 | Budget 0 | no order | done |
| C14 | US-01 | Scale-in off while holding | no order, budget unchanged | done |
| C15 | US-01 | Sell signal while holding | units unchanged, no order | done |
| C16 | US-01 | Forced purchase, last 2 days, next open, budget 5000 | order of 5000, reason `forceDeployAtPeriodEnd`, time = last trading day's open; budget 0 | done |
| C17 | US-01 | Forced purchase, last 1 day, next open | fills at that day's close, inside the month | done |
| C18 | US-01 | Forced purchase filling at the close, last 2 days | fills at the 2nd-to-last day's close | done |
| C19 | US-01 | 0 days, or not stated | no forced purchase | done |
| C20 | US-01 | Ends 15 March with budget left | no forced purchase in March | done |
| C21 | US-01 | Budget already 0 when the window arrives | no order | done |
| C22 | US-01 | N longer than the period | buys on the period's first trading day | done |
| C23 | US-01 | Several candles a day | the decision is the last candle of the Nth-to-last day | done |
| C24 | US-01 | Fee 0.0855%, slippage 0.05%, price 100, spend 10000 | price 100.05, cost 8.5427, units 99.8646, average 100.1355, cash exactly 0 | done |
| C25 | US-01 | Next-open signal on a period's last candle | fills in the next period, after its deposit | done |
| C26 | US-01 | Signal on the final candle, next open | never fills | done |
| C27 | US-01 | Forced days −1 | 400, field `recurringDeposit.forceDeployDaysBeforeEnd`; no run | done |
| C28 | US-01 | Each setting that does not fit | 400 naming its field (12 rows of the outline, plus unknown sizing mode); no run | done |
| C29 | US-01 | Fill timing not stated in DCA | reported as `nextOpen`; an explicit `close` is honoured | done |
| C30 | US-02 | 10000 → 11000, +10000, 21000 → 18900 | twr −0.01 | done |
| C31 | US-02 | 10000 → 11000 after exactly 365 days | xirr 0.10 | done |
| C32 | US-02 | 12 deposits of 10000, final 132000 | total deposited 120000; the xirr balances every deposit with the final value | done |
| C33 | US-02 | Every deposit on the last replayed day | xirr null, gain or no gain | done |
| C34 | US-02 | Final value 0 | xirr null | done |
| C35 | US-02 | An annual rate too large for a number | xirr null | done |
| C36 | US-02 | 5000 at 100 and 5000 at 80, baseline 10000 at 100 | baseline 100, strategy 88.89, reduction 0.1111, 12.5 extra shares | done |
| C37 | US-02 | The strategy never bought | strategy average and reduction null; extra shares −100 | done |
| C38 | US-02 | 15 January – 31 March | monthly lines 2025-02 and 2025-03 | done |
| C39 | US-02 | Whole year | 12 monthly lines | done |
| C40 | US-02 | 4 complete months, 3 gained | win rate 0.75 | done |
| C41 | US-02 | No complete month | win rate null, monthly lines empty | done |
| C42 | US-02 | A flat month | does not count as a gain | done |
| C43 | US-02 | Monthly line | deposited, deployed (costs in), that month's average price, month-end equity, month's return | done |
| C44 | US-02 | Summary in DCA | initial capital 0, total return = twr, win rate null, no closed trades, open count = purchases, excess = twr − buy-and-hold | done |
| C45 | US-03 | 188 before, 47 after, Taiwan stock, no costs | buy-and-hold 0; signals, fills and curve read 47 throughout | done |
| C46 | US-03 | Stock falls to a quarter overnight | earlier prices ÷ 4, earlier volume × 4, later candles untouched | done |
| C47 | US-03 | 1-for-5 reverse split (10 → 50) | earlier prices × 5, volume ÷ 5 | done |
| C48 | US-03 | Two splits | factors multiply | done |
| C49 | US-03 | Crypto pair halves | unchanged | done |
| C50 | US-03 | A normal limit-down day; a ratio far from a whole number; a gap over 15 days; a fall inside one day | unchanged | done |
| C51 | US-03 | q ÷ n exactly 0.90 and 1.10 | recognised | done |
| C52 | US-04 | 3 symbols, 0.5/0.3/0.2 | one run saved, symbol `0050,2330,2454`; one combined report | done |
| C53 | US-04 | 100000 at 0%, +20%, +30% | final equity 112000, total return 0.12 | done |
| C54 | US-04 | Weights 0.999, 1.001 / 0.9989, 1.0011 | accepted / 400 naming the sum | done |
| C55 | US-04 | Each unusable portfolio | 400 naming its field; no run | done |
| C56 | US-04 | Deposit 10000 at 0.5/0.3/0.2 | 5000, 3000, 2000 | done |
| C57 | US-04 | Weights summing 0.999 | the shares still add up to the whole amount | done |
| C58 | US-04 | 2454 has no candles | run failed, reason names 2454 | done |
| C59 | US-04 | 3 by 3 correlation | diagonal 1, symmetric; +1 for moving alike, −1 for opposite; null without variation or with fewer than 2 shared returns | done |
| C60 | US-04 | One symbol misses a candle, or starts later | keeps its last value; before its first candle its undeployed share | done |
| C61 | US-04 | DCA portfolio | combined twr and xirr; baseline comparison null on top, present per symbol; monthly average price null | done |
| C62 | US-04 | Statistics of a portfolio | trade count summed; win rate recomputed from all trades; every closed trade names its symbol | done |
| C63 | US-04 | Portfolio over its time allowance, or cancelled | fails with the allowance reason; no report | done |
| C64 | US-04 | A trading strategy portfolio | same as a script portfolio | done |
| C65 | — | A run stored before this release | still decodes, with nothing new set | done |
| C66 | US-02 | Years without a deposit before the first one | xirr null or the true rate; the empty candles change nothing | done |
| C67 | US-03 | The split falls on the candle the stretch stops before (script, trading strategy, portfolio of either) | prices stay at 188; nothing is adjusted | done |
| C68 | US-05 | Contract submit with a portfolio and no `symbol`, both routes | 400, field `portfolio.symbols`, says only spot backtests support it | done |
| C69 | US-04 | A shorter symbol after a longer one | its progress is still written along the way | done |
| C70 | US-04 | Returns too large to compute a correlation from | null | done |
| C71 | US-01 | Scaling in at another price, costs included | average cost is recalculated on that order | done |
| C72 | US-05 | Run list rows | whole row pinned; `executionMode` is the only addition; DCA (portfolio and trading strategy included) reads `dcaAccumulation`, the rest `singlePosition` | done |
