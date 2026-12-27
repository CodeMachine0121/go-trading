package tradejournal

import (
	"errors"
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

// FeeRateMissing means at least one fee is zero only because no rate was set.
func (recordDomain ContractTradeRecordDomain) FeeRateMissing() bool {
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

// ErrContractTradeValidation is the single sentinel for every trade rule violation; the wrapped message names the rule.
var ErrContractTradeValidation = errors.New("contract trade validation failed")

// ErrContractTradeNotFound also covers trades owned by someone else so identifiers can't be probed for existence.
var ErrContractTradeNotFound = errors.New("contract trade not found")

func ContractTradeNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到這筆交易（識別碼 %d）", ErrContractTradeNotFound, id)
}

// ErrContractTradeOpenPositionExists keeps one open trade per symbol and direction, as the venue does.
var ErrContractTradeOpenPositionExists = errors.New("contract trade open position exists")

// ContractTradeOpenPositionExistsError carries the open trade so a caller can send the person straight to it.
type ContractTradeOpenPositionExistsError struct {
	OpenTradeID uint
	message     string
}

func (openPositionError ContractTradeOpenPositionExistsError) Error() string {
	return openPositionError.message
}

func (openPositionError ContractTradeOpenPositionExistsError) Unwrap() error {
	return ErrContractTradeOpenPositionExists
}

// ContractTradeOpenPositionExists leaves OpenTradeID zero when the database refused a racing second trade before its identifier was known.
func ContractTradeOpenPositionExists(symbol string, directionInWords string, openTradeID uint) error {
	if openTradeID == 0 {
		return ContractTradeOpenPositionExistsError{message: fmt.Sprintf("%s: %s %s 已有一筆持倉中的交易，請在那一筆加倉",
			ErrContractTradeOpenPositionExists, symbol, directionInWords)}
	}

	return ContractTradeOpenPositionExistsError{OpenTradeID: openTradeID, message: fmt.Sprintf(
		"%s: %s %s 已有持倉中的 #%d，請在那一筆加倉",
		ErrContractTradeOpenPositionExists, symbol, directionInWords, openTradeID)}
}

// ErrContractTradeLocked refuses changes to a closed trade's plan and positions so it keeps showing what the person meant then.
var ErrContractTradeLocked = errors.New("contract trade locked")

// ErrJournalLinkNotFound covers rounds the bot has forgotten and rounds of somebody else's bot alike.
var ErrJournalLinkNotFound = errors.New("journal link not found")

const fundingUnavailableNoSettlementData = "noSettlementData"

// ContractTradeFundingDomain charges each settlement on the position held at that moment: a positive rate makes longs pay and shorts receive.
type ContractTradeFundingDomain struct {
	ledger    TradeLedgerDomain
	direction position.PositionDirectionVo
}

func NewContractTradeFundingDomain(
	ledger TradeLedgerDomain, direction position.PositionDirectionVo,
) ContractTradeFundingDomain {
	return ContractTradeFundingDomain{ledger: ledger, direction: direction}
}

// FundingFor reports no data when a settlement was due inside the holding window yet none is stored, rather than a misleading zero.
func (fundingDomain ContractTradeFundingDomain) FundingFor(
	facts ContractTradeMarketFactsVo,
) ContractTradeFundingDto {
	if len(facts.FundingSettlements) == 0 {
		if facts.FundingSettlementDue {
			return ContractTradeFundingDto{UnavailableReason: fundingUnavailableNoSettlementData}
		}

		return ContractTradeFundingDto{Available: true, Amount: decimal.Zero}
	}

	received := decimal.Zero
	settlementCount := 0
	for _, settlement := range facts.FundingSettlements {
		openQuantity := fundingDomain.ledger.PositionAt(settlement.SettlementTime)
		if !openQuantity.IsPositive() {
			continue
		}

		// A missing mark only affects the venue's earliest settlements, long before any journal trade; the entry average stands in.
		markPrice := fundingDomain.ledger.AverageEntryPrice()
		if settlement.MarkPrice.Valid {
			markPrice = settlement.MarkPrice.Decimal
		}

		payment := openQuantity.Mul(markPrice).Mul(settlement.FundingRate)
		if fundingDomain.direction == position.PositionDirectionShort {
			received = received.Add(payment)
		} else {
			received = received.Sub(payment)
		}
		settlementCount++
	}

	return ContractTradeFundingDto{Available: true, Amount: received, SettlementCount: settlementCount}
}

const outcomeUnavailableNotClosed = "notClosed"

// contractPlausibleFeeRateBand is far wider than any contract venue's rate, so only a fee written against the wrong unit falls outside it.
var contractPlausibleFeeRateBand = PlausibleFeeRateBandVo{
	LowestPercentage:  decimal.RequireFromString("0.001"),
	HighestPercentage: decimal.RequireFromString("0.5"),
}

// ContractTradeOutcomeDomain puts a trade's fills, plan and market facts together into what it came to.
type ContractTradeOutcomeDomain struct {
	record      ContractTradeRecordDomain
	ledger      TradeLedgerDomain
	figures     TradeOutcomeDomain
	funding     ContractTradeFundingDto
	liquidation ContractTradeLiquidationDomain
}

func NewContractTradeOutcomeDomain(
	recordDomain ContractTradeRecordDomain, facts ContractTradeMarketFactsVo,
) ContractTradeOutcomeDomain {
	ledger, direction := recordDomain.Ledger(), recordDomain.Direction()

	return ContractTradeOutcomeDomain{
		record: recordDomain,
		ledger: ledger,
		figures: NewTradeOutcomeDomain(
			ledger, direction, recordDomain.IsOpen(), recordDomain.record.PlannedStopLossPrice, facts.ToPriceFacts()),
		funding:     NewContractTradeFundingDomain(ledger, direction).FundingFor(facts),
		liquidation: NewContractTradeLiquidationDomain(ledger, direction, recordDomain.record.Leverage),
	}
}

// WithTradingRules asks for a liquidation estimate; hasTradingRules false means the symbol has no specification yet.
func (outcomeDomain ContractTradeOutcomeDomain) WithTradingRules(
	tradingRules position.ContractTradingRulesDomain, hasTradingRules bool,
) ContractTradeOutcomeDomain {
	outcomeDomain.liquidation = outcomeDomain.liquidation.WithTradingRules(tradingRules, hasTradingRules)

	return outcomeDomain
}

func (outcomeDomain ContractTradeOutcomeDomain) Outcome() ContractTradeOutcomeDto {
	ledger, figures, funding := outcomeDomain.ledger, outcomeDomain.figures, outcomeDomain.funding
	isHeld := outcomeDomain.record.IsOpen()

	totalFee := ledger.TotalFee()
	netProfit := figures.GrossProfit().Sub(totalFee)
	if funding.Available {
		netProfit = netProfit.Add(funding.Amount)
	}

	entryNotional := ledger.EntryValue()
	entryMargin := entryNotional.DivRound(outcomeDomain.record.EntryLeverage(), averagePriceScale)

	outcomeDto := ContractTradeOutcomeDto{
		GrossProfit:                figures.GrossProfit(),
		TotalFee:                   totalFee,
		FeeRateMissing:             outcomeDomain.record.FeeRateMissing(),
		Funding:                    funding,
		NetProfit:                  netProfit,
		NetProfitExcludesFunding:   !funding.Available,
		PlannedRisk:                figures.PlannedRisk(),
		RMultiple:                  figures.RMultipleOf(netProfit),
		RMultipleUnavailableReason: figures.RMultipleUnavailableReason(),
		Excursion:                  figures.Excursion(),
		ProfitCaptureRate:          figures.ProfitCaptureRate(),
		FloatingProfit:             figures.FloatingProfit(),
		LiquidationPrice:           outcomeDomain.liquidation.Estimate(isHeld),
		EntrySlippagePercentage:    figures.EntrySlippagePercentage(outcomeDomain.record.record.SourceReferencePrice),
		EntryNotional:              entryNotional,
		EntryMargin:                entryMargin,
		ImplausibleFeeFillIDs:      ledger.ImplausibleFeeFillIDs(contractPlausibleFeeRateBand),
	}

	switch {
	case isHeld:
		outcomeDto.ReturnOnMarginUnavailableReason = outcomeUnavailableNotClosed
	case entryMargin.IsPositive():
		returnOnMarginPercentage := netProfit.Div(entryMargin).Mul(tradeJournalHundredPercent).InexactFloat64()
		outcomeDto.ReturnOnMarginPercentage = &returnOnMarginPercentage
	}

	return outcomeDto
}

const (
	contractTradePrefillModeNewTrade             = "newTrade"
	contractTradePrefillModeAddEntryFill         = "addEntryFill"
	missingReferenceRoundPredatesReferencePrices = "roundPredatesReferencePrices"
)

// ContractTradePrefillDomain turns one remembered bot round into a form to confirm; it reads the round as it was, never the bot's settings today.
type ContractTradePrefillDomain struct {
	round JournalLinkRoundDto
}

func NewContractTradePrefillDomain(round JournalLinkRoundDto) ContractTradePrefillDomain {
	return ContractTradePrefillDomain{round: round}
}

func (prefillDomain ContractTradePrefillDomain) Direction() string {
	return prefillDomain.round.SuggestedDirection
}

// Prefill switches to adding an entry fill when the person already holds the symbol that way, since a second open trade would be refused.
func (prefillDomain ContractTradePrefillDomain) Prefill(
	openTrade ContractTradeRecord, hasOpenTrade bool,
) ContractTradePrefillDto {
	round := prefillDomain.round
	tradingStrategyID := round.TradingStrategyID
	prefillDto := ContractTradePrefillDto{
		Mode:                        contractTradePrefillModeNewTrade,
		StrategyBotID:               round.StrategyBotID,
		StrategyBotName:             round.StrategyBotName,
		RunNumber:                   round.RunNumber,
		RanAt:                       round.RanAt,
		Symbol:                      round.Symbol,
		Direction:                   round.SuggestedDirection,
		Leverage:                    round.SuggestedLeverage,
		PlannedStopLossPrice:        round.SuggestedStopLossPrice,
		PlannedTakeProfitPrice:      round.SuggestedTakeProfitPrice,
		TradingStrategyID:           &tradingStrategyID,
		EntryPrice:                  round.ReferencePrice,
		Quantity:                    round.SuggestedQuantity,
		EntryPriceNeedsConfirmation: true,
	}

	if !round.ReferencePrice.Valid {
		prefillDto.MissingReferenceReason = missingReferenceRoundPredatesReferencePrices
	}

	if hasOpenTrade {
		openTradeID := openTrade.ID
		prefillDto.Mode = contractTradePrefillModeAddEntryFill
		prefillDto.TargetTradeID = &openTradeID
	}

	return prefillDto
}
