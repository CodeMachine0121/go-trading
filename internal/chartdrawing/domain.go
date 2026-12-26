package chartdrawing

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

var ErrChartDrawingValidation = errors.New("chart drawing validation failed")

// ErrChartDrawingNotFound is scoped to one board; another person's board is never read.
var ErrChartDrawingNotFound = errors.New("chart drawing not found")

// ErrChartDrawingHandDrawn keeps the assistant from removing anything the person drew.
var ErrChartDrawingHandDrawn = errors.New("chart drawing drawn by hand")

var ErrChartDrawingBoardRevisionConflict = errors.New("chart drawing board revision conflict")

// ChartDrawingBoardRevisionConflictError carries the board as it is now, so the caller can reread and reapply without another request.
type ChartDrawingBoardRevisionConflictError struct {
	CurrentBoard ChartDrawingBoardDto
}

func (revisionConflictError ChartDrawingBoardRevisionConflictError) Error() string {
	return fmt.Sprintf("%s: 繪圖板在你讀取之後已經變了（現在是第 %d 版），請重新讀取後再存",
		ErrChartDrawingBoardRevisionConflict, revisionConflictError.CurrentBoard.Revision)
}

func (revisionConflictError ChartDrawingBoardRevisionConflictError) Unwrap() error {
	return ErrChartDrawingBoardRevisionConflict
}

// ChartDrawingBoardDomain is one person's drawings on one market and symbol; it alone decides who may change which drawing.
type ChartDrawingBoardDomain struct {
	place         ChartDrawingPlaceDomain
	boardID       uint
	revision      int64
	lastDrawingID uint
	drawings      []ChartDrawingDto
	limits        ChartDrawingLimitsVo
}

// NewChartDrawingBoardDomain takes the stored row, or a zero row for a board never drawn on.
func NewChartDrawingBoardDomain(
	place ChartDrawingPlaceDomain, storedBoard ChartDrawingBoard, limits ChartDrawingLimitsVo,
) ChartDrawingBoardDomain {
	return ChartDrawingBoardDomain{
		place:         place,
		boardID:       storedBoard.ID,
		revision:      storedBoard.Revision,
		lastDrawingID: storedBoard.LastDrawingID,
		drawings:      append([]ChartDrawingDto{}, storedBoard.Drawings...),
		limits:        limits,
	}
}

func (chartDrawingBoardDomain ChartDrawingBoardDomain) Revision() int64 {
	return chartDrawingBoardDomain.revision
}

