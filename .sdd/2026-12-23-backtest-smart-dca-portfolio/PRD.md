# Product Requirements Document (PRD) — Smart DCA & Portfolio Backtest

**Status:** Finalized (autonomous run; assumptions are in `BRIEF.md`)
**Version:** v1.1 (dividend restoration removed from scope)
**Owner:** James Hsueh
**Stakeholders:** Engineering, QA

---

## 1. Background & Goal (Why & Goal)

- **Problem Statement:** A backtest today uses one lump sum, all in or all out. It cannot replay a Smart DCA. Counting deposits as profit would inflate its return. An unadjusted split made the 0050 buy-and-hold comparison read −63%. One symbol gives only 1–3 trades a year, and testing several uses up the owner's run limit.
- **Expected Outcome:**
  - A Smart DCA can be replayed end to end, with every deposit and purchase visible.
  - Returns exclude deposits, and the report says whether timing beat buying on the first trading day.
  - A split never appears as a gain or loss.
  - Up to 10 symbols are replayed in one backtest run.
  - Existing backtests are unchanged.
- **Out of Scope:** selling, rebalancing and withdrawals in DCA accumulation; contract backtests; sweeps, walk-forward validation and validation starts over DCA or portfolios; minimum fees and whole-share rounding; dividend restoration; adjusted prices on charts, indicator calculations or live bots; screen and assistant changes.

---

## 2. User Personas

- **Primary Role(s):** signed-in quant strategy developer.
- **Usage Context:** submits a backtest, leaves it running, and reads the report later.

---

## 3. User Stories & Acceptance Criteria

Scenarios marked **[Spec]** come from the source specification. The others cover boundaries, compatibility or a recorded assumption.

### US-01 — [priority: P0] Recurring deposits and accumulation
**As a** quant strategy developer, **I want** to simulate a fixed monthly deposit, scale in on signals and buy the remaining budget before month end, **so that** I can validate how a Smart DCA really performs.

```gherkin
Scenario: [Spec] The budget is deposited on the first trading day of each month
  Given a DCA accumulation backtest with a monthly deposit of 10000
  When simulated time reaches the first trading day of a new month
  Then available cash increases by 10000
  And the month's remaining budget is reset to 10000
  And total deposited capital increases by 10000

Scenario: [Spec] Scaling in on a signal while holding a position
  Given the account already holds 0050 and scale-in is on
  And the month's remaining budget is 10000
  And each tranche is a fixed 5000
  When the strategy says buy on the 10th trading day of the month
  Then 5000 is spent on shares at the next open, fee and slippage included
  And the month's remaining budget becomes 5000
  And the position's weighted average cost is recalculated

Scenario: [Spec] The remaining budget is bought in the last N trading days
  Given the forced purchase covers the last 2 trading days
  And today is the month's second-to-last trading day
  And the month's remaining budget is 5000
  When the day's closing or the next opening match is made
  Then the whole remaining 5000 is spent on the symbol
  And the order's reason is a forced period-end purchase
  And the month's remaining budget is 0 at month end

Scenario: Unspent budget does not roll over
  Given no forced purchase and 3000 of last month's budget unspent
  When the next deposit of 10000 lands
  Then the remaining budget is 10000
  And available cash is 13000

Scenario: A stretch starting mid-month still gets that month's deposit
  Given the backtest starts on 15 January
  When the first replayed trading day arrives
  Then January's deposit lands on that day

Scenario: Weekly deposits
  Given a weekly deposit of 2500
  When the first trading day of a new week arrives
  Then available cash increases by 2500
  And the remaining budget is reset to 2500

Scenario: Half-of-budget tranches
  Given each tranche is half of the remaining budget, which is 10000
  When the strategy says buy twice in the month
  Then 5000 is spent first and 2500 second

Scenario: A tranche larger than the remaining budget
  Given a remaining budget of 3000 and a fixed tranche of 5000
  When the strategy says buy
  Then 3000 is spent and the remaining budget becomes 0

Scenario: Scale-in switched off
  Given the account holds a position and scale-in is off
  When the strategy says buy
  Then nothing is bought and the remaining budget is unchanged

Scenario: A sell signal does not sell
  Given the account holds a position in a DCA accumulation backtest
  When the strategy says sell
  Then the number of shares held is unchanged

Scenario: The forced purchase on the last day stays inside the month
  Given the forced purchase covers the last 1 trading day and 5000 remains
  When the month's last trading day ends
  Then 5000 was spent within that month and the remaining budget is 0

Scenario: Zero forced-purchase days
  Given the forced purchase covers the last 0 trading days and 5000 remains
  When the month ends
  Then no forced purchase was made

Scenario: No forced purchase in a month the backtest does not finish
  Given the backtest ends on 15 March with 5000 of March's budget remaining
  When the report is made
  Then March has no forced purchase

Scenario: Costs are taken out of the amount spent
  Given an entry fee of 0.0855%, slippage of 0.05% and a price of 100
  And cash and remaining budget are both 10000
  When 10000 is spent
  Then the price paid is 100.05, the fee is about 8.54 and about 99.86 shares are bought
  And available cash is 0, not negative

Scenario: A negative forced-purchase day count is refused
  When I submit a backtest whose forced purchase covers the last -1 trading days
  Then it is refused on the spot, saying the count cannot be negative
  And no backtest run is added

Scenario Outline: Settings that do not fit DCA accumulation are refused
  When I submit a DCA accumulation backtest with <setting>
  Then it is refused on the spot, naming <setting>
  And no backtest run is added

  Examples:
    | setting                              |
    | no recurring deposit                 |
    | a deposit amount of 0                |
    | an unknown deposit interval          |
    | an unknown deposit day               |
    | no tranche size                      |
    | a fixed tranche of 0                 |
    | an initial capital above 0           |
    | a single-position size               |
    | a stop-loss or take-profit distance  |
    | a validation start                   |
    | a parameter sweep                    |
    | a walk-forward validation            |
```

