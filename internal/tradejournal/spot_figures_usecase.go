package tradejournal

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// SpotTradeFiguresUseCase puts what the market said beside spot trades and works out what each came to.
type SpotTradeFiguresUseCase struct {
	kCandleRepository       kcandle.IKCandleRepository
	followedStrategyUseCase *FollowedStrategyUseCase
	now                     func() time.Time
}

func NewSpotTradeFiguresUseCase(
	kCandleRepository kcandle.IKCandleRepository, followedStrategyUseCase *FollowedStrategyUseCase, now func() time.Time,
) *SpotTradeFiguresUseCase {
	return &SpotTradeFiguresUseCase{
		kCandleRepository: kCandleRepository, followedStrategyUseCase: followedStrategyUseCase, now: now,
	}
}

// DetailOf reads everything one trade's outcome can use; a failed read only leaves its own figure unavailable.
func (figuresUseCase *SpotTradeFiguresUseCase) DetailOf(
	executionContext context.Context, record SpotTradeRecord,
) SpotTradeRecordDto {
	recordDomain := record.ToDomain()
	facts := figuresUseCase.latestPricesOf(executionContext, []SpotTradeRecord{record})[record.Symbol]

	extremes, extremesError := figuresUseCase.kCandleRepository.FindPriceExtremesInRange(
		executionContext, record.Symbol, recordDomain.Ledger().FirstEntryAt().Truncate(time.Minute),
		recordDomain.HoldingEnd(figuresUseCase.now))
	facts.ExtremesRequested = true
	if extremesError == nil {
		facts.PriceExtremes = extremes
	}

	recordDto := recordDomain.ToDto()
	recordDto.Outcome = NewSpotTradeOutcomeDomain(recordDomain, facts).Outcome()

	recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = figuresUseCase.followedStrategyUseCase.NamesOf(
		executionContext, record.OwnerID, []*uint{record.TradingStrategyID}).Describe(record.TradingStrategyID)

	return recordDto
}

// SummariesOf leaves out the excursion, which only the detail reads.
func (figuresUseCase *SpotTradeFiguresUseCase) SummariesOf(
	executionContext context.Context, records []SpotTradeRecord, tradingStrategyNames tradingstrategy.TradingStrategyNamesDomain,
) []SpotTradeRecordDto {
	latestPrices := figuresUseCase.latestPricesOf(executionContext, records)

	summaries := make([]SpotTradeRecordDto, 0, len(records))
	for _, record := range records {
		recordDomain := record.ToDomain()
		recordDto := recordDomain.ToDto()
		recordDto.Outcome = NewSpotTradeOutcomeDomain(recordDomain, latestPrices[record.Symbol]).Outcome()

		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingStrategyNames.Describe(record.TradingStrategyID)

		summaries = append(summaries, recordDto)
	}

	return summaries
}

// latestPricesOf reads every held symbol's latest price in one call; a failed read leaves each held symbol without one, never at zero.
func (figuresUseCase *SpotTradeFiguresUseCase) latestPricesOf(
	executionContext context.Context, records []SpotTradeRecord,
) map[string]TradePriceFactsVo {
	factsBySymbol := map[string]TradePriceFactsVo{}
	heldSymbols := []string{}
	for _, record := range records {
		if _, isHeld := factsBySymbol[record.Symbol]; isHeld || record.Status != string(TradeStatusOpen) {
			continue
		}
		factsBySymbol[record.Symbol] = TradePriceFactsVo{}
		heldSymbols = append(heldSymbols, record.Symbol)
	}
	if len(heldSymbols) == 0 {
		return factsBySymbol
	}

	latestCandles, latestError := figuresUseCase.kCandleRepository.ListLatestBySymbols(executionContext, heldSymbols)
	if latestError != nil {
		return factsBySymbol
	}
	for _, latestCandle := range latestCandles {
		factsBySymbol[latestCandle.Symbol] = TradePriceFactsVo{LatestPrice: latestCandle.Close, HasLatestPrice: true}
	}

	return factsBySymbol
}