// Replace takes the whole board the person saved; a drawing keeping a known number keeps who drew it, and every other one is newly hand drawn.
func (chartDrawingBoardDomain ChartDrawingBoardDomain) Replace(
	basedOnRevision int64, writeDtos []ChartDrawingWriteDto,
) (ChartDrawingBoardDomain, error) {
	if basedOnRevision != chartDrawingBoardDomain.revision {
		return ChartDrawingBoardDomain{}, ChartDrawingBoardRevisionConflictError{
			CurrentBoard: chartDrawingBoardDomain.ToDto(),
		}
	}

	if len(writeDtos) > chartDrawingBoardDomain.limits.BoardCapacity {
		return ChartDrawingBoardDomain{}, fmt.Errorf("%w: 一份繪圖板最多 %d 個繪圖，收到 %d 個",
			ErrChartDrawingValidation, chartDrawingBoardDomain.limits.BoardCapacity, len(writeDtos))
	}

	provenanceByID := make(map[uint]ChartDrawingProvenanceVo, len(chartDrawingBoardDomain.drawings))
	for _, storedDrawing := range chartDrawingBoardDomain.drawings {
		provenanceByID[storedDrawing.ID] = ChartDrawingProvenanceVo{
			Source:                  ChartDrawingSourceVo(storedDrawing.Source),
			AssistantConversationID: storedDrawing.AssistantConversationID,
			AssistantTurnID:         storedDrawing.AssistantTurnID,
		}
	}

	replaced := chartDrawingBoardDomain
	replaced.drawings = make([]ChartDrawingDto, 0, len(writeDtos))
	for position, writeDto := range writeDtos {
		provenance, keepsKnownDrawing := provenanceByID[writeDto.ID]
		if !keepsKnownDrawing {
			provenance = ChartDrawingProvenanceVo{Source: ChartDrawingSourceManual}
		}

		drawing, drawingError := NewChartDrawingDomain(writeDto.Kind, writeDto.Anchors, writeDto.Style, provenance)
		if drawingError != nil {
			return ChartDrawingBoardDomain{}, fmt.Errorf(
				"%w: 第 %d 個繪圖：%w", ErrChartDrawingValidation, position+1, drawingError)
		}

		drawingID := writeDto.ID
		if !keepsKnownDrawing {
			replaced.lastDrawingID++
			drawingID = replaced.lastDrawingID
		}
		// A number listed twice keeps its drawing only the first time.
		delete(provenanceByID, writeDto.ID)

		replaced.drawings = append(replaced.drawings, drawing.ToDto(drawingID))
	}

	if anchorCount := replaced.anchorCount(); anchorCount > replaced.limits.BoardAnchorCapacity {
		return ChartDrawingBoardDomain{}, fmt.Errorf("%w: 一份繪圖板的繪圖最多共 %d 個錨點，收到 %d 個",
			ErrChartDrawingValidation, replaced.limits.BoardAnchorCapacity, anchorCount)
	}
	replaced.revision++

	return replaced, nil
}

// AppendAssistantDrawings puts the whole batch on top or none of it, naming the free places left when it does not fit.
func (chartDrawingBoardDomain ChartDrawingBoardDomain) AppendAssistantDrawings(
	drawings []ChartDrawingDomain,
) (ChartDrawingBoardDomain, []ChartDrawingDto, error) {
	freePlaces := chartDrawingBoardDomain.limits.BoardCapacity - len(chartDrawingBoardDomain.drawings)
	if len(drawings) > freePlaces {
		return ChartDrawingBoardDomain{}, nil, fmt.Errorf(
			"%w: 一份繪圖板最多 %d 個繪圖，這份只剩 %d 個空位，這一批有 %d 個",
			ErrChartDrawingValidation, chartDrawingBoardDomain.limits.BoardCapacity, max(freePlaces, 0), len(drawings))
	}

	freeAnchors := chartDrawingBoardDomain.limits.BoardAnchorCapacity - chartDrawingBoardDomain.anchorCount()
	batchAnchorCount := 0
	for _, drawing := range drawings {
		batchAnchorCount += drawing.AnchorCount()
	}
	if batchAnchorCount > freeAnchors {
		return ChartDrawingBoardDomain{}, nil, fmt.Errorf(
			"%w: 一份繪圖板的繪圖最多共 %d 個錨點，這份只剩 %d 個錨點的空間，這一批有 %d 個",
			ErrChartDrawingValidation, chartDrawingBoardDomain.limits.BoardAnchorCapacity, max(freeAnchors, 0), batchAnchorCount)
	}

	appended := chartDrawingBoardDomain
	appended.drawings = slices.Clone(chartDrawingBoardDomain.drawings)
	addedDrawings := make([]ChartDrawingDto, 0, len(drawings))
	for _, drawing := range drawings {
		appended.lastDrawingID++
		addedDrawing := drawing.ToDto(appended.lastDrawingID)
		appended.drawings = append(appended.drawings, addedDrawing)
		addedDrawings = append(addedDrawings, addedDrawing)
	}
	appended.revision++

	return appended, addedDrawings, nil
}

