# Test Plan — 風險調整後報酬指標

**Mode:** code-first

| ID | Story | Case | Expected outcome | Status |
|----|-------|------|------------------|--------|
| C1 | US-01 | Crypto, daily returns +10%, −10%, +10% | Sharpe 5.52, Sortino 11.03 (2 dp) | done |
| C2 | US-01 | Taiwan stock (252), same returns | Sharpe 4.58, Sortino 9.17 | done |
| C3 | US-01 | Losing strategy −10%, +10%, −10% (crypto) | Sharpe −5.52 (not clipped) | done |
| C4 | US-01 | Unregistered spot symbol, +10%, −10%, +10% | Sharpe 5.52 (365 days) | done |
| C5 | US-01 | Contract replay, +10%, −10%, +10% | Sharpe 5.52, Sortino 11.03 | done |
| C6 | US-01 | Spot script, spot strategy, contract script, contract strategy | all four summaries carry the three fields (JSON keys present) | done |
| C7 | US-02 | Initial 100, first day close 110 | first daily return +10% | done |
| C8 | US-02 | Hourly, day 1 peaks 130 closes 105 | first daily return +5% | done |
| C9 | US-02 | Same curve | maximum drawdown ≥ 19.23% | done |
| C10 | US-02 | Taiwan Fri 100, Mon 102, no weekend points | Monday return +2%; no weekend returns | done |
| C11 | US-03 | Crypto, 730 daily returns, 100 → 121, MDD 5% | Calmar 2.00 | done |
| C12 | US-03 | Taiwan, 126 daily returns, 100 → 110, MDD 7% | Calmar 3.00 | done |
| C13 | US-03 | Contract, final equity 0, MDD 100%, ≥ 2 returns | Calmar −1.00 | done |
| C14 | US-04 | One daily return only | all three nil | done |
| C15 | US-04 | +2%, +1% crypto with intraday 1% dip | Sharpe 40.53, Sortino nil, Calmar not nil | done |
| C16 | US-04 | Several days, no trades, equity flat at 100 | all three nil (not 0) | done |
| C17 | US-04 | Rises every candle, never retraces | Calmar nil | done |
| C18 | US-04 | Huge annualisation overflow | nil, never ±Inf | done |
| C19 | US-05 | Split replay | whole, in-sample and validation each carry three fields; validation first day from initial capital | done |
| C20 | US-05 | Validation part one day only | validation three nil; whole and in-sample have values | done |
| C21 | US-06 | Stored run result without the fields | decodes as nil for all three | done |
