package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// ChartDrawingCreateAssistantQuery lets the assistant draw on the asker's chart; drawings touch no money, so they take effect at once instead of waiting for confirmation.
type ChartDrawingCreateAssistantQuery struct {
	chartDrawingApplication *chartdrawing.ChartDrawingApplication
	limits                  chartdrawing.ChartDrawingLimitsVo
}

func NewChartDrawingCreateAssistantQuery(
	chartDrawingApplication *chartdrawing.ChartDrawingApplication, limits chartdrawing.ChartDrawingLimitsVo,
) *ChartDrawingCreateAssistantQuery {
	return &ChartDrawingCreateAssistantQuery{chartDrawingApplication: chartDrawingApplication, limits: limits}
}

func (chartDrawingCreateAssistantQuery *ChartDrawingCreateAssistantQuery) Name() string {
	return "create_chart_drawings"
}

func (chartDrawingCreateAssistantQuery *ChartDrawingCreateAssistantQuery) Description() string {
	return fmt.Sprintf("在使用者的 K 線圖上畫一批線（一次 1 到 %d 個，整批成功或整批不畫，一份圖最多 %d 個、錨點加總最多 %d 個）。"+
		"interval 要說出你是看哪一種彙總刻度的 K 線畫的；每個錨點的 openTime 必須正好是那個刻度上一根真的 K 線的起始時間（RFC3339），"+
		"先用 get_k_candle_series 找出高低點再畫。每個錨點的價格二選一：price 直接給價格，或 snapTo 吸附那一根的 open／high／low／close"+
		"（畫支撐壓力時優先吸附，不要自己編價位）。趨勢線、射線、斐波那契回撤、矩形、日期與價格範圍要 2 個錨點；水平線、水平射線、垂直線要 1 個。"+
		"奇異筆（brush）只能由使用者手畫，你不能畫。"+
		"樣式可以不給。你畫的線都標成助手畫的，之後可以用 remove_chart_drawings 移除；使用者手畫的你動不到。",
		chartDrawingCreateAssistantQuery.limits.AssistantBatchCapacity, chartDrawingCreateAssistantQuery.limits.BoardCapacity,
		chartDrawingCreateAssistantQuery.limits.BoardAnchorCapacity)
}

func (chartDrawingCreateAssistantQuery *ChartDrawingCreateAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` + chartDrawingPlaceArgumentSchema + `,` +
		`"interval":{"type":"string","enum":["1m","5m","15m","1h","4h","1d"],"description":"錨點對齊的彙總刻度"},` +
		`"drawings":{"type":"array","items":{"type":"object","properties":{` +
		`"kind":{"type":"string","enum":["trendLine","ray","horizontalLine","horizontalRay","verticalLine","fibonacciRetracement","rectangle","dateAndPriceRange"]},` +
		`"anchors":{"type":"array","items":{"type":"object","properties":{` +
		`"openTime":{"type":"string","description":"那一根 K 線的起始時間，RFC3339"},` +
		`"price":{"type":"string","description":"價格，大於零；與 snapTo 恰好給一個"},` +
		`"snapTo":{"type":"string","enum":["open","high","low","close"],"description":"吸附到那一根的哪個價格；與 price 恰好給一個"}` +
		`},"required":["openTime"],"additionalProperties":false}},` +
		`"color":{"type":"string","enum":["red","orange","yellow","green","teal","cyan","blue","indigo","purple","pink","gray","silver"]},` +
		`"lineWidth":{"type":"integer","minimum":1,"maximum":4},` +
		`"lineStyle":{"type":"string","enum":["solid","dashed","dotted"]}` +
		`},"required":["kind","anchors"],"additionalProperties":false}}` +
		`},"required":["market","symbol","interval","drawings"],"additionalProperties":false}`
}

func (chartDrawingCreateAssistantQuery *ChartDrawingCreateAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	createArguments := chartDrawingCreateAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &createArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	additionDto, addError := chartDrawingCreateAssistantQuery.chartDrawingApplication.AddAssistantDrawings(
		executionContext, createArguments.ToBatchDto(origin.ViewerID, origin.ConversationID, origin.TurnID))
	if addError != nil {
		return "", addError
	}

	payload, marshalError := json.Marshal(additionDto)
	if marshalError != nil {
		return "", fmt.Errorf("render chart drawings: %w", marshalError)
	}

	return string(payload), nil
}

// ChartDrawingListAssistantQuery shows the whole board with each drawing's source, so the assistant knows which lines are its own.
type ChartDrawingListAssistantQuery struct {
	chartDrawingApplication *chartdrawing.ChartDrawingApplication
}

func NewChartDrawingListAssistantQuery(
	chartDrawingApplication *chartdrawing.ChartDrawingApplication,
) *ChartDrawingListAssistantQuery {
	return &ChartDrawingListAssistantQuery{chartDrawingApplication: chartDrawingApplication}
}

func (chartDrawingListAssistantQuery *ChartDrawingListAssistantQuery) Name() string {
	return "list_chart_drawings"
}

func (chartDrawingListAssistantQuery *ChartDrawingListAssistantQuery) Description() string {
	return "列出使用者某一張 K 線圖（現貨或合約的某個交易標的）上的每一個繪圖：編號、種類、錨點、樣式與來源" +
		"（source 為 manual 是使用者手畫的、assistant 是助手畫的）。kind 為 brush 的是使用者用奇異筆隨手畫的筆跡：" +
		"anchors 是依筆跡先後排列的一連串點，openTime 不一定是 K 線的起始時間。畫之前先看一下，不要重複畫。"
}

func (chartDrawingListAssistantQuery *ChartDrawingListAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` + chartDrawingPlaceArgumentSchema +
		`},"required":["market","symbol"],"additionalProperties":false}`
}

