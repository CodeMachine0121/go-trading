package backtest

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// DcaPlanDomain is the validated way a replay accumulates out of recurring deposits; its zero value does not accumulate and leaves the single-position rules alone.
type DcaPlanDomain struct {
	accumulates            bool
	allowsScaleIn          bool
	depositAmount          decimal.Decimal
	depositInterval        DepositIntervalDomain
	forcedPurchaseDayCount int
	trancheMode            OrderSizingModeVo
	trancheAmount          decimal.Decimal
}

// NewDcaPlanDomain refuses accumulation settings on a single position rather than ignoring them, since the report would silently answer a different question.
func NewDcaPlanDomain(execution BacktestExecutionDto) (DcaPlanDomain, error) {
	executionMode := strings.TrimSpace(execution.ExecutionMode)
	if executionMode == "" || strings.EqualFold(executionMode, string(BacktestExecutionModeSinglePosition)) {
		switch {
		case execution.RecurringDeposit != nil:
			return DcaPlanDomain{}, BacktestValidationFailure(
				BacktestRecurringDepositField, "定期入金只有定期定額累積（dcaAccumulation）用得到，單一倉位不能帶")
		case execution.OrderSizing != nil:
			return DcaPlanDomain{}, BacktestValidationFailure(
				BacktestOrderSizingField, "單筆下單金額只有定期定額累積（dcaAccumulation）用得到，單一倉位請用 positionSizingMode")
		case execution.AllowScaleIn != nil && *execution.AllowScaleIn:
			return DcaPlanDomain{}, BacktestValidationFailure(
				BacktestAllowScaleInField, "持有中加碼只有定期定額累積（dcaAccumulation）用得到，單一倉位不能開")
		}

		return DcaPlanDomain{}, nil
	}
	if !strings.EqualFold(executionMode, string(BacktestExecutionModeDcaAccumulation)) {
		return DcaPlanDomain{}, BacktestValidationFailure(BacktestExecutionModeField, fmt.Sprintf(
			"執行模式只能是 %s（單一倉位）或 %s（定期定額累積）",
			BacktestExecutionModeSinglePosition, BacktestExecutionModeDcaAccumulation))
	}

	deposit := execution.RecurringDeposit
	if deposit == nil {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestRecurringDepositField, "定期定額累積一定要說每期入金多少")
	}
	if !deposit.Amount.IsPositive() {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestRecurringDepositAmountField, "每期入金金額必須大於零")
	}
	depositInterval, intervalError := NewDepositIntervalDomain(deposit.Interval)
	if intervalError != nil {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestRecurringDepositIntervalField, intervalError.Error())
	}
	if depositDay := strings.TrimSpace(deposit.DepositDay); depositDay != "" &&
		!strings.EqualFold(depositDay, string(DepositDayFirstTradingDay)) {
		return DcaPlanDomain{}, BacktestValidationFailure(BacktestRecurringDepositDayField, fmt.Sprintf(
			"入金日目前只能是 %s（每期第一個交易日）", DepositDayFirstTradingDay))
	}
	if deposit.ForceDeployDaysBeforeEnd < 0 {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestForceDeployDaysBeforeEndField, "期末強制買進的天數不得為負——不要強制買進請填 0")
	}

	sizing := execution.OrderSizing
	if sizing == nil {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestOrderSizingField, "定期定額累積一定要說一次買入信號花多少")
	}
	plan := DcaPlanDomain{
		accumulates:            true,
		allowsScaleIn:          execution.AllowScaleIn == nil || *execution.AllowScaleIn,
		depositAmount:          deposit.Amount,
		depositInterval:        depositInterval,
		forcedPurchaseDayCount: deposit.ForceDeployDaysBeforeEnd,
	}
	switch trancheMode := strings.TrimSpace(sizing.Mode); {
	case strings.EqualFold(trancheMode, string(OrderSizingModeHalfRemainingBudget)):
		plan.trancheMode = OrderSizingModeHalfRemainingBudget
	case !strings.EqualFold(trancheMode, string(OrderSizingModeFixedAmount)):
		return DcaPlanDomain{}, BacktestValidationFailure(BacktestOrderSizingModeField, fmt.Sprintf(
			"單筆下單金額只能是 %s（固定金額）或 %s（當期剩餘預算的一半）",
			OrderSizingModeFixedAmount, OrderSizingModeHalfRemainingBudget))
	case !sizing.Value.IsPositive():
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestOrderSizingValueField, "固定的單筆下單金額必須大於零")
	default:
		plan.trancheMode, plan.trancheAmount = OrderSizingModeFixedAmount, sizing.Value
	}

	return plan, nil
}

