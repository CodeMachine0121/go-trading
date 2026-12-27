package backtest

import (
	"math"
	"time"

	"github.com/shopspring/decimal"
)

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
