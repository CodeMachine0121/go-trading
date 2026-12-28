package tradejournal

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// contractTradeRulesWording names a contract trade's entries and exits the way the venue does.
var contractTradeRulesWording = TradeRulesWordingVo{
	NoMoreFills:     "不能再加倉或減倉",
	SubmittedFills:  "成交",
	RecordedFills:   "開平倉紀錄",
	ValidationError: ErrContractTradeValidation,
	LockedError:     ErrContractTradeLocked,
	Ledger: TradeLedgerWordingVo{
		Entry:           "開倉",
		Exit:            "平倉",
		Holding:         "持倉",
		Price:           "開倉價、平倉價",
		OverExitAdvice:  "，要反手請先平倉再新增一筆反方向的交易",
		ValidationError: ErrContractTradeValidation,
	},
}

// smallestTradeLeverage borrows nothing.
var smallestTradeLeverage = decimal.NewFromInt(1)

// ContractTradeRecordDomain is the only way a trade changes, so a closed trade cannot be quietly rewritten.
type ContractTradeRecordDomain struct {
	record ContractTradeRecord
}

// NewOpeningContractTradeRecordDomain opens a trade from its first entry fill; a further fill that is refused refuses the whole trade.
func NewOpeningContractTradeRecordDomain(
	openingDto ContractTradeOpeningDto, now time.Time,
) (ContractTradeRecordDomain, error) {
	writeDto, firstEntryFill := openingDto.Trade, openingDto.Fills[0]
	direction := position.PositionDirectionVo(strings.TrimSpace(writeDto.Direction))
	if direction != position.PositionDirectionLong && direction != position.PositionDirectionShort {
		return ContractTradeRecordDomain{}, fmt.Errorf(
			"%w: 方向只有做多（long）與做空（short）", ErrContractTradeValidation)
	}

	leverage := writeDto.Leverage
	if leverage.IsZero() {
		leverage = smallestTradeLeverage
	}
	if leverage.LessThan(smallestTradeLeverage) {
		return ContractTradeRecordDomain{}, fmt.Errorf(
			"%w: 槓桿倍數不得小於一", ErrContractTradeValidation)
	}

	// The first fill can only be an opening, so a caller that leaves its kind out means exactly that.
	if strings.TrimSpace(firstEntryFill.Kind) == "" {
		firstEntryFill.Kind = string(ContractTradeFillKindEntry)
	}
	if firstEntryFill.Kind != string(ContractTradeFillKindEntry) {
		return ContractTradeRecordDomain{}, fmt.Errorf(
			"%w: 一筆交易的第一筆必須是開倉", ErrContractTradeValidation)
	}

	recordDomain := ContractTradeRecordDomain{
		record: ContractTradeRecord{
			OwnerID:           openingDto.OwnerID,
			Symbol:            openingDto.Symbol,
			Direction:         string(direction),
			Leverage:          leverage,
			Status:            string(TradeStatusOpen),
			TradingStrategyID: writeDto.TradingStrategyID,
		},
	}
	if fillError := recordDomain.settle([]ContractTradeFill{firstEntryFill}, now); fillError != nil {
		return ContractTradeRecordDomain{}, fillError
	}

	if planError := recordDomain.AmendPlan(writeDto.Plan); planError != nil {
		return ContractTradeRecordDomain{}, planError
	}

	if tagError := recordDomain.AssignSetupTags(openingDto.SetupTags); tagError != nil {
		return ContractTradeRecordDomain{}, tagError
	}

	if furtherFills := openingDto.Fills[1:]; len(furtherFills) > 0 {
		if fillsError := recordDomain.AddFills(furtherFills, now); fillsError != nil {
			return ContractTradeRecordDomain{}, fillsError
		}
	}

	return recordDomain, nil
}

func (recordDomain ContractTradeRecordDomain) Direction() position.PositionDirectionVo {
	return position.PositionDirectionVo(recordDomain.record.Direction)
}

func (recordDomain ContractTradeRecordDomain) DirectionInWords() string {
	if recordDomain.Direction() == position.PositionDirectionShort {
		return "做空"
	}

	return "做多"
}

