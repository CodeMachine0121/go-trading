package domains

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestSimulationDomain replays a strategy script candle by candle as pure arithmetic (no storage, clock or interpreter), so trading rules are table-testable.
type BacktestSimulationDomain struct {
	initialCapital decimal.Decimal
	positionTerms  position.BacktestPositionTermsDomain
	fillTiming     BacktestFillTimingDomain
	inputKCandles  []kcandle.KCandleVo
	// signals holds exactly one opinion per candle; the script runner guarantees equal length.
	signals []position.SignalDomain
	// tradingDaysPerYear belongs to the replayed symbol's market and only annualises the risk-adjusted returns.
	tradingDaysPerYear int
}

// NewBacktestSimulationDomain expects signals[n] to be the opinion produced on inputKCandles[n].
func NewBacktestSimulationDomain(
	initialCapital decimal.Decimal,
	positionTerms position.BacktestPositionTermsDomain,
	fillTiming BacktestFillTimingDomain,
	inputKCandles []kcandle.KCandleVo,
	signals []position.SignalDomain,
	tradingDaysPerYear int,
) BacktestSimulationDomain {
	return BacktestSimulationDomain{
		initialCapital:     initialCapital,
		positionTerms:      positionTerms,
		fillTiming:         fillTiming,
		inputKCandles:      inputKCandles,
		signals:            signals,
		tradingDaysPerYear: tradingDaysPerYear,
	}
}

// ToDto produces the summary, trades and equity curve in a single walk so they cannot disagree.
func (backtestSimulationDomain BacktestSimulationDomain) ToDto() backtest.BacktestResultDto {
	account := NewBacktestAccountDomain(
		backtestSimulationDomain.initialCapital,
		backtestSimulationDomain.positionTerms)
	equityCurve := NewBacktestEquityCurveDomain(backtestSimulationDomain.initialCapital)
	buyAndHold := NewBacktestBuyAndHoldDomain(
		backtestSimulationDomain.initialCapital,
		backtestSimulationDomain.positionTerms.TransactionCosts(),
		backtestSimulationDomain.positionTerms.Slippage())

	for candleIndex, inputKCandle := range backtestSimulationDomain.inputKCandles {
		candleTime := time.Unix(inputKCandle.OpenTimeUnixSeconds, 0).UTC()
		closePrice := decimal.NewFromFloat(inputKCandle.Close)

		// Next-open fills apply the previous bar's signal at this bar's open before checking exits, since this bar's high and low come after that fill; the last bar's signal is never filled.
		if backtestSimulationDomain.fillTiming.FillsAtNextOpen() {
			if candleIndex > 0 {
				previousSignal := backtestSimulationDomain.signals[candleIndex-1]
				openPrice := decimal.NewFromFloat(inputKCandle.Open)
				account.Apply(previousSignal, candleTime, openPrice)
				buyAndHold.FillAt(openPrice)
			}
			account.ApplyExitLevels(inputKCandle, candleTime)
			equityCurve.Record(candleTime, account.EquityAt(closePrice))
			buyAndHold.Record(candleTime, closePrice)

			continue
		}

		// Close fills check exits before the signal, so a position opened at this close is first examined on the next candle.
		account.ApplyExitLevels(inputKCandle, candleTime)
		account.Apply(backtestSimulationDomain.signals[candleIndex], candleTime, closePrice)
		buyAndHold.FillAt(closePrice)
		equityCurve.Record(candleTime, account.EquityAt(closePrice))
		buyAndHold.Record(candleTime, closePrice)
	}

	backtestSummaryDto := backtest.BacktestSummaryDto{
		InitialCapital:             backtestSimulationDomain.initialCapital,
		FinalEquity:                equityCurve.FinalEquity(),
		TotalReturnRate:            equityCurve.TotalReturnRate(),
		MaximumDrawdown:            equityCurve.MaximumDrawdown(),
		PositionOpenCount:          account.PositionOpenCount(),
		StopLossExitCount:          account.ExitCountFor(position.TradeExitReasonStopLoss),
		TakeProfitExitCount:        account.ExitCountFor(position.TradeExitReasonTakeProfit),
		TotalTransactionCost:       account.TotalTransactionCost(),
		BacktestTradeStatisticsDto: account.TradeStatisticsDto(),
		BacktestRiskAdjustedReturnDto: equityCurve.RiskAdjustedReturnDto(
			backtestSimulationDomain.tradingDaysPerYear),
		BacktestBuyAndHoldBenchmarkDto: buyAndHold.ToDto(equityCurve.FinalEquity()),
	}
	// WinRate stays absent when nothing closed, so "no trades" is not reported as "every trade lost".
	if winRate, isApplicable := account.WinRate(); isApplicable {
		backtestSummaryDto.WinRate = &winRate
	}

	return backtest.BacktestResultDto{
		FillTiming:      string(backtestSimulationDomain.fillTiming.Value()),
		UsedCandleCount: len(backtestSimulationDomain.inputKCandles),
		Summary:         backtestSummaryDto,
		ClosedTrades:    account.ClosedTradeDtos(),
		EquityCurve:     equityCurve.PointDtos(),
	}
}