// RemoveAssistantDrawings removes every assistant drawing when none are named; naming a hand drawing or an unknown one removes nothing.
// Nothing removed leaves the revision where it was.
func (chartDrawingBoardDomain ChartDrawingBoardDomain) RemoveAssistantDrawings(
	drawingIDs []uint,
) (ChartDrawingBoardDomain, []uint, error) {
	drawingsByID := make(map[uint]ChartDrawingDto, len(chartDrawingBoardDomain.drawings))
	for _, drawing := range chartDrawingBoardDomain.drawings {
		drawingsByID[drawing.ID] = drawing
	}

	for _, drawingID := range drawingIDs {
		drawing, exists := drawingsByID[drawingID]
		if !exists {
			return ChartDrawingBoardDomain{}, nil, fmt.Errorf(
				"%w: 這份繪圖板上沒有編號 %d 的繪圖", ErrChartDrawingNotFound, drawingID)
		}
		if drawing.Source != string(ChartDrawingSourceAssistant) {
			return ChartDrawingBoardDomain{}, nil, fmt.Errorf(
				"%w: 編號 %d 的繪圖是使用者手畫的，助手不能移除", ErrChartDrawingHandDrawn, drawingID)
		}
	}

	remaining := chartDrawingBoardDomain
	remaining.drawings = make([]ChartDrawingDto, 0, len(chartDrawingBoardDomain.drawings))
	removedDrawingIDs := make([]uint, 0)
	for _, drawing := range chartDrawingBoardDomain.drawings {
		isAssistantDrawing := drawing.Source == string(ChartDrawingSourceAssistant)
		if isAssistantDrawing && (len(drawingIDs) == 0 || slices.Contains(drawingIDs, drawing.ID)) {
			removedDrawingIDs = append(removedDrawingIDs, drawing.ID)
			continue
		}

		remaining.drawings = append(remaining.drawings, drawing)
	}

	if len(removedDrawingIDs) > 0 {
		remaining.revision++
	}

	return remaining, removedDrawingIDs, nil
}

func (chartDrawingBoardDomain ChartDrawingBoardDomain) anchorCount() int {
	anchorCount := 0
	for _, drawing := range chartDrawingBoardDomain.drawings {
		anchorCount += len(drawing.Anchors)
	}

	return anchorCount
}

func (chartDrawingBoardDomain ChartDrawingBoardDomain) ToDto() ChartDrawingBoardDto {
	return ChartDrawingBoardDto{
		Market:   chartDrawingBoardDomain.place.Market(),
		Symbol:   chartDrawingBoardDomain.place.Symbol(),
		Revision: chartDrawingBoardDomain.revision,
		Drawings: slices.Clone(chartDrawingBoardDomain.drawings),
	}
}

func (chartDrawingBoardDomain ChartDrawingBoardDomain) ToEntity() ChartDrawingBoard {
	return ChartDrawingBoard{
		ID:            chartDrawingBoardDomain.boardID,
		OwnerID:       chartDrawingBoardDomain.place.OwnerID(),
		Market:        chartDrawingBoardDomain.place.Market(),
		Symbol:        chartDrawingBoardDomain.place.Symbol(),
		Revision:      chartDrawingBoardDomain.revision,
		LastDrawingID: chartDrawingBoardDomain.lastDrawingID,
		Drawings:      slices.Clone(chartDrawingBoardDomain.drawings),
	}
}

// ChartDrawingDomain is one drawing that can be drawn: a known kind, the right number of anchors with positive prices, and a valid look.
type ChartDrawingDomain struct {
	kind       ChartDrawingKindDomain
	anchors    []ChartDrawingAnchorDto
	style      ChartDrawingStyleDomain
	provenance ChartDrawingProvenanceVo
}

