# Smart DCA & Portfolio Backtest — Architecture Design

**Status:** Confirmed (autonomous run; decisions are in `BRIEF.md` A1–A28 and §8)
**Source PRD:** `.sdd/2026-12-23-backtest-smart-dca-portfolio/PRD.md`
**Tech context:** Go · Gin · GORM (Postgres) · Clean / Onion · mockgen · background backtest runs

---

## 1. Design Goal & Guiding Principle

- **In one sentence:** the two spot submit routes accept an execution mode, a recurring deposit, a tranche size and an optional portfolio; the request stays **one** backtest run, and its report gains cash-flow, baseline and portfolio blocks only when they were asked for.
- **Guiding principle:** **keep the single-position path closed.** DCA gets its own account and simulation beside `BacktestAccountDomain` and `BacktestSimulationDomain`, with no mode branches inside them. The two paths share the parts that already mean the same thing: costs, slippage, fill timing, equity curve, risk ratios and buy-and-hold.
- **Two ideas do most of the work:**
  1. **Unit-value curve.** Start at 1 and grow it by each candle's deposit-free return. Its total return *is* the TWR. Feeding it to the existing `BacktestEquityCurveDomain` with initial capital 1 gives drawdown, Sharpe, Sortino and Calmar without new formulas.
  2. **Adjust once, before aggregation.** Stored one-minute candles are adjusted right after they are read. Every later step then sees one series, and no later step knows that adjustment exists.

---

## 2. Change Scope

| Area | Action | What / Why |
| :--- | :--- | :--- |
| `controller/models` | **Add** `backtest_execution_request.go`, `recurring_deposit_request.go`, `order_sizing_request.go`, `backtest_portfolio_request.go`. **Modify** the four backtest request models | Bind the new fields. Contract models bind them only to refuse them |
| `controller` | **Modify** `BacktestController`, `TradingStrategyBacktestController` | Pass the portfolio on. Existing 400 mapping is reused |
| `application` | **Modify** `BacktestApplication`, `TradingStrategyBacktestApplication` | Validate the portfolio before queueing |
| `domain/models/domains` | **Add** the domain models in §3. **Modify** `BacktestDomain`, `BacktestRunDomain`, `BacktestPositionTermsDomain`, `MarketDomain`, `backtest_errors.go` | DCA, cash-flow measurement, adjustment, portfolio |
| `domain/models/{dto,vo,entities}` | **Add** see §3 (no new entity). **Modify** `ClosedTradeDto` (`symbol`, omitted when empty), `BacktestRequestDto`, `TradingStrategyBacktestRequestDto`, `ContractBacktestRequestDto`, `ContractTradingStrategyBacktestRequestDto`, `BacktestRunRequestDto`, `BacktestResultDto`, `BacktestRun` | Carry the request and the report. `BacktestRun.Symbol` widens from 64 to 255 for joined portfolio symbols |
| `domain/service` | **Add** `BacktestPortfolioService`. **Modify** `BacktestService`, `backtestRunner`, `BacktestRunService` | Portfolio replay; one adjustment step; one dispatch branch |
| `cmd/server`, `config` | **Modify** the wiring and the Taiwan market rules | Portfolio service; daily price limit |
| Postman collection, `UL-MAP.md` | **Modify** | Examples; vocabulary |
| `BacktestAccountDomain`, `BacktestSimulationDomain`, `BacktestPositionDomain` | **Not touched** | Guarantees the single-position rules cannot move |
| `BacktestBuyAndHoldDomain`, `BacktestEquityCurveDomain`, `BacktestRiskAdjustedReturnDomain` | **Reused** (at most an accessor for curve points) | Already generic over "initial capital + curve" |
| Sweep, walk-forward, contract replay | **Not touched** | DCA and portfolio are refused there. Spot sweeps and walk-forward get adjusted prices for free through `BacktestService` |
| Stored candles, chart series, indicator calculation, live bots | **Not touched** | Stored prices stay raw; adjustment happens at read time, in backtests only |

---

## 3. New Classes / Modules

### 3.1 Recurring deposits and accumulation (P0)

