package tradejournal

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// spotTradeRulesWording names a spot trade's entries and exits as buys and sells.
var spotTradeRulesWording = TradeRulesWordingVo{
	NoMoreFills:     "不能再加買進或賣出",
	SubmittedFills:  "買賣",
	RecordedFills:   "買賣",
	ValidationError: ErrSpotTradeValidation,
	LockedError:     ErrSpotTradeLocked,
	Ledger: TradeLedgerWordingVo{
		Entry:           "買進",
		Exit:            "賣出",
		Holding:         "持有",
		Price:           "價格",
		ValidationError: ErrSpotTradeValidation,
	},
}

// SpotTradeRecordDomain is the only way a spot trade changes: bought first, sold later, never leveraged.
type SpotTradeRecordDomain struct {
	record SpotTradeRecord
}

// NewOpeningSpotTradeRecordDomain opens a trade from its first buy; a further fill that is refused refuses the whole trade.
func NewOpeningSpotTradeRecordDomain(
	openingDto SpotTradeOpeningDto, now time.Time,
) (SpotTradeRecordDomain, error) {
	writeDto, firstBuyFill := openingDto.Trade, openingDto.Fills[0]
	if writeDto.Leverage.Valid || strings.TrimSpace(writeDto.Direction) != "" {
		return SpotTradeRecordDomain{}, fmt.Errorf("%w: 現貨只有先買後賣，沒有槓桿", ErrSpotTradeValidation)
	}

	// The first fill can only be a buy, so a caller that leaves its kind out means exactly that.
	if strings.TrimSpace(firstBuyFill.Kind) == "" {
		firstBuyFill.Kind = string(SpotTradeFillKindBuy)
	}
	if firstBuyFill.Kind != string(SpotTradeFillKindBuy) {
		return SpotTradeRecordDomain{}, fmt.Errorf("%w: 現貨只有先買後賣，第一筆必須是買進", ErrSpotTradeValidation)
	}

	recordDomain := SpotTradeRecordDomain{
		record: SpotTradeRecord{
			OwnerID:           openingDto.OwnerID,
			Symbol:            openingDto.Symbol,
			Market:            string(NewSpotTradeMarketDomain(openingDto.Market).Market()),
			Status:            string(TradeStatusOpen),
			TradingStrategyID: writeDto.TradingStrategyID,
		},
	}
	if fillError := recordDomain.settle([]SpotTradeFill{firstBuyFill}, now); fillError != nil {
		return SpotTradeRecordDomain{}, fillError
	}

	if planError := recordDomain.AmendPlan(writeDto.Plan); planError != nil {
		return SpotTradeRecordDomain{}, planError
	}

	if tagError := recordDomain.AssignSetupTags(openingDto.SetupTags); tagError != nil {
		return SpotTradeRecordDomain{}, tagError
	}

	if furtherFills := openingDto.Fills[1:]; len(furtherFills) > 0 {
		if fillsError := recordDomain.AddFills(furtherFills, now); fillsError != nil {
			return SpotTradeRecordDomain{}, fillsError
		}
	}

	return recordDomain, nil
}

func (recordDomain SpotTradeRecordDomain) Ledger() TradeLedgerDomain {
	return recordDomain.fills().Ledger()
}

func (recordDomain SpotTradeRecordDomain) IsOpen() bool {
	return recordDomain.record.Status == string(TradeStatusOpen)
}

// WithSource copies the bot round's suggestion onto the trade, since the bot forgets old rounds.
// WithSource keeps a round only when it was about this very symbol, so its reference price never skews another trade's slippage.
func (recordDomain *SpotTradeRecordDomain) WithSource(round JournalLinkRoundDto) {
	if round.Symbol != recordDomain.record.Symbol {
		return
	}

	strategyBotID := round.StrategyBotID
	runNumber := round.RunNumber

	recordDomain.record.SourceStrategyBotID = &strategyBotID
	recordDomain.record.SourceStrategyBotName = round.StrategyBotName
	recordDomain.record.SourceRunNumber = &runNumber
	recordDomain.record.SourceReferencePrice = round.ReferencePrice
	recordDomain.record.SourceSuggestedStopLossPrice = round.SuggestedStopLossPrice
	recordDomain.record.SourceSuggestedTakeProfitPrice = round.SuggestedTakeProfitPrice
}

