package backtest

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

const (
	maximumPortfolioSymbolCount = 10
	// maximumJoinedSymbolLength is what a run's symbol column holds.
	maximumJoinedSymbolLength = 255
)

var portfolioWeightTolerance = decimal.RequireFromString("0.001")

// BacktestPortfolioDomain is one submission spread over several symbols, each with a fixed share it never lends to or borrows from another.
type BacktestPortfolioDomain struct {
	request BacktestRunRequestDto
	symbols []string
	// shares are the weights over their own sum, the last one taking the rounding, so the money handed out is exactly the money given.
	shares []decimal.Decimal
}

// NewBacktestPortfolioDomain expects a request that carries a portfolio.
func NewBacktestPortfolioDomain(request BacktestRunRequestDto) (BacktestPortfolioDomain, error) {
	portfolio := *request.Portfolio
	if len(portfolio.Symbols) == 0 {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(
			BacktestPortfolioSymbolsField, "投資組合至少要有一個交易標的")
	}
	if len(portfolio.Symbols) > maximumPortfolioSymbolCount {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
			"投資組合最多 %d 個交易標的，這次有 %d 個", maximumPortfolioSymbolCount, len(portfolio.Symbols)))
	}

	symbols := make([]string, 0, len(portfolio.Symbols))
	for _, declaredSymbol := range portfolio.Symbols {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(declaredSymbol))
		if symbolError != nil {
			return BacktestPortfolioDomain{}, BacktestValidationFailure(
				BacktestPortfolioSymbolsField, symbolError.Error())
		}
		if slices.Contains(symbols, tradingSymbol.Value()) {
			return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
				"投資組合裡 %s 重複了", tradingSymbol.Value()))
		}
		symbols = append(symbols, tradingSymbol.Value())
	}

	if len(portfolio.Weights) != len(symbols) {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioWeightsField, fmt.Sprintf(
			"權重要和交易標的一樣多：%d 個標的、%d 個權重", len(symbols), len(portfolio.Weights)))
	}
	for weightIndex, weight := range portfolio.Weights {
		if !weight.IsPositive() {
			return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioWeightsField, fmt.Sprintf(
				"%s 的權重必須大於零", symbols[weightIndex]))
		}
	}
	weightSum := decimal.Sum(decimal.Zero, portfolio.Weights...)
	if weightSum.Sub(backtestUnitCapital).Abs().GreaterThan(portfolioWeightTolerance) {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioWeightsField, fmt.Sprintf(
			"權重加起來要是 1（容許誤差 %s），這次加起來是 %s", portfolioWeightTolerance, weightSum))
	}

	shares := make([]decimal.Decimal, 0, len(symbols))
	unallocated := backtestUnitCapital
	for _, weight := range portfolio.Weights[:len(symbols)-1] {
		share := weight.Div(weightSum)
		shares = append(shares, share)
		unallocated = unallocated.Sub(share)
	}
	portfolioDomain := BacktestPortfolioDomain{
		request: request, symbols: symbols, shares: append(shares, unallocated)}
	if len(portfolioDomain.JoinedSymbol()) > maximumJoinedSymbolLength {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
			"投資組合的交易標的名稱加起來太長了，最多 %d 個字元", maximumJoinedSymbolLength))
	}

	declaredSymbol, isSplit := "", false
	switch {
	case request.SpotScript != nil:
		declaredSymbol, isSplit = request.SpotScript.Symbol, !request.SpotScript.ValidationStartTime.IsZero()
	case request.SpotTradingStrategy != nil:
		declaredSymbol = request.SpotTradingStrategy.Symbol
		isSplit = !request.SpotTradingStrategy.ValidationStartTime.IsZero()
	}
	if declaredSymbol != "" && !slices.Contains(symbols, strings.ToUpper(strings.TrimSpace(declaredSymbol))) {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
			"另外指定的交易標的 %s 不在投資組合裡", declaredSymbol))
	}
	if isSplit {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(
			BacktestValidationStartTimeField, "投資組合回測不能切成樣本內與驗證兩段")
	}

	return portfolioDomain, nil
}

func (portfolioDomain BacktestPortfolioDomain) Symbols() []string {
	return portfolioDomain.symbols
}

