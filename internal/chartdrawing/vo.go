package chartdrawing

// ChartDrawingAnchorSnapVo names which price of the anchored candle an assistant anchor takes instead of a price of its
// own.
type ChartDrawingAnchorSnapVo string

const (
	ChartDrawingAnchorSnapOpen  ChartDrawingAnchorSnapVo = "open"
	ChartDrawingAnchorSnapHigh  ChartDrawingAnchorSnapVo = "high"
	ChartDrawingAnchorSnapLow   ChartDrawingAnchorSnapVo = "low"
	ChartDrawingAnchorSnapClose ChartDrawingAnchorSnapVo = "close"
)

// ChartDrawingColorVo is a palette name, not a colour value, so each screen picks the shade that suits its theme.
type ChartDrawingColorVo string

const (
	ChartDrawingColorRed    ChartDrawingColorVo = "red"
	ChartDrawingColorOrange ChartDrawingColorVo = "orange"
	ChartDrawingColorYellow ChartDrawingColorVo = "yellow"
	ChartDrawingColorGreen  ChartDrawingColorVo = "green"
	ChartDrawingColorTeal   ChartDrawingColorVo = "teal"
	ChartDrawingColorCyan   ChartDrawingColorVo = "cyan"
	ChartDrawingColorBlue   ChartDrawingColorVo = "blue"
	ChartDrawingColorIndigo ChartDrawingColorVo = "indigo"
	ChartDrawingColorPurple ChartDrawingColorVo = "purple"
	ChartDrawingColorPink   ChartDrawingColorVo = "pink"
	ChartDrawingColorGray   ChartDrawingColorVo = "gray"
	ChartDrawingColorSilver ChartDrawingColorVo = "silver"
)

// ChartDrawingKindVo is one kind of drawing on the chart workspace; its anchor counts, default style and who may draw
// it live in ChartDrawingKindDomain.
type ChartDrawingKindVo string

const (
	ChartDrawingKindTrendLine            ChartDrawingKindVo = "trendLine"
	ChartDrawingKindRay                  ChartDrawingKindVo = "ray"
	ChartDrawingKindHorizontalLine       ChartDrawingKindVo = "horizontalLine"
	ChartDrawingKindHorizontalRay        ChartDrawingKindVo = "horizontalRay"
	ChartDrawingKindVerticalLine         ChartDrawingKindVo = "verticalLine"
	ChartDrawingKindFibonacciRetracement ChartDrawingKindVo = "fibonacciRetracement"
	ChartDrawingKindRectangle            ChartDrawingKindVo = "rectangle"
	ChartDrawingKindDateAndPriceRange    ChartDrawingKindVo = "dateAndPriceRange"
	ChartDrawingKindBrush                ChartDrawingKindVo = "brush"
)

// ChartDrawingLimitsVo is the one place the drawing ceilings are decided; all come from configuration.
type ChartDrawingLimitsVo struct {
	BoardCapacity          int
	BoardAnchorCapacity    int
	AssistantBatchCapacity int
}

// ChartDrawingLineStyleVo is how a line is drawn; it is stored, so its values never change.
type ChartDrawingLineStyleVo string

const (
	ChartDrawingLineStyleSolid  ChartDrawingLineStyleVo = "solid"
	ChartDrawingLineStyleDashed ChartDrawingLineStyleVo = "dashed"
	ChartDrawingLineStyleDotted ChartDrawingLineStyleVo = "dotted"
)

// ChartDrawingProvenanceVo is who drew a drawing and, for the in-app assistant, in which answer; nil identifiers mean
// none.
type ChartDrawingProvenanceVo struct {
	Source                  ChartDrawingSourceVo
	AssistantConversationID *uint
	AssistantTurnID         *uint
}

// ChartDrawingSourceVo says who drew a drawing; the system records it, so a saved board can never relabel one.
type ChartDrawingSourceVo string

const (
	ChartDrawingSourceManual    ChartDrawingSourceVo = "manual"
	ChartDrawingSourceAssistant ChartDrawingSourceVo = "assistant"
)