| Name | Kind | Responsibility | Satisfies |
| :--- | :--- | :--- | :--- |
| `BacktestExecutionDto` | DTO | `ExecutionMode string`, `AllowScaleIn *bool`, `RecurringDeposit *RecurringDepositDto`, `OrderSizing *OrderSizingDto`. One field, `Execution`, on each request DTO. All `omitempty`, so stored requests stay readable | US-01 |
| `DcaPlanDomain` | Domain model | The validated settings. `NewDcaPlanDomain(execution)` applies defaults and refuses bad values with their `field`. Owns `TrancheFrom(remainingBudget)` | US-01 refusals, tranche scenarios |
| `DepositPeriodCalendarDomain` | Domain model | Built from candle open times, market, interval and requested stretch. Answers per candle: does a deposit land here, is this the forced-purchase decision candle, does the next candle stay in this period; and which months are complete | Deposit day, forced window, partial months |
| `DcaAccountDomain` | Domain model | Cash, remaining budget, units, total spent, deposits and orders. `Deposit`, `BuyOnSignal`, `ForceDeploy`, `EquityAt`. Never sells | US-01 |
| `DcaSimulationDomain` | Domain model | Walks the candles once in the order of §4.1, driving the strategy account, the baseline account, the ledger and buy-and-hold | US-01, US-02 |

The baseline is a **second `DcaAccountDomain`** that spends each deposit at once. It needs no class of its own, and it cannot drift from the strategy's cost rules.

### 3.2 Cash-flow measurement (P0)

| Name | Kind | Responsibility | Satisfies |
| :--- | :--- | :--- | :--- |
| `CashFlowLedgerDomain` | Domain model | `Record(time, deposited, equity)` once per candle. Keeps the money curve and the unit-value curve. Answers `TimeWeightedReturn()`, `MoneyWeightedReturn()`, `TotalDepositedCapital()`, monthly returns. Knows nothing about orders | US-02 |
| `DcaPerformanceDomain` | Domain model | Turns ledger, both accounts and calendar into `DcaReportDto`: monthly lines, win rate, baseline comparison | US-02 |
| `DcaReportDto`, `MonthlyStatDto`, `DcaBaselineComparisonDto`, `DcaDepositDto`, `DcaOrderDto` | DTO | Report shape (§5.3). `*DcaReportDto` is embedded in `BacktestResultDto`; a nil pointer adds no JSON keys | US-02, US-05 |
| `DcaOrderReasonVo` | VO | `signal`, `forceDeployAtPeriodEnd` | US-01 |

### 3.3 Adjusted prices (P1)

| Name | Kind | Responsibility | Satisfies |
| :--- | :--- | :--- | :--- |
| `PriceAdjustmentDomain` | Domain model | `NewPriceAdjustmentDomain(market)`; `Adjusted(kCandles) []entities.KCandle`. Holds the factor arithmetic **and** the rule that recognises a split. Returns its input untouched when there is nothing to adjust | US-03 |

Nothing is looked up or stored: there is no corporate-action record, proxy, repository or job.

### 3.4 Portfolio (P2)

| Name | Kind | Responsibility | Satisfies |
| :--- | :--- | :--- | :--- |
| `BacktestPortfolioDto` | DTO | `Symbols`, `Weights`. Stored as `BacktestRunRequestDto.Portfolio` | US-04 |
| `BacktestPortfolioDomain` | Domain model | Validates symbols and weights. `SleeveRequest(index)` returns the ordinary request for one symbol with every money amount scaled | Weights, split deposits, refusals |
| `BacktestSleeveDomain` | Domain model | One symbol's finished replay: result DTO, ledger, buy-and-hold curve, daily closes | — |
| `BacktestPortfolioResultDomain` | Domain model | Merges sleeves into one `BacktestResultDto` and computes correlations | Combined report, correlation |
| `BacktestPortfolioService` | Domain service | Validates the market of every symbol, replays sleeves one by one through `BacktestService`, hands them to the result domain | One run, failing symbol |

A **sleeve** is one symbol's independent share of the portfolio.

---

## 4. Behaviour the Implementation Must Follow

### 4.1 DCA candle order

For each candle, in this order:

1. If a deposit lands here: cash += amount; **remaining budget = amount** (reset, not added); total deposited += amount. The baseline deposits and buys in full: at this candle's **open** for `nextOpen`, at its **close** for `close`.
2. `nextOpen` only: fill what the previous candle decided, at this open. Signal purchase first, then forced purchase.
3. `close` only: fill this candle's buy signal at this close.
4. If this is the last candle of the period's Nth-to-last trading day (or of its first day when N exceeds the period): force-deploy.
   - `close`: at this close.
   - `nextOpen`: at the next candle's open **if it is in the same period**; otherwise at this close. This keeps N = 1 inside the month.
