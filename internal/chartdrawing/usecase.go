package chartdrawing

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// assistantBoardWriteAttempts bounds the rereads when the person saves the same board while the assistant writes it.
const assistantBoardWriteAttempts = 3

// ChartDrawingService keeps each person's chart drawing boards and gives the assistant a pen that only reaches its own drawings.
type ChartDrawingService struct {
	chartDrawingBoardRepository IChartDrawingBoardRepository
	kCandleService              *kcandle.KCandleService
	kCandleContractService      *contractkcandle.KCandleContractService
	limits                      ChartDrawingLimitsVo
}

func NewChartDrawingService(
	chartDrawingBoardRepository IChartDrawingBoardRepository,
	kCandleService *kcandle.KCandleService,
	kCandleContractService *contractkcandle.KCandleContractService,
	limits ChartDrawingLimitsVo,
) *ChartDrawingService {
	return &ChartDrawingService{
		chartDrawingBoardRepository: chartDrawingBoardRepository,
		kCandleService:              kCandleService,
		kCandleContractService:      kCandleContractService,
		limits:                      limits,
	}
}

// GetBoard answers an empty board at revision zero for a place never drawn on.
func (chartDrawingService *ChartDrawingService) GetBoard(
	executionContext context.Context, placeDto ChartDrawingBoardPlaceDto,
) (ChartDrawingBoardDto, error) {
	place, placeError := NewChartDrawingPlaceDomain(placeDto)
	if placeError != nil {
		return ChartDrawingBoardDto{}, placeError
	}

	board, loadError := chartDrawingService.loadBoard(executionContext, place)
	if loadError != nil {
		return ChartDrawingBoardDto{}, loadError
	}

	return board.ToDto(), nil
}

// ReplaceBoard never compares hand drawings with candles; a board changed since the given revision is refused with the board as it is now.
func (chartDrawingService *ChartDrawingService) ReplaceBoard(
	executionContext context.Context, replaceDto ChartDrawingBoardReplaceDto,
) (ChartDrawingBoardDto, error) {
	place, placeError := NewChartDrawingPlaceDomain(replaceDto.Place)
	if placeError != nil {
		return ChartDrawingBoardDto{}, placeError
	}

	board, loadError := chartDrawingService.loadBoard(executionContext, place)
	if loadError != nil {
		return ChartDrawingBoardDto{}, loadError
	}

	replacedBoard, replaceError := board.Replace(replaceDto.Revision, replaceDto.Drawings)
	if replaceError != nil {
		return ChartDrawingBoardDto{}, replaceError
	}

	if _, saveError := chartDrawingService.chartDrawingBoardRepository.Save(
		executionContext, replacedBoard.ToEntity(), board.Revision()); saveError != nil {
		return ChartDrawingBoardDto{}, chartDrawingService.revisionConflictOr(executionContext, place, saveError)
	}

	return replacedBoard.ToDto(), nil
}

// AddAssistantDrawings reads each anchor's candle once, outside the rereads, since the market does not change when the board does.
func (chartDrawingService *ChartDrawingService) AddAssistantDrawings(
	executionContext context.Context, batchDto AssistantChartDrawingBatchDto,
) (AssistantChartDrawingAdditionDto, error) {
	batch, batchError := NewAssistantChartDrawingBatchDomain(batchDto, chartDrawingService.limits)
	if batchError != nil {
		return AssistantChartDrawingAdditionDto{}, batchError
	}

	anchorCandles := make([]ChartDrawingAnchorCandleDto, 0)
	for _, seriesQueryDto := range batch.AnchorCandleQueries() {
		if batch.Place().IsContract() {
			seriesDto, seriesError := chartDrawingService.kCandleContractService.GetKCandleContractSeries(
				executionContext, seriesQueryDto)
			if seriesError != nil {
				return AssistantChartDrawingAdditionDto{}, seriesError
			}
			for _, kCandleContractDto := range seriesDto.KCandles {
				// The traded prices, the line the contract chart draws.
				anchorCandles = append(anchorCandles, ChartDrawingAnchorCandleDto{
					OpenTime: kCandleContractDto.OpenTime, Open: kCandleContractDto.Open, High: kCandleContractDto.High, Low: kCandleContractDto.Low, Close: kCandleContractDto.Close,
				})
			}
			continue
		}

		seriesDto, seriesError := chartDrawingService.kCandleService.GetKCandleSeries(executionContext, seriesQueryDto)
		if seriesError != nil {
			return AssistantChartDrawingAdditionDto{}, seriesError
		}
		for _, kCandleDto := range seriesDto.KCandles {
			anchorCandles = append(anchorCandles, ChartDrawingAnchorCandleDto{
				OpenTime: kCandleDto.OpenTime, Open: kCandleDto.Open, High: kCandleDto.High, Low: kCandleDto.Low, Close: kCandleDto.Close,
			})
		}
	}

	drawings, drawingsError := batch.ToDrawings(anchorCandles)
	if drawingsError != nil {
		return AssistantChartDrawingAdditionDto{}, drawingsError
	}

	additionDto := AssistantChartDrawingAdditionDto{}
	writeError := chartDrawingService.rewriteBoardForAssistant(executionContext, batch.Place(),
		func(board ChartDrawingBoardDomain) (ChartDrawingBoardDomain, bool, error) {
			appendedBoard, addedDrawings, appendError := board.AppendAssistantDrawings(drawings)
			if appendError != nil {
				return ChartDrawingBoardDomain{}, false, appendError
			}

			additionDto = AssistantChartDrawingAdditionDto{
				Revision: appendedBoard.Revision(), AddedDrawings: addedDrawings,
			}

			return appendedBoard, true, nil
		})
	if writeError != nil {
		return AssistantChartDrawingAdditionDto{}, writeError
	}

	return additionDto, nil
}