func (chartDrawingListAssistantQuery *ChartDrawingListAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	placeArguments := chartDrawingPlaceAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &placeArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	boardDto, getError := chartDrawingListAssistantQuery.chartDrawingApplication.GetBoard(
		executionContext, placeArguments.ToPlaceDto(origin.ViewerID))
	if getError != nil {
		return "", getError
	}

	payload, marshalError := json.Marshal(boardDto)
	if marshalError != nil {
		return "", fmt.Errorf("render chart drawing board: %w", marshalError)
	}

	return string(payload), nil
}

// ChartDrawingRemoveAssistantQuery removes only what an assistant drew; naming a hand drawing removes nothing at all.
type ChartDrawingRemoveAssistantQuery struct {
	chartDrawingApplication *chartdrawing.ChartDrawingApplication
}

func NewChartDrawingRemoveAssistantQuery(
	chartDrawingApplication *chartdrawing.ChartDrawingApplication,
) *ChartDrawingRemoveAssistantQuery {
	return &ChartDrawingRemoveAssistantQuery{chartDrawingApplication: chartDrawingApplication}
}

func (chartDrawingRemoveAssistantQuery *ChartDrawingRemoveAssistantQuery) Name() string {
	return "remove_chart_drawings"
}

func (chartDrawingRemoveAssistantQuery *ChartDrawingRemoveAssistantQuery) Description() string {
	return "移除 K 線圖上助手畫的繪圖：不給 drawingIds 就移除助手畫的全部，給了就只移除那幾個。" +
		"只能移除助手畫的——指名裡只要有一個是使用者手畫的，整次被拒絕、一個都不刪。要改一條線就移除再畫。"
}