func (recordDomain *SpotTradeRecordDomain) AddFill(fill SpotTradeFill, now time.Time) error {
	if lockedError := recordDomain.rules().CheckNewFill(); lockedError != nil {
		return lockedError
	}

	return recordDomain.settle(recordDomain.fills().With(fill), now)
}

// AddFills adds every fill in order or none of them: the first rejection leaves the trade exactly as it was.
func (recordDomain *SpotTradeRecordDomain) AddFills(fills []SpotTradeFill, now time.Time) error {
	if countError := recordDomain.rules().CheckSubmittedFillCount(len(fills)); countError != nil {
		return countError
	}

	pending := *recordDomain
	for _, fill := range fills {
		if addError := pending.AddFill(fill, now); addError != nil {
			return addError
		}
	}
	*recordDomain = pending

	return nil
}

func (recordDomain *SpotTradeRecordDomain) AmendFill(fillID uint, fill SpotTradeFill, now time.Time) error {
	if lockedError := recordDomain.rules().CheckRecordedFillChange(); lockedError != nil {
		return lockedError
	}

	fill.ID = fillID
	fill.SpotTradeRecordID = recordDomain.record.ID
	amendedFills, findError := recordDomain.fills().Amended(fillID, fill)
	if findError != nil {
		return findError
	}

	return recordDomain.settle(amendedFills, now)
}

func (recordDomain *SpotTradeRecordDomain) RemoveFill(fillID uint, now time.Time) error {
	if lockedError := recordDomain.rules().CheckRecordedFillChange(); lockedError != nil {
		return lockedError
	}

	remainingFills, findError := recordDomain.fills().Without(fillID)
	if findError != nil {
		return findError
	}

	return recordDomain.settle(remainingFills, now)
}

// settle takes the fills only when they still make one trade, and closes it the moment nothing is held, dated by the last sell.
func (recordDomain *SpotTradeRecordDomain) settle(fills []SpotTradeFill, now time.Time) error {
	marketDomain := recordDomain.MarketDomain()
	for _, fill := range fills {
		if quantityError := marketDomain.RequireQuantity(fill.Quantity); quantityError != nil {
			return quantityError
		}
	}

	ledger := NewTradeFillsDomain(fills, spotTradeRulesWording).Ledger()
	if ledgerError := ledger.Validate(now); ledgerError != nil {
		return ledgerError
	}

	if planError := recordDomain.planFitsFirstBuy(
		recordDomain.record.PlannedStopLossPrice, recordDomain.record.PlannedTakeProfitPrice,
		ledger.FirstEntryPrice()); planError != nil {
		return planError
	}

	recordDomain.record.Fills = fills
	recordDomain.record.OpenedAt = ledger.FirstEntryAt()

	if ledger.IsFlat() {
		closedAt := ledger.LastFillAt()
		recordDomain.record.Status = string(TradeStatusClosed)
		recordDomain.record.ClosedAt = &closedAt
	}

	return nil
}

func (recordDomain *SpotTradeRecordDomain) AmendPlan(planDto TradePlanWriteDto) error {
	if ruleError := recordDomain.rules().CheckPlan(planDto); ruleError != nil {
		return ruleError
	}

	if planError := recordDomain.planFitsFirstBuy(
		planDto.PlannedStopLossPrice, planDto.PlannedTakeProfitPrice,
		recordDomain.Ledger().FirstEntryPrice()); planError != nil {
		return planError
	}

	recordDomain.record.PlannedStopLossPrice = planDto.PlannedStopLossPrice
	recordDomain.record.PlannedTakeProfitPrice = planDto.PlannedTakeProfitPrice
	recordDomain.record.EntryReason = strings.TrimSpace(planDto.EntryReason)
	recordDomain.record.Confidence = planDto.Confidence

	return nil
}