// RemoveAssistantDrawings writes nothing when there was nothing of the assistant's to remove.
func (chartDrawingService *ChartDrawingService) RemoveAssistantDrawings(
	executionContext context.Context, removalDto AssistantChartDrawingRemovalDto,
) (AssistantChartDrawingRemovalResultDto, error) {
	place, placeError := NewChartDrawingPlaceDomain(removalDto.Place)
	if placeError != nil {
		return AssistantChartDrawingRemovalResultDto{}, placeError
	}

	resultDto := AssistantChartDrawingRemovalResultDto{}
	writeError := chartDrawingService.rewriteBoardForAssistant(executionContext, place,
		func(board ChartDrawingBoardDomain) (ChartDrawingBoardDomain, bool, error) {
			remainingBoard, removedDrawingIDs, removeError := board.RemoveAssistantDrawings(removalDto.DrawingIDs)
			if removeError != nil {
				return ChartDrawingBoardDomain{}, false, removeError
			}

			resultDto = AssistantChartDrawingRemovalResultDto{
				Revision:          remainingBoard.Revision(),
				RemovedCount:      len(removedDrawingIDs),
				RemovedDrawingIDs: removedDrawingIDs,
			}

			return remainingBoard, len(removedDrawingIDs) > 0, nil
		})
	if writeError != nil {
		return AssistantChartDrawingRemovalResultDto{}, writeError
	}

	return resultDto, nil
}

func (chartDrawingService *ChartDrawingService) loadBoard(
	executionContext context.Context, place ChartDrawingPlaceDomain,
) (ChartDrawingBoardDomain, error) {
	storedBoard, _, findError := chartDrawingService.chartDrawingBoardRepository.FindOne(
		executionContext, place.OwnerID(), place.Market(), place.Symbol())
	if findError != nil {
		return ChartDrawingBoardDomain{}, findError
	}

	return NewChartDrawingBoardDomain(place, storedBoard, chartDrawingService.limits), nil
}

// rewriteBoardForAssistant rereads and reapplies the assistant's relative change when someone wrote the board in between.
func (chartDrawingService *ChartDrawingService) rewriteBoardForAssistant(
	executionContext context.Context,
	place ChartDrawingPlaceDomain,
	change func(board ChartDrawingBoardDomain) (ChartDrawingBoardDomain, bool, error),
) error {
	for attempt := 1; ; attempt++ {
		board, loadError := chartDrawingService.loadBoard(executionContext, place)
		if loadError != nil {
			return loadError
		}

		changedBoard, needsSaving, changeError := change(board)
		if changeError != nil || !needsSaving {
			return changeError
		}

		_, saveError := chartDrawingService.chartDrawingBoardRepository.Save(
			executionContext, changedBoard.ToEntity(), board.Revision())
		if !errors.Is(saveError, ErrChartDrawingBoardRevisionConflict) || attempt == assistantBoardWriteAttempts {
			if saveError != nil {
				return chartDrawingService.revisionConflictOr(executionContext, place, saveError)
			}

			return nil
		}
	}
}

// revisionConflictOr rereads the board for a revision conflict so the caller sees what it is now; other failures pass through.
func (chartDrawingService *ChartDrawingService) revisionConflictOr(
	executionContext context.Context, place ChartDrawingPlaceDomain, saveError error,
) error {
	if !errors.Is(saveError, ErrChartDrawingBoardRevisionConflict) {
		return saveError
	}

	currentBoard, loadError := chartDrawingService.loadBoard(executionContext, place)
	if loadError != nil {
		return loadError
	}

	return ChartDrawingBoardRevisionConflictError{CurrentBoard: currentBoard.ToDto()}
}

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