func (planDomain DcaPlanDomain) Accumulates() bool {
	return planDomain.accumulates
}

func (planDomain DcaPlanDomain) ExecutionMode() BacktestExecutionModeVo {
	if planDomain.accumulates {
		return BacktestExecutionModeDcaAccumulation
	}

	return BacktestExecutionModeSinglePosition
}

// Settle refuses what an accumulating replay cannot use and fills in its own default fill timing; a single position's request comes back untouched.
func (planDomain DcaPlanDomain) Settle(requestDto BacktestRequestDto) (BacktestRequestDto, error) {
	if !planDomain.accumulates {
		return requestDto, nil
	}

	switch {
	case !requestDto.InitialCapital.IsZero():
		return BacktestRequestDto{}, BacktestValidationFailure(
			BacktestInitialCapitalField, "定期定額累積從零開始、只靠定期入金，不能另外給初始資金")
	case strings.TrimSpace(requestDto.PositionSizingMode) != "" || !requestDto.PositionSizingValue.IsZero():
		return BacktestRequestDto{}, BacktestValidationFailure(
			BacktestPositionSizingValueField, "定期定額累積用單筆下單金額（orderSizing）決定買多少，不能另外給每次開倉押多少")
	case !requestDto.StopLossPercentage.IsZero() || !requestDto.TakeProfitPercentage.IsZero():
		return BacktestRequestDto{}, BacktestValidationFailure(
			BacktestExitLevelsField, "定期定額累積只買不賣，不能設停損或停利")
	case !requestDto.ValidationStartTime.IsZero():
		return BacktestRequestDto{}, BacktestValidationFailure(
			BacktestValidationStartTimeField, "定期定額累積不能切成樣本內與驗證兩段")
	}
	if strings.TrimSpace(requestDto.FillTiming) == "" {
		requestDto.FillTiming = string(FillTimingNextOpen)
	}

	return requestDto, nil
}

// TrancheFrom is what one buy signal spends, never more than what is left of the period's budget.
func (planDomain DcaPlanDomain) TrancheFrom(remainingBudget decimal.Decimal) decimal.Decimal {
	if planDomain.trancheMode == OrderSizingModeHalfRemainingBudget {
		return remainingBudget.Div(decimal.NewFromInt(2))
	}

	return decimal.Min(planDomain.trancheAmount, remainingBudget)
}

const (
	// cashFlowDay is the length deposits are dated by.
	cashFlowDay              = 24 * time.Hour
	daysPerMoneyWeightedYear = 365
	// maximumGrowthLogarithm is about the largest exponent a float can still raise e to.
	maximumGrowthLogarithm = 709.0
	// growthBisectionCount halves the search far below a float's own precision.
	growthBisectionCount = 200
)

// backtestUnitCapital is the capital a return is measured on when only its growth matters, and what the shares of a portfolio add up to.
var backtestUnitCapital = decimal.NewFromInt(1)

// CashFlowLedgerDomain measures an account that keeps receiving deposits, so growth is never confused with money paid in; it knows nothing of orders.
// Its unit-value curve starts at one and grows by each candle's deposit-free return, so the existing curve arithmetic measures it like any other.
type CashFlowLedgerDomain struct {
	deposits       []decimal.Decimal
	moneyCurve     *BacktestEquityCurveDomain
	unitValueCurve *BacktestEquityCurveDomain
}