5. Record equity at the close in the ledger; record buy-and-hold.

A `nextOpen` signal on a period's last candle fills in the next period, after its deposit, from the new budget. A signal on the final candle never fills, as today.

### 4.2 Spending an amount `A`

- `price = slippage.BuyingAt(fill)`; `stake = transactionCosts.MaximumStakeFrom(A)`; `cost = A − stake`; `units = stake ÷ price`.
- Cash and budget fall by exactly `A`, so neither can go negative.
- Average entry price = total spent ÷ total units, **costs included**.
- Worked example: `A` 10000, fee 0.0855%, slippage 0.05%, price 100 → price 100.05, cost 8.5427, units 99.8646, average 100.1355.

### 4.3 Calendar

- Trading days are the market-local dates that have candles. Weeks run Monday to Sunday.
- The first replayed day always receives a deposit.
- A period is **finished** when the market has no weekday session after the requested end *date* within it. An unfinished period gets no forced purchase.
- A month is **complete** when it is finished and has no weekday session before the requested start *date*. Judge by date, not time of day: an end of `2025-12-31T00:00:00Z` still covers December.
- The engine still drops the unfinished last candle, as today. "Last N trading days" counts the days that were replayed.

### 4.4 Returns

- Candle return = `equity ÷ (previous equity + deposit) − 1`; unit value multiplies by `1 + return`; if the denominator is 0 it stays unchanged. TWR = last unit value − 1.
- XIRR solves `Σ deposit × (1+r)^((T−t)/365) = final equity`. Candles without a deposit are not cash flows. The left side only rises with `r`, so bisection finds the single root. Return nil when every deposit is on day `T`, when no root exists above −1, or when the result is not finite.
- `summary.totalReturnRate`, `maximumDrawdown`, `sharpeRatio`, `sortinoRatio` and `calmarRatio` come from the unit-value curve. `summary.finalEquity` and `equityCurve` are money.
- Buy-and-hold runs with a capital of 1, so `excessReturn = twr − buyAndHoldTotalReturnRate`.

### 4.5 Price adjustment

- A 1-for-`n` split has factor `1 ÷ n`; an `n`-for-1 reverse split has factor `n`. It applies to every candle before the split's market-local date; factors multiply. The newest candle read is never changed.
- Earlier `Volume` and `TakerBuyBaseVolume` are divided by the factor, because the share count changed. Quote volumes are money and stay.
- **Recognising a split**, only in markets with a daily price limit (new `MarketRulesVo.DailyPriceLimitRate`; Taiwan 0.10, crypto 0 = never):
  - Compare each day's first open with the previous trading day's last close.
  - Take `q` = the larger ÷ the smaller, and `n` = `q` rounded to a whole number.
  - Treat it as a 1-for-`n` split (or a reverse split) when `n ≥ 2`, `q ÷ n` is within 0.90–1.10, and the two days are at most 15 calendar days apart.
- Dividends are not adjusted (`BRIEF.md` A28); an ex-dividend fall stays in every figure.
- Only replayed candles are compared. The read also returns the candle opening exactly at the cut-off; `ReplayedCandles` drops it first, so a split outside the stretch changes nothing.
- `BacktestService` applies this between `FindInRange` and `SelectInputCandles`, in both `RunBacktest` and `RunTradingStrategyBacktest`.

### 4.6 Portfolio

- Weights are divided by their sum, so the ±0.001 tolerance leaves nothing unallocated. The last sleeve takes the rounding remainder.
- Scaled by weight: `initialCapital`, `recurringDeposit.amount`, a fixed-amount `orderSizing.value`, and `positionSizingValue` when its mode is a fixed amount.
- The combined curve is the sum over the union of candle times. A sleeve without a candle keeps its last value; before its first candle it counts its undeployed initial capital (zero in DCA).
- Deposits are summed by time into a combined ledger, which gives the combined TWR and XIRR. Buy-and-hold is the weighted sum of the sleeves' curves.
- `BacktestSleeveDomain` replays `BacktestBuyAndHoldDomain` over its own candles to get that curve, so `BacktestSimulationDomain` stays untouched.
- Other summary figures: money and counts are summed; win rate and trade statistics are recomputed from all closed trades; drawdown and risk ratios come from the combined curve.
- Correlation is Pearson over daily returns of adjusted closes, on dates both symbols have. Null with fewer than 2 shared returns, no variation, or returns too extreme to compute. The diagonal is 1.
- The run keeps its existing `kind` and one time allowance. Progress reuses `sweepProgressSink`.

