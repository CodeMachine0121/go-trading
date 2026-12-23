package domains

import (
	"slices"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// PortfolioTradesDomain gathers the closed trades of every symbol and measures them as one account's, in the order they closed, which is also the order a losing streak is counted in.
type PortfolioTradesDomain struct {
	closedTradeDtos []dto.ClosedTradeDto
}

func NewPortfolioTradesDomain() *PortfolioTradesDomain {
	return &PortfolioTradesDomain{closedTradeDtos: make([]dto.ClosedTradeDto, 0)}
}

func (tradesDomain *PortfolioTradesDomain) Add(symbol string, closedTradeDtos []dto.ClosedTradeDto) {
	for _, closedTradeDto := range closedTradeDtos {
		closedTradeDto.Symbol = symbol
		tradesDomain.closedTradeDtos = append(tradesDomain.closedTradeDtos, closedTradeDto)
	}
	slices.SortStableFunc(tradesDomain.closedTradeDtos, func(one dto.ClosedTradeDto, other dto.ClosedTradeDto) int {
		return one.ExitTime.Compare(other.ExitTime)
	})
}

func (tradesDomain *PortfolioTradesDomain) ToDtos() []dto.ClosedTradeDto {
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

func (tradesDomain *PortfolioTradesDomain) StatisticsDto() dto.BacktestTradeStatisticsDto {
	outcomes := make([]vo.TradeOutcomeVo, 0, len(tradesDomain.closedTradeDtos))
	for _, closedTradeDto := range tradesDomain.closedTradeDtos {
		transactionCost := closedTradeDto.EntryCost.Add(closedTradeDto.ExitCost)
		outcomes = append(outcomes, vo.TradeOutcomeVo{
			NetProfit:       closedTradeDto.Profit,
			GrossProfit:     closedTradeDto.Profit.Add(transactionCost),
			TransactionCost: transactionCost,
			EntryTime:       closedTradeDto.EntryTime,
			ExitTime:        closedTradeDto.ExitTime,
		})
	}

	return NewBacktestTradeStatisticsDomain(outcomes).ToDto()
}
