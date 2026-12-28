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

// ChartDrawingBoardRevisionConflictError carries the board as it is now, so the caller can reread and reapply without
// another request.
type ChartDrawingBoardRevisionConflictError struct {
	CurrentBoard ChartDrawingBoardDto
}

func (c ChartDrawingBoardRevisionConflictError) Error() string {
	return fmt.Sprintf("%s: 繪圖板在你讀取之後已經變了（現在是第 %d 版），請重新讀取後再存",
		ErrChartDrawingBoardRevisionConflict, c.CurrentBoard.Revision)
}

func (c ChartDrawingBoardRevisionConflictError) Unwrap() error {
	return ErrChartDrawingBoardRevisionConflict
}

// ChartDrawingBoardDomain is one person's drawings on one market and symbol; it alone decides who may change which
// drawing.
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

func (c ChartDrawingBoardDomain) Revision() int64 {
	return c.revision
}

// Replace takes the whole board the person saved; a drawing keeping a known number keeps who drew it, and every other
// one is newly hand drawn.
func (c ChartDrawingBoardDomain) Replace(
	basedOnRevision int64, writeDtos []ChartDrawingWriteDto,
) (ChartDrawingBoardDomain, error) {
	if basedOnRevision != c.revision {
		return ChartDrawingBoardDomain{}, ChartDrawingBoardRevisionConflictError{
			CurrentBoard: c.ToDto(),
		}
	}

	if len(writeDtos) > c.limits.BoardCapacity {
		return ChartDrawingBoardDomain{}, fmt.Errorf("%w: 一份繪圖板最多 %d 個繪圖，收到 %d 個",
			ErrChartDrawingValidation, c.limits.BoardCapacity, len(writeDtos))
	}

	provenanceByID := make(map[uint]ChartDrawingProvenanceVo, len(c.drawings))
	for _, storedDrawing := range c.drawings {
		provenanceByID[storedDrawing.ID] = ChartDrawingProvenanceVo{
			Source:                  ChartDrawingSourceVo(storedDrawing.Source),
			AssistantConversationID: storedDrawing.AssistantConversationID,
			AssistantTurnID:         storedDrawing.AssistantTurnID,
		}
	}

	replaced := c
	replaced.drawings = make([]ChartDrawingDto, 0, len(writeDtos))
	for position, writeDto := range writeDtos {
		provenance, keepsKnownDrawing := provenanceByID[writeDto.ID]
		if !keepsKnownDrawing {
			provenance = ChartDrawingProvenanceVo{Source: ChartDrawingSourceManual}
		}

		drawing, err := NewChartDrawingDomain(writeDto.Kind, writeDto.Anchors, writeDto.Style, provenance)
		if err != nil {
			return ChartDrawingBoardDomain{}, fmt.Errorf(
				"%w: 第 %d 個繪圖：%w", ErrChartDrawingValidation, position+1, err)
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
func (c ChartDrawingBoardDomain) AppendAssistantDrawings(
	drawings []ChartDrawingDomain,
) (ChartDrawingBoardDomain, []ChartDrawingDto, error) {
	freePlaces := c.limits.BoardCapacity - len(c.drawings)
	if len(drawings) > freePlaces {
		return ChartDrawingBoardDomain{}, nil, fmt.Errorf(
			"%w: 一份繪圖板最多 %d 個繪圖，這份只剩 %d 個空位，這一批有 %d 個",
			ErrChartDrawingValidation, c.limits.BoardCapacity, max(freePlaces, 0), len(drawings))
	}

	freeAnchors := c.limits.BoardAnchorCapacity - c.anchorCount()
	batchAnchorCount := 0
	for _, drawing := range drawings {
		batchAnchorCount += drawing.AnchorCount()
	}
	if batchAnchorCount > freeAnchors {
		return ChartDrawingBoardDomain{}, nil, fmt.Errorf(
			"%w: 一份繪圖板的繪圖最多共 %d 個錨點，這份只剩 %d 個錨點的空間，這一批有 %d 個",
			ErrChartDrawingValidation, c.limits.BoardAnchorCapacity, max(freeAnchors, 0), batchAnchorCount)
	}

	appended := c
	appended.drawings = slices.Clone(c.drawings)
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

// RemoveAssistantDrawings removes every assistant drawing when none are named; naming a hand drawing or an unknown one
// removes nothing. Nothing removed leaves the revision where it was.
func (c ChartDrawingBoardDomain) RemoveAssistantDrawings(
	drawingIDs []uint,
) (ChartDrawingBoardDomain, []uint, error) {
	drawingsByID := make(map[uint]ChartDrawingDto, len(c.drawings))
	for _, drawing := range c.drawings {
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

	remaining := c
	remaining.drawings = make([]ChartDrawingDto, 0, len(c.drawings))
	removedDrawingIDs := make([]uint, 0)
	for _, drawing := range c.drawings {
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

func (c ChartDrawingBoardDomain) anchorCount() int {
	anchorCount := 0
	for _, drawing := range c.drawings {
		anchorCount += len(drawing.Anchors)
	}

	return anchorCount
}

func (c ChartDrawingBoardDomain) ToDto() ChartDrawingBoardDto {
	return ChartDrawingBoardDto{
		Market:   c.place.Market(),
		Symbol:   c.place.Symbol(),
		Revision: c.revision,
		Drawings: slices.Clone(c.drawings),
	}
}

func (c ChartDrawingBoardDomain) ToEntity() ChartDrawingBoard {
	return ChartDrawingBoard{
		ID:            c.boardID,
		OwnerID:       c.place.OwnerID(),
		Market:        c.place.Market(),
		Symbol:        c.place.Symbol(),
		Revision:      c.revision,
		LastDrawingID: c.lastDrawingID,
		Drawings:      slices.Clone(c.drawings),
	}
}

// ChartDrawingDomain is one drawing that can be drawn: a known kind, the right number of anchors with positive prices,
// and a valid look.
type ChartDrawingDomain struct {
	kind       ChartDrawingKindDomain
	anchors    []ChartDrawingAnchorDto
	style      ChartDrawingStyleDomain
	provenance ChartDrawingProvenanceVo
}

// NewChartDrawingDomain checks the drawing alone; anchors are never compared with candles here, since a person draws
// wherever they mean to.
func NewChartDrawingDomain(
	kindValue string, anchorDtos []ChartDrawingAnchorDto, styleDto ChartDrawingStyleWriteDto,
	provenance ChartDrawingProvenanceVo,
) (ChartDrawingDomain, error) {
	kind, err := NewChartDrawingKindDomain(kindValue)
	if err != nil {
		return ChartDrawingDomain{}, err
	}

	if anchorCountError := kind.CheckAnchorCount(len(anchorDtos)); anchorCountError != nil {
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

	style, err := NewChartDrawingStyleDomain(kind, styleDto)
	if err != nil {
		return ChartDrawingDomain{}, err
	}

	return ChartDrawingDomain{kind: kind, anchors: anchors, style: style, provenance: provenance}, nil
}

func (c ChartDrawingDomain) AnchorCount() int {
	return len(c.anchors)
}

func (c ChartDrawingDomain) ToDto(id uint) ChartDrawingDto {
	return ChartDrawingDto{
		ID:                      id,
		Kind:                    string(c.kind.Value()),
		Anchors:                 c.anchors,
		Color:                   string(c.style.color),
		LineWidth:               c.style.lineWidth,
		LineStyle:               string(c.style.lineStyle),
		Locked:                  c.style.locked,
		Visible:                 c.style.visible,
		Source:                  string(c.provenance.Source),
		AssistantConversationID: c.provenance.AssistantConversationID,
		AssistantTurnID:         c.provenance.AssistantTurnID,
	}
}

// chartDrawingKindEntry keeps a kind's name, anchor counts, default look and who may draw it together; adding a kind is
// adding one entry.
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
	// A brush stroke follows the hand, so its anchors are as many points as the stroke kept and the assistant, which
	// pins to candles, cannot draw one.
	{value: ChartDrawingKindBrush, label: "奇異筆", minimumAnchorCount: 2, maximumAnchorCount: 200, drawnByHandOnly: true, defaultColor: ChartDrawingColorOrange, defaultLineWidth: 2},
}

// ChartDrawingKindDomain is what a kind of drawing allows: how many anchors, whether the assistant may draw it, and its
// default style.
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

func (c ChartDrawingKindDomain) Value() ChartDrawingKindVo {
	return c.entry.value
}

// CheckAnchorCount names the kind in its own words so the refusal reads like the chart's toolbar.
func (c ChartDrawingKindDomain) CheckAnchorCount(givenCount int) error {
	entry := c.entry
	if givenCount >= entry.minimumAnchorCount && givenCount <= entry.maximumAnchorCount {
		return nil
	}

	if entry.minimumAnchorCount == entry.maximumAnchorCount {
		return fmt.Errorf("%s要 %d 個錨點，收到 %d 個", entry.label, entry.minimumAnchorCount, givenCount)
	}

	return fmt.Errorf("%s要 %d 到 %d 個錨點，收到 %d 個",
		entry.label, entry.minimumAnchorCount, entry.maximumAnchorCount, givenCount)
}

func (c ChartDrawingKindDomain) CheckAssistantDrawable() error {
	if c.entry.drawnByHandOnly {
		return fmt.Errorf("%s只能由使用者手畫，助手不能畫", c.entry.label)
	}

	return nil
}

func (c ChartDrawingKindDomain) DefaultColor() ChartDrawingColorVo {
	return c.entry.defaultColor
}

func (c ChartDrawingKindDomain) DefaultLineWidth() int {
	return c.entry.defaultLineWidth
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

	tradingSymbol, err := market.NewTradingSymbolDomain(placeDto.Symbol)
	if err != nil {
		return ChartDrawingPlaceDomain{}, fmt.Errorf("%w: %w", ErrChartDrawingValidation, err)
	}

	return ChartDrawingPlaceDomain{ownerID: placeDto.OwnerID, market: tradableMarket, symbol: tradingSymbol.Value()}, nil
}

func (c ChartDrawingPlaceDomain) OwnerID() uint {
	return c.ownerID
}

func (c ChartDrawingPlaceDomain) Market() string {
	return string(c.market)
}

func (c ChartDrawingPlaceDomain) Symbol() string {
	return c.symbol
}

func (c ChartDrawingPlaceDomain) IsContract() bool {
	return c.market == market.TradableMarketContract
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
