package market

// MarketDataKindVo is which kind of market a strategy script is fed; see MarketDataKindDomain.
type MarketDataKindVo string

const (
	// MarketDataKindKCandle is the spot K candle, the kind of every script saved before contracts existed.
	MarketDataKindKCandle MarketDataKindVo = "kCandle"
	// MarketDataKindContractKCandle is a contract K candle with its funding rate and position statistics aligned.
	MarketDataKindContractKCandle MarketDataKindVo = "contractKCandle"
)

// TradableMarketVo is spot or contract: the trading a Binance trading key was allowed, and the market a chart drawing
// board belongs to.
type TradableMarketVo string

const (
	TradableMarketSpot TradableMarketVo = "spot"
	// TradableMarketContract is USDT-margined perpetual contracts; Binance grants every futures kind with one
	// permission.
	TradableMarketContract TradableMarketVo = "contract"
)
