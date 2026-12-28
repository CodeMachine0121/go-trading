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

// NewOpeningSpotTradeRecordDomain opens a trade from its first buy; a further fill that is refused refuses the whole
// trade.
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
	if err := recordDomain.settle([]SpotTradeFill{firstBuyFill}, now); err != nil {
		return SpotTradeRecordDomain{}, err
	}

	if err := recordDomain.AmendPlan(writeDto.Plan); err != nil {
		return SpotTradeRecordDomain{}, err
	}

	if err := recordDomain.AssignSetupTags(openingDto.SetupTags); err != nil {
		return SpotTradeRecordDomain{}, err
	}

	if furtherFills := openingDto.Fills[1:]; len(furtherFills) > 0 {
		if err := recordDomain.AddFills(furtherFills, now); err != nil {
			return SpotTradeRecordDomain{}, err
		}
	}

	return recordDomain, nil
}

func (s SpotTradeRecordDomain) Ledger() TradeLedgerDomain {
	return s.fills().Ledger()
}

func (s SpotTradeRecordDomain) IsOpen() bool {
	return s.record.Status == string(TradeStatusOpen)
}

// WithSource copies the bot round's suggestion onto the trade, since the bot forgets old rounds.
// WithSource keeps a round only when it was about this very symbol, so its reference price never skews another trade's
// slippage.
func (s *SpotTradeRecordDomain) WithSource(round JournalLinkRoundDto) {
	if round.Symbol != s.record.Symbol {
		return
	}

	strategyBotID := round.StrategyBotID
	runNumber := round.RunNumber

	s.record.SourceStrategyBotID = &strategyBotID
	s.record.SourceStrategyBotName = round.StrategyBotName
	s.record.SourceRunNumber = &runNumber
	s.record.SourceReferencePrice = round.ReferencePrice
	s.record.SourceSuggestedStopLossPrice = round.SuggestedStopLossPrice
	s.record.SourceSuggestedTakeProfitPrice = round.SuggestedTakeProfitPrice
}

func (s *SpotTradeRecordDomain) AddFill(fill SpotTradeFill, now time.Time) error {
	if err := s.rules().CheckNewFill(); err != nil {
		return err
	}

	return s.settle(s.fills().With(fill), now)
}

// AddFills adds every fill in order or none of them: the first rejection leaves the trade exactly as it was.
func (s *SpotTradeRecordDomain) AddFills(fills []SpotTradeFill, now time.Time) error {
	if err := s.rules().CheckSubmittedFillCount(len(fills)); err != nil {
		return err
	}

	pending := *s
	for _, fill := range fills {
		if err := pending.AddFill(fill, now); err != nil {
			return err
		}
	}
	*s = pending

	return nil
}

func (s *SpotTradeRecordDomain) AmendFill(fillID uint, fill SpotTradeFill, now time.Time) error {
	if err := s.rules().CheckRecordedFillChange(); err != nil {
		return err
	}

	fill.ID = fillID
	fill.SpotTradeRecordID = s.record.ID
	amendedFills, err := s.fills().Amended(fillID, fill)
	if err != nil {
		return err
	}

	return s.settle(amendedFills, now)
}

func (s *SpotTradeRecordDomain) RemoveFill(fillID uint, now time.Time) error {
	if err := s.rules().CheckRecordedFillChange(); err != nil {
		return err
	}

	remainingFills, err := s.fills().Without(fillID)
	if err != nil {
		return err
	}

	return s.settle(remainingFills, now)
}

// settle takes the fills only when they still make one trade, and closes it the moment nothing is held, dated by the
// last sell.
func (s *SpotTradeRecordDomain) settle(fills []SpotTradeFill, now time.Time) error {
	marketDomain := s.MarketDomain()
	for _, fill := range fills {
		if err := marketDomain.CheckQuantity(fill.Quantity); err != nil {
			return err
		}
	}

	ledger := NewTradeFillsDomain(fills, spotTradeRulesWording).Ledger()
	if err := ledger.Validate(now); err != nil {
		return err
	}

	if err := s.planFitsFirstBuy(
		s.record.PlannedStopLossPrice, s.record.PlannedTakeProfitPrice,
		ledger.FirstEntryPrice()); err != nil {
		return err
	}

	s.record.Fills = fills
	s.record.OpenedAt = ledger.FirstEntryAt()

	if ledger.IsFlat() {
		closedAt := ledger.LastFillAt()
		s.record.Status = string(TradeStatusClosed)
		s.record.ClosedAt = &closedAt
	}

	return nil
}