// JoinedSymbol names the whole portfolio where a single symbol's name would stand.
func (portfolioDomain BacktestPortfolioDomain) JoinedSymbol() string {
	return strings.Join(portfolioDomain.symbols, ",")
}

// SleeveRequest is an ordinary single-symbol request with every amount of money cut down to that symbol's share; the submission itself is left as it was.
func (portfolioDomain BacktestPortfolioDomain) SleeveRequest(symbolIndex int) BacktestRunRequestDto {
	symbol, share := portfolioDomain.symbols[symbolIndex], NewPortfolioShareDomain(portfolioDomain.shares[symbolIndex])
	sleeveRequest := BacktestRunRequestDto{}
	if portfolioDomain.request.SpotScript != nil {
		scriptRequest := *portfolioDomain.request.SpotScript
		scriptRequest.Symbol = symbol
		scriptRequest.InitialCapital = share.Of(scriptRequest.InitialCapital)
		scriptRequest.PositionSizingValue = share.OfPositionSizing(
			scriptRequest.PositionSizingMode, scriptRequest.PositionSizingValue)
		scriptRequest.Execution = share.OfExecution(scriptRequest.Execution)
		sleeveRequest.SpotScript = &scriptRequest
	}
	if portfolioDomain.request.SpotTradingStrategy != nil {
		strategyRequest := *portfolioDomain.request.SpotTradingStrategy
		strategyRequest.Symbol = symbol
		strategyRequest.InitialCapital = share.Of(strategyRequest.InitialCapital)
		strategyRequest.PositionSizingValue = share.OfPositionSizing(
			strategyRequest.PositionSizingMode, strategyRequest.PositionSizingValue)
		strategyRequest.Execution = share.OfExecution(strategyRequest.Execution)
		sleeveRequest.SpotTradingStrategy = &strategyRequest
	}

	return sleeveRequest
}

// RequireOneMarket takes each symbol's market in the portfolio's order; calendars and trading days could not be shared across two.
func (portfolioDomain BacktestPortfolioDomain) RequireOneMarket(markets []market.MarketDomain) error {
	for symbolIndex, market := range markets {
		if market.Value() != markets[0].Value() {
			return BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
				"投資組合的交易標的要在同一個市場：%s 和 %s 不是",
				portfolioDomain.symbols[0], portfolioDomain.symbols[symbolIndex]))
		}
	}

	return nil
}

// Combined expects one finished sleeve per symbol, in the portfolio's order.
func (portfolioDomain BacktestPortfolioDomain) Combined(sleeves []BacktestSleeveDomain) BacktestResultDto {
	return NewBacktestPortfolioResultDomain(portfolioDomain, sleeves).ToDto()
}

// PortfolioShareDomain is one symbol's part of the portfolio's money.
type PortfolioShareDomain struct {
	share decimal.Decimal
}

func NewPortfolioShareDomain(share decimal.Decimal) PortfolioShareDomain {
	return PortfolioShareDomain{share: share}
}

func (shareDomain PortfolioShareDomain) Of(amount decimal.Decimal) decimal.Decimal {
	return amount.Mul(shareDomain.share)
}

// OfPositionSizing cuts a fixed amount only: a percentage is of the symbol's own capital, which is already its share.
func (shareDomain PortfolioShareDomain) OfPositionSizing(declaredMode string, value decimal.Decimal) decimal.Decimal {
	if strings.EqualFold(strings.TrimSpace(declaredMode), string(position.PositionSizingModeFixedAmount)) {
		return shareDomain.Of(value)
	}

	return value
}

// OfExecution is a copy with every fixed amount of money cut to the share, sharing nothing the caller could see change.
func (shareDomain PortfolioShareDomain) OfExecution(executionDto BacktestExecutionDto) BacktestExecutionDto {
	if executionDto.RecurringDeposit != nil {
		recurringDeposit := *executionDto.RecurringDeposit
		recurringDeposit.Amount = shareDomain.Of(recurringDeposit.Amount)
		executionDto.RecurringDeposit = &recurringDeposit
	}
	if executionDto.OrderSizing != nil {
		orderSizing := *executionDto.OrderSizing
		orderSizing.Value = shareDomain.Of(orderSizing.Value)
		executionDto.OrderSizing = &orderSizing
	}

	return executionDto
}

