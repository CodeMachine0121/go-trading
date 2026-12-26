package chartdrawing

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the chart drawing feature needs of the rest of the program.
type Deps struct {
	Boards IChartDrawingBoardRepository
	// KCandles and ContractKCandles hold the candles an assistant's drawing is pinned to.
	KCandles         *kcandle.KCandleService
	ContractKCandles *contractkcandle.KCandleContractService
	Limits           ChartDrawingLimitsVo

	RequiresSignIn gin.HandlerFunc
	// RequiresWebSignIn lets only the person in the browser through, not a connector.
	RequiresWebSignIn gin.HandlerFunc
}

// Feature is what the chart drawing feature offers to the others: the assistant draws through it.
type Feature struct {
	Application *ChartDrawingApplication
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{Application: NewChartDrawingApplication(
		NewChartDrawingService(deps.Boards, deps.KCandles, deps.ContractKCandles, deps.Limits))}

	chartDrawingHandler := NewChartDrawingHandler(feature.Application)
	router.GET("/users/me/chart-drawings/:market/:symbol", deps.RequiresSignIn, chartDrawingHandler.GetBoard)
	// Saving the whole board can erase hand drawings, so only the person in the browser may; connectors reach only the assistant's own drawings.
	router.PUT("/users/me/chart-drawings/:market/:symbol", deps.RequiresWebSignIn, chartDrawingHandler.ReplaceBoard)
	router.POST("/users/me/chart-drawings/:market/:symbol/assistant-drawings", deps.RequiresSignIn,
		chartDrawingHandler.AddAssistantDrawings)
	router.DELETE("/users/me/chart-drawings/:market/:symbol/assistant-drawings", deps.RequiresSignIn,
		chartDrawingHandler.RemoveAssistantDrawings)

	return feature
}

type ChartDrawingAnchorRequest struct {
	OpenTime time.Time                           `json:"openTime"`
	Price    submitteddecimal.SubmittedDecimalVo `json:"price"`
}

// ChartDrawingRequest ignores any source sent along: who drew a drawing is recorded by the system, never by the saved board.
type ChartDrawingRequest struct {
	ID        uint                        `json:"id"`
	Kind      string                      `json:"kind"`
	Anchors   []ChartDrawingAnchorRequest `json:"anchors"`
	Color     string                      `json:"color"`
	LineWidth int                         `json:"lineWidth"`
	LineStyle string                      `json:"lineStyle"`
	Locked    *bool                       `json:"locked"`
	Visible   *bool                       `json:"visible"`
}

// ChartDrawingBoardRequest requires the revision it was based on; a pointer tells a missing one from zero, the revision of a board never saved.
type ChartDrawingBoardRequest struct {
	Revision *int64                `json:"revision" binding:"required"`
	Drawings []ChartDrawingRequest `json:"drawings"`
}

func (boardRequest ChartDrawingBoardRequest) ToReplaceDto(placeDto ChartDrawingBoardPlaceDto) ChartDrawingBoardReplaceDto {
	writeDtos := make([]ChartDrawingWriteDto, 0, len(boardRequest.Drawings))
	for _, drawingRequest := range boardRequest.Drawings {
		anchorDtos := make([]ChartDrawingAnchorDto, 0, len(drawingRequest.Anchors))
		for _, anchorRequest := range drawingRequest.Anchors {
			anchorDtos = append(anchorDtos, ChartDrawingAnchorDto{
				OpenTime: anchorRequest.OpenTime, Price: anchorRequest.Price.ToDecimal(),
			})
		}

		writeDtos = append(writeDtos, ChartDrawingWriteDto{
			ID:      drawingRequest.ID,
			Kind:    drawingRequest.Kind,
			Anchors: anchorDtos,
			Style: ChartDrawingStyleWriteDto{
				Color:     drawingRequest.Color,
				LineWidth: drawingRequest.LineWidth,
				LineStyle: drawingRequest.LineStyle,
				Locked:    drawingRequest.Locked,
				Visible:   drawingRequest.Visible,
			},
		})
	}

	return ChartDrawingBoardReplaceDto{Place: placeDto, Revision: *boardRequest.Revision, Drawings: writeDtos}
}

type AssistantChartDrawingAnchorRequest struct {
	OpenTime time.Time                                   `json:"openTime"`
	Price    submitteddecimal.OptionalSubmittedDecimalVo `json:"price"`
	SnapTo   string                                      `json:"snapTo"`
}

type AssistantChartDrawingRequest struct {
	Kind      string                               `json:"kind"`
	Anchors   []AssistantChartDrawingAnchorRequest `json:"anchors"`
	Color     string                               `json:"color"`
	LineWidth int                                  `json:"lineWidth"`
	LineStyle string                               `json:"lineStyle"`
}

// AssistantChartDrawingBatchRequest names no answer: drawings through this route come from a connector.
type AssistantChartDrawingBatchRequest struct {
	Interval string                         `json:"interval"`
	Drawings []AssistantChartDrawingRequest `json:"drawings"`
}

