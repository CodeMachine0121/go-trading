package tradejournal

// TradeTagKindVo is whether a tag names a mistake or a setup; it is stored, so its values never change.
type TradeTagKindVo string

const (
	TradeTagKindMistake TradeTagKindVo = "mistake"
	TradeTagKindSetup   TradeTagKindVo = "setup"
)