// BacktestPortfolioResultDomain merges every symbol's finished replay into one report, measured as if it had been one account.
type BacktestPortfolioResultDomain struct {
	portfolio BacktestPortfolioDomain
	sleeves   []BacktestSleeveDomain
}

// NewBacktestPortfolioResultDomain expects one finished sleeve per symbol, in the portfolio's order.
func NewBacktestPortfolioResultDomain(
	portfolio BacktestPortfolioDomain, sleeves []BacktestSleeveDomain,
) BacktestPortfolioResultDomain {
	return BacktestPortfolioResultDomain{portfolio: portfolio, sleeves: sleeves}
}

func (portfolioResultDomain BacktestPortfolioResultDomain) ToDto() BacktestResultDto {
	portfolio := portfolioResultDomain.portfolio
	reportDto := PortfolioReportDto{
		Portfolio: BacktestPortfolioDto{Symbols: portfolio.symbols, Weights: portfolio.request.Portfolio.Weights},
	}
	totals, trades := NewPortfolioTotalsDomain(), NewPortfolioTradesDomain()
	accumulation, curves := NewPortfolioAccumulationDomain(), NewPortfolioCurvesDomain()
	for symbolIndex, sleeve := range portfolioResultDomain.sleeves {
		symbol := portfolio.symbols[symbolIndex]
		totals.Add(sleeve.resultDto)
		trades.Add(symbol, sleeve.resultDto.ClosedTrades)
		accumulation.Add(sleeve)
		curves.Add(sleeve, portfolio.shares[symbolIndex])
		reportDto.SymbolResults = append(reportDto.SymbolResults,
			sleeve.ToPortfolioSymbolResultDto(symbol, reportDto.Portfolio.Weights[symbolIndex]))
		reportDto.CorrelationMatrix = append(reportDto.CorrelationMatrix,
			sleeve.CorrelationsWith(portfolioResultDomain.sleeves, symbolIndex))
	}

	performance := curves.Measured(totals.InitialCapital(), accumulation)
	summaryDto := performance.MeasuredOnto(
		totals.SummaryDto(), portfolioResultDomain.sleeves[0].market.TradingDaysPerYear())
	summaryDto.WinRate = trades.WinRate()
	summaryDto.BacktestTradeStatisticsDto = trades.StatisticsDto()
	reportDto.TotalTradeCount = summaryDto.PositionOpenCount

	firstResultDto := portfolioResultDomain.sleeves[0].resultDto
	equityPointDtos := performance.equityCurve.PointDtos()

	return BacktestResultDto{
		Symbol:             portfolio.JoinedSymbol(),
		Interval:           firstResultDto.Interval,
		StartTime:          equityPointDtos[0].OpenTime,
		EndTime:            equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:    totals.UsedCandleCount(),
		Summary:            summaryDto,
		ClosedTrades:       trades.ToDtos(),
		EquityCurve:        equityPointDtos,
		FillTiming:         firstResultDto.FillTiming,
		DcaReportDto:       accumulation.ReportDtoOver(performance.ledger),
		PortfolioReportDto: &reportDto,
	}
}

// PortfolioTotalsDomain adds up what is simply the sum of every symbol's own figure.
type PortfolioTotalsDomain struct {
	usedCandleCount int
	summaryDto      BacktestSummaryDto
}

func NewPortfolioTotalsDomain() *PortfolioTotalsDomain {
	return &PortfolioTotalsDomain{}
}

func (totalsDomain *PortfolioTotalsDomain) Add(resultDto BacktestResultDto) {
	totalsDomain.usedCandleCount += resultDto.UsedCandleCount
	totalsDomain.summaryDto.InitialCapital = totalsDomain.summaryDto.InitialCapital.Add(resultDto.Summary.InitialCapital)
	totalsDomain.summaryDto.PositionOpenCount += resultDto.Summary.PositionOpenCount
	totalsDomain.summaryDto.StopLossExitCount += resultDto.Summary.StopLossExitCount
	totalsDomain.summaryDto.TakeProfitExitCount += resultDto.Summary.TakeProfitExitCount
	totalsDomain.summaryDto.ConflictedCandleCount += resultDto.Summary.ConflictedCandleCount
	totalsDomain.summaryDto.TotalTransactionCost = totalsDomain.summaryDto.TotalTransactionCost.Add(
		resultDto.Summary.TotalTransactionCost)
}