---

## 5. HTTP Contract

### 5.1 Endpoints

| Method and path | Use | Change |
| :--- | :--- | :--- |
| `POST /backtests` | Submit a script backtest → `202` with a run | New optional fields |
| `POST /trading-strategies/:id/backtests` | Submit a trading strategy backtest → `202` with a run | Same new fields |
| `GET /backtest-runs?status=…&limit=…` | List runs, newest first | Each row gains `executionMode` (§5.5) |
| `GET /backtest-runs/:id?wait=…` | Read status; the report is under `result` | New `result` fields |
| `POST /contract-backtests`, `POST /trading-strategies/:id/contract-backtests` | — | New fields are refused with `400` |

No new endpoints. All need sign-in. The replay is **asynchronous**: the submit answer has no report. Poll the run until `status` is `succeeded`.

### 5.2 New request fields

Fields already in the API (`strategyScriptId`, `script`, `aggregationInterval`, `startTime`, `endTime`, `fillTiming`, …) are unchanged.

| Field | Type | Rule |
| :--- | :--- | :--- |
| `executionMode` | string | `singlePosition` (default) or `dcaAccumulation` |
| `allowScaleIn` | boolean | Default `true` in `dcaAccumulation` |
| `recurringDeposit.amount` | decimal | Required, > 0 |
| `recurringDeposit.interval` | string | `monthly` (default) or `weekly` |
| `recurringDeposit.depositDay` | string | `firstTradingDay` (default, and the only value) |
| `recurringDeposit.forceDeployDaysBeforeEnd` | integer | Default 0 = no forced purchase; negative → 400 |
| `orderSizing.mode` | string | Required: `fixedAmount` or `halfRemainingBudget` |
| `orderSizing.value` | decimal | > 0 for `fixedAmount`; ignored for `halfRemainingBudget` |
| `portfolio.symbols` | string[] | 1–10, unique, all from one market |
| `portfolio.weights` | decimal[] | Same length, each > 0, sum within 1.0 ± 0.001 inclusive |

In `dcaAccumulation`:

- `recurringDeposit` and `orderSizing` are required.
- `initialCapital` must be absent or 0.
- `fillTiming` defaults to `nextOpen` when absent; an explicit `close` is honoured.
- `positionSizingMode`, `positionSizingValue`, `stopLossPercentage` and `takeProfitPercentage` are refused.
- Fee and slippage use the existing `entryCostPercentage` (`0.0855` means 0.0855%) and `slippagePercentage` (`0.05` means 0.05%).

In `singlePosition`, `recurringDeposit`, `orderSizing` and `allowScaleIn: true` are refused.

With `portfolio`, `symbol` may be omitted. If given, it must be one of `portfolio.symbols`. `portfolio` works in both execution modes. `validationStartTime`, `parameterSweep` and `walkForwardValidation` are refused with either `dcaAccumulation` or `portfolio`.

```json
{
  "strategyScriptId": 12,
  "aggregationInterval": "1d",
  "startTime": "2025-01-01T00:00:00Z",
  "endTime": "2026-01-01T00:00:00Z",
  "fillTiming": "nextOpen",
  "entryCostPercentage": 0.0855,
  "slippagePercentage": 0.05,
  "executionMode": "dcaAccumulation",
  "allowScaleIn": true,
  "recurringDeposit": { "amount": 10000, "interval": "monthly", "depositDay": "firstTradingDay", "forceDeployDaysBeforeEnd": 2 },
  "orderSizing": { "mode": "fixedAmount", "value": 5000 },
  "portfolio": { "symbols": ["0050", "2330", "2454"], "weights": [0.5, 0.3, 0.2] }
}
```