func NewCashFlowLedgerDomain() *CashFlowLedgerDomain {
	return &CashFlowLedgerDomain{
		deposits:       make([]decimal.Decimal, 0),
		moneyCurve:     NewBacktestEquityCurveDomain(decimal.Zero),
		unitValueCurve: NewBacktestEquityCurveDomain(backtestUnitCapital),
	}
}

// Record is called exactly once per candle; deposited is what landed on it, before anything was bought, and equity is the account at its close.
func (ledgerDomain *CashFlowLedgerDomain) Record(
	candleTime time.Time, deposited decimal.Decimal, equity decimal.Decimal,
) {
	unitValue := ledgerDomain.unitValueCurve.FinalEquity()
	if investedEquity := ledgerDomain.moneyCurve.FinalEquity().Add(deposited); investedEquity.IsPositive() {
		unitValue = unitValue.Mul(equity).Div(investedEquity)
	}

	ledgerDomain.deposits = append(ledgerDomain.deposits, deposited)
	ledgerDomain.moneyCurve.Record(candleTime, equity)
	ledgerDomain.unitValueCurve.Record(candleTime, unitValue)
}

func (ledgerDomain *CashFlowLedgerDomain) TotalDepositedCapital() decimal.Decimal {
	return decimal.Sum(decimal.Zero, ledgerDomain.deposits...)
}

func (ledgerDomain *CashFlowLedgerDomain) TimeWeightedReturn() float64 {
	return ledgerDomain.unitValueCurve.TotalReturnRate()
}

// MoneyWeightedReturn is the annual rate at which every deposit, grown from its own date, adds up to the final equity.
// It is nil when no such rate above −100% exists or it is too large to write down, which includes every deposit landing on the last day.
func (ledgerDomain *CashFlowLedgerDomain) MoneyWeightedReturn() *float64 {
	points := ledgerDomain.moneyCurve.points
	if len(points) == 0 {
		return nil
	}

	lastDay := points[len(points)-1].OpenTime.UTC().Truncate(cashFlowDay)
	finalEquity, _ := ledgerDomain.moneyCurve.FinalEquity().Float64()
	yearsHeld := make([]float64, 0, len(points))
	amounts := make([]float64, 0, len(points))
	lastDayDeposits := 0.0
	for pointIndex, point := range points {
		// A candle without a deposit is no cash flow; zero grown past what a float holds would be no number at all.
		if !ledgerDomain.deposits[pointIndex].IsPositive() {
			continue
		}
		amount, _ := ledgerDomain.deposits[pointIndex].Float64()
		years := lastDay.Sub(point.OpenTime.UTC().Truncate(cashFlowDay)).Hours() / 24 / daysPerMoneyWeightedYear
		if years == 0 {
			lastDayDeposits += amount
			continue
		}
		amounts = append(amounts, amount)
		yearsHeld = append(yearsHeld, years)
	}
	if finalEquity <= lastDayDeposits {
		return nil
	}

	// Searching the logarithm of the yearly growth keeps every candidate above −100%, and the sum only ever rises with it.
	shortfallAt := func(growthLogarithm float64) float64 {
		grown := lastDayDeposits
		for depositIndex, amount := range amounts {
			grown += amount * math.Exp(growthLogarithm*yearsHeld[depositIndex])
		}

		return finalEquity - grown
	}
	// Without an earlier deposit nothing can grow, so this also ends a gain made within the last day.
	// Asked as "not covered" rather than "short", so a sum that is no number is refused too.
	if isCovered := shortfallAt(maximumGrowthLogarithm) <= 0; !isCovered {
		return nil
	}
	upper := maximumGrowthLogarithm
	lower := -1.0
	for shortfallAt(lower) < 0 {
		lower *= 2
	}
	for range growthBisectionCount {
		middle := (lower + upper) / 2
		if shortfallAt(middle) > 0 {
			lower = middle
			continue
		}
		upper = middle
	}
	moneyWeightedReturn := math.Expm1(upper)

	return &moneyWeightedReturn
}

