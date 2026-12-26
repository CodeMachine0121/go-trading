package chartdrawing

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type ChartDrawingController struct {
	chartDrawingApplication *ChartDrawingApplication
}

func NewChartDrawingController(chartDrawingApplication *ChartDrawingApplication) *ChartDrawingController {
	return &ChartDrawingController{chartDrawingApplication: chartDrawingApplication}
}

func (chartDrawingController *ChartDrawingController) GetBoard(ginContext *gin.Context) {
	boardDto, err := chartDrawingController.chartDrawingApplication.GetBoard(
		ginContext.Request.Context(), chartDrawingController.placeOf(ginContext))
	if err != nil {
		chartDrawingController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, boardDto)
}

func (chartDrawingController *ChartDrawingController) ReplaceBoard(ginContext *gin.Context) {
	var boardRequest ChartDrawingBoardRequest
	if bindError := ginContext.ShouldBindJSON(&boardRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": "要整份交回繪圖板，並以 revision 說出是根據第幾版改的（從沒存過給 0）：" + wiretypename.Keep(bindError, wiretypename.Models).Error(),
		})
		return
	}

	boardDto, err := chartDrawingController.chartDrawingApplication.ReplaceBoard(
		ginContext.Request.Context(), boardRequest.ToReplaceDto(chartDrawingController.placeOf(ginContext)))
	if err != nil {
		chartDrawingController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, boardDto)
}

func (chartDrawingController *ChartDrawingController) AddAssistantDrawings(ginContext *gin.Context) {
	var batchRequest AssistantChartDrawingBatchRequest
	if bindError := ginContext.ShouldBindJSON(&batchRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	additionDto, err := chartDrawingController.chartDrawingApplication.AddAssistantDrawings(
		ginContext.Request.Context(), batchRequest.ToBatchDto(chartDrawingController.placeOf(ginContext)))
	if err != nil {
		chartDrawingController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, additionDto)
}

// RemoveAssistantDrawings removes every assistant drawing when ids is absent or empty.
func (chartDrawingController *ChartDrawingController) RemoveAssistantDrawings(ginContext *gin.Context) {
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

	resultDto, err := chartDrawingController.chartDrawingApplication.RemoveAssistantDrawings(
		ginContext.Request.Context(), AssistantChartDrawingRemovalDto{
			Place: chartDrawingController.placeOf(ginContext), DrawingIDs: drawingIDs,
		})
	if err != nil {
		chartDrawingController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, resultDto)
}

func (chartDrawingController *ChartDrawingController) placeOf(ginContext *gin.Context) ChartDrawingBoardPlaceDto {
	return ChartDrawingBoardPlaceDto{
		OwnerID: user.CurrentUserID(ginContext),
		Market:  ginContext.Param("market"),
		Symbol:  ginContext.Param("symbol"),
	}
}

func (chartDrawingController *ChartDrawingController) respondWithError(ginContext *gin.Context, err error) {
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