### US-02 — [priority: P0] Cash-flow-adjusted performance
**As a** quant strategy developer, **I want** returns that ignore deposits and a comparison with first-day DCA, **so that** I know what timing was worth.

```gherkin
Scenario: [Spec] Time-weighted and money-weighted returns are computed correctly
  Given 12 monthly deposits of 10000 and a final account value of 132000
  When the performance report is made
  Then total deposited capital is 120000
  And the time-weighted return is the chained product of the returns between deposits
  And the money-weighted return is the annual rate that balances every deposit, on its date, with the final value

Scenario: [Spec] The first-day DCA comparison is always included
  Given a Smart DCA backtest that completed
  When the report is made
  Then a baseline that spends the full deposit on each month's first trading day was replayed beside it
  And the report shows the strategy's average cost, the baseline's average cost and the cost reduction
  And there is one monthly line for each complete trading month covered

Scenario: Time-weighted return across one deposit
  Given 10000 grows to 11000, another 10000 is deposited, and 21000 falls to 18900
  When the report is made
  Then the time-weighted return is -1%

Scenario: Money-weighted return of a single deposit
  Given 10000 is deposited and the account is worth 11000 exactly 365 days later
  When the report is made
  Then the money-weighted return is 10%

Scenario: A money-weighted return that cannot be worked out
  Given the only deposit landed on the last replayed day
  When the report is made
  Then the money-weighted return is shown as not available

Scenario: Cheaper average cost and extra shares
  Given a price of 100 on the first trading day and 80 later, with no costs
  And the strategy spends 5000 at each price
  When the report is made
  Then the baseline's average cost is 100 and the strategy's is about 88.89
  And the cost reduction is about 11.11% and 12.5 more shares were accumulated

Scenario: The strategy never bought
  Given no buy signal and no forced purchase
  When the report is made
  Then the strategy's average cost and the cost reduction are shown as not available

Scenario: Partial months have no monthly line
  Given the backtest runs from 15 January to 31 March
  When the report is made
  Then the monthly lines are February and March

Scenario: Monthly win rate
  Given 4 complete months, 3 of which gained
  When the report is made
  Then the monthly win rate is 75%
```

### US-03 — [priority: P1] One adjusted price series
**As a** quant strategy developer, **I want** splits restored everywhere at once, **so that** no comparison is distorted.

```gherkin
Scenario: [Spec] A split does not distort the comparison
  Given 0050 had a 1-for-N split within the stretch
  When daily candles are loaded and buy-and-hold is computed
  Then signals, fill prices, the equity curve and buy-and-hold all use the same adjusted prices
  And the buy-and-hold total return shows no abnormal loss such as -63% caused by the split

Scenario: A 1-for-4 split with an unchanged value
  Given 0050 closes at 188 before a 1-for-4 split and trades at 47 after it
  When buy-and-hold is computed without costs
  Then its total return is 0%

Scenario: A split is recognised from the prices alone
  Given a Taiwan stock's price falls to a quarter between two trading days
  When the backtest runs
  Then the fall is treated as a 1-for-4 split

Scenario: A real crash is kept
  Given a crypto pair's price halves overnight
  When the backtest runs
  Then the loss is reported in full
```

### US-04 — [priority: P2] Portfolio backtest
**As a** quant strategy developer, **I want** several weighted symbols in one backtest, **so that** I get enough trades without using up my run limit.