// NewChartDrawingDomain checks the drawing alone; anchors are never compared with candles here, since a person draws wherever they mean to.
func NewChartDrawingDomain(
	kindValue string, anchorDtos []ChartDrawingAnchorDto, styleDto ChartDrawingStyleWriteDto,
	provenance ChartDrawingProvenanceVo,
) (ChartDrawingDomain, error) {
	kind, kindError := NewChartDrawingKindDomain(kindValue)
	if kindError != nil {
		return ChartDrawingDomain{}, kindError
	}

	if anchorCountError := kind.RequireAnchorCount(len(anchorDtos)); anchorCountError != nil {
		return ChartDrawingDomain{}, anchorCountError
	}

	anchors := make([]ChartDrawingAnchorDto, 0, len(anchorDtos))
	for _, anchorDto := range anchorDtos {
		if anchorDto.OpenTime.IsZero() {
			return ChartDrawingDomain{}, errors.New("每個錨點都要有起始時間")
		}
		if !anchorDto.Price.IsPositive() {
			return ChartDrawingDomain{}, errors.New("錨點價格必須大於零")
		}

		anchors = append(anchors, ChartDrawingAnchorDto{OpenTime: anchorDto.OpenTime.UTC(), Price: anchorDto.Price})
	}

	style, styleError := NewChartDrawingStyleDomain(kind, styleDto)
	if styleError != nil {
		return ChartDrawingDomain{}, styleError
	}

	return ChartDrawingDomain{kind: kind, anchors: anchors, style: style, provenance: provenance}, nil
}

func (chartDrawingDomain ChartDrawingDomain) AnchorCount() int {
	return len(chartDrawingDomain.anchors)
}

func (chartDrawingDomain ChartDrawingDomain) ToDto(id uint) ChartDrawingDto {
	return ChartDrawingDto{
		ID:                      id,
		Kind:                    string(chartDrawingDomain.kind.Value()),
		Anchors:                 chartDrawingDomain.anchors,
		Color:                   string(chartDrawingDomain.style.color),
		LineWidth:               chartDrawingDomain.style.lineWidth,
		LineStyle:               string(chartDrawingDomain.style.lineStyle),
		Locked:                  chartDrawingDomain.style.locked,
		Visible:                 chartDrawingDomain.style.visible,
		Source:                  string(chartDrawingDomain.provenance.Source),
		AssistantConversationID: chartDrawingDomain.provenance.AssistantConversationID,
		AssistantTurnID:         chartDrawingDomain.provenance.AssistantTurnID,
	}
}

// chartDrawingKindEntry keeps a kind's name, anchor counts, default look and who may draw it together; adding a kind is adding one entry.
type chartDrawingKindEntry struct {
	value              ChartDrawingKindVo
	label              string
	minimumAnchorCount int
	maximumAnchorCount int
	drawnByHandOnly    bool
	defaultColor       ChartDrawingColorVo
	defaultLineWidth   int
}

// chartDrawingKinds matches the chart workspace's catalogue, including its default styles.
var chartDrawingKinds = []chartDrawingKindEntry{
	{value: ChartDrawingKindTrendLine, label: "趨勢線", minimumAnchorCount: 2, maximumAnchorCount: 2, defaultColor: ChartDrawingColorBlue, defaultLineWidth: 2},
	{value: ChartDrawingKindRay, label: "射線", minimumAnchorCount: 2, maximumAnchorCount: 2, defaultColor: ChartDrawingColorBlue, defaultLineWidth: 2},
	{value: ChartDrawingKindHorizontalLine, label: "水平線", minimumAnchorCount: 1, maximumAnchorCount: 1, defaultColor: ChartDrawingColorBlue, defaultLineWidth: 1},
	{value: ChartDrawingKindHorizontalRay, label: "水平射線", minimumAnchorCount: 1, maximumAnchorCount: 1, defaultColor: ChartDrawingColorBlue, defaultLineWidth: 1},
	{value: ChartDrawingKindVerticalLine, label: "垂直線", minimumAnchorCount: 1, maximumAnchorCount: 1, defaultColor: ChartDrawingColorBlue, defaultLineWidth: 1},
	{value: ChartDrawingKindFibonacciRetracement, label: "斐波那契回撤", minimumAnchorCount: 2, maximumAnchorCount: 2, defaultColor: ChartDrawingColorGray, defaultLineWidth: 1},
	{value: ChartDrawingKindRectangle, label: "矩形", minimumAnchorCount: 2, maximumAnchorCount: 2, defaultColor: ChartDrawingColorPurple, defaultLineWidth: 1},
	{value: ChartDrawingKindDateAndPriceRange, label: "日期與價格範圍", minimumAnchorCount: 2, maximumAnchorCount: 2, defaultColor: ChartDrawingColorBlue, defaultLineWidth: 1},
	// A brush stroke follows the hand, so its anchors are as many points as the stroke kept and the assistant, which pins to candles, cannot draw one.
	{value: ChartDrawingKindBrush, label: "奇異筆", minimumAnchorCount: 2, maximumAnchorCount: 200, drawnByHandOnly: true, defaultColor: ChartDrawingColorOrange, defaultLineWidth: 2},
}

