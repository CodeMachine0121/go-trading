package tradejournal

// TradeTagDto is one of the person's own tags.
type TradeTagDto struct {
	ID   uint   `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// TradeTagWriteDto is a new tag as typed, not yet judged.
type TradeTagWriteDto struct {
	Kind string
	Name string
}