func (totalsDomain *PortfolioTotalsDomain) UsedCandleCount() int {
	return totalsDomain.usedCandleCount
}

func (totalsDomain *PortfolioTotalsDomain) InitialCapital() decimal.Decimal {
	return totalsDomain.summaryDto.InitialCapital
}

// SummaryDto leaves every figure that is not a sum empty.
func (totalsDomain *PortfolioTotalsDomain) SummaryDto() BacktestSummaryDto {
	return totalsDomain.summaryDto
}

// PortfolioAccumulationDomain gathers every symbol's deposits, purchases and whole months; it stays empty unless the replays accumulated.
type PortfolioAccumulationDomain struct {
	accumulates bool
	depositDtos []DcaDepositDto
	orderDtos   []DcaOrderDto
	months      *PortfolioMonthsDomain
}

func NewPortfolioAccumulationDomain() *PortfolioAccumulationDomain {
	return &PortfolioAccumulationDomain{
		depositDtos: make([]DcaDepositDto, 0), orderDtos: make([]DcaOrderDto, 0), months: NewPortfolioMonthsDomain(),
	}
}

func (accumulationDomain *PortfolioAccumulationDomain) Add(sleeve BacktestSleeveDomain) {
	if sleeve.resultDto.DcaReportDto == nil {
		return
	}

	accumulationDomain.accumulates = true
	accumulationDomain.depositDtos = append(accumulationDomain.depositDtos, sleeve.resultDto.Deposits...)
	accumulationDomain.orderDtos = append(accumulationDomain.orderDtos, sleeve.resultDto.Orders...)
	accumulationDomain.months.Add(sleeve.completeMonths)
}

func (accumulationDomain *PortfolioAccumulationDomain) Accumulates() bool {
	return accumulationDomain.accumulates
}

// DepositedByOpenTime is keyed by Unix seconds.
func (accumulationDomain *PortfolioAccumulationDomain) DepositedByOpenTime() map[int64]decimal.Decimal {
	depositedByOpenTime := make(map[int64]decimal.Decimal)
	for _, depositDto := range accumulationDomain.depositDtos {
		openTime := depositDto.Time.Unix()
		depositedByOpenTime[openTime] = depositedByOpenTime[openTime].Add(depositDto.Amount)
	}

	return depositedByOpenTime
}

// ReportDtoOver is nil unless the replays accumulated.
func (accumulationDomain *PortfolioAccumulationDomain) ReportDtoOver(ledger *CashFlowLedgerDomain) *DcaReportDto {
	if !accumulationDomain.accumulates {
		return nil
	}

	slices.SortStableFunc(accumulationDomain.depositDtos, func(one DcaDepositDto, other DcaDepositDto) int {
		return one.Time.Compare(other.Time)
	})
	slices.SortStableFunc(accumulationDomain.orderDtos, func(one DcaOrderDto, other DcaOrderDto) int {
		return one.Time.Compare(other.Time)
	})
	dcaReportDto := NewDcaPerformanceDomain(ledger, accumulationDomain.months.Months(),
		accumulationDomain.depositDtos, accumulationDomain.orderDtos).ToDto()
	// One average over shares of different symbols would mean nothing.
	for monthIndex := range dcaReportDto.MonthlyStats {
		dcaReportDto.MonthlyStats[monthIndex].AverageEntryPrice = decimal.NullDecimal{}
	}

	return &dcaReportDto
}

// PortfolioCurvesDomain adds up every symbol's equity, and beside it what buying and holding the same shares would have made.
type PortfolioCurvesDomain struct {
	equity     *CombinedEquityCurveDomain
	buyAndHold *CombinedEquityCurveDomain
}

func NewPortfolioCurvesDomain() PortfolioCurvesDomain {
	return PortfolioCurvesDomain{equity: NewCombinedEquityCurveDomain(), buyAndHold: NewCombinedEquityCurveDomain()}
}

