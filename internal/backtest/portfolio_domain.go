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
	symbol, share := portfolioDomain.symbols[symbolIndex], portfolioDomain.shares[symbolIndex]
	positionSizingShare := func(declaredMode string) decimal.Decimal {
		if strings.EqualFold(strings.TrimSpace(declaredMode), string(position.PositionSizingModeFixedAmount)) {
			return share
		}

		// A percentage is of the symbol's own capital, which is already its share.
		return backtestUnitCapital
	}

	sleeveRequest := BacktestRunRequestDto{}
	if portfolioDomain.request.SpotScript != nil {
		scriptRequest := *portfolioDomain.request.SpotScript
		scriptRequest.Symbol = symbol
		scriptRequest.InitialCapital = scriptRequest.InitialCapital.Mul(share)
		scriptRequest.PositionSizingValue = scriptRequest.PositionSizingValue.Mul(
			positionSizingShare(scriptRequest.PositionSizingMode))
		scriptRequest.Execution = scriptRequest.Execution.ScaledBy(share)
		sleeveRequest.SpotScript = &scriptRequest
	}
	if portfolioDomain.request.SpotTradingStrategy != nil {
		strategyRequest := *portfolioDomain.request.SpotTradingStrategy
		strategyRequest.Symbol = symbol
		strategyRequest.InitialCapital = strategyRequest.InitialCapital.Mul(share)
		strategyRequest.PositionSizingValue = strategyRequest.PositionSizingValue.Mul(
			positionSizingShare(strategyRequest.PositionSizingMode))
		strategyRequest.Execution = strategyRequest.Execution.ScaledBy(share)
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
	firstResultDto := portfolioResultDomain.sleeves[0].resultDto
	accumulates := firstResultDto.DcaReportDto != nil
	summaryDto := BacktestSummaryDto{}
	reportDto := PortfolioReportDto{
		Portfolio: BacktestPortfolioDto{Symbols: portfolio.symbols, Weights: portfolio.request.Portfolio.Weights},
	}
	usedCandleCount := 0
	trades, months := NewPortfolioTradesDomain(), NewPortfolioMonthsDomain()
	depositDtos, orderDtos := make([]DcaDepositDto, 0), make([]DcaOrderDto, 0)
	combinedEquity, combinedBuyAndHold := NewCombinedEquityCurveDomain(), NewCombinedEquityCurveDomain()
	for symbolIndex, sleeve := range portfolioResultDomain.sleeves {
		symbol, sleeveSummary := portfolio.symbols[symbolIndex], sleeve.resultDto.Summary
		combinedEquity.Add(sleeveSummary.InitialCapital, sleeve.resultDto.EquityCurve, backtestUnitCapital)
		combinedBuyAndHold.Add(backtestUnitCapital, sleeve.buyAndHoldPoints, portfolio.shares[symbolIndex])

		usedCandleCount += sleeve.resultDto.UsedCandleCount
		summaryDto.InitialCapital = summaryDto.InitialCapital.Add(sleeveSummary.InitialCapital)
		summaryDto.PositionOpenCount += sleeveSummary.PositionOpenCount
		summaryDto.StopLossExitCount += sleeveSummary.StopLossExitCount
		summaryDto.TakeProfitExitCount += sleeveSummary.TakeProfitExitCount
		summaryDto.ConflictedCandleCount += sleeveSummary.ConflictedCandleCount
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.Add(sleeveSummary.TotalTransactionCost)
		trades.Add(symbol, sleeve.resultDto.ClosedTrades)
		months.Add(sleeve.completeMonths)

		symbolResultDto := PortfolioSymbolResultDto{
			Symbol: symbol, Weight: reportDto.Portfolio.Weights[symbolIndex], Summary: sleeveSummary}
		if accumulates {
			symbolResultDto.DcaBaselineComparison = sleeve.resultDto.DcaBaselineComparison
			depositDtos = append(depositDtos, sleeve.resultDto.Deposits...)
			orderDtos = append(orderDtos, sleeve.resultDto.Orders...)
		}
		reportDto.SymbolResults = append(reportDto.SymbolResults, symbolResultDto)

		correlations := make([]*float64, 0, len(portfolioResultDomain.sleeves))
		for otherIndex, otherSleeve := range portfolioResultDomain.sleeves {
			if otherIndex == symbolIndex {
				correlations = append(correlations, new(1.0))
				continue
			}
			correlations = append(correlations, sleeve.CorrelationWith(otherSleeve))
		}
		reportDto.CorrelationMatrix = append(reportDto.CorrelationMatrix, correlations)
	}
	reportDto.TotalTradeCount = summaryDto.PositionOpenCount

	summaryDto.WinRate = trades.WinRate()
	summaryDto.BacktestTradeStatisticsDto = trades.StatisticsDto()

	depositedByOpenTime := make(map[int64]decimal.Decimal)
	for _, depositDto := range depositDtos {
		openTime := depositDto.Time.Unix()
		depositedByOpenTime[openTime] = depositedByOpenTime[openTime].Add(depositDto.Amount)
	}
	equityCurve := NewBacktestEquityCurveDomain(summaryDto.InitialCapital)
	ledger := NewCashFlowLedgerDomain()
	for _, equityPoint := range combinedEquity.Points() {
		equityCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
		ledger.Record(equityPoint.OpenTime, depositedByOpenTime[equityPoint.OpenTime.Unix()], equityPoint.Equity)
	}
	buyAndHoldCurve := NewBacktestEquityCurveDomain(backtestUnitCapital)
	for _, equityPoint := range combinedBuyAndHold.Points() {
		buyAndHoldCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
	}

	// Growth is read off the money itself, unless deposits would pass for growth.
	growthCurve := equityCurve
	if accumulates {
		growthCurve = ledger.unitValueCurve
	}
	summaryDto.FinalEquity = equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = growthCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = growthCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = growthCurve.RiskAdjustedReturnDto(
		portfolioResultDomain.sleeves[0].market.TradingDaysPerYear())
	buyAndHoldReturnRate, buyAndHoldDrawdown := buyAndHoldCurve.TotalReturnRate(), buyAndHoldCurve.MaximumDrawdown()
	excessReturn := summaryDto.TotalReturnRate - buyAndHoldReturnRate
	summaryDto.BacktestBuyAndHoldBenchmarkDto = BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &buyAndHoldReturnRate,
		BuyAndHoldMaximumDrawdown: &buyAndHoldDrawdown,
		ExcessReturn:              &excessReturn,
	}

	equityPointDtos := equityCurve.PointDtos()
	resultDto := BacktestResultDto{
		Symbol:             portfolio.JoinedSymbol(),
		Interval:           firstResultDto.Interval,
		StartTime:          equityPointDtos[0].OpenTime,
		EndTime:            equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:    usedCandleCount,
		Summary:            summaryDto,
		ClosedTrades:       trades.ToDtos(),
		EquityCurve:        equityPointDtos,
		FillTiming:         firstResultDto.FillTiming,
		PortfolioReportDto: &reportDto,
	}
	if !accumulates {
		return resultDto
	}

	slices.SortStableFunc(depositDtos, func(one DcaDepositDto, other DcaDepositDto) int {
		return one.Time.Compare(other.Time)
	})
	slices.SortStableFunc(orderDtos, func(one DcaOrderDto, other DcaOrderDto) int {
		return one.Time.Compare(other.Time)
	})
	dcaReportDto := NewDcaPerformanceDomain(ledger, months.Months(), depositDtos, orderDtos).ToDto()
	// One average over shares of different symbols would mean nothing.
	for monthIndex := range dcaReportDto.MonthlyStats {
		dcaReportDto.MonthlyStats[monthIndex].AverageEntryPrice = decimal.NullDecimal{}
	}
	resultDto.DcaReportDto = &dcaReportDto

	return resultDto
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