**Refusals** keep today's shape: `400` with `{"message": "…", "field": "…"}`. New `field` values: `executionMode`, `allowScaleIn`, `recurringDeposit`, `recurringDeposit.amount`, `recurringDeposit.interval`, `recurringDeposit.depositDay`, `recurringDeposit.forceDeployDaysBeforeEnd`, `orderSizing`, `orderSizing.mode`, `orderSizing.value`, `portfolio.symbols`, `portfolio.weights`. A refused existing field uses its existing name (`initialCapital`, `positionSizingValue`, `exitLevels`, `validationStartTime`); a refused sweep or walk-forward uses `parameterSweep` or `walkForwardValidation`. A value of the wrong JSON type gives `400` with `message` only.

### 5.3 New report fields, all under `result`

Present only for `dcaAccumulation`:

| Field | Type | Meaning |
| :--- | :--- | :--- |
| `totalDepositedCapital` | decimal | All principal deposited |
| `twr` | number | 0.1425 = 14.25% |
| `xirr` | number or null | Annualised |
| `monthlyWinRate` | number or null | Null without a complete month |
| `dcaBaselineComparison` | object | Null at the top level of a portfolio report |
| `….baselineAvgEntryPrice`, `….strategyAvgEntryPrice` | decimal or null | Costs included; null when nothing was bought |
| `….costReductionPct` | number or null | 0.0202 = 2.02% |
| `….excessShares` | decimal | Strategy shares − baseline shares |
| `monthlyStats[]` | array | Complete months only, oldest first |
| `….month` | string | `2026-01` |
| `….deposited`, `….deployed`, `….monthEndEquity` | decimal | `deployed` includes costs |
| `….avgEntryPrice` | decimal or null | That month's purchases; null in portfolio totals |
| `….monthlyReturnPct` | number | The month's time-weighted return |
| `deposits[]` | array | **Added.** `symbol`, `time`, `amount`, `cashBalance`, `currentMonthRemainingBudget`, `totalDepositedCapital`, all after the deposit |
| `orders[]` | array | **Added.** `symbol`, `time`, `reason` (`signal` or `forceDeployAtPeriodEnd`), `amount`, `price`, `units`, `transactionCost`, and after the order: `cashBalance`, `currentMonthRemainingBudget`, `avgEntryPrice` |

Present only with `portfolio`:

| Field | Type | Meaning |
| :--- | :--- | :--- |
| `totalTradeCount` | integer | Positions opened, or purchases in DCA, over all symbols |
| `correlationMatrix` | (number or null)[][] | Rows and columns follow `portfolio.symbols` |
| `portfolio.symbols`, `portfolio.weights` | arrays | As submitted |
| `symbolResults[]` | array | `symbol`, `weight`, `summary`, and `dcaBaselineComparison` in DCA |

Existing fields to read:

- `result.equityCurve[]` — the combined curve for a portfolio.
- `result.summary.sharpeRatio`, `calmarRatio`, `buyAndHoldTotalReturnRate`, `excessReturn`, `finalEquity`.
- `result.closedTrades[]` gains `symbol`, in portfolio reports only.
- In DCA: `summary.initialCapital` is `"0"`, `closedTrades` is empty, `summary.winRate` is null, and `summary.positionOpenCount` is the number of purchases.
- For a portfolio, `symbol` on both the run and the result is the symbols joined with commas: `0050,2330,2454`.

### 5.4 Deviations from the specification

**No specified JSON name was changed.** The differences are:

| # | Specification | Here | Reason |
| :--- | :--- | :--- | :--- |
| D1 | Money, prices and shares shown as JSON numbers | Returned as decimal **strings** (`"120000"`), like every existing money field. Requests accept numbers or strings. Rates (`twr`, `xirr`, `…Pct`, `monthlyWinRate`) are numbers | Existing API convention; exact decimals |
| D2 | Output fields shown at the root | They sit under `result` of `GET /backtest-runs/:id` | Backtests run in the background |
| D3 | `cashBalance`, `currentMonthRemainingBudget`, `avgEntryPrice` and the order reason appear in scenarios but not in the output schema | Exposed through the added `deposits[]` and `orders[]` | Otherwise the scenarios cannot be observed |
| D4 | No names given for trade count, correlation or per-symbol results | `totalTradeCount`, `correlationMatrix`, `symbolResults` | Named here |
| D5 | Module table lists `symbols[]` and `weights[]` | Nested under `portfolio`, as in the specification's own request sample | — |
| D6 | "All existing behaviour stays 100% unchanged" | True, except that a stretch containing a split now reports corrected prices | Feature 3 requires it |
| D7 | `currentMonthRemainingBudget` | Same name with weekly deposits, where it holds the week's budget | One name for both intervals |