func (curvesDomain PortfolioCurvesDomain) Add(sleeve BacktestSleeveDomain, share decimal.Decimal) {
	curvesDomain.equity.Add(sleeve.resultDto.Summary.InitialCapital, sleeve.resultDto.EquityCurve, backtestUnitCapital)
	curvesDomain.buyAndHold.Add(backtestUnitCapital, sleeve.buyAndHoldPoints, share)
}

func (curvesDomain PortfolioCurvesDomain) Measured(
	initialCapital decimal.Decimal, accumulation *PortfolioAccumulationDomain,
) PortfolioPerformanceDomain {
	performance := PortfolioPerformanceDomain{
		equityCurve:     NewBacktestEquityCurveDomain(initialCapital),
		buyAndHoldCurve: NewBacktestEquityCurveDomain(backtestUnitCapital),
		ledger:          NewCashFlowLedgerDomain(),
	}
	depositedByOpenTime := accumulation.DepositedByOpenTime()
	for _, equityPoint := range curvesDomain.equity.Points() {
		performance.equityCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
		performance.ledger.Record(
			equityPoint.OpenTime, depositedByOpenTime[equityPoint.OpenTime.Unix()], equityPoint.Equity)
	}
	for _, equityPoint := range curvesDomain.buyAndHold.Points() {
		performance.buyAndHoldCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
	}

	performance.growthCurve = performance.equityCurve
	if accumulation.Accumulates() {
		performance.growthCurve = performance.ledger.unitValueCurve
	}

	return performance
}

// PortfolioPerformanceDomain is how the portfolio did as one account.
type PortfolioPerformanceDomain struct {
	equityCurve     *BacktestEquityCurveDomain
	buyAndHoldCurve *BacktestEquityCurveDomain
	ledger          *CashFlowLedgerDomain
	// growthCurve is the money itself, unless deposits would pass for growth.
	growthCurve *BacktestEquityCurveDomain
}

// MeasuredOnto fills in the figures read off the curves.
func (performanceDomain PortfolioPerformanceDomain) MeasuredOnto(
	summaryDto BacktestSummaryDto, tradingDaysPerYear int,
) BacktestSummaryDto {
	summaryDto.FinalEquity = performanceDomain.equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = performanceDomain.growthCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = performanceDomain.growthCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = performanceDomain.growthCurve.RiskAdjustedReturnDto(tradingDaysPerYear)

	buyAndHoldReturnRate := performanceDomain.buyAndHoldCurve.TotalReturnRate()
	buyAndHoldDrawdown := performanceDomain.buyAndHoldCurve.MaximumDrawdown()
	excessReturn := summaryDto.TotalReturnRate - buyAndHoldReturnRate
	summaryDto.BacktestBuyAndHoldBenchmarkDto = BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &buyAndHoldReturnRate,
		BuyAndHoldMaximumDrawdown: &buyAndHoldDrawdown,
		ExcessReturn:              &excessReturn,
	}

	return summaryDto
}

// BacktestSleeveDomain is one symbol's finished share of a portfolio.
type BacktestSleeveDomain struct {
	resultDto BacktestResultDto
	market    market.MarketDomain
	// buyAndHoldPoints grow from a capital of one, so a share of the portfolio is a plain multiplication.
	buyAndHoldPoints []EquityPointDto
	dailyCloses      []DailyCloseVo
	// completeMonths is empty unless the replay accumulated.
	completeMonths []ReplayMonthVo
}

func (sleeveDomain BacktestSleeveDomain) ToPortfolioSymbolResultDto(
	symbol string, weight decimal.Decimal,
) PortfolioSymbolResultDto {
	symbolResultDto := PortfolioSymbolResultDto{Symbol: symbol, Weight: weight, Summary: sleeveDomain.resultDto.Summary}
	if sleeveDomain.resultDto.DcaReportDto != nil {
		symbolResultDto.DcaBaselineComparison = sleeveDomain.resultDto.DcaBaselineComparison
	}

	return symbolResultDto
}

