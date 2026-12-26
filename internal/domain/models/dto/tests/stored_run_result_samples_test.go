package dto_test

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

func storedRunResultSamples() []storedSample {
	return []storedSample{
		{fileName: "result_spot.json", value: sampleSpotResult()},
		{fileName: "result_spot_accumulation_portfolio.json", value: sampleAccumulationPortfolioResult()},
		{fileName: "result_contract.json", value: sampleContractResult()},
		{fileName: "result_sweep_spot.json", value: sampleSweepResult(
			backtest.ParameterSweepSummaryDto{Spot: pointerTo(sampleSpotSummary())})},
		{fileName: "result_sweep_contract.json", value: sampleSweepResult(
			backtest.ParameterSweepSummaryDto{Contract: pointerTo(sampleContractSummary())})},
		{fileName: "result_walk_forward.json", value: sampleWalkForwardResult()},
	}
}

func sampleTradeStatistics() backtest.BacktestTradeStatisticsDto {
	return backtest.BacktestTradeStatisticsDto{
		ProfitFactor: pointerTo(1.8), Expectancy: decimal.NewNullDecimal(sampleAmount("42.5")),
		AverageHoldingSeconds: pointerTo(int64(7200)), MaximumConsecutiveLossCount: 3,
		CostToGrossProfitRatio: pointerTo(0.04),
	}
}

func sampleRiskAdjustedReturn() backtest.BacktestRiskAdjustedReturnDto {
	return backtest.BacktestRiskAdjustedReturnDto{
		SharpeRatio: pointerTo(1.25), SortinoRatio: pointerTo(1.75), CalmarRatio: pointerTo(0.9),
	}
}

func sampleBuyAndHoldBenchmark() backtest.BacktestBuyAndHoldBenchmarkDto {
	return backtest.BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: pointerTo(0.08), BuyAndHoldMaximumDrawdown: pointerTo(0.3), ExcessReturn: pointerTo(0.04),
	}
}

func sampleSpotSummary() backtest.BacktestSummaryDto {
	return backtest.BacktestSummaryDto{
		BacktestTradeStatisticsDto:     sampleTradeStatistics(),
		BacktestRiskAdjustedReturnDto:  sampleRiskAdjustedReturn(),
		BacktestBuyAndHoldBenchmarkDto: sampleBuyAndHoldBenchmark(),
		InitialCapital:                 sampleAmount("10000"), FinalEquity: sampleAmount("11200"),
		TotalReturnRate: 0.12, MaximumDrawdown: 0.07, WinRate: pointerTo(0.6), PositionOpenCount: 10,
		StopLossExitCount: 2, TakeProfitExitCount: 4, TotalTransactionCost: sampleAmount("12.34"), ConflictedCandleCount: 1,
	}
}

func sampleContractSummary() backtest.ContractBacktestSummaryDto {
	return backtest.ContractBacktestSummaryDto{
		BacktestTradeStatisticsDto:     sampleTradeStatistics(),
		BacktestRiskAdjustedReturnDto:  sampleRiskAdjustedReturn(),
		BacktestBuyAndHoldBenchmarkDto: sampleBuyAndHoldBenchmark(),
		InitialCapital:                 sampleAmount("10000"), FinalEquity: sampleAmount("11200"),
		TotalReturnRate: 0.12, MaximumDrawdown: 0.07, WinRate: pointerTo(0.6), PositionOpenCount: 10,
		StopLossExitCount: 2, TakeProfitExitCount: 4, LiquidationExitCount: 1, TotalTransactionCost: sampleAmount("12.34"),
		TotalFundingFee: sampleAmount("-3.21"), LongTradeCount: 6, LongWinRate: pointerTo(0.5),
		ShortTradeCount: 4, ShortWinRate: pointerTo(0.75), BlockedOpeningCount: 5, ConflictedCandleCount: 7,
		MaintenanceMarginBasis: position.MaintenanceMarginBasisDto{
			Kind: "tiers", ConfirmedAt: pointerTo(sampleTime(time.March, 1)),
		},
	}
}

func sampleEquityCurve() []backtest.EquityPointDto {
	return []backtest.EquityPointDto{{OpenTime: sampleTime(time.January, 1), Equity: sampleAmount("10000")}}
}