func (chartDrawingRemoveAssistantQuery *ChartDrawingRemoveAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` + chartDrawingPlaceArgumentSchema + `,` +
		`"drawingIds":{"type":"array","items":{"type":"integer"},"description":"要移除的繪圖編號；不給即移除助手畫的全部"}` +
		`},"required":["market","symbol"],"additionalProperties":false}`
}

func (chartDrawingRemoveAssistantQuery *ChartDrawingRemoveAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	removeArguments := chartDrawingRemoveAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &removeArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	resultDto, removeError := chartDrawingRemoveAssistantQuery.chartDrawingApplication.RemoveAssistantDrawings(
		executionContext, chartdrawing.AssistantChartDrawingRemovalDto{
			Place:      removeArguments.ToPlaceDto(origin.ViewerID),
			DrawingIDs: removeArguments.DrawingIDs,
		})
	if removeError != nil {
		return "", removeError
	}

	payload, marshalError := json.Marshal(resultDto)
	if marshalError != nil {
		return "", fmt.Errorf("render removed chart drawings: %w", marshalError)
	}

	return string(payload), nil
}

type chartDrawingPlaceAssistantArguments struct {
	Market string `json:"market"`
	Symbol string `json:"symbol"`
}

// ToPlaceDto takes the owner from the calling capability, never from the assistant, which always draws for whoever asked it.
func (placeArguments chartDrawingPlaceAssistantArguments) ToPlaceDto(ownerID uint) chartdrawing.ChartDrawingBoardPlaceDto {
	return chartdrawing.ChartDrawingBoardPlaceDto{OwnerID: ownerID, Market: placeArguments.Market, Symbol: placeArguments.Symbol}
}

type chartDrawingAnchorAssistantArgument struct {
	OpenTime time.Time                                   `json:"openTime"`
	Price    submitteddecimal.OptionalSubmittedDecimalVo `json:"price"`
	SnapTo   string                                      `json:"snapTo"`
}

type chartDrawingAssistantArgument struct {
	Kind      string                                `json:"kind"`
	Anchors   []chartDrawingAnchorAssistantArgument `json:"anchors"`
	Color     string                                `json:"color"`
	LineWidth int                                   `json:"lineWidth"`
	LineStyle string                                `json:"lineStyle"`
}

type chartDrawingCreateAssistantArguments struct {
	chartDrawingPlaceAssistantArguments
	Interval string                          `json:"interval"`
	Drawings []chartDrawingAssistantArgument `json:"drawings"`
}

// ToBatchDto ties every drawing to the answer it was drawn in.
func (createArguments chartDrawingCreateAssistantArguments) ToBatchDto(
	ownerID uint, conversationID uint, turnID uint,
) chartdrawing.AssistantChartDrawingBatchDto {
	writeDtos := make([]chartdrawing.AssistantChartDrawingWriteDto, 0, len(createArguments.Drawings))
	for _, drawingArgument := range createArguments.Drawings {
		anchorDtos := make([]chartdrawing.AssistantChartDrawingAnchorWriteDto, 0, len(drawingArgument.Anchors))
		for _, anchorArgument := range drawingArgument.Anchors {
			anchorDtos = append(anchorDtos, chartdrawing.AssistantChartDrawingAnchorWriteDto{
				OpenTime: anchorArgument.OpenTime, Price: anchorArgument.Price.ToNullDecimal(), SnapTo: anchorArgument.SnapTo,
			})
		}

		writeDtos = append(writeDtos, chartdrawing.AssistantChartDrawingWriteDto{
			Kind:    drawingArgument.Kind,
			Anchors: anchorDtos,
			Style: chartdrawing.ChartDrawingStyleWriteDto{
				Color: drawingArgument.Color, LineWidth: drawingArgument.LineWidth, LineStyle: drawingArgument.LineStyle,
			},
		})
	}

	return chartdrawing.AssistantChartDrawingBatchDto{
		Place:          createArguments.ToPlaceDto(ownerID),
		Interval:       createArguments.Interval,
		ConversationID: conversationID,
		TurnID:         turnID,
		Drawings:       writeDtos,
	}
}

type chartDrawingRemoveAssistantArguments struct {
	chartDrawingPlaceAssistantArguments
	DrawingIDs []uint `json:"drawingIds"`
}

// chartDrawingPlaceArgumentSchema is shared by all three drawing capabilities, which all name one board.
const chartDrawingPlaceArgumentSchema = `` +
	`"market":{"type":"string","enum":["spot","contract"],"description":"spot 是現貨 K 線圖，contract 是合約 K 線圖"},` +
	`"symbol":{"type":"string","description":"交易標的代號，例如 BTCUSDT"}`