// CorrelationsWith is this sleeve's row of the matrix; it stands at ownIndex among the sleeves, where it is one.
func (sleeveDomain BacktestSleeveDomain) CorrelationsWith(sleeves []BacktestSleeveDomain, ownIndex int) []*float64 {
	correlations := make([]*float64, 0, len(sleeves))
	for sleeveIndex, sleeve := range sleeves {
		if sleeveIndex == ownIndex {
			correlations = append(correlations, new(1.0))
			continue
		}
		correlations = append(correlations, sleeveDomain.CorrelationWith(sleeve))
	}

	return correlations
}

// CorrelationWith is Pearson's, over the returns between the dates both symbols traded.
// It is nil with fewer than two such returns, when either symbol's never vary, or when they are beyond what a float can work out.
func (sleeveDomain BacktestSleeveDomain) CorrelationWith(other BacktestSleeveDomain) *float64 {
	otherCloses := make(map[time.Time]decimal.Decimal, len(other.dailyCloses))
	for _, otherClose := range other.dailyCloses {
		otherCloses[otherClose.Date] = otherClose.Close
	}

	returns, otherReturns := make([]float64, 0), make([]float64, 0)
	previousClose, previousOtherClose := decimal.Zero, decimal.Zero
	for _, dailyClose := range sleeveDomain.dailyCloses {
		otherClose, bothTraded := otherCloses[dailyClose.Date]
		if !bothTraded {
			continue
		}
		if previousClose.IsPositive() && previousOtherClose.IsPositive() {
			returns = append(returns, dailyClose.Close.Div(previousClose).InexactFloat64()-1)
			otherReturns = append(otherReturns, otherClose.Div(previousOtherClose).InexactFloat64()-1)
		}
		previousClose, previousOtherClose = dailyClose.Close, otherClose
	}

	// Identical returns have no variation; the computed one would be float noise, not zero.
	varies, otherVaries := false, false
	mean, otherMean := 0.0, 0.0
	for returnIndex := range returns {
		varies = varies || returns[returnIndex] != returns[0]
		otherVaries = otherVaries || otherReturns[returnIndex] != otherReturns[0]
		mean += returns[returnIndex] / float64(len(returns))
		otherMean += otherReturns[returnIndex] / float64(len(returns))
	}
	if !varies || !otherVaries {
		return nil
	}

	covariance, variance, otherVariance := 0.0, 0.0, 0.0
	for returnIndex := range returns {
		deviation, otherDeviation := returns[returnIndex]-mean, otherReturns[returnIndex]-otherMean
		covariance += deviation * otherDeviation
		variance += deviation * deviation
		otherVariance += otherDeviation * otherDeviation
	}
	correlation := max(-1, min(1, covariance/math.Sqrt(variance*otherVariance)))
	// Returns too large or too small to square leave no number, which JSON cannot carry.
	if math.IsNaN(correlation) {
		return nil
	}

	return &correlation
}

// CombinedEquityCurveDomain adds curves whose candles need not line up: it adds up changes, so a curve without a candle at some moment simply keeps its last value there.
type CombinedEquityCurveDomain struct {
	openingEquity decimal.Decimal
	// changesByOpenTime is keyed by Unix seconds.
	changesByOpenTime map[int64]decimal.Decimal
}

func NewCombinedEquityCurveDomain() *CombinedEquityCurveDomain {
	return &CombinedEquityCurveDomain{changesByOpenTime: make(map[int64]decimal.Decimal)}
}

// Add counts openingEquity until the curve's own first point.
func (combinedCurveDomain *CombinedEquityCurveDomain) Add(
	openingEquity decimal.Decimal, pointDtos []EquityPointDto, share decimal.Decimal,
) {
	combinedCurveDomain.openingEquity = combinedCurveDomain.openingEquity.Add(openingEquity.Mul(share))
	previousEquity := openingEquity
	for _, pointDto := range pointDtos {
		openTime := pointDto.OpenTime.Unix()
		combinedCurveDomain.changesByOpenTime[openTime] = combinedCurveDomain.changesByOpenTime[openTime].
			Add(pointDto.Equity.Sub(previousEquity).Mul(share))
		previousEquity = pointDto.Equity
	}
}

