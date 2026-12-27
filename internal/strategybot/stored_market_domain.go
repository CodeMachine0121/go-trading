package strategybot

import (
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// StrategyBotStoredMarketDomain reads the market a stored bot trades in, giving what older rows leave blank the meaning it always had.
type StrategyBotStoredMarketDomain struct {
	marketDataKind      string
	contractTradingMode position.ContractTradingModeVo
}

// NewStrategyBotStoredMarketDomain reads a blank kind as spot, and a contract bot's blank trading mode as long-short.
func NewStrategyBotStoredMarketDomain(marketDataKind string, contractTradingMode string) StrategyBotStoredMarketDomain {
	switch {
	case marketDataKind == "":
		return StrategyBotStoredMarketDomain{marketDataKind: string(market.MarketDataKindKCandle)}
	case marketDataKind != string(market.MarketDataKindContractKCandle):
		return StrategyBotStoredMarketDomain{marketDataKind: marketDataKind}
	case contractTradingMode == "":
		return StrategyBotStoredMarketDomain{
			marketDataKind: marketDataKind, contractTradingMode: position.ContractTradingModeLongShort}
	default:
		return StrategyBotStoredMarketDomain{
			marketDataKind: marketDataKind, contractTradingMode: position.ContractTradingModeVo(contractTradingMode)}
	}
}

func (storedMarket StrategyBotStoredMarketDomain) MarketDataKind() string {
	return storedMarket.marketDataKind
}

// ContractTradingMode is blank for a spot bot.
func (storedMarket StrategyBotStoredMarketDomain) ContractTradingMode() string {
	return string(storedMarket.contractTradingMode)
}

// TradingDirections are nil for a spot bot, which only goes long.
func (storedMarket StrategyBotStoredMarketDomain) TradingDirections() []string {
	if storedMarket.contractTradingMode == "" {
		return nil
	}

	tradingDirections := []string{}
	for _, tradingDirection := range storedMarket.contractTradingMode.TradingDirections() {
		tradingDirections = append(tradingDirections, string(tradingDirection))
	}

	return tradingDirections
}

// ToWatchedSymbolDto shows what auto orders hold only on a contract bot, the only kind that opens positions.
func (storedMarket StrategyBotStoredMarketDomain) ToWatchedSymbolDto(
	watchedSymbol StrategyBotWatchedSymbol,
) StrategyBotWatchedSymbolDto {
	watchedSymbolDto := watchedSymbol.ToDto()
	if storedMarket.contractTradingMode != "" {
		autoOrderPosition := watchedSymbol.ToAutoOrderPositionDto()
		watchedSymbolDto.AutoOrderPosition = &autoOrderPosition
	}

	return watchedSymbolDto
}