func (batchRequest AssistantChartDrawingBatchRequest) ToBatchDto(
	placeDto ChartDrawingBoardPlaceDto,
) AssistantChartDrawingBatchDto {
	writeDtos := make([]AssistantChartDrawingWriteDto, 0, len(batchRequest.Drawings))
	for _, drawingRequest := range batchRequest.Drawings {
		anchorDtos := make([]AssistantChartDrawingAnchorWriteDto, 0, len(drawingRequest.Anchors))
		for _, anchorRequest := range drawingRequest.Anchors {
			anchorDtos = append(anchorDtos, AssistantChartDrawingAnchorWriteDto{
				OpenTime: anchorRequest.OpenTime, Price: anchorRequest.Price.ToNullDecimal(), SnapTo: anchorRequest.SnapTo,
			})
		}

		writeDtos = append(writeDtos, AssistantChartDrawingWriteDto{
			Kind:    drawingRequest.Kind,
			Anchors: anchorDtos,
			Style: ChartDrawingStyleWriteDto{
				Color: drawingRequest.Color, LineWidth: drawingRequest.LineWidth, LineStyle: drawingRequest.LineStyle,
			},
		})
	}

	return AssistantChartDrawingBatchDto{
		Place: placeDto, Interval: batchRequest.Interval, Drawings: writeDtos,
	}
}

type ChartDrawingHandler struct {
	chartDrawingApplication *ChartDrawingApplication
}

func NewChartDrawingHandler(chartDrawingApplication *ChartDrawingApplication) *ChartDrawingHandler {
	return &ChartDrawingHandler{chartDrawingApplication: chartDrawingApplication}
}

func (chartDrawingHandler *ChartDrawingHandler) GetBoard(ginContext *gin.Context) {
	boardDto, err := chartDrawingHandler.chartDrawingApplication.GetBoard(
		ginContext.Request.Context(), chartDrawingHandler.placeOf(ginContext))
	if err != nil {
		chartDrawingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, boardDto)
}

func (chartDrawingHandler *ChartDrawingHandler) ReplaceBoard(ginContext *gin.Context) {
	var boardRequest ChartDrawingBoardRequest
	if bindError := ginContext.ShouldBindJSON(&boardRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": "要整份交回繪圖板，並以 revision 說出是根據第幾版改的（從沒存過給 0）：" + wiretypename.Keep(bindError, wiretypename.Models).Error(),
		})
		return
	}

	boardDto, err := chartDrawingHandler.chartDrawingApplication.ReplaceBoard(
		ginContext.Request.Context(), boardRequest.ToReplaceDto(chartDrawingHandler.placeOf(ginContext)))
	if err != nil {
		chartDrawingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, boardDto)
}

func (chartDrawingHandler *ChartDrawingHandler) AddAssistantDrawings(ginContext *gin.Context) {
	var batchRequest AssistantChartDrawingBatchRequest
	if bindError := ginContext.ShouldBindJSON(&batchRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	additionDto, err := chartDrawingHandler.chartDrawingApplication.AddAssistantDrawings(
		ginContext.Request.Context(), batchRequest.ToBatchDto(chartDrawingHandler.placeOf(ginContext)))
	if err != nil {
		chartDrawingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, additionDto)
}

// RemoveAssistantDrawings removes every assistant drawing when ids is absent or empty.
func (chartDrawingHandler *ChartDrawingHandler) RemoveAssistantDrawings(ginContext *gin.Context) {
	drawingIDs := make([]uint, 0)
	for _, token := range strings.Split(ginContext.Query("ids"), ",") {
		trimmedToken := strings.TrimSpace(token)
		if trimmedToken == "" {
			continue
		}

		drawingID, parseError := strconv.ParseUint(trimmedToken, 10, strconv.IntSize)
		if parseError != nil || drawingID == 0 || drawingID > math.MaxInt64 {
			ginContext.JSON(http.StatusBadRequest, gin.H{"message": "ids 必須是以逗號分隔的正整數繪圖編號"})
			return
		}
		drawingIDs = append(drawingIDs, uint(drawingID))
	}

	resultDto, err := chartDrawingHandler.chartDrawingApplication.RemoveAssistantDrawings(
		ginContext.Request.Context(), AssistantChartDrawingRemovalDto{
			Place: chartDrawingHandler.placeOf(ginContext), DrawingIDs: drawingIDs,
		})
	if err != nil {
		chartDrawingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, resultDto)
}

func (chartDrawingHandler *ChartDrawingHandler) placeOf(ginContext *gin.Context) ChartDrawingBoardPlaceDto {
	return ChartDrawingBoardPlaceDto{
		OwnerID: user.CurrentUserID(ginContext),
		Market:  ginContext.Param("market"),
		Symbol:  ginContext.Param("symbol"),
	}
}

func (chartDrawingHandler *ChartDrawingHandler) respondWithError(ginContext *gin.Context, err error) {
	if revisionConflictError, isRevisionConflict := errors.AsType[ChartDrawingBoardRevisionConflictError](err); isRevisionConflict {
		ginContext.JSON(http.StatusConflict, gin.H{
			"message": revisionConflictError.Error(), "board": revisionConflictError.CurrentBoard,
		})
		return
	}
	if errors.Is(err, ErrChartDrawingValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrChartDrawingNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrChartDrawingHandDrawn) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
