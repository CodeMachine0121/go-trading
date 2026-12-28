package contractkcandle

import "github.com/CodeMachine0121/go-trading/internal/kcandle"

// ContractKCandleVo is one contract bar with its funding rate and position statistics aligned; it embeds KCandleVo so
// spot scripts keep working, and missing figures read as zero (e.g. zero open interest likely means "not recorded").
type ContractKCandleVo struct {
	kcandle.KCandleVo
	TradeCount int64
	// Mark, Index and PremiumIndex are merged across the bucket like the traded prices.
	Mark         PriceLineVo
	Index        PriceLineVo
	PremiumIndex PriceLineVo
	// FundingRate is the rate set by the most recent settlement before the close.
	FundingRate float64
	// FundingSettledInBar tells the bar that paid funding apart from bars that merely inherited the rate.
	FundingSettledInBar bool
	// The position statistic in force when this bar closed.
	OpenInterest                    float64
	OpenInterestValue               float64
	AccountLongShare                float64
	AccountShortShare               float64
	AccountLongShortRatio           float64
	TopTraderPositionLongShare      float64
	TopTraderPositionShortShare     float64
	TopTraderPositionLongShortRatio float64
	// Footprint is this bar's trades by price level; empty unless the script declared an order flow price step.
	Footprint OrderFlowFootprintVo
}

// OrderFlowFootprintVo is one bar's trades tallied by price level, as a script reads it (named Footprint there); it is
// the zero value when the script declared no order flow price step.
type OrderFlowFootprintVo struct {
	// PriceStep is the width this run tallied at; zero means no order flow was asked for.
	PriceStep float64
	// Levels holds only levels that traded, lowest price first.
	Levels []OrderFlowPriceLevelVo
	// Delta is all buyer-initiated volume minus all seller-initiated volume; it may be negative.
	Delta float64
	// PointOfControl is the level with the most volume both ways, the lower one on a tie; zero when nothing traded.
	PointOfControl float64
}

// OrderFlowPriceLevelVo is one footprint price level (named PriceLevel in a script): the lower edge of the level and
// what traded there.
type OrderFlowPriceLevelVo struct {
	Price float64
	// BuyVolume traded when a buyer took the offer; SellVolume when a seller hit the bid.
	BuyVolume  float64
	SellVolume float64
	TradeCount int64
}

// PriceLineVo is one OHLC line; a perpetual contract has three besides its traded prices: mark, index and premium
// index.
type PriceLineVo struct {
	Open  float64
	High  float64
	Low   float64
	Close float64
}
