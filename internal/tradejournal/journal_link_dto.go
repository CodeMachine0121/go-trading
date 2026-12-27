package tradejournal

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// JournalLinkRoundDto is the remembered bot round a journal link names, read back only for the bot's owner.
type JournalLinkRoundDto struct {
	StrategyBotID            uint
	StrategyBotName          string
	Symbol                   string
	MarketDataKind           string
	TradingStrategyID        uint
	RunNumber                int
	RanAt                    time.Time
	Result                   string
	ReferencePrice           decimal.NullDecimal
	SuggestedStake           decimal.NullDecimal
	SuggestedQuantity        decimal.NullDecimal
	SuggestedDirection       string
	SuggestedLeverage        decimal.NullDecimal
	SuggestedStopLossPrice   decimal.NullDecimal
	SuggestedTakeProfitPrice decimal.NullDecimal
}

// IsContract tells which journal the round belongs to; a round of an unknown kind belongs to the spot journal.
func (roundDto JournalLinkRoundDto) IsContract() bool {
	marketDataKind, _ := market.NewMarketDataKindDomain(roundDto.MarketDataKind)

	return marketDataKind.IsContract()
}
