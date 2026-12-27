package tradejournal

// SpotTradeFillKindVo has no direction: spot is bought first and sold later.
type SpotTradeFillKindVo string

const (
	SpotTradeFillKindBuy  SpotTradeFillKindVo = "buy"
	SpotTradeFillKindSell SpotTradeFillKindVo = "sell"
)

// SpotTradeStatusVo has no planned state: a spot trade exists only once its first buy does.
type SpotTradeStatusVo string

const (
	SpotTradeStatusOpen     SpotTradeStatusVo = "open"
	SpotTradeStatusClosed   SpotTradeStatusVo = "closed"
	SpotTradeStatusReviewed SpotTradeStatusVo = "reviewed"
)
