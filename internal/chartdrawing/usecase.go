package chartdrawing

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// assistantBoardWriteAttempts bounds the rereads when the person saves the same board while the assistant writes it.
const assistantBoardWriteAttempts = 3

// ChartDrawingUseCase keeps each person's chart drawing boards and gives the assistant a pen that only reaches its own
// drawings.
type ChartDrawingUseCase struct {
	chartDrawingBoardRepository IChartDrawingBoardRepository
	kCandleUseCase              *kcandle.KCandleUseCase
	contractKCandleUseCase      *contractkcandle.ContractKCandleUseCase
	limits                      ChartDrawingLimitsVo
}

func NewChartDrawingUseCase(
	chartDrawingBoardRepository IChartDrawingBoardRepository,
	kCandleUseCase *kcandle.KCandleUseCase,
	contractKCandleUseCase *contractkcandle.ContractKCandleUseCase,
	limits ChartDrawingLimitsVo,
) *ChartDrawingUseCase {
	return &ChartDrawingUseCase{
		chartDrawingBoardRepository: chartDrawingBoardRepository,
		kCandleUseCase:              kCandleUseCase,
		contractKCandleUseCase:      contractKCandleUseCase,
		limits:                      limits,
	}
}

// GetBoard answers an empty board at revision zero for a place never drawn on.
func (u *ChartDrawingUseCase) GetBoard(
	ctx context.Context, placeDto ChartDrawingBoardPlaceDto,
) (ChartDrawingBoardDto, error) {
	place, err := NewChartDrawingPlaceDomain(placeDto)
	if err != nil {
		return ChartDrawingBoardDto{}, err
	}

	board, err := u.loadBoard(ctx, place)
	if err != nil {
		return ChartDrawingBoardDto{}, err
	}

	return board.ToDto(), nil
}

// ReplaceBoard never compares hand drawings with candles; a board changed since the given revision is refused with the
// board as it is now.
func (u *ChartDrawingUseCase) ReplaceBoard(
	ctx context.Context, replaceDto ChartDrawingBoardReplaceDto,
) (ChartDrawingBoardDto, error) {
	place, err := NewChartDrawingPlaceDomain(replaceDto.Place)
	if err != nil {
		return ChartDrawingBoardDto{}, err
	}

	board, err := u.loadBoard(ctx, place)
	if err != nil {
		return ChartDrawingBoardDto{}, err
	}

	replacedBoard, err := board.Replace(replaceDto.Revision, replaceDto.Drawings)
	if err != nil {
		return ChartDrawingBoardDto{}, err
	}

	if _, saveError := u.chartDrawingBoardRepository.Save(
		ctx, replacedBoard.ToEntity(), board.Revision()); saveError != nil {
		return ChartDrawingBoardDto{}, u.revisionConflictOr(ctx, place, saveError)
	}

	return replacedBoard.ToDto(), nil
}

