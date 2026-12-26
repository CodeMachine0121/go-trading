package chartdrawing

import (
	"context"
)

type ChartDrawingApplication struct {
	chartDrawingService *ChartDrawingService
}

func NewChartDrawingApplication(chartDrawingService *ChartDrawingService) *ChartDrawingApplication {
	return &ChartDrawingApplication{chartDrawingService: chartDrawingService}
}

func (chartDrawingApplication *ChartDrawingApplication) GetBoard(
	executionContext context.Context, placeDto ChartDrawingBoardPlaceDto,
) (ChartDrawingBoardDto, error) {
	return chartDrawingApplication.chartDrawingService.GetBoard(executionContext, placeDto)
}

func (chartDrawingApplication *ChartDrawingApplication) ReplaceBoard(
	executionContext context.Context, replaceDto ChartDrawingBoardReplaceDto,
) (ChartDrawingBoardDto, error) {
	return chartDrawingApplication.chartDrawingService.ReplaceBoard(executionContext, replaceDto)
}

func (chartDrawingApplication *ChartDrawingApplication) AddAssistantDrawings(
	executionContext context.Context, batchDto AssistantChartDrawingBatchDto,
) (AssistantChartDrawingAdditionDto, error) {
	return chartDrawingApplication.chartDrawingService.AddAssistantDrawings(executionContext, batchDto)
}

func (chartDrawingApplication *ChartDrawingApplication) RemoveAssistantDrawings(
	executionContext context.Context, removalDto AssistantChartDrawingRemovalDto,
) (AssistantChartDrawingRemovalResultDto, error) {
	return chartDrawingApplication.chartDrawingService.RemoveAssistantDrawings(executionContext, removalDto)
}
