package tradejournal

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractTradeHoldingsDomain is several contract trades grouped by symbol, so the market is asked once per symbol rather
// than once per trade.
type ContractTradeHoldingsDomain struct {
	// symbols keeps the order in which the trades name them.
	symbols        []string
	tradesBySymbol map[string][]ContractTradeRecordDomain
}

func NewContractTradeHoldingsDomain(records []ContractTradeRecord) ContractTradeHoldingsDomain {
	holdingsDomain := ContractTradeHoldingsDomain{
		symbols: []string{}, tradesBySymbol: map[string][]ContractTradeRecordDomain{},
	}
	for _, record := range records {
		if _, isGrouped := holdingsDomain.tradesBySymbol[record.Symbol]; !isGrouped {
			holdingsDomain.symbols = append(holdingsDomain.symbols, record.Symbol)
		}
		holdingsDomain.tradesBySymbol[record.Symbol] = append(holdingsDomain.tradesBySymbol[record.Symbol], record.ToDomain())
	}

	return holdingsDomain
}

func (holdingsDomain ContractTradeHoldingsDomain) Symbols() []string {
	return holdingsDomain.symbols
}

// OpenSymbols are the symbols at least one trade still holds.
func (holdingsDomain ContractTradeHoldingsDomain) OpenSymbols() []string {
	openSymbols := []string{}
	for _, symbol := range holdingsDomain.symbols {
		for _, trade := range holdingsDomain.tradesBySymbol[symbol] {
			if trade.IsOpen() {
				openSymbols = append(openSymbols, symbol)

				break
			}
		}
	}

	return openSymbols
}

// Trades answers the trades symbol by symbol.
func (holdingsDomain ContractTradeHoldingsDomain) Trades() []ContractTradeRecordDomain {
	trades := []ContractTradeRecordDomain{}
	for _, symbol := range holdingsDomain.symbols {
		trades = append(trades, holdingsDomain.tradesBySymbol[symbol]...)
	}

	return trades
}

// Windows run from each symbol's earliest opening to its latest holding end, so a trade opened before a statistics period
// still gets its whole holding.
func (holdingsDomain ContractTradeHoldingsDomain) Windows(now func() time.Time) []kcandle.SymbolTimeWindowVo {
	windows := make([]kcandle.SymbolTimeWindowVo, 0, len(holdingsDomain.symbols))
	for _, symbol := range holdingsDomain.symbols {
		trades := holdingsDomain.tradesBySymbol[symbol]
		window := kcandle.SymbolTimeWindowVo{
			Symbol: symbol, StartTime: trades[0].record.OpenedAt, EndTime: trades[0].HoldingEnd(now),
		}
		for _, trade := range trades {
			if trade.record.OpenedAt.Before(window.StartTime) {
				window.StartTime = trade.record.OpenedAt
			}
			if holdingEnd := trade.HoldingEnd(now); holdingEnd.After(window.EndTime) {
				window.EndTime = holdingEnd
			}
		}
		windows = append(windows, window)
	}

	return windows
}