func sampleSpotTrade(symbol string) position.ClosedTradeDto {
	return position.ClosedTradeDto{
		Symbol: symbol, Direction: "long", EntryTime: sampleTime(time.January, 2), EntryPrice: sampleAmount("100"),
		ExitTime: sampleTime(time.January, 5), ExitPrice: sampleAmount("110"), Stake: sampleAmount("2500"),
		EntryCost: sampleAmount("1.25"), ExitCost: sampleAmount("1.5"), Profit: sampleAmount("247.25"), ExitReason: "signal",
	}
}

func sampleSpotResult() backtest.BacktestResultDto {
	split := func(startTime time.Time, endTime time.Time) *backtest.BacktestResultDto {
		return &backtest.BacktestResultDto{
			Symbol: "BTCUSDT", Interval: "1h", StartTime: startTime, EndTime: endTime, UsedCandleCount: 40,
			Summary: sampleSpotSummary(), ClosedTrades: []position.ClosedTradeDto{}, EquityCurve: sampleEquityCurve(),
			FillTiming: "nextOpen",
		}
	}
	result := *split(sampleTime(time.January, 1), sampleTime(time.June, 30))
	result.ClosedTrades = []position.ClosedTradeDto{sampleSpotTrade("")}
	result.ValidationStartTime = pointerTo(sampleTime(time.May, 1))
	result.InSample = split(sampleTime(time.January, 1), sampleTime(time.April, 30))
	result.Validation = split(sampleTime(time.May, 1), sampleTime(time.June, 30))

	return result
}

func sampleBaselineComparison() *backtest.DcaBaselineComparisonDto {
	return &backtest.DcaBaselineComparisonDto{
		BaselineAverageEntryPrice: decimal.NewNullDecimal(sampleAmount("101")),
		StrategyAverageEntryPrice: decimal.NewNullDecimal(sampleAmount("99")),
		CostReductionRate:         pointerTo(0.0198), ExcessShares: sampleAmount("1.5"),
	}
}

func sampleAccumulationPortfolioResult() backtest.BacktestResultDto {
	return backtest.BacktestResultDto{
		Symbol: "0050,2330", Interval: "1d", StartTime: sampleTime(time.January, 1), EndTime: sampleTime(time.June, 30),
		UsedCandleCount: 120, Summary: sampleSpotSummary(), ClosedTrades: []position.ClosedTradeDto{sampleSpotTrade("0050")},
		EquityCurve: sampleEquityCurve(), FillTiming: "close",
		DcaReportDto: &backtest.DcaReportDto{
			TotalDepositedCapital: sampleAmount("3000"), TimeWeightedReturn: 0.11, MoneyWeightedReturn: pointerTo(0.13),
			MonthlyWinRate: pointerTo(0.8), DcaBaselineComparison: sampleBaselineComparison(),
			MonthlyStats: []backtest.MonthlyStatDto{{
				Month: "2026-01", Deposited: sampleAmount("500"), Deployed: sampleAmount("400"),
				AverageEntryPrice: decimal.NewNullDecimal(sampleAmount("99.5")), MonthEndEquity: sampleAmount("510"),
				MonthlyReturnRate: 0.02,
			}},
			Deposits: []backtest.DcaDepositDto{{
				Symbol: "0050", Time: sampleTime(time.January, 2), Amount: sampleAmount("500"),
				CashBalance: sampleAmount("600"), RemainingBudget: sampleAmount("450"),
				TotalDepositedCapital: sampleAmount("500"),
			}},
			Orders: []backtest.DcaOrderDto{{
				Symbol: "0050", Time: sampleTime(time.January, 3), Reason: "signal", Amount: sampleAmount("100"),
				Price: sampleAmount("99.5"), Units: sampleAmount("1"), TransactionCost: sampleAmount("0.5"),
				CashBalance: sampleAmount("500"), RemainingBudget: sampleAmount("350"), AverageEntryPrice: sampleAmount("100"),
			}},
		},
		PortfolioReportDto: &backtest.PortfolioReportDto{
			TotalTradeCount: 11, Portfolio: *samplePortfolio(),
			CorrelationMatrix: [][]*float64{{pointerTo(1.0), nil}, {nil, pointerTo(1.0)}},
			SymbolResults: []backtest.PortfolioSymbolResultDto{
				{
					Symbol: "0050", Weight: sampleAmount("0.6"), Summary: sampleSpotSummary(),
					DcaBaselineComparison: sampleBaselineComparison(),
				},
				{Symbol: "2330", Weight: sampleAmount("0.4"), Summary: sampleSpotSummary()},
			},
		},
	}
}