type ChartDrawingKindDomain struct {
	entry chartDrawingKindEntry
}

func NewChartDrawingKindDomain(declared string) (ChartDrawingKindDomain, error) {
	for _, entry := range chartDrawingKinds {
		if string(entry.value) == declared {
			return ChartDrawingKindDomain{entry: entry}, nil
		}
	}

	spellings := make([]string, 0, len(chartDrawingKinds))
	for _, entry := range chartDrawingKinds {
		spellings = append(spellings, string(entry.value))
	}

	return ChartDrawingKindDomain{}, fmt.Errorf("不認得的繪圖種類「%s」，只能是 %s 其中之一",
		declared, strings.Join(spellings, "、"))
}

func (chartDrawingKindDomain ChartDrawingKindDomain) Value() ChartDrawingKindVo {
	return chartDrawingKindDomain.entry.value
}

// RequireAnchorCount names the kind in its own words so the refusal reads like the chart's toolbar.
func (chartDrawingKindDomain ChartDrawingKindDomain) RequireAnchorCount(givenCount int) error {
	entry := chartDrawingKindDomain.entry
	if givenCount >= entry.minimumAnchorCount && givenCount <= entry.maximumAnchorCount {
		return nil
	}

	if entry.minimumAnchorCount == entry.maximumAnchorCount {
		return fmt.Errorf("%s要 %d 個錨點，收到 %d 個", entry.label, entry.minimumAnchorCount, givenCount)
	}

	return fmt.Errorf("%s要 %d 到 %d 個錨點，收到 %d 個",
		entry.label, entry.minimumAnchorCount, entry.maximumAnchorCount, givenCount)
}

func (chartDrawingKindDomain ChartDrawingKindDomain) RequireAssistantDrawable() error {
	if chartDrawingKindDomain.entry.drawnByHandOnly {
		return fmt.Errorf("%s只能由使用者手畫，助手不能畫", chartDrawingKindDomain.entry.label)
	}

	return nil
}

func (chartDrawingKindDomain ChartDrawingKindDomain) DefaultColor() ChartDrawingColorVo {
	return chartDrawingKindDomain.entry.defaultColor
}

func (chartDrawingKindDomain ChartDrawingKindDomain) DefaultLineWidth() int {
	return chartDrawingKindDomain.entry.defaultLineWidth
}

// ChartDrawingPlaceDomain is one board's address: the owner, spot or contract, and an upper-cased symbol.
type ChartDrawingPlaceDomain struct {
	ownerID uint
	market  market.TradableMarketVo
	symbol  string
}

func NewChartDrawingPlaceDomain(placeDto ChartDrawingBoardPlaceDto) (ChartDrawingPlaceDomain, error) {
	tradableMarket := market.TradableMarketVo(placeDto.Market)
	if tradableMarket != market.TradableMarketSpot && tradableMarket != market.TradableMarketContract {
		return ChartDrawingPlaceDomain{}, fmt.Errorf(
			"%w: 市場只能是現貨（spot）或合約（contract），收到的是「%s」", ErrChartDrawingValidation, placeDto.Market)
	}

	tradingSymbol, symbolError := market.NewTradingSymbolDomain(placeDto.Symbol)
	if symbolError != nil {
		return ChartDrawingPlaceDomain{}, fmt.Errorf("%w: %w", ErrChartDrawingValidation, symbolError)
	}

	return ChartDrawingPlaceDomain{ownerID: placeDto.OwnerID, market: tradableMarket, symbol: tradingSymbol.Value()}, nil
}

