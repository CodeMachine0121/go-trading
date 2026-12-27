package backtest

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// DcaAccountDomain starts empty, takes deposits and only ever buys; the first-day baseline is another of these that spends each deposit at once, so both pay by the same rules.
type DcaAccountDomain struct {
	symbol        string
	plan          DcaPlanDomain
	positionTerms position.BacktestPositionTermsDomain
	cash          decimal.Decimal
	// remainingBudget is what is left of the current deposit; older unspent cash is no longer part of it.
	remainingBudget  decimal.Decimal
	totalDeposited   decimal.Decimal
	totalSpent       decimal.Decimal
	units            decimal.Decimal
	depositDtos      []DcaDepositDto
	orderDtos        []DcaOrderDto
	transactionCosts decimal.Decimal
}

func NewDcaAccountDomain(
	symbol string, plan DcaPlanDomain, positionTerms position.BacktestPositionTermsDomain,
) *DcaAccountDomain {
	return &DcaAccountDomain{
		symbol:        symbol,
		plan:          plan,
		positionTerms: positionTerms,
		depositDtos:   make([]DcaDepositDto, 0),
		orderDtos:     make([]DcaOrderDto, 0),
	}
}

// Deposit resets the budget to this deposit instead of adding to it, and answers how much was paid in.
func (accountDomain *DcaAccountDomain) Deposit(depositTime time.Time) decimal.Decimal {
	amount := accountDomain.plan.depositAmount
	accountDomain.cash = accountDomain.cash.Add(amount)
	accountDomain.totalDeposited = accountDomain.totalDeposited.Add(amount)
	accountDomain.remainingBudget = amount
	accountDomain.depositDtos = append(accountDomain.depositDtos, DcaDepositDto{
		Symbol:                accountDomain.symbol,
		Time:                  depositTime,
		Amount:                amount,
		CashBalance:           accountDomain.cash,
		RemainingBudget:       accountDomain.remainingBudget,
		TotalDepositedCapital: accountDomain.totalDeposited,
	})

	return amount
}

// BuyOnSignal ignores every signal but a buy, since an accumulating account never sells.
func (accountDomain *DcaAccountDomain) BuyOnSignal(
	signal position.SignalDomain, fillTime time.Time, fillPrice decimal.Decimal,
) {
	if signal.TargetPosition() != position.TargetPositionLong {
		return
	}
	if accountDomain.units.IsPositive() && !accountDomain.plan.allowsScaleIn {
		return
	}

	accountDomain.spend(accountDomain.plan.TrancheFrom(accountDomain.remainingBudget),
		DcaOrderReasonSignal, fillTime, fillPrice)
}

// SpendRemainingBudget buys with whatever is left of the period's budget, scale-in or not.
func (accountDomain *DcaAccountDomain) SpendRemainingBudget(fillTime time.Time, fillPrice decimal.Decimal) {
	accountDomain.spend(accountDomain.remainingBudget,
		DcaOrderReasonForceDeployAtPeriodEnd, fillTime, fillPrice)
}

func (accountDomain *DcaAccountDomain) spend(
	amount decimal.Decimal, reason DcaOrderReasonVo, fillTime time.Time, fillPrice decimal.Decimal,
) {
	purchase, isAffordable := accountDomain.positionTerms.PurchaseFor(amount, fillPrice)
	if !isAffordable {
		return
	}

	accountDomain.cash = accountDomain.cash.Sub(amount)
	accountDomain.remainingBudget = accountDomain.remainingBudget.Sub(amount)
	accountDomain.totalSpent = accountDomain.totalSpent.Add(amount)
	accountDomain.units = accountDomain.units.Add(purchase.Units)
	accountDomain.transactionCosts = accountDomain.transactionCosts.Add(purchase.TransactionCost)
	accountDomain.orderDtos = append(accountDomain.orderDtos, DcaOrderDto{
		Symbol:            accountDomain.symbol,
		Time:              fillTime,
		Reason:            string(reason),
		Amount:            amount,
		Price:             purchase.Price,
		Units:             purchase.Units,
		TransactionCost:   purchase.TransactionCost,
		CashBalance:       accountDomain.cash,
		RemainingBudget:   accountDomain.remainingBudget,
		AverageEntryPrice: accountDomain.AverageEntryPrice().Decimal,
	})
}

func (accountDomain *DcaAccountDomain) EquityAt(closePrice decimal.Decimal) decimal.Decimal {
	return accountDomain.cash.Add(accountDomain.units.Mul(closePrice))
}

func (accountDomain *DcaAccountDomain) TotalTransactionCost() decimal.Decimal {
	return accountDomain.transactionCosts
}

func (accountDomain *DcaAccountDomain) DepositDtos() []DcaDepositDto {
	return accountDomain.depositDtos
}

func (accountDomain *DcaAccountDomain) OrderDtos() []DcaOrderDto {
	return accountDomain.orderDtos
}

// AverageEntryPrice includes costs, and is null when nothing was bought so it is not read as a free share.
func (accountDomain *DcaAccountDomain) AverageEntryPrice() decimal.NullDecimal {
	if !accountDomain.units.IsPositive() {
		return decimal.NullDecimal{}
	}

	return decimal.NewNullDecimal(accountDomain.totalSpent.Div(accountDomain.units))
}