func sampleContractResult() backtest.ContractBacktestResultDto {
	split := func(startTime time.Time, endTime time.Time) *backtest.ContractBacktestResultDto {
		return &backtest.ContractBacktestResultDto{
			Symbol: "BTCUSDT", Interval: "4h", TradingMode: "longShort", Leverage: sampleAmount("3"),
			StartTime: startTime, EndTime: endTime, UsedCandleCount: 40, Summary: sampleContractSummary(),
			ClosedTrades: []position.ContractClosedTradeDto{}, EquityCurve: sampleEquityCurve(), FillTiming: "nextOpen",
		}
	}
	result := *split(sampleTime(time.January, 1), sampleTime(time.June, 30))
	result.ClosedTrades = []position.ContractClosedTradeDto{{
		Direction: "short", EntryTime: sampleTime(time.January, 2), EntryPrice: sampleAmount("100"),
		ExitTime: sampleTime(time.January, 5), ExitPrice: sampleAmount("90"), Leverage: sampleAmount("3"),
		Quantity: sampleAmount("75"), Margin: sampleAmount("2500"), EntryCost: sampleAmount("3.75"),
		ExitCost: sampleAmount("3.5"), FundingFee: sampleAmount("-1.2"), Profit: sampleAmount("743.95"),
		ExitReason: "takeProfit",
	}}
	result.OpenPositionEntryTime = pointerTo(sampleTime(time.June, 29))
	result.ValidationStartTime = pointerTo(sampleTime(time.May, 1))
	result.InSample = split(sampleTime(time.January, 1), sampleTime(time.April, 30))
	result.Validation = split(sampleTime(time.May, 1), sampleTime(time.June, 30))

	return result
}

func sampleAxisResults() []backtest.ParameterSweepAxisResultDto {
	return []backtest.ParameterSweepAxisResultDto{{
		Label: "A · period", Field: "strategyScriptParameter", StrategyScriptParameterName: "period", SignalSourceLabel: "A",
		Values: []decimal.Decimal{sampleAmount("5"), sampleAmount("10")},
	}}
}

func sampleSweepResult(summary backtest.ParameterSweepSummaryDto) backtest.ParameterSweepResultDto {
	return backtest.ParameterSweepResultDto{Axes: sampleAxisResults(), Cells: []backtest.ParameterSweepCellDto{
		{
			Values: []decimal.Decimal{sampleAmount("5")}, Summary: &summary,
			InSampleSummary: &summary, ValidationSummary: &summary,
		},
		{Values: []decimal.Decimal{sampleAmount("10")}, FailureReason: "the script took too long"},
	}}
}

func sampleWalkForwardResult() backtest.WalkForwardValidationResultDto {
	return backtest.WalkForwardValidationResultDto{
		SelectionMetric: "winRate", Axes: sampleAxisResults(),
		Windows: []backtest.WalkForwardWindowDto{
			{
				TuningStartTime: sampleTime(time.January, 1), TuningEndTime: sampleTime(time.March, 31),
				ValidationStartTime: sampleTime(time.April, 1), ValidationEndTime: sampleTime(time.April, 30),
				ChosenValues: []decimal.Decimal{sampleAmount("10")}, TuningSelectionFigure: pointerTo(0.6),
				TuningSummary:     &backtest.ParameterSweepSummaryDto{Spot: pointerTo(sampleSpotSummary())},
				ValidationSummary: &backtest.ParameterSweepSummaryDto{Contract: pointerTo(sampleContractSummary())},
			},
			{
				TuningStartTime: sampleTime(time.February, 1), TuningEndTime: sampleTime(time.April, 30),
				ValidationStartTime: sampleTime(time.May, 1), ValidationEndTime: sampleTime(time.May, 31),
				NoSelectableValues: true, FailureReason: "no candles in this stretch",
			},
		},
		CombinedValidationReturnRate: pointerTo(0.05), WalkForwardEfficiency: pointerTo(0.7),
	}
}