// planFitsFirstBuy keeps the stop below and the target above the first buy.
func (recordDomain SpotTradeRecordDomain) planFitsFirstBuy(
	plannedStopLossPrice decimal.NullDecimal, plannedTakeProfitPrice decimal.NullDecimal, firstBuyPrice decimal.Decimal,
) error {
	if plannedStopLossPrice.Valid {
		if plannedStopLossPrice.Decimal.IsNegative() {
			return fmt.Errorf("%w: 計畫止損不得為負", ErrSpotTradeValidation)
		}
		if !plannedStopLossPrice.Decimal.LessThan(firstBuyPrice) {
			return fmt.Errorf("%w: 止損必須低於買進價", ErrSpotTradeValidation)
		}
	}

	if plannedTakeProfitPrice.Valid && !plannedTakeProfitPrice.Decimal.GreaterThan(firstBuyPrice) {
		return fmt.Errorf("%w: 止盈必須高於買進價", ErrSpotTradeValidation)
	}

	return nil
}

func (recordDomain *SpotTradeRecordDomain) AddNote(content string, now time.Time) error {
	note, blankError := recordDomain.rules().NoteOf(content, now)
	if blankError != nil {
		return blankError
	}

	recordDomain.record.Notes = append(recordDomain.record.Notes, SpotTradeNote{
		SpotTradeRecordID: recordDomain.record.ID,
		Content:           note.Content,
		CreatedAt:         note.CreatedAt,
	})

	return nil
}

func (recordDomain *SpotTradeRecordDomain) WriteReview(
	reviewDto TradeReviewWriteDto, mistakeTags []TradeTag, now time.Time,
) error {
	if ruleError := recordDomain.rules().CheckReview(reviewDto); ruleError != nil {
		return ruleError
	}

	if tagError := recordDomain.replaceTagsOfKind(TradeTagKindMistake, mistakeTags); tagError != nil {
		return tagError
	}

	executionScore := reviewDto.ExecutionScore
	reviewedAt := now.UTC()

	recordDomain.record.ReviewWentWell = strings.TrimSpace(reviewDto.WentWell)
	recordDomain.record.ReviewWentWrong = strings.TrimSpace(reviewDto.WentWrong)
	recordDomain.record.ReviewNextTime = strings.TrimSpace(reviewDto.NextTime)
	recordDomain.record.ExecutionScore = &executionScore
	recordDomain.record.ReviewedAt = &reviewedAt
	recordDomain.record.Status = string(TradeStatusReviewed)

	return nil
}

func (recordDomain *SpotTradeRecordDomain) AssignSetupTags(setupTags []TradeTag) error {
	return recordDomain.replaceTagsOfKind(TradeTagKindSetup, setupTags)
}

func (recordDomain *SpotTradeRecordDomain) replaceTagsOfKind(kind TradeTagKindVo, tags []TradeTag) error {
	replacedTags, kindError := NewTradeTagsDomain(recordDomain.record.Tags).WithKind(kind, tags, ErrSpotTradeValidation)
	if kindError != nil {
		return kindError
	}
	recordDomain.record.Tags = replacedTags

	return nil
}

// HoldingEnd is when the trade closed; the clock is only read while it is still held.
func (recordDomain SpotTradeRecordDomain) HoldingEnd(now func() time.Time) time.Time {
	if recordDomain.record.ClosedAt != nil {
		return recordDomain.record.ClosedAt.UTC()
	}

	return now().UTC()
}

func (recordDomain SpotTradeRecordDomain) ToEntity() SpotTradeRecord {
	return recordDomain.record
}

// ToDto adds the figures the fills alone decide; the outcome needs the market and is left blank.
func (recordDomain SpotTradeRecordDomain) ToDto() SpotTradeRecordDto {
	ledger := recordDomain.Ledger()
	recordDto := recordDomain.record.ToDto()
	recordDto.Currency = recordDomain.MarketDomain().Currency()
	recordDto.AverageBuyPrice = ledger.AverageEntryPrice()
	recordDto.BoughtQuantity = ledger.EnteredQuantity()
	recordDto.Holding = ledger.Position()
	if averageSellPrice, hasSold := ledger.AverageExitPrice(); hasSold {
		recordDto.AverageSellPrice = decimal.NewNullDecimal(averageSellPrice)
	}

	return recordDto
}

func (recordDomain SpotTradeRecordDomain) fills() TradeFillsDomain[SpotTradeFill] {
	return NewTradeFillsDomain(recordDomain.record.Fills, spotTradeRulesWording)
}

func (recordDomain SpotTradeRecordDomain) rules() TradeRulesDomain {
	return NewTradeRulesDomain(recordDomain.IsOpen(), spotTradeRulesWording)
}