func (recordDomain ContractTradeRecordDomain) Ledger() TradeLedgerDomain {
	return recordDomain.fills().Ledger()
}

// EntryLeverage reads a leverage that is not positive as one times, as a trade gets when it is opened without one.
func (recordDomain ContractTradeRecordDomain) EntryLeverage() decimal.Decimal {
	if !recordDomain.record.Leverage.IsPositive() {
		return smallestTradeLeverage
	}

	return recordDomain.record.Leverage
}

// IsFeeRateMissing means at least one fee is zero only because no rate was set.
func (recordDomain ContractTradeRecordDomain) IsFeeRateMissing() bool {
	return slices.ContainsFunc(recordDomain.record.Fills, func(fill ContractTradeFill) bool {
		return fill.FeeRateMissing
	})
}

func (recordDomain ContractTradeRecordDomain) IsOpen() bool {
	return recordDomain.record.Status == string(TradeStatusOpen)
}

// WithSource copies the bot round's suggestion onto the trade, since the bot forgets old rounds.
// WithSource keeps a round only when it suggested this very symbol and direction, so its reference price never skews another trade's slippage.
func (recordDomain *ContractTradeRecordDomain) WithSource(round JournalLinkRoundDto) {
	if round.Symbol != recordDomain.record.Symbol || round.SuggestedDirection != recordDomain.record.Direction {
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

func (recordDomain *ContractTradeRecordDomain) AddFill(fill ContractTradeFill, now time.Time) error {
	if lockedError := recordDomain.rules().CheckNewFill(); lockedError != nil {
		return lockedError
	}

	return recordDomain.settle(recordDomain.fills().With(fill), now)
}

// AddFills adds every fill in order or none of them: the first rejection leaves the trade exactly as it was.
func (recordDomain *ContractTradeRecordDomain) AddFills(fills []ContractTradeFill, now time.Time) error {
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

func (recordDomain *ContractTradeRecordDomain) AmendFill(fillID uint, fill ContractTradeFill, now time.Time) error {
	if lockedError := recordDomain.rules().CheckRecordedFillChange(); lockedError != nil {
		return lockedError
	}

	fill.ID = fillID
	fill.ContractTradeRecordID = recordDomain.record.ID
	amendedFills, findError := recordDomain.fills().Amended(fillID, fill)
	if findError != nil {
		return findError
	}

	return recordDomain.settle(amendedFills, now)
}

func (recordDomain *ContractTradeRecordDomain) RemoveFill(fillID uint, now time.Time) error {
	if lockedError := recordDomain.rules().CheckRecordedFillChange(); lockedError != nil {
		return lockedError
	}

	remainingFills, findError := recordDomain.fills().Without(fillID)
	if findError != nil {
		return findError
	}

	return recordDomain.settle(remainingFills, now)
}

// settle takes the fills only when they still make one trade, and closes it the moment its position reaches exactly zero, dated by the last fill rather than by when it was typed in.
func (recordDomain *ContractTradeRecordDomain) settle(fills []ContractTradeFill, now time.Time) error {
	for _, fill := range fills {
		if fill.Liquidity != string(TradeFillLiquidityMaker) && fill.Liquidity != string(TradeFillLiquidityTaker) {
			return fmt.Errorf("%w: 掛單或吃單只有 maker 與 taker", ErrContractTradeValidation)
		}
	}

	ledger := NewTradeFillsDomain(fills, contractTradeRulesWording).Ledger()
	if ledgerError := ledger.Validate(now); ledgerError != nil {
		return ledgerError
	}

	if planError := recordDomain.planFitsEntry(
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

func (recordDomain *ContractTradeRecordDomain) AmendPlan(planDto TradePlanWriteDto) error {
	if ruleError := recordDomain.rules().CheckPlan(planDto); ruleError != nil {
		return ruleError
	}

	if planError := recordDomain.planFitsEntry(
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

// planFitsEntry keeps the stop on the losing side and the target on the winning side of the opening.
func (recordDomain ContractTradeRecordDomain) planFitsEntry(
	plannedStopLossPrice decimal.NullDecimal, plannedTakeProfitPrice decimal.NullDecimal,
	firstEntryPrice decimal.Decimal,
) error {
	isShort := recordDomain.Direction() == position.PositionDirectionShort

	if plannedStopLossPrice.Valid {
		if plannedStopLossPrice.Decimal.IsNegative() {
			return fmt.Errorf("%w: 計畫止損不得為負", ErrContractTradeValidation)
		}
		if !isShort && !plannedStopLossPrice.Decimal.LessThan(firstEntryPrice) {
			return fmt.Errorf("%w: 做多的止損必須低於開倉價", ErrContractTradeValidation)
		}
		if isShort && !plannedStopLossPrice.Decimal.GreaterThan(firstEntryPrice) {
			return fmt.Errorf("%w: 做空的止損必須高於開倉價", ErrContractTradeValidation)
		}
	}

	if plannedTakeProfitPrice.Valid {
		if plannedTakeProfitPrice.Decimal.IsNegative() {
			return fmt.Errorf("%w: 計畫止盈不得為負", ErrContractTradeValidation)
		}
		if !isShort && !plannedTakeProfitPrice.Decimal.GreaterThan(firstEntryPrice) {
			return fmt.Errorf("%w: 做多的止盈必須高於開倉價", ErrContractTradeValidation)
		}
		if isShort && !plannedTakeProfitPrice.Decimal.LessThan(firstEntryPrice) {
			return fmt.Errorf("%w: 做空的止盈必須低於開倉價", ErrContractTradeValidation)
		}
	}

	return nil
}

func (recordDomain *ContractTradeRecordDomain) AddNote(content string, now time.Time) error {
	note, blankError := recordDomain.rules().NoteOf(content, now)
	if blankError != nil {
		return blankError
	}

	recordDomain.record.Notes = append(recordDomain.record.Notes, ContractTradeNote{
		ContractTradeRecordID: recordDomain.record.ID,
		Content:               note.Content,
		CreatedAt:             note.CreatedAt,
	})

	return nil
}

func (recordDomain *ContractTradeRecordDomain) WriteReview(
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

func (recordDomain *ContractTradeRecordDomain) AssignSetupTags(setupTags []TradeTag) error {
	return recordDomain.replaceTagsOfKind(TradeTagKindSetup, setupTags)
}

func (recordDomain *ContractTradeRecordDomain) replaceTagsOfKind(kind TradeTagKindVo, tags []TradeTag) error {
	replacedTags, kindError := NewTradeTagsDomain(recordDomain.record.Tags).WithKind(kind, tags, ErrContractTradeValidation)
	if kindError != nil {
		return kindError
	}
	recordDomain.record.Tags = replacedTags

	return nil
}

// HoldingEnd is when the trade closed; the clock is only read while it is still held.
func (recordDomain ContractTradeRecordDomain) HoldingEnd(now func() time.Time) time.Time {
	if recordDomain.record.ClosedAt != nil {
		return recordDomain.record.ClosedAt.UTC()
	}

	return now().UTC()
}

func (recordDomain ContractTradeRecordDomain) ToEntity() ContractTradeRecord {
	return recordDomain.record
}

// ToDto adds the figures the fills alone decide; the outcome needs the market and is left blank.
func (recordDomain ContractTradeRecordDomain) ToDto() ContractTradeRecordDto {
	ledger := recordDomain.Ledger()
	recordDto := recordDomain.record.ToDto()
	recordDto.AverageEntryPrice = ledger.AverageEntryPrice()
	recordDto.EnteredQuantity = ledger.EnteredQuantity()
	recordDto.Position = ledger.Position()
	if averageExitPrice, hasExited := ledger.AverageExitPrice(); hasExited {
		recordDto.AverageExitPrice = decimal.NewNullDecimal(averageExitPrice)
	}

	return recordDto
}

func (recordDomain ContractTradeRecordDomain) fills() TradeFillsDomain[ContractTradeFill] {
	return NewTradeFillsDomain(recordDomain.record.Fills, contractTradeRulesWording)
}

func (recordDomain ContractTradeRecordDomain) rules() TradeRulesDomain {
	return NewTradeRulesDomain(recordDomain.IsOpen(), contractTradeRulesWording)
}