func (chartDrawingPlaceDomain ChartDrawingPlaceDomain) OwnerID() uint {
	return chartDrawingPlaceDomain.ownerID
}

func (chartDrawingPlaceDomain ChartDrawingPlaceDomain) Market() string {
	return string(chartDrawingPlaceDomain.market)
}

func (chartDrawingPlaceDomain ChartDrawingPlaceDomain) Symbol() string {
	return chartDrawingPlaceDomain.symbol
}

func (chartDrawingPlaceDomain ChartDrawingPlaceDomain) IsContract() bool {
	return chartDrawingPlaceDomain.market == market.TradableMarketContract
}

const (
	chartDrawingMinimumLineWidth = 1
	chartDrawingMaximumLineWidth = 4
)

var chartDrawingColors = []ChartDrawingColorVo{
	ChartDrawingColorRed, ChartDrawingColorOrange, ChartDrawingColorYellow, ChartDrawingColorGreen,
	ChartDrawingColorTeal, ChartDrawingColorCyan, ChartDrawingColorBlue, ChartDrawingColorIndigo,
	ChartDrawingColorPurple, ChartDrawingColorPink, ChartDrawingColorGray, ChartDrawingColorSilver,
}

var chartDrawingLineStyles = []ChartDrawingLineStyleVo{
	ChartDrawingLineStyleSolid, ChartDrawingLineStyleDashed, ChartDrawingLineStyleDotted,
}

// ChartDrawingStyleDomain is how a drawing looks; anything not given takes its kind's default, unlocked and shown.
type ChartDrawingStyleDomain struct {
	color     ChartDrawingColorVo
	lineWidth int
	lineStyle ChartDrawingLineStyleVo
	locked    bool
	visible   bool
}

func NewChartDrawingStyleDomain(
	kind ChartDrawingKindDomain, styleDto ChartDrawingStyleWriteDto,
) (ChartDrawingStyleDomain, error) {
	style := ChartDrawingStyleDomain{
		color:     kind.DefaultColor(),
		lineWidth: kind.DefaultLineWidth(),
		lineStyle: ChartDrawingLineStyleSolid,
		locked:    false,
		visible:   true,
	}

	if styleDto.Color != "" {
		style.color = ChartDrawingColorVo(styleDto.Color)
		if !slices.Contains(chartDrawingColors, style.color) {
			return ChartDrawingStyleDomain{}, fmt.Errorf(
				"線色只能是調色盤上的十二色之一（red、orange、yellow、green、teal、cyan、blue、indigo、purple、pink、gray、silver），收到的是「%s」",
				styleDto.Color)
		}
	}

	if styleDto.LineWidth != 0 {
		style.lineWidth = styleDto.LineWidth
		if style.lineWidth < chartDrawingMinimumLineWidth || style.lineWidth > chartDrawingMaximumLineWidth {
			return ChartDrawingStyleDomain{}, fmt.Errorf("線寬只能是 %d 到 %d，收到的是 %d",
				chartDrawingMinimumLineWidth, chartDrawingMaximumLineWidth, styleDto.LineWidth)
		}
	}

	if styleDto.LineStyle != "" {
		style.lineStyle = ChartDrawingLineStyleVo(styleDto.LineStyle)
		if !slices.Contains(chartDrawingLineStyles, style.lineStyle) {
			return ChartDrawingStyleDomain{}, errors.New("線型只能是實線（solid）、虛線（dashed）、點線（dotted）")
		}
	}

	if styleDto.Locked != nil {
		style.locked = *styleDto.Locked
	}
	if styleDto.Visible != nil {
		style.visible = *styleDto.Visible
	}

	return style, nil
}