// Points holds one point per moment any curve has one, oldest first.
func (combinedCurveDomain *CombinedEquityCurveDomain) Points() []EquityPointVo {
	points := make([]EquityPointVo, 0, len(combinedCurveDomain.changesByOpenTime))
	equity := combinedCurveDomain.openingEquity
	for _, openTime := range slices.Sorted(maps.Keys(combinedCurveDomain.changesByOpenTime)) {
		equity = equity.Add(combinedCurveDomain.changesByOpenTime[openTime])
		points = append(points, EquityPointVo{OpenTime: time.Unix(openTime, 0).UTC(), Equity: equity})
	}

	return points
}

// PortfolioMonthsDomain joins the complete months of every symbol: all cover the same requested stretch, but one may be missing some of a month's candles.
type PortfolioMonthsDomain struct {
	months []ReplayMonthVo
}

func NewPortfolioMonthsDomain() *PortfolioMonthsDomain {
	return &PortfolioMonthsDomain{months: make([]ReplayMonthVo, 0)}
}

func (monthsDomain *PortfolioMonthsDomain) Add(symbolMonths []ReplayMonthVo) {
	for _, symbolMonth := range symbolMonths {
		monthIndex := slices.IndexFunc(monthsDomain.months, func(month ReplayMonthVo) bool {
			return month.Month == symbolMonth.Month
		})
		if monthIndex < 0 {
			monthsDomain.months = append(monthsDomain.months, symbolMonth)
			continue
		}
		monthsDomain.months[monthIndex] = monthsDomain.months[monthIndex].Covering(symbolMonth)
	}
	slices.SortFunc(monthsDomain.months, func(one ReplayMonthVo, other ReplayMonthVo) int {
		return one.FirstOpenTime.Compare(other.FirstOpenTime)
	})
}

// Months are oldest first.
func (monthsDomain *PortfolioMonthsDomain) Months() []ReplayMonthVo {
	return monthsDomain.months
}

// PortfolioTradesDomain gathers the closed trades of every symbol and measures them as one account's, in the order they closed, which is also the order a losing streak is counted in.
type PortfolioTradesDomain struct {
	closedTradeDtos []position.ClosedTradeDto
}

func NewPortfolioTradesDomain() *PortfolioTradesDomain {
	return &PortfolioTradesDomain{closedTradeDtos: make([]position.ClosedTradeDto, 0)}
}

func (tradesDomain *PortfolioTradesDomain) Add(symbol string, closedTradeDtos []position.ClosedTradeDto) {
	for _, closedTradeDto := range closedTradeDtos {
		closedTradeDto.Symbol = symbol
		tradesDomain.closedTradeDtos = append(tradesDomain.closedTradeDtos, closedTradeDto)
	}
	slices.SortStableFunc(tradesDomain.closedTradeDtos, func(one position.ClosedTradeDto, other position.ClosedTradeDto) int {
		return one.ExitTime.Compare(other.ExitTime)
	})
}

func (tradesDomain *PortfolioTradesDomain) ToDtos() []position.ClosedTradeDto {
	return tradesDomain.closedTradeDtos
}

// WinRate is nil when nothing has closed, so it is not read as losing every time.
func (tradesDomain *PortfolioTradesDomain) WinRate() *float64 {
	if len(tradesDomain.closedTradeDtos) == 0 {
		return nil
	}

	winCount := 0
	for _, closedTradeDto := range tradesDomain.closedTradeDtos {
		if closedTradeDto.Profit.IsPositive() {
			winCount++
		}
	}
	winRate := float64(winCount) / float64(len(tradesDomain.closedTradeDtos))

	return &winRate
}

func (tradesDomain *PortfolioTradesDomain) StatisticsDto() BacktestTradeStatisticsDto {
	outcomes := make([]position.TradeOutcomeVo, 0, len(tradesDomain.closedTradeDtos))
	for _, closedTradeDto := range tradesDomain.closedTradeDtos {
		transactionCost := closedTradeDto.EntryCost.Add(closedTradeDto.ExitCost)
		outcomes = append(outcomes, position.TradeOutcomeVo{
			NetProfit:       closedTradeDto.Profit,
			GrossProfit:     closedTradeDto.Profit.Add(transactionCost),
			TransactionCost: transactionCost,
			EntryTime:       closedTradeDto.EntryTime,
			ExitTime:        closedTradeDto.ExitTime,
		})
	}

	return NewBacktestTradeStatisticsDomain(outcomes).ToDto()
}
