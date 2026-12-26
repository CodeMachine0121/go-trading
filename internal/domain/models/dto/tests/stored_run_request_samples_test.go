package dto_test

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

func storedRunRequestSamples() []storedSample {
	return []storedSample{
		{fileName: "request_spot_script.json", value: backtest.BacktestRunRequestDto{
			SpotScript: sampleSpotScriptRequest(),
			ParameterSweep: &backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
				{
					Field: "strategyScriptParameter", StrategyScriptParameterName: "period", SignalSourceLabel: "A",
					From: pointerTo(sampleAmount("5")), To: pointerTo(sampleAmount("20")), Step: pointerTo(sampleAmount("5")),
				},
				{Field: "stopLossPercentage", Values: []decimal.Decimal{sampleAmount("1.5"), sampleAmount("3")}},
			}},
			WalkForwardValidation: &backtest.WalkForwardValidationDto{
				TuningStretchDays: 90, ValidationStretchDays: 30, SelectionMetric: "winRate",
			},
		}},
		{fileName: "request_spot_portfolio.json", value: backtest.BacktestRunRequestDto{
			SpotScript: sampleSpotScriptRequest(),
			Portfolio:  samplePortfolio(),
		}},
		{fileName: "request_contract_script.json", value: backtest.BacktestRunRequestDto{
			ContractScript: &backtest.ContractBacktestRequestDto{
				Symbol: "BTCUSDT", AggregationInterval: "4h",
				StartTime: sampleTime(time.January, 1), EndTime: sampleTime(time.June, 30),
				Script: "// a contract script", Parameters: sampleParameters(), ParameterValues: sampleParameterValues(),
				InitialCapital: sampleAmount("10000"), PositionSizingMode: "percentage", PositionSizingValue: sampleAmount("25"),
				StopLossPercentage: sampleAmount("2.5"), TakeProfitPercentage: sampleAmount("7.5"),
				EntryCostPercentage: sampleAmount("0.05"), ExitCostPercentage: sampleAmount("0.06"),
				FillTiming: "nextOpen", ValidationStartTime: sampleTime(time.May, 1),
				Leverage: sampleAmount("3"), TradingMode: "longShort", SlippagePercentage: sampleAmount("0.02"),
				MaintenanceMarginRate: sampleAmount("0.004"), TimeAllowance: 90 * time.Second, DefaultWarmupBarCount: 120,
				Execution: sampleExecution(), Portfolio: samplePortfolio(),
			},
		}},
		{fileName: "request_spot_trading_strategy.json", value: backtest.BacktestRunRequestDto{
			SpotTradingStrategy: &backtest.TradingStrategyBacktestRequestDto{
				Symbol: "ETHUSDT", StartTime: sampleTime(time.January, 1), EndTime: sampleTime(time.June, 30),
				SignalSources: sampleSignalSources("kCandle"), TradingStrategyMarketDataKind: "kCandle",
				BuyCondition: sampleBuyCondition(), SellCondition: sampleSellCondition(),
				InitialCapital: sampleAmount("10000"), PositionSizingMode: "percentage", PositionSizingValue: sampleAmount("25"),
				StopLossPercentage: sampleAmount("2.5"), TakeProfitPercentage: sampleAmount("7.5"),
				TradingMode: "longOnly", Leverage: sampleAmount("1"), MaintenanceMarginRate: sampleAmount("0.004"),
				EntryCostPercentage: sampleAmount("0.05"), ExitCostPercentage: sampleAmount("0.06"),
				SlippagePercentage: sampleAmount("0.02"), FillTiming: "nextOpen", ValidationStartTime: sampleTime(time.May, 1),
				TimeAllowance: 90 * time.Second, DefaultWarmupBarCount: 120, Execution: sampleExecution(),
			},
		}},
		{fileName: "request_contract_trading_strategy.json", value: backtest.BacktestRunRequestDto{
			ContractTradingStrategy: sampleContractTradingStrategyRequest(),
		}},
		{fileName: "request_contract_trading_strategy_legacy.json", value: backtest.BacktestRunRequestDto{
			ContractTradingStrategy: sampleLegacyContractTradingStrategyRequest(),
		}},
	}
}

func sampleSpotScriptRequest() *backtest.BacktestRequestDto {
	return &backtest.BacktestRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1h",
		StartTime: sampleTime(time.January, 1), EndTime: sampleTime(time.June, 30),
		Script: "// a spot script", Parameters: sampleParameters(), ParameterValues: sampleParameterValues(),
		InitialCapital: sampleAmount("10000"), PositionSizingMode: "percentage", PositionSizingValue: sampleAmount("25"),
		TradingMode: "longOnly", StopLossPercentage: sampleAmount("2.5"), TakeProfitPercentage: sampleAmount("7.5"),
		Leverage: sampleAmount("1"), MaintenanceMarginRate: sampleAmount("0.004"),
		EntryCostPercentage: sampleAmount("0.05"), ExitCostPercentage: sampleAmount("0.06"),
		SlippagePercentage: sampleAmount("0.02"), FillTiming: "nextOpen", ValidationStartTime: sampleTime(time.May, 1),
		TimeAllowance: 90 * time.Second, DefaultWarmupBarCount: 120, Execution: sampleExecution(),
	}
}

