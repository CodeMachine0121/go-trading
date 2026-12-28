package chartdrawing

import (
	"time"

	"github.com/shopspring/decimal"
)

// ChartDrawingAnchorCandleDto is the candle an assistant anchor is pinned to, the same shape for spot and contract.
type ChartDrawingAnchorCandleDto struct {
	OpenTime time.Time
	Open     decimal.Decimal
	High     decimal.Decimal
	Low      decimal.Decimal
	Close    decimal.Decimal
}

// ChartDrawingBoardPlaceDto names one board: whose, which market, which symbol.
type ChartDrawingBoardPlaceDto struct {
	OwnerID uint
	Market  string
	Symbol  string
}

// ChartDrawingBoardDto lists drawings bottom first; a board never drawn on has revision zero and no drawings.
type ChartDrawingBoardDto struct {
	Market   string            `json:"market"`
	Symbol   string            `json:"symbol"`
	Revision int64             `json:"revision"`
	Drawings []ChartDrawingDto `json:"drawings"`
}

// ChartDrawingBoardReplaceDto carries the revision the drawings were based on, so a board changed since is never
// overwritten.
type ChartDrawingBoardReplaceDto struct {
	Place    ChartDrawingBoardPlaceDto
	Revision int64
	Drawings []ChartDrawingWriteDto
}

// ChartDrawingDto is also the stored shape of a drawing on its board, so new fields must be optional.
type ChartDrawingDto struct {
	ID        uint                    `json:"id"`
	Kind      string                  `json:"kind"`
	Anchors   []ChartDrawingAnchorDto `json:"anchors"`
	Color     string                  `json:"color"`
	LineWidth int                     `json:"lineWidth"`
	LineStyle string                  `json:"lineStyle"`
	Locked    bool                    `json:"locked"`
	Visible   bool                    `json:"visible"`
	Source    string                  `json:"source"`
	// AssistantConversationID and AssistantTurnID name the in-app answer that drew it; both are null for hand drawings
	// and connector drawings.
	AssistantConversationID *uint `json:"assistantConversationId"`
	AssistantTurnID         *uint `json:"assistantTurnId"`
}

// ChartDrawingAnchorDto is one point of a drawing: the open time of a candle and a price.
type ChartDrawingAnchorDto struct {
	OpenTime time.Time       `json:"openTime"`
	Price    decimal.Decimal `json:"price"`
}

// ChartDrawingStyleWriteDto leaves every field optional; anything not given takes the kind's default.
type ChartDrawingStyleWriteDto struct {
	Color     string
	LineWidth int
	LineStyle string
	Locked    *bool
	Visible   *bool
}

// ChartDrawingWriteDto is one drawing of a board saved whole; a zero or unknown identifier means newly drawn.
type ChartDrawingWriteDto struct {
	ID      uint
	Kind    string
	Anchors []ChartDrawingAnchorDto
	Style   ChartDrawingStyleWriteDto
}
