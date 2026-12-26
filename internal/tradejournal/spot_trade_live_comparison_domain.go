package tradejournal

import (
	"slices"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SpotTradeLiveComparisonDomain groups a spot strategy's closed live trades by symbol and sets each group beside a replay of its stretch.
type SpotTradeLiveComparisonDomain struct {
	closedTrades []SpotTradeRecordDto
}

func NewSpotTradeLiveComparisonDomain(closedTrades []SpotTradeRecordDto) SpotTradeLiveComparisonDomain {
	return SpotTradeLiveComparisonDomain{closedTrades: closedTrades}
}

// Plan replays each symbol from its first buy to its last sell, all in and without costs, since spot keeps no fee rates.
func (comparisonDomain SpotTradeLiveComparisonDomain) Plan() SpotTradeComparisonPlanDto {
	tradesBySymbol := map[string][]SpotTradeRecordDto{}
	symbols := []string{}
	for _, trade := range comparisonDomain.closedTrades {
		if _, isGrouped := tradesBySymbol[trade.Symbol]; !isGrouped {
			symbols = append(symbols, trade.Symbol)
		}
		tradesBySymbol[trade.Symbol] = append(tradesBySymbol[trade.Symbol], trade)
	}
	slices.Sort(symbols)

	groups := make([]SpotTradeComparisonGroupDto, 0, len(symbols))
	for _, symbol := range symbols {
		trades := tradesBySymbol[symbol]
		startTime := trades[0].OpenedAt
		endTime := *trades[0].ClosedAt
		for _, trade := range trades {
			if trade.OpenedAt.Before(startTime) {
				startTime = trade.OpenedAt
			}
			if trade.ClosedAt.After(endTime) {
				endTime = *trade.ClosedAt
			}
		}

		tally := NewSpotTradeResultsDomain(trades).Tally()
		groups = append(groups, SpotTradeComparisonGroupDto{
			Symbol: symbol,
			Market: trades[0].Market,
			Live: SpotTradeLiveFiguresDto{
				SpotTradeComparisonFiguresDto: SpotTradeComparisonFiguresDto{
					ClosedTradeCount: tally.TradeCount(),
					WinRate:          tally.WinRate(),
				},
				AverageEntrySlippagePercentage: tally.AverageEntrySlippagePercentage(),
				EntrySlippageTradeCount:        tally.EntrySlippageTradeCount(),
			},
			BacktestRequest: backtest.TradingStrategyBacktestRequestDto{
				Symbol:             symbol,
				StartTime:          startTime,
				EndTime:            endTime,
				InitialCapital:     liveComparisonInitialCapital,
				PositionSizingMode: string(position.PositionSizingModeAllIn),
			},
		})
	}

	allTrades := NewSpotTradeResultsDomain(comparisonDomain.closedTrades).Tally()

	return SpotTradeComparisonPlanDto{
		Groups:                         groups,
		AverageEntrySlippagePercentage: allTrades.AverageEntrySlippagePercentage(),
		EntrySlippageTradeCount:        allTrades.EntrySlippageTradeCount(),
	}
}

// ComposeForDeletedTradingStrategy keeps the live figures and says why nothing was replayed.
func (comparisonDomain SpotTradeLiveComparisonDomain) ComposeForDeletedTradingStrategy(
	groups []SpotTradeComparisonGroupDto,
) []SpotTradeLiveComparisonRowDto {
	attempts := make([]SpotTradeBacktestAttemptDto, len(groups))
	for index := range attempts {
		attempts[index].FailureReason = "交易策略已刪除，無法重演"
	}

	return comparisonDomain.Compose(groups, attempts)
}

// Compose lines each group up with how its replay went, in the same order.
func (comparisonDomain SpotTradeLiveComparisonDomain) Compose(
	groups []SpotTradeComparisonGroupDto, attempts []SpotTradeBacktestAttemptDto,
) []SpotTradeLiveComparisonRowDto {
	rows := make([]SpotTradeLiveComparisonRowDto, 0, len(groups))
	for index, group := range groups {
		row := SpotTradeLiveComparisonRowDto{
			Symbol:    group.Symbol,
			Market:    group.Market,
			StartTime: group.BacktestRequest.StartTime,
			EndTime:   group.BacktestRequest.EndTime,
			Live:      group.Live,
		}

		if index < len(attempts) {
			attempt := attempts[index]
			if attempt.FailureReason != "" {
				row.BacktestUnavailableReason = attempt.FailureReason
			} else {
				row.Backtest = &SpotTradeComparisonFiguresDto{
					ClosedTradeCount: len(attempt.Result.ClosedTrades),
					WinRate:          attempt.Result.Summary.WinRate,
				}
			}
		}

		rows = append(rows, row)
	}

	return rows
}