// MonthlyStatDto leaves out purchases, which the ledger never sees.
func (ledgerDomain *CashFlowLedgerDomain) MonthlyStatDto(month ReplayMonthVo) MonthlyStatDto {
	monthlyStatDto := MonthlyStatDto{Month: month.Month}
	openingUnitValue, closingUnitValue := backtestUnitCapital, backtestUnitCapital
	for pointIndex, unitValuePoint := range ledgerDomain.unitValueCurve.points {
		if unitValuePoint.OpenTime.Before(month.FirstOpenTime) {
			openingUnitValue, closingUnitValue = unitValuePoint.Equity, unitValuePoint.Equity
			continue
		}
		if !month.Holds(unitValuePoint.OpenTime) {
			break
		}
		closingUnitValue = unitValuePoint.Equity
		monthlyStatDto.Deposited = monthlyStatDto.Deposited.Add(ledgerDomain.deposits[pointIndex])
		monthlyStatDto.MonthEndEquity = ledgerDomain.moneyCurve.points[pointIndex].Equity
	}
	if openingUnitValue.IsPositive() {
		monthlyStatDto.MonthlyReturnRate, _ = closingUnitValue.Sub(openingUnitValue).Div(openingUnitValue).Float64()
	}

	return monthlyStatDto
}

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

// DcaPerformanceDomain turns one account's cash flows and purchases, or a whole portfolio's added together, into the accumulation report.
type DcaPerformanceDomain struct {
	ledger         *CashFlowLedgerDomain
	completeMonths []ReplayMonthVo
	depositDtos    []DcaDepositDto
	orderDtos      []DcaOrderDto
}

func NewDcaPerformanceDomain(
	ledger *CashFlowLedgerDomain,
	completeMonths []ReplayMonthVo,
	depositDtos []DcaDepositDto,
	orderDtos []DcaOrderDto,
) DcaPerformanceDomain {
	return DcaPerformanceDomain{
		ledger:         ledger,
		completeMonths: completeMonths,
		depositDtos:    depositDtos,
		orderDtos:      orderDtos,
	}
}

// ToDto leaves the baseline comparison to the caller, since only a single symbol has one.
func (performanceDomain DcaPerformanceDomain) ToDto() DcaReportDto {
	reportDto := DcaReportDto{
		TotalDepositedCapital: performanceDomain.ledger.TotalDepositedCapital(),
		TimeWeightedReturn:    performanceDomain.ledger.TimeWeightedReturn(),
		MoneyWeightedReturn:   performanceDomain.ledger.MoneyWeightedReturn(),
		MonthlyStats:          make([]MonthlyStatDto, 0, len(performanceDomain.completeMonths)),
		Deposits:              performanceDomain.depositDtos,
		Orders:                performanceDomain.orderDtos,
	}

	gainingMonthCount := 0
	for _, month := range performanceDomain.completeMonths {
		monthlyStatDto := performanceDomain.ledger.MonthlyStatDto(month)
		boughtUnits := decimal.Zero
		for _, orderDto := range performanceDomain.orderDtos {
			if month.Holds(orderDto.Time) {
				monthlyStatDto.Deployed = monthlyStatDto.Deployed.Add(orderDto.Amount)
				boughtUnits = boughtUnits.Add(orderDto.Units)
			}
		}
		if boughtUnits.IsPositive() {
			monthlyStatDto.AverageEntryPrice = decimal.NewNullDecimal(monthlyStatDto.Deployed.Div(boughtUnits))
		}
		if monthlyStatDto.MonthlyReturnRate > 0 {
			gainingMonthCount++
		}
		reportDto.MonthlyStats = append(reportDto.MonthlyStats, monthlyStatDto)
	}
	if len(performanceDomain.completeMonths) > 0 {
		monthlyWinRate := float64(gainingMonthCount) / float64(len(performanceDomain.completeMonths))
		reportDto.MonthlyWinRate = &monthlyWinRate
	}

	return reportDto
}

// DcaSimulationDomain replays an accumulating account candle by candle, with its first-day baseline and buy-and-hold beside it, as pure arithmetic.
type DcaSimulationDomain struct {
	symbol        string
	plan          DcaPlanDomain
	positionTerms position.BacktestPositionTermsDomain
	fillTiming    BacktestFillTimingDomain
	calendar      DepositPeriodCalendarDomain
	inputKCandles []kcandle.KCandleVo
	// signals holds exactly one opinion per candle.
	signals            []position.SignalDomain
	tradingDaysPerYear int
}

