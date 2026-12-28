package chartdrawing

import (
	"time"

	"github.com/shopspring/decimal"
)

// AssistantChartDrawingBatchDto is one batch the assistant draws; a zero conversation or turn means it came through a
// connector.
type AssistantChartDrawingBatchDto struct {
	Place          ChartDrawingBoardPlaceDto
	Interval       string
	ConversationID uint
	TurnID         uint
	Drawings       []AssistantChartDrawingWriteDto
}

// AssistantChartDrawingWriteDto is one drawing the assistant asks for; its anchors may name a candle's price instead of
// giving a number.
type AssistantChartDrawingWriteDto struct {
	Kind    string
	Anchors []AssistantChartDrawingAnchorWriteDto
	Style   ChartDrawingStyleWriteDto
}

// AssistantChartDrawingAnchorWriteDto takes exactly one of a price and a snap to the anchored candle.
type AssistantChartDrawingAnchorWriteDto struct {
	OpenTime time.Time
	Price    decimal.NullDecimal
	SnapTo   string
}

// AssistantChartDrawingAdditionDto is what one batch added, with the board's revision after it.
type AssistantChartDrawingAdditionDto struct {
	Revision      int64             `json:"revision"`
	AddedDrawings []ChartDrawingDto `json:"addedDrawings"`
}

// AssistantChartDrawingRemovalDto with no identifiers removes every drawing the assistant drew on the board.
type AssistantChartDrawingRemovalDto struct {
	Place      ChartDrawingBoardPlaceDto
	DrawingIDs []uint
}

// AssistantChartDrawingRemovalResultDto names what was removed, with the board's revision after it.
type AssistantChartDrawingRemovalResultDto struct {
	Revision          int64  `json:"revision"`
	RemovedCount      int    `json:"removedCount"`
	RemovedDrawingIDs []uint `json:"removedDrawingIds"`
}