```gherkin
Scenario: [Spec] Several weighted symbols in one run
  Given the symbols 0050, 2330 and 2454 with weights 0.5, 0.3 and 0.2
  When the backtest runs
  Then all three are replayed in a single backtest run that counts once against my limit
  And the report has the combined equity curve, total trade count, Sharpe ratio and Calmar ratio

Scenario: The symbols' correlation is reported
  Given a completed portfolio backtest of 3 symbols
  When I read the report
  Then it has a 3 by 3 correlation matrix whose diagonal is 1

Scenario Outline: The weights' tolerance
  When I submit a portfolio whose weights add up to <sum>
  Then it is <outcome>

  Examples:
    | sum    | outcome                                          |
    | 0.999  | accepted                                         |
    | 1.001  | accepted                                         |
    | 0.9989 | refused on the spot, saying what they add up to  |
    | 1.0011 | refused on the spot, saying what they add up to  |

Scenario Outline: An unusable portfolio is refused
  When I submit a portfolio with <problem>
  Then it is refused on the spot, naming <problem>
  And no backtest run is added

  Examples:
    | problem                             |
    | a different number of weights       |
    | a repeated symbol                   |
    | a weight of 0 or less               |
    | no symbols                          |
    | 11 symbols                          |
    | symbols from different markets      |
    | a validation start                  |
    | a parameter sweep                   |
    | a walk-forward validation           |

Scenario: Deposits are split by weight
  Given a monthly deposit of 10000 and weights 0.5, 0.3 and 0.2
  When a month's first trading day arrives
  Then 5000, 3000 and 2000 are deposited for the three symbols

Scenario: A symbol that cannot be replayed
  Given 2454 has no candles in the stretch
  When the portfolio backtest runs
  Then the run fails and its reason names 2454
```

### US-05 — [priority: P0] Existing backtests are unchanged
**As a** current user, **I want** my backtests to behave as before, **so that** nothing I rely on breaks.

```gherkin
Scenario: [Spec] No execution mode, or single position
  Given a backtest that names no execution mode, and the same one naming single position
  And neither stretch contains a split
  When both run
  Then both reports equal the report made before this feature, with no item added or removed

Scenario: The run list says how each run spends its money
  Given a DCA accumulation run, a DCA accumulation portfolio run, a run that named no execution mode and a contract run
  When I list my backtest runs
  Then the first two are marked DCA accumulation and the others single position
  And the portfolio run shows all its symbols
  And every row still carries everything it did before, with the execution mode as the only addition

Scenario: DCA settings without DCA accumulation
  When I submit a single-position backtest that also has a recurring deposit
  Then it is refused on the spot, saying recurring deposits need DCA accumulation

Scenario: Contract backtests
  When I submit a contract backtest with DCA accumulation or a portfolio
  Then it is refused on the spot, saying only spot backtests support it
  And a portfolio is refused that way even when no single symbol is named
```

---

## 4. Business Flow & Logic

- **Flow:** submit → judged on the spot → queued as one backtest run → replayed in the background → report read from the run.
- **Order of events within one candle:** deposit first, then purchases at the open, then purchases at the close, then the account is valued.
- **Core Business Rules:**
  - Period: a calendar month, or a Monday–Sunday week, in the market's own time zone.
  - Forced purchase: decided at the end of the Nth-to-last trading day. It fills at that close, or at the next open when that is still in the period.
  - Average cost = everything spent, costs included ÷ shares bought.
  - Cost reduction = (baseline average − strategy average) ÷ baseline average.
  - Extra shares = strategy shares − baseline shares.
  - Time-weighted return: multiply (1 + return) over every stretch between deposits, then subtract 1. Cash waiting to be spent counts as part of the account.
  - Money-weighted return: actual days ÷ 365.
  - Monthly win rate = months that gained ÷ complete months; not available without a complete month.
  - Earlier prices are scaled to the latest price in the replayed stretch.
  - Correlation: daily closing returns on days both symbols traded; not available when it cannot be computed.
- **Edge Cases:**
  - Cancelling, restarts, time limits and retention follow the existing backtest run rules.
  - A split is recognised from an overnight jump that the market's daily price limit makes impossible. A market without a daily price limit is never adjusted.

---

## 5. UI/UX Design & Interaction

N/A — no screen changes in this release.

---

## 6. Non-Functional Requirements

- **Performance:** a portfolio's symbols are replayed one after another inside one run and share the existing background time limit. Each symbol keeps the existing candle ceiling.
- **Security:** sign-in and owner-only access are unchanged.
- **Accuracy:** money and shares use exact decimals. Rates may be approximate.
- **Compatibility:** backtest runs stored before this release stay readable.
- **Analytics / Tracking:** N/A.

---

## 7. Dependencies & Risks

- **External Dependencies:** none.
- **Known Risks:** splits are inferred from prices, not looked up; exchange holidays are unknown, so a stretch starting just after a holiday on the 1st treats that month as partial.

---

## 8. Appendix

- `BRIEF.md` (examples and assumptions)
- Source: *Backtest Engine v2 Extension Spec*, 22 December 2026
