package watchlist

import (
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type WatchlistEntryRequest struct {
	Symbol string `json:"symbol"`
	Market string `json:"market"`
}

func (watchlistEntryRequest WatchlistEntryRequest) ToDto() tradingsymbol.WatchlistEntryDto {
	return tradingsymbol.WatchlistEntryDto{
		Symbol: watchlistEntryRequest.Symbol,
		Market: watchlistEntryRequest.Market,
	}
}