**Notes for black-box tests**

- The split rule needs the symbol to be registered as a Taiwan stock. An unregistered symbol is treated as a 24-hour crypto market.
- The candle containing `endTime` is not replayed, as today. To include 31 December in daily candles, end at `2026-01-01T00:00:00Z`.
- With `nextOpen`, a forced purchase decided on the 2nd-to-last trading day has the **last** trading day's opening as its `time`.

### 5.5 Run rows

Every run object — a row of `GET /backtest-runs`, the `202` of a submit, a cancel, and the top level of `GET /backtest-runs/:id` — gains one field, right after `tradingMode`:

| Field | Type | Meaning |
| :--- | :--- | :--- |
| `executionMode` | string, never null | `dcaAccumulation` for an accumulating spot run; `singlePosition` for every other run, contract runs and runs stored before this release included |

```json
{
  "runs": [
    {
      "id": 31, "kind": "spotScript", "status": "succeeded", "progressPercent": 100,
      "symbol": "0050,2330", "interval": "1d",
      "startTime": "2025-01-01T00:00:00Z", "endTime": "2026-01-01T00:00:00Z",
      "leverage": null, "tradingMode": null, "executionMode": "dcaAccumulation",
      "strategyScriptId": 12, "tradingStrategyId": null, "subjectName": "Buy the dip",
      "submittedAt": "2026-01-02T00:00:00Z", "startedAt": "2026-01-02T00:00:01Z", "finishedAt": "2026-01-02T00:00:09Z",
      "totalReturnRate": 0.12, "maximumDrawdown": 0.1, "tradeCount": 24, "failureReason": ""
    }
  ],
  "totalCount": 1
}
```

- Rows of single-position runs keep every field they had, in the same order; `executionMode` is the only addition. A golden test pins the whole row. The report under `result` is unchanged.
- The value is normalised, however the request spelled it. It is read from the stored request, so there is no new column and no migration.
- A portfolio needs no flag of its own: its `symbol` is the symbols joined with commas. A portfolio of one symbol looks like a plain run.

---

## 6. Component Relationships

```mermaid
flowchart TD
    C[BacktestController / TradingStrategyBacktestController] --> A[Backtest applications]
    A -->|validate| PS[BacktestPortfolioService]
    A -->|validate| BS[BacktestService]
    A --> RS[BacktestRunService]
    RS --> R[backtestRunner]
    R -->|portfolio| PS
    R -->|single symbol| BS
    PS -->|per sleeve| BS
    PS --> PR[BacktestPortfolioResultDomain]
    BS --> K[(KCandles)]
    BS --> PA[PriceAdjustmentDomain]
    PA --> BD[BacktestDomain]
    BD -->|singlePosition| SIM[BacktestSimulationDomain]
    BD -->|dcaAccumulation| DCA[DcaSimulationDomain]
    DCA --> ACC[DcaAccountDomain: strategy + baseline]
    DCA --> CAL[DepositPeriodCalendarDomain]
    DCA --> LED[CashFlowLedgerDomain]
    LED --> EC[BacktestEquityCurveDomain]
```

**Modified components**

| Component | Change |
| :--- | :--- |
| `BacktestDomain` | Holds an optional `DcaPlanDomain`. Validation branches once on the mode; `ReplayOver` picks the simulation once. It can also return a `BacktestSleeveDomain` for portfolios |
| `BacktestService` | Adjusts candles in both run methods; offers the sleeve variant of each |
| `BacktestPositionTermsDomain` | Exposes "spend this amount at this price" (§4.2), so costs stay in one place |
| `backtestRunner` | One branch: a portfolio goes to `BacktestPortfolioService` |
| `BacktestRunDomain` | Joins portfolio symbols for the run row. Headline figures are unchanged in meaning: rate, drawdown, trade count |
| `MarketDomain`, `MarketRulesVo` | Add the daily price limit |

**New settings:** none.

---

## 7. Extensibility, Order and Traceability

### 7.1 Handoff notes