func NewDcaSimulationDomain(
	symbol string,
	plan DcaPlanDomain,
	positionTerms position.BacktestPositionTermsDomain,
	fillTiming BacktestFillTimingDomain,
	calendar DepositPeriodCalendarDomain,
	inputKCandles []kcandle.KCandleVo,
	signals []position.SignalDomain,
	tradingDaysPerYear int,
) DcaSimulationDomain {
	return DcaSimulationDomain{
		symbol:             symbol,
		plan:               plan,
		positionTerms:      positionTerms,
		fillTiming:         fillTiming,
		calendar:           calendar,
		inputKCandles:      inputKCandles,
		signals:            signals,
		tradingDaysPerYear: tradingDaysPerYear,
	}
}

// ToDto walks once in the order that keeps a report honest: a deposit lands, then what was decided is bought, then the account is valued.
func (simulationDomain DcaSimulationDomain) ToDto() BacktestResultDto {
	strategy := NewDcaAccountDomain(simulationDomain.symbol, simulationDomain.plan, simulationDomain.positionTerms)
	baseline := NewDcaAccountDomain(simulationDomain.symbol, simulationDomain.plan, simulationDomain.positionTerms)
	ledger := NewCashFlowLedgerDomain()
	// The benchmark is measured against the unit value, which also starts at one.
	buyAndHold := NewBacktestBuyAndHoldDomain(
		backtestUnitCapital, simulationDomain.positionTerms.TransactionCosts(), simulationDomain.positionTerms.Slippage())
	fillsAtNextOpen := simulationDomain.fillTiming.FillsAtNextOpen()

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
		FillTiming:      string(simulationDomain.fillTiming.Value()),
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

// DepositIntervalDomain cuts the calendar into deposit periods; every date it takes and gives is a UTC midnight standing for a market's own date.
type DepositIntervalDomain struct {
	value DepositIntervalVo
}

// NewDepositIntervalDomain defaults an empty declaration to monthly.
func NewDepositIntervalDomain(declared string) (DepositIntervalDomain, error) {
	switch normalizedDeclaration := strings.TrimSpace(declared); {
	case normalizedDeclaration == "", strings.EqualFold(normalizedDeclaration, string(DepositIntervalMonthly)):
		return DepositIntervalDomain{value: DepositIntervalMonthly}, nil
	case strings.EqualFold(normalizedDeclaration, string(DepositIntervalWeekly)):
		return DepositIntervalDomain{value: DepositIntervalWeekly}, nil
	}

	return DepositIntervalDomain{}, fmt.Errorf("入金週期只能是 %s（每月）或 %s（每週）",
		DepositIntervalMonthly, DepositIntervalWeekly)
}

func (depositIntervalDomain DepositIntervalDomain) PeriodStartOf(date time.Time) time.Time {
	if depositIntervalDomain.value == DepositIntervalWeekly {
		daysSinceMonday := (int(date.Weekday()) + 6) % 7

		return date.AddDate(0, 0, -daysSinceMonday)
	}

	return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// PeriodEndOf is the first date of the period after the one starting on periodStart.
func (depositIntervalDomain DepositIntervalDomain) PeriodEndOf(periodStart time.Time) time.Time {
	if depositIntervalDomain.value == DepositIntervalWeekly {
		return periodStart.AddDate(0, 0, 7)
	}

	return periodStart.AddDate(0, 1, 0)
}

// DepositPeriodCalendarDomain places every replayed candle in its deposit period, by the market's own dates; trading days are simply the dates that have candles.
type DepositPeriodCalendarDomain struct {
	places         []candlePeriodPlace
	completeMonths []ReplayMonthVo
}

type candlePeriodPlace struct {
	receivesDeposit bool
	forcesPurchase  bool
	continuesPeriod bool
}

// NewDepositPeriodCalendarDomain judges the requested stretch by date rather than time of day, so an end at midnight on 31 December still covers December.
func NewDepositPeriodCalendarDomain(
	plan DcaPlanDomain, market market.MarketDomain, candleOpenTimes []time.Time, startTime time.Time, endTime time.Time,
) DepositPeriodCalendarDomain {
	candleDates := make([]time.Time, 0, len(candleOpenTimes))
	for _, candleOpenTime := range candleOpenTimes {
		candleDates = append(candleDates, market.CalendarDateOf(candleOpenTime))
	}
	// Dates after the requested end are never replayed, so a period still holding a session there is unfinished.
	firstDateAfterStretch := market.CalendarDateOf(endTime).AddDate(0, 0, 1)

	places := make([]candlePeriodPlace, len(candleOpenTimes))
	for firstIndex, nextIndex := 0, 0; firstIndex < len(candleDates); firstIndex = nextIndex {
		periodStart := plan.depositInterval.PeriodStartOf(candleDates[firstIndex])
		periodEnd := plan.depositInterval.PeriodEndOf(periodStart)
		lastIndexPerTradingDay := make([]int, 0)
		for ; nextIndex < len(candleDates) && candleDates[nextIndex].Before(periodEnd); nextIndex++ {
			places[nextIndex].continuesPeriod = true
			if nextIndex > firstIndex && candleDates[nextIndex].Equal(candleDates[nextIndex-1]) {
				lastIndexPerTradingDay[len(lastIndexPerTradingDay)-1] = nextIndex
				continue
			}
			lastIndexPerTradingDay = append(lastIndexPerTradingDay, nextIndex)
		}
		places[firstIndex].receivesDeposit = true
		places[nextIndex-1].continuesPeriod = false

		if plan.forcedPurchaseDayCount > 0 && !market.HoldsSessionBetween(firstDateAfterStretch, periodEnd) {
			decidingDay := max(0, len(lastIndexPerTradingDay)-plan.forcedPurchaseDayCount)
			places[lastIndexPerTradingDay[decidingDay]].forcesPurchase = true
		}
	}

	monthly := DepositIntervalDomain{value: DepositIntervalMonthly}
	startDate := market.CalendarDateOf(startTime)
	completeMonths := make([]ReplayMonthVo, 0)
	for candleIndex, candleDate := range candleDates {
		monthStart := monthly.PeriodStartOf(candleDate)
		if market.HoldsSessionBetween(monthStart, startDate) ||
			market.HoldsSessionBetween(firstDateAfterStretch, monthly.PeriodEndOf(monthStart)) {
			continue
		}
		month := monthStart.Format("2006-01")
		if len(completeMonths) == 0 || completeMonths[len(completeMonths)-1].Month != month {
			completeMonths = append(completeMonths,
				ReplayMonthVo{Month: month, FirstOpenTime: candleOpenTimes[candleIndex]})
		}
		completeMonths[len(completeMonths)-1].LastOpenTime = candleOpenTimes[candleIndex]
	}

	return DepositPeriodCalendarDomain{places: places, completeMonths: completeMonths}
}

func (calendarDomain DepositPeriodCalendarDomain) ReceivesDepositAt(candleIndex int) bool {
	return calendarDomain.places[candleIndex].receivesDeposit
}

// ForcesPurchaseAfter reports that whatever is left of the period's budget has to be spent once this candle is over, and that the next candle still belongs to the period.
func (calendarDomain DepositPeriodCalendarDomain) ForcesPurchaseAfter(candleIndex int) bool {
	place := calendarDomain.places[candleIndex]

	return place.forcesPurchase && place.continuesPeriod
}

// ForcesPurchaseAtClose reports the same on the period's last candle, whose close is the last price the period has.
func (calendarDomain DepositPeriodCalendarDomain) ForcesPurchaseAtClose(candleIndex int) bool {
	place := calendarDomain.places[candleIndex]

	return place.forcesPurchase && !place.continuesPeriod
}

// CompleteMonths are the calendar months the requested stretch covers whole, oldest first, whatever the deposit interval.
func (calendarDomain DepositPeriodCalendarDomain) CompleteMonths() []ReplayMonthVo {
	return calendarDomain.completeMonths
}