func sampleContractTradingStrategyRequest() *backtest.ContractTradingStrategyBacktestRequestDto {
	return &backtest.ContractTradingStrategyBacktestRequestDto{
		Symbol: "ETHUSDT", StartTime: sampleTime(time.January, 1), EndTime: sampleTime(time.June, 30),
		SignalSources: sampleSignalSources("contractKCandle"), TradingStrategyMarketDataKind: "contractKCandle",
		BuyCondition: sampleBuyCondition(), SellCondition: sampleSellCondition(),
		InitialCapital: sampleAmount("10000"), PositionSizingMode: "percentage", PositionSizingValue: sampleAmount("25"),
		StopLossPercentage: sampleAmount("2.5"), TakeProfitPercentage: sampleAmount("7.5"),
		EntryCostPercentage: sampleAmount("0.05"), ExitCostPercentage: sampleAmount("0.06"),
		FillTiming: "nextOpen", ValidationStartTime: sampleTime(time.May, 1), Leverage: sampleAmount("3"),
		SlippagePercentage: sampleAmount("0.02"), MaintenanceMarginRate: sampleAmount("0.004"), TradingMode: "shortOnly",
		TimeAllowance: 90 * time.Second, DefaultWarmupBarCount: 120,
		Execution: sampleExecution(), Portfolio: samplePortfolio(),
	}
}

// sampleLegacyContractTradingStrategyRequest is a run queued while trading strategies still held the trading mode.
func sampleLegacyContractTradingStrategyRequest() *backtest.ContractTradingStrategyBacktestRequestDto {
	request := sampleContractTradingStrategyRequest()
	request.TradingMode = ""
	request.LegacyTradingStrategyTradingMode = "shortOnly"
	request.Execution = backtest.BacktestExecutionDto{}
	request.Portfolio = nil

	return request
}

func sampleExecution() backtest.BacktestExecutionDto {
	return backtest.BacktestExecutionDto{
		ExecutionMode: "dcaAccumulation", AllowScaleIn: pointerTo(true),
		RecurringDeposit: &backtest.RecurringDepositDto{
			Amount: sampleAmount("500"), Interval: "monthly", DepositDay: "firstTradingDay", ForceDeployDaysBeforeEnd: 3,
		},
		OrderSizing: &backtest.OrderSizingDto{Mode: "fixedAmount", Value: sampleAmount("100")},
	}
}

func samplePortfolio() *backtest.BacktestPortfolioDto {
	return &backtest.BacktestPortfolioDto{
		Symbols: []string{"0050", "2330"}, Weights: []decimal.Decimal{sampleAmount("0.6"), sampleAmount("0.4")},
	}
}

func sampleParameters() []strategyscript.StrategyScriptParameterWriteDto {
	return []strategyscript.StrategyScriptParameterWriteDto{
		{Name: "period", Kind: "lookbackCount", DefaultValue: 14}, {Name: "threshold", Kind: "number"},
	}
}

func sampleParameterValues() []strategyscript.StrategyScriptParameterValueDto {
	return []strategyscript.StrategyScriptParameterValueDto{{Name: "period", Value: 21}, {Name: "threshold", Value: 0.5}}
}

func sampleSignalSources(marketDataKind string) []backtest.ResolvedSignalSourceDto {
	return []backtest.ResolvedSignalSourceDto{
		{
			Label: "A", AggregationInterval: "1h", Script: "// source A", MarketDataKind: marketDataKind,
			Parameters: sampleParameters(), ParameterValues: sampleParameterValues(),
		},
		{Label: "B", AggregationInterval: "4h", Script: "// source B", MarketDataKind: marketDataKind},
	}
}

func sampleBuyCondition() tradingstrategy.TradingStrategyConditionDto {
	return tradingstrategy.TradingStrategyConditionDto{Operator: "and", Conditions: []tradingstrategy.TradingStrategyConditionDto{
		{SourceLabel: "A", Signal: "buy"},
		{Operator: "or", Conditions: []tradingstrategy.TradingStrategyConditionDto{
			{SourceLabel: "B", Signal: "buy"}, {SourceLabel: "B", Signal: "hold"},
		}},
	}}
}

func sampleSellCondition() tradingstrategy.TradingStrategyConditionDto {
	return tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"}
}
