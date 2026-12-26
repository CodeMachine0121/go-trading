package tradingsymbol

import "time"

// TradingSymbol is a market the system knows about, keyed by name, whether or not it holds any K candles for it.
type TradingSymbol struct {
	Symbol string `gorm:"column:symbol;primaryKey;size:64;not null"`
	// Market is empty on rows registered before markets existed, which reads as the original market.
	Market    string `gorm:"column:market;size:32"`
	IsWatched bool   `gorm:"column:is_watched;not null;default:false"`
	// DisplayName is the venue's name for the symbol (台積電 for 2330), empty for crypto pairs; it is stored so watchlists read the same when the source is down.
	DisplayName string `gorm:"column:display_name;size:128"`
	// RegisteredAt orders symbols first-come-first-served when a market can follow only a few; zero-valued legacy rows tie and are settled by name.
	RegisteredAt time.Time `gorm:"column:registered_at;type:timestamptz"`
}

func (tradingSymbol TradingSymbol) TableName() string {
	return "TradingSymbols"
}