// AddAssistantDrawings reads each anchor's candle once, outside the rereads, since the market does not change when the
// board does.
func (u *ChartDrawingUseCase) AddAssistantDrawings(
	ctx context.Context, batchDto AssistantChartDrawingBatchDto,
) (AssistantChartDrawingAdditionDto, error) {
	batch, err := NewAssistantChartDrawingBatchDomain(batchDto, u.limits)
	if err != nil {
		return AssistantChartDrawingAdditionDto{}, err
	}

	anchorCandles := make([]ChartDrawingAnchorCandleDto, 0)
	for _, seriesQueryDto := range batch.AnchorCandleQueries() {
		if batch.Place().IsContract() {
			seriesDto, seriesError := u.contractKCandleUseCase.GetSeries(
				ctx, seriesQueryDto)
			if seriesError != nil {
				return AssistantChartDrawingAdditionDto{}, seriesError
			}
			for _, contractKCandleDto := range seriesDto.KCandles {
				// The traded prices, the line the contract chart draws.
				anchorCandles = append(anchorCandles, ChartDrawingAnchorCandleDto{
					OpenTime: contractKCandleDto.OpenTime, Open: contractKCandleDto.Open, High: contractKCandleDto.High, Low: contractKCandleDto.Low, Close: contractKCandleDto.Close,
				})
			}
			continue
		}

		seriesDto, seriesError := u.kCandleUseCase.GetSeries(ctx, seriesQueryDto)
		if seriesError != nil {
			return AssistantChartDrawingAdditionDto{}, seriesError
		}
		for _, kCandleDto := range seriesDto.KCandles {
			anchorCandles = append(anchorCandles, ChartDrawingAnchorCandleDto{
				OpenTime: kCandleDto.OpenTime, Open: kCandleDto.Open, High: kCandleDto.High, Low: kCandleDto.Low, Close: kCandleDto.Close,
			})
		}
	}

	drawings, err := batch.ToDrawings(anchorCandles)
	if err != nil {
		return AssistantChartDrawingAdditionDto{}, err
	}

	additionDto := AssistantChartDrawingAdditionDto{}
	err = u.rewriteBoardForAssistant(ctx, batch.Place(),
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
	if err != nil {
		return AssistantChartDrawingAdditionDto{}, err
	}

	return additionDto, nil
}

// RemoveAssistantDrawings writes nothing when there was nothing of the assistant's to remove.
func (u *ChartDrawingUseCase) RemoveAssistantDrawings(
	ctx context.Context, removalDto AssistantChartDrawingRemovalDto,
) (AssistantChartDrawingRemovalResultDto, error) {
	place, err := NewChartDrawingPlaceDomain(removalDto.Place)
	if err != nil {
		return AssistantChartDrawingRemovalResultDto{}, err
	}

	resultDto := AssistantChartDrawingRemovalResultDto{}
	err = u.rewriteBoardForAssistant(ctx, place,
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
	if err != nil {
		return AssistantChartDrawingRemovalResultDto{}, err
	}

	return resultDto, nil
}

func (u *ChartDrawingUseCase) loadBoard(
	ctx context.Context, place ChartDrawingPlaceDomain,
) (ChartDrawingBoardDomain, error) {
	storedBoard, _, err := u.chartDrawingBoardRepository.FindByOwnerAndSymbol(
		ctx, place.OwnerID(), place.Market(), place.Symbol())
	if err != nil {
		return ChartDrawingBoardDomain{}, err
	}

	return NewChartDrawingBoardDomain(place, storedBoard, u.limits), nil
}

// rewriteBoardForAssistant rereads and reapplies the assistant's relative change when someone wrote the board in
// between.
func (u *ChartDrawingUseCase) rewriteBoardForAssistant(
	ctx context.Context,
	place ChartDrawingPlaceDomain,
	change func(board ChartDrawingBoardDomain) (ChartDrawingBoardDomain, bool, error),
) error {
	for attempt := 1; ; attempt++ {
		board, err := u.loadBoard(ctx, place)
		if err != nil {
			return err
		}

		changedBoard, needsSaving, err := change(board)
		if err != nil || !needsSaving {
			return err
		}

		_, err = u.chartDrawingBoardRepository.Save(
			ctx, changedBoard.ToEntity(), board.Revision())
		if !errors.Is(err, ErrChartDrawingBoardRevisionConflict) || attempt == assistantBoardWriteAttempts {
			if err != nil {
				return u.revisionConflictOr(ctx, place, err)
			}

			return nil
		}
	}
}

// revisionConflictOr rereads the board for a revision conflict so the caller sees what it is now; other failures pass
// through.
func (u *ChartDrawingUseCase) revisionConflictOr(
	ctx context.Context, place ChartDrawingPlaceDomain, err error,
) error {
	if !errors.Is(err, ErrChartDrawingBoardRevisionConflict) {
		return err
	}

	currentBoard, err := u.loadBoard(ctx, place)
	if err != nil {
		return err
	}

	return ChartDrawingBoardRevisionConflictError{CurrentBoard: currentBoard.ToDto()}
}