- **Most likely next requirement:** another tranche rule or deposit day. It lands in `DcaPlanDomain` and `DepositPeriodCalendarDomain`; the account and simulation do not change.
- **Selling in DCA:** add it to `DcaAccountDomain` and first decide what happens to the proceeds.
- **Another market's splits:** give that market a daily price limit; `PriceAdjustmentDomain` does not change.
- **Dividends or recorded splits:** pass recorded events into `PriceAdjustmentDomain`; everything after it already reads one adjusted series.
- **Rebalancing:** this breaks the independent-sleeve assumption and needs a shared-cash simulation. Do not patch it into the merge.
- **Do not hardcode:** the 10% limit outside the market rules, or `monthly` outside the calendar.
- **Deferred:** a fixed minimum fee; sweeping DCA settings.

### 7.2 Suggested implementation order

Each step ships on its own.

1. **P0a** — request fields, validation and contract refusals; `DcaPlanDomain`, calendar, account and simulation; `deposits[]` and `orders[]`. Pin single-position JSON with a golden test **before** this step.
2. **P0b** — ledger, TWR, XIRR, monthly lines, baseline.
3. **P1** — `PriceAdjustmentDomain`. No external dependency; closes the specification's split scenario.
4. **P2** — portfolio.
5. Postman examples.

### 7.3 Follow-ups outside this repository's scope

- **MCP connector:** add the new inputs to the backtest tools and describe the new result blocks.
- **Frontend:** DCA and portfolio inputs; monthly table, baseline card and correlation matrix; handle a comma-joined `symbol`.
- **In-app assistant:** its backtest query keeps single-position inputs for now.
- **Charts and live bots:** still use raw prices, so a signal near a split can differ from the backtest.

### 7.4 Traceability

| PRD scenario | Fulfilled by |
| :--- | :--- |
| US-01 deposit on the first trading day; no rollover; mid-month start; weekly | `DepositPeriodCalendarDomain`, `DcaAccountDomain.Deposit` |
| US-01 scale-in; scale-in off; sell signal; costs inside the amount | `DcaAccountDomain`, `BacktestPositionTermsDomain` |
| US-01 half-of-budget; tranche larger than budget | `DcaPlanDomain.TrancheFrom` |
| US-01 forced purchase; last day; zero days; unfinished month | `DepositPeriodCalendarDomain`, `DcaSimulationDomain` |
| US-01 negative day count; settings that do not fit | `DcaPlanDomain`, `BacktestDomain`, applications (sweep, walk-forward) |
| US-02 TWR and XIRR; one deposit; 10%; not available | `CashFlowLedgerDomain` |
| US-02 first-day DCA comparison; cheaper cost; never bought | `DcaPerformanceDomain`, baseline `DcaAccountDomain` |
| US-02 partial months; monthly win rate | `DepositPeriodCalendarDomain`, `DcaPerformanceDomain` |
| US-03 split; 1-for-4; recognised from the prices alone; real crash kept | `PriceAdjustmentDomain`, `MarketDomain`, `BacktestService` |
| US-04 one run; symbol that cannot be replayed | `backtestRunner`, `BacktestPortfolioService` |
| US-04 combined report; correlation matrix | `BacktestPortfolioResultDomain` |
| US-04 weight tolerance; unusable portfolio; deposits by weight | `BacktestPortfolioDomain`, `BacktestPortfolioService` (one market), applications (sweep, walk-forward) |
| US-05 unchanged reports | Untouched single-position domains; nil embedded report blocks; golden test |
| US-05 the run list's execution mode | `DcaPlanDomain.ExecutionMode`, `BacktestRunDomain.ToDto`; golden row test |
| US-05 DCA settings without the mode; contract backtests | `BacktestDomain`; contract request DTO validation |

---

## 8. Risks & Open Decisions

- **Dividends are not restored.** A long backtest of a high-dividend stock understates its return, buy-and-hold included. This is a product decision, not a gap.
- **The split rule is an inference.** It can misread a stock without a price limit that halves overnight. With large split ratios the rounded ratio can be one off, leaving an error of about one normal day's move.
- **Adjusted entry prices.** Trades before a split show adjusted prices, not what was printed that day. The spot trade journal's comparison with a backtest inherits this.
- **Holidays are unknown.** A stretch starting on 2 January after a weekday holiday treats January as partial. Starting on the 1st avoids it.
- **Memory.** Sleeves are replayed one by one, and only curves, daily closes and results are kept between them.
- **Open decisions:** none.