func (s *SpotTradeRecordDomain) AmendPlan(planDto TradePlanWriteDto) error {
	if err := s.rules().CheckPlan(planDto); err != nil {
		return err
	}

	if err := s.planFitsFirstBuy(
		planDto.PlannedStopLossPrice, planDto.PlannedTakeProfitPrice,
		s.Ledger().FirstEntryPrice()); err != nil {
		return err
	}

	s.record.PlannedStopLossPrice = planDto.PlannedStopLossPrice
	s.record.PlannedTakeProfitPrice = planDto.PlannedTakeProfitPrice
	s.record.EntryReason = strings.TrimSpace(planDto.EntryReason)
	s.record.Confidence = planDto.Confidence

	return nil
}

// planFitsFirstBuy keeps the stop below and the target above the first buy.
func (s SpotTradeRecordDomain) planFitsFirstBuy(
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

func (s *SpotTradeRecordDomain) AddNote(content string, now time.Time) error {
	note, err := s.rules().NoteOf(content, now)
	if err != nil {
		return err
	}

	s.record.Notes = append(s.record.Notes, SpotTradeNote{
		SpotTradeRecordID: s.record.ID,
		Content:           note.Content,
		CreatedAt:         note.CreatedAt,
	})

	return nil
}

func (s *SpotTradeRecordDomain) WriteReview(
	reviewDto TradeReviewWriteDto, mistakeTags []TradeTag, now time.Time,
) error {
	if err := s.rules().CheckReview(reviewDto); err != nil {
		return err
	}

	if err := s.replaceTagsOfKind(TradeTagKindMistake, mistakeTags); err != nil {
		return err
	}

	executionScore := reviewDto.ExecutionScore
	reviewedAt := now.UTC()

	s.record.ReviewWentWell = strings.TrimSpace(reviewDto.WentWell)
	s.record.ReviewWentWrong = strings.TrimSpace(reviewDto.WentWrong)
	s.record.ReviewNextTime = strings.TrimSpace(reviewDto.NextTime)
	s.record.ExecutionScore = &executionScore
	s.record.ReviewedAt = &reviewedAt
	s.record.Status = string(TradeStatusReviewed)

	return nil
}

func (s *SpotTradeRecordDomain) AssignSetupTags(setupTags []TradeTag) error {
	return s.replaceTagsOfKind(TradeTagKindSetup, setupTags)
}

func (s *SpotTradeRecordDomain) replaceTagsOfKind(kind TradeTagKindVo, tags []TradeTag) error {
	replacedTags, err := NewTradeTagsDomain(s.record.Tags).WithKind(kind, tags, ErrSpotTradeValidation)
	if err != nil {
		return err
	}
	s.record.Tags = replacedTags

	return nil
}

// HoldingEnd is when the trade closed; the clock is only read while it is still held.
func (s SpotTradeRecordDomain) HoldingEnd(now func() time.Time) time.Time {
	if s.record.ClosedAt != nil {
		return s.record.ClosedAt.UTC()
	}

	return now().UTC()
}

func (s SpotTradeRecordDomain) ToEntity() SpotTradeRecord {
	return s.record
}

// ToDto adds the figures the fills alone decide; the outcome needs the market and is left blank.
func (s SpotTradeRecordDomain) ToDto() SpotTradeRecordDto {
	ledger := s.Ledger()
	recordDto := s.record.ToDto()
	recordDto.Currency = s.MarketDomain().Currency()
	recordDto.AverageBuyPrice = ledger.AverageEntryPrice()
	recordDto.BoughtQuantity = ledger.EnteredQuantity()
	recordDto.Holding = ledger.Position()
	if averageSellPrice, hasSold := ledger.AverageExitPrice(); hasSold {
		recordDto.AverageSellPrice = decimal.NewNullDecimal(averageSellPrice)
	}

	return recordDto
}

func (s SpotTradeRecordDomain) fills() TradeFillsDomain[SpotTradeFill] {
	return NewTradeFillsDomain(s.record.Fills, spotTradeRulesWording)
}

func (s SpotTradeRecordDomain) rules() TradeRulesDomain {
	return NewTradeRulesDomain(s.IsOpen(), spotTradeRulesWording)
}
