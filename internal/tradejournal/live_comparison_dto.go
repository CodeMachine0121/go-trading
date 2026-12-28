package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// ContractTradeLiveComparisonDto sets a strategy's closed live trades beside a replay of the same stretch, one row per
// symbol.
type ContractTradeLiveComparisonDto struct {
	TradingStrategyID      uint   `json:"tradingStrategyId"`
	TradingStrategyName    string `json:"tradingStrategyName"`
	TradingStrategyDeleted bool   `json:"tradingStrategyDeleted"`
	// NoClosedTrades is true when nothing linked to the strategy has closed, so nothing was replayed.
	NoClosedTrades bool                                `json:"noClosedTrades"`
	Rows           []ContractTradeLiveComparisonRowDto `json:"rows"`
	// AverageEntrySlippagePercentage spans every symbol and is null when no trade started from a bot round.
	AverageEntrySlippagePercentage *float64 `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int      `json:"entrySlippageTradeCount"`
}

// ContractTradeLiveComparisonRowDto sets one contract's real trades beside the replay of the same stretch.
type ContractTradeLiveComparisonRowDto struct {
	Symbol    string                      `json:"symbol"`
	StartTime time.Time                   `json:"startTime"`
	EndTime   time.Time                   `json:"endTime"`
	Leverage  decimal.Decimal             `json:"leverage"`
	Live      ContractTradeLiveFiguresDto `json:"live"`
	// Backtest is null when the replay could not run; BacktestUnavailableReason says why.
	Backtest                  *ContractTradeComparisonFiguresDto `json:"backtest"`
	BacktestUnavailableReason string                             `json:"backtestUnavailableReason"`
}

// ContractTradeComparisonFiguresDto rates are fractions and are null for a side that never closed a trade.
type ContractTradeComparisonFiguresDto struct {
	ClosedTradeCount int      `json:"closedTradeCount"`
	WinRate          *float64 `json:"winRate"`
	LongWinRate      *float64 `json:"longWinRate"`
	ShortWinRate     *float64 `json:"shortWinRate"`
}

// ContractTradeLiveFiguresDto adds what only live trades have: how far fills slipped from the bot's reference price.
type ContractTradeLiveFiguresDto struct {
	ContractTradeComparisonFiguresDto
	AverageEntrySlippagePercentage *float64 `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int      `json:"entrySlippageTradeCount"`
}

// ContractTradeComparisonPlanDto is every symbol's group plus the slippage across all of them.
type ContractTradeComparisonPlanDto struct {
	Groups                         []ContractTradeComparisonGroupDto
	AverageEntrySlippagePercentage *float64
	EntrySlippageTradeCount        int
}

// ContractTradeComparisonGroupDto is one symbol's live trades with the replay that stands beside them.
type ContractTradeComparisonGroupDto struct {
	Symbol          string
	Live            ContractTradeLiveFiguresDto
	BacktestRequest backtest.ContractTradingStrategyBacktestRequestDto
}

// RequestFor completes the group's replay with what the strategy decides.
func (c ContractTradeComparisonGroupDto) RequestFor(
	tradingStrategyDto tradingstrategy.TradingStrategyDto, signalSources []backtest.ResolvedSignalSourceDto, timeAllowance time.Duration,
) backtest.ContractTradingStrategyBacktestRequestDto {
	requestDto := c.BacktestRequest
	requestDto.SignalSources = signalSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	requestDto.TimeAllowance = timeAllowance

	return requestDto
}

// ContractTradeBacktestAttemptDto is how one group's replay went; FailureReason is set when it did not run.
type ContractTradeBacktestAttemptDto struct {
	Result        backtest.ContractBacktestResultDto
	FailureReason string
}

// SpotTradeLiveComparisonDto sets a spot strategy's closed live trades beside a replay of the same stretch, one row per
// symbol.
type SpotTradeLiveComparisonDto struct {
	TradingStrategyID      uint   `json:"tradingStrategyId"`
	TradingStrategyName    string `json:"tradingStrategyName"`
	TradingStrategyDeleted bool   `json:"tradingStrategyDeleted"`
	// NoClosedTrades is true when nothing linked to the strategy has closed, so nothing was replayed.
	NoClosedTrades bool                            `json:"noClosedTrades"`
	Rows           []SpotTradeLiveComparisonRowDto `json:"rows"`
	// AverageEntrySlippagePercentage spans every symbol and is null when no trade started from a bot round.
	AverageEntrySlippagePercentage *float64 `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int      `json:"entrySlippageTradeCount"`
}

// SpotTradeLiveComparisonRowDto sets one symbol's real trades beside the replay of the same stretch.
type SpotTradeLiveComparisonRowDto struct {
	Symbol    string                  `json:"symbol"`
	Market    string                  `json:"market"`
	StartTime time.Time               `json:"startTime"`
	EndTime   time.Time               `json:"endTime"`
	Live      SpotTradeLiveFiguresDto `json:"live"`
	// Backtest is null when the replay could not run; BacktestUnavailableReason says why.
	Backtest                  *SpotTradeComparisonFiguresDto `json:"backtest"`
	BacktestUnavailableReason string                         `json:"backtestUnavailableReason"`
}

// SpotTradeComparisonFiguresDto win rate is a fraction and is null when nothing closed.
type SpotTradeComparisonFiguresDto struct {
	ClosedTradeCount int      `json:"closedTradeCount"`
	WinRate          *float64 `json:"winRate"`
}

// SpotTradeLiveFiguresDto adds what only live trades have: how far buys slipped from the bot's reference price.
type SpotTradeLiveFiguresDto struct {
	SpotTradeComparisonFiguresDto
	AverageEntrySlippagePercentage *float64 `json:"averageEntrySlippagePercentage"`
	EntrySlippageTradeCount        int      `json:"entrySlippageTradeCount"`
}

// SpotTradeComparisonPlanDto is every symbol's group plus the slippage across all of them.
type SpotTradeComparisonPlanDto struct {
	Groups                         []SpotTradeComparisonGroupDto
	AverageEntrySlippagePercentage *float64
	EntrySlippageTradeCount        int
}

// SpotTradeComparisonGroupDto is one symbol's live trades with the replay that stands beside them.
type SpotTradeComparisonGroupDto struct {
	Symbol          string
	Market          string
	Live            SpotTradeLiveFiguresDto
	BacktestRequest backtest.TradingStrategyBacktestRequestDto
}

// RequestFor completes the group's replay with what the strategy decides.
func (s SpotTradeComparisonGroupDto) RequestFor(
	tradingStrategyDto tradingstrategy.TradingStrategyDto, signalSources []backtest.ResolvedSignalSourceDto, timeAllowance time.Duration,
) backtest.TradingStrategyBacktestRequestDto {
	requestDto := s.BacktestRequest
	requestDto.SignalSources = signalSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	requestDto.TimeAllowance = timeAllowance

	return requestDto
}

// SpotTradeBacktestAttemptDto is how one group's replay went; FailureReason is set when it did not run.
type SpotTradeBacktestAttemptDto struct {
	Result        backtest.BacktestResultDto
	FailureReason string
}