func (accountDomain *DcaAccountDomain) ComparedWith(baseline *DcaAccountDomain) DcaBaselineComparisonDto {
	comparisonDto := DcaBaselineComparisonDto{
		BaselineAverageEntryPrice: baseline.AverageEntryPrice(),
		StrategyAverageEntryPrice: accountDomain.AverageEntryPrice(),
		ExcessShares:              accountDomain.units.Sub(baseline.units),
	}
	if comparisonDto.BaselineAverageEntryPrice.Valid && comparisonDto.StrategyAverageEntryPrice.Valid {
		baselineAverage := comparisonDto.BaselineAverageEntryPrice.Decimal
		costReductionRate, _ := baselineAverage.Sub(comparisonDto.StrategyAverageEntryPrice.Decimal).
			Div(baselineAverage).Float64()
		comparisonDto.CostReductionRate = &costReductionRate
	}

	return comparisonDto
}

// DcaSimulationDomain replays an accumulating account candle by candle, with its first-day baseline and buy-and-hold beside it, as pure arithmetic.
type DcaSimulationDomain struct {
	backtest      BacktestDomain
	calendar      DepositPeriodCalendarDomain
	inputKCandles []kcandle.KCandleVo
	// signals holds exactly one opinion per candle.
	signals            []position.SignalDomain
	tradingDaysPerYear int
}

func NewDcaSimulationDomain(
	backtest BacktestDomain,
	calendar DepositPeriodCalendarDomain,
	inputKCandles []kcandle.KCandleVo,
	signals []position.SignalDomain,
	tradingDaysPerYear int,
) DcaSimulationDomain {
	return DcaSimulationDomain{
		backtest:           backtest,
		calendar:           calendar,
		inputKCandles:      inputKCandles,
		signals:            signals,
		tradingDaysPerYear: tradingDaysPerYear,
	}
}

// ToDto walks once in the order that keeps a report honest: a deposit lands, then what was decided is bought, then the account is valued.
func (simulationDomain DcaSimulationDomain) ToDto() BacktestResultDto {
	backtest := simulationDomain.backtest
	strategy := NewDcaAccountDomain(backtest.symbol, backtest.dcaPlan, backtest.positionTerms)
	baseline := NewDcaAccountDomain(backtest.symbol, backtest.dcaPlan, backtest.positionTerms)
	ledger := NewCashFlowLedgerDomain()
	// The benchmark is measured against the unit value, which also starts at one.
	buyAndHold := NewBacktestBuyAndHoldDomain(
		backtestUnitCapital, backtest.positionTerms.TransactionCosts(), backtest.positionTerms.Slippage())
	fillsAtNextOpen := backtest.fillTiming.FillsAtNextOpen()

	for candleIndex, inputKCandle := range simulationDomain.inputKCandles {
		candleTime := time.Unix(inputKCandle.OpenTimeUnixSeconds, 0).UTC()
		openPrice := decimal.NewFromFloat(inputKCandle.Open)
		closePrice := decimal.NewFromFloat(inputKCandle.Close)
		fillPrice := closePrice
		if fillsAtNextOpen {
			fillPrice = openPrice
		}

		deposited := decimal.Zero
		if simulationDomain.calendar.ReceivesDepositAt(candleIndex) {
			deposited = strategy.Deposit(candleTime)
			baseline.Deposit(candleTime)
			baseline.SpendRemainingBudget(candleTime, fillPrice)
		}

		// decidingIndex is the candle whose decision fills now; the first candle has none before it to fill at its open.
		decidingIndex := candleIndex
		if fillsAtNextOpen {
			decidingIndex = candleIndex - 1
		}
		if decidingIndex >= 0 {
			strategy.BuyOnSignal(simulationDomain.signals[decidingIndex], candleTime, fillPrice)
			buyAndHold.FillAt(fillPrice)
			if simulationDomain.calendar.ForcesPurchaseAfter(decidingIndex) {
				strategy.SpendRemainingBudget(candleTime, fillPrice)
			}
		}
		if simulationDomain.calendar.ForcesPurchaseAtClose(candleIndex) {
			strategy.SpendRemainingBudget(candleTime, closePrice)
		}

		ledger.Record(candleTime, deposited, strategy.EquityAt(closePrice))
		buyAndHold.Record(candleTime, closePrice)
	}

	reportDto := NewDcaPerformanceDomain(ledger, simulationDomain.calendar.CompleteMonths(),
		strategy.DepositDtos(), strategy.OrderDtos()).ToDto()
	comparisonDto := strategy.ComparedWith(baseline)
	reportDto.DcaBaselineComparison = &comparisonDto

	return BacktestResultDto{
		FillTiming:      string(backtest.fillTiming.Value()),
		UsedCandleCount: len(simulationDomain.inputKCandles),
		Summary: BacktestSummaryDto{
			InitialCapital:       decimal.Zero,
			FinalEquity:          ledger.moneyCurve.FinalEquity(),
			TotalReturnRate:      ledger.TimeWeightedReturn(),
			MaximumDrawdown:      ledger.unitValueCurve.MaximumDrawdown(),
			PositionOpenCount:    len(strategy.OrderDtos()),
			TotalTransactionCost: strategy.TotalTransactionCost(),
			BacktestRiskAdjustedReturnDto: ledger.unitValueCurve.RiskAdjustedReturnDto(
				simulationDomain.tradingDaysPerYear),
			BacktestBuyAndHoldBenchmarkDto: buyAndHold.ToDto(ledger.unitValueCurve.FinalEquity()),
		},
		ClosedTrades: []position.ClosedTradeDto{},
		EquityCurve:  ledger.moneyCurve.PointDtos(),
		DcaReportDto: &reportDto,
	}
}
