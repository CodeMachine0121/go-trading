package tradejournal

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// maximumFillsPerSubmission bounds one submission, so a single request cannot carry an unbounded batch.
const maximumFillsPerSubmission = 100

// contractTradeLedgerWording names a contract trade's entries and exits the way the venue does.
var contractTradeLedgerWording = TradeLedgerWordingVo{
	Entry:           "開倉",
	Exit:            "平倉",
	Holding:         "持倉",
	Price:           "開倉價、平倉價",
	OverExitAdvice:  "，要反手請先平倉再新增一筆反方向的交易",
	ValidationError: ErrContractTradeValidation,
}

// smallestTradeLeverage borrows nothing.
var smallestTradeLeverage = decimal.NewFromInt(1)

// ContractTradeRecordDomain is the only way a trade changes, so a closed trade cannot be quietly rewritten.
type ContractTradeRecordDomain struct {
	record ContractTradeRecord
}

func NewContractTradeRecordDomain(record ContractTradeRecord) ContractTradeRecordDomain {
	return ContractTradeRecordDomain{record: record}
}

// NewOpeningContractTradeRecordDomain opens a trade from its first entry fill; the symbol arrives already confirmed as a known contract.
func NewOpeningContractTradeRecordDomain(
	ownerID uint, symbol string, writeDto ContractTradeRecordWriteDto,
	firstEntryFill ContractTradeFill, setupTags []TradeTag, now time.Time,
) (ContractTradeRecordDomain, error) {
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
			OwnerID:           ownerID,
			Symbol:            symbol,
			Direction:         string(direction),
			Leverage:          leverage,
			Status:            string(ContractTradeStatusOpen),
			TradingStrategyID: writeDto.TradingStrategyID,
		},
	}
	if fillError := recordDomain.settle([]ContractTradeFill{firstEntryFill}, now); fillError != nil {
		return ContractTradeRecordDomain{}, fillError
	}

	if planError := recordDomain.AmendPlan(writeDto.Plan); planError != nil {
		return ContractTradeRecordDomain{}, planError
	}

	if tagError := recordDomain.AssignSetupTags(setupTags); tagError != nil {
		return ContractTradeRecordDomain{}, tagError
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
	return recordDomain.ledgerOf(recordDomain.record.Fills)
}

// FeeRateMissing means at least one fee is zero only because no rate was set.
func (recordDomain ContractTradeRecordDomain) FeeRateMissing() bool {
	return slices.ContainsFunc(recordDomain.record.Fills, func(fill ContractTradeFill) bool {
		return fill.FeeRateMissing
	})
}

func (recordDomain ContractTradeRecordDomain) IsOpen() bool {
	return recordDomain.record.Status == string(ContractTradeStatusOpen)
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
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 這筆交易已經平倉，不能再加倉或減倉", ErrContractTradeLocked)
	}

	return recordDomain.settle(append(slices.Clone(recordDomain.record.Fills), fill), now)
}

// AddFills adds every fill in order or none of them: the first rejection leaves the trade exactly as it was.
func (recordDomain *ContractTradeRecordDomain) AddFills(fills []ContractTradeFill, now time.Time) error {
	if len(fills) == 0 || len(fills) > maximumFillsPerSubmission {
		return fmt.Errorf("%w: 一次要加 1 到 %d 筆成交", ErrContractTradeValidation, maximumFillsPerSubmission)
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

func (recordDomain *ContractTradeRecordDomain) AmendFill(
	fillID uint, fill ContractTradeFill, now time.Time,
) error {
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後開平倉紀錄已鎖定，可以加附註或刪除整筆重記", ErrContractTradeLocked)
	}

	index, findError := recordDomain.indexOfFill(fillID)
	if findError != nil {
		return findError
	}

	amendedFills := slices.Clone(recordDomain.record.Fills)
	fill.ID = fillID
	fill.ContractTradeRecordID = recordDomain.record.ID
	amendedFills[index] = fill

	return recordDomain.settle(amendedFills, now)
}

func (recordDomain *ContractTradeRecordDomain) RemoveFill(fillID uint, now time.Time) error {
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後開平倉紀錄已鎖定，可以加附註或刪除整筆重記", ErrContractTradeLocked)
	}

	index, findError := recordDomain.indexOfFill(fillID)
	if findError != nil {
		return findError
	}

	return recordDomain.settle(slices.Delete(slices.Clone(recordDomain.record.Fills), index, index+1), now)
}

func (recordDomain ContractTradeRecordDomain) indexOfFill(fillID uint) (int, error) {
	index := slices.IndexFunc(recordDomain.record.Fills, func(fill ContractTradeFill) bool {
		return fill.ID == fillID
	})
	if index < 0 {
		return -1, fmt.Errorf("%w: 這筆交易沒有識別碼為 %d 的開平倉紀錄", ErrContractTradeValidation, fillID)
	}

	return index, nil
}

// settle takes the fills only when they still make one trade, and closes it the moment its position reaches exactly zero, dated by the last fill rather than by when it was typed in.
func (recordDomain *ContractTradeRecordDomain) settle(fills []ContractTradeFill, now time.Time) error {
	for _, fill := range fills {
		if fill.Liquidity != string(TradeFillLiquidityMaker) && fill.Liquidity != string(TradeFillLiquidityTaker) {
			return fmt.Errorf("%w: 掛單或吃單只有 maker 與 taker", ErrContractTradeValidation)
		}
	}

	ledger := recordDomain.ledgerOf(fills)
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
		recordDomain.record.Status = string(ContractTradeStatusClosed)
		recordDomain.record.ClosedAt = &closedAt
	}

	return nil
}

func (recordDomain *ContractTradeRecordDomain) AmendPlan(planDto ContractTradePlanWriteDto) error {
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後計畫已鎖定，可以加附註", ErrContractTradeLocked)
	}

	if planDto.Confidence != nil && (*planDto.Confidence < 1 || *planDto.Confidence > 5) {
		return fmt.Errorf("%w: 信心只能是 1 到 5", ErrContractTradeValidation)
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
	trimmedContent := strings.TrimSpace(content)
	if trimmedContent == "" {
		return fmt.Errorf("%w: 附註不得為空白", ErrContractTradeValidation)
	}

	recordDomain.record.Notes = append(recordDomain.record.Notes, ContractTradeNote{
		ContractTradeRecordID: recordDomain.record.ID,
		Content:               trimmedContent,
		CreatedAt:             now.UTC(),
	})

	return nil
}

func (recordDomain *ContractTradeRecordDomain) WriteReview(
	reviewDto ContractTradeReviewWriteDto, mistakeTags []TradeTag, now time.Time,
) error {
	if recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後才能檢討", ErrContractTradeValidation)
	}

	if reviewDto.ExecutionScore < 1 || reviewDto.ExecutionScore > 5 {
		return fmt.Errorf("%w: 執行評分只能是 1 到 5", ErrContractTradeValidation)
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
	recordDomain.record.Status = string(ContractTradeStatusReviewed)

	return nil
}

func (recordDomain *ContractTradeRecordDomain) AssignSetupTags(setupTags []TradeTag) error {
	return recordDomain.replaceTagsOfKind(TradeTagKindSetup, setupTags)
}

// replaceTagsOfKind leaves the other kind of tag alone, since setup tags and mistake tags are written at different moments.
func (recordDomain *ContractTradeRecordDomain) replaceTagsOfKind(
	kind TradeTagKindVo, tags []TradeTag,
) error {
	for _, tag := range tags {
		if tag.Kind != string(kind) {
			return fmt.Errorf("%w: 標籤「%s」不能用在這裡", ErrContractTradeValidation, tag.Name)
		}
	}

	keptTags := slices.DeleteFunc(slices.Clone(recordDomain.record.Tags), func(tag TradeTag) bool {
		return tag.Kind == string(kind)
	})
	recordDomain.record.Tags = slices.Concat(keptTags, tags)

	return nil
}

func (recordDomain ContractTradeRecordDomain) ToEntity() ContractTradeRecord {
	return recordDomain.record
}

func (recordDomain ContractTradeRecordDomain) ledgerOf(fills []ContractTradeFill) TradeLedgerDomain {
	ledgerFills := make([]TradeLedgerFillVo, 0, len(fills))
	for _, fill := range fills {
		ledgerFills = append(ledgerFills, fill.ToTradeLedgerFillVo())
	}

	return NewTradeLedgerDomain(ledgerFills, contractTradeLedgerWording)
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

const (
	rMultipleUnavailableNoStopLoss           = "noStopLoss"
	outcomeUnavailableNotOpen                = "notOpen"
	outcomeUnavailableNoLatestPrice          = "noLatestPrice"
	outcomeUnavailableNoTradingSpecification = "noTradingSpecification"
	outcomeUnavailableNotComputed            = "notComputed"
	outcomeUnavailableNotClosed              = "notClosed"
)

// contractPlausibleFeeRateBand is far wider than any contract venue's rate, so only a fee written against the wrong unit falls outside it.
var contractPlausibleFeeRateBand = PlausibleFeeRateBandVo{
	LowestPercentage:  decimal.RequireFromString("0.001"),
	HighestPercentage: decimal.RequireFromString("0.5"),
}

// ContractTradeOutcomeDomain puts a trade's fills, plan and market facts together into what it came to.
type ContractTradeOutcomeDomain struct {
	record          ContractTradeRecord
	ledger          TradeLedgerDomain
	feeRateMissing  bool
	direction       position.PositionDirectionVo
	facts           ContractTradeMarketFactsVo
	tradingRules    position.ContractTradingRulesDomain
	rulesRequested  bool
	hasTradingRules bool
}

func NewContractTradeOutcomeDomain(
	recordDomain ContractTradeRecordDomain, facts ContractTradeMarketFactsVo,
) ContractTradeOutcomeDomain {
	return ContractTradeOutcomeDomain{
		record:         recordDomain.record,
		ledger:         recordDomain.Ledger(),
		feeRateMissing: recordDomain.FeeRateMissing(),
		direction:      recordDomain.Direction(),
		facts:          facts,
	}
}

// WithTradingRules asks for a liquidation estimate; hasTradingRules false means the symbol has no specification yet.
func (outcomeDomain ContractTradeOutcomeDomain) WithTradingRules(
	tradingRules position.ContractTradingRulesDomain, hasTradingRules bool,
) ContractTradeOutcomeDomain {
	outcomeDomain.tradingRules = tradingRules
	outcomeDomain.rulesRequested = true
	outcomeDomain.hasTradingRules = hasTradingRules

	return outcomeDomain
}

func (outcomeDomain ContractTradeOutcomeDomain) Outcome() ContractTradeOutcomeDto {
	ledger := outcomeDomain.ledger
	grossProfit := ledger.GrossProfit(outcomeDomain.direction)
	totalFee := ledger.TotalFee()
	funding := NewContractTradeFundingDomain(ledger, outcomeDomain.direction).FundingFor(outcomeDomain.facts)

	netProfit := grossProfit.Sub(totalFee)
	if funding.Available {
		netProfit = netProfit.Add(funding.Amount)
	}

	plannedRisk := NewPlannedRiskDomain(
		ledger.AverageEntryPrice(), ledger.EnteredQuantity(), outcomeDomain.record.PlannedStopLossPrice)
	isHeld := outcomeDomain.record.Status == string(ContractTradeStatusOpen)

	floatingProfit := TradeFloatingDto{UnavailableReason: outcomeUnavailableNotOpen}
	if isHeld && !outcomeDomain.facts.HasLatestPrice {
		floatingProfit = TradeFloatingDto{UnavailableReason: outcomeUnavailableNoLatestPrice}
	}
	if isHeld && outcomeDomain.facts.HasLatestPrice {
		floatingProfit = TradeFloatingDto{
			Available: true,
			Price:     outcomeDomain.facts.LatestPrice,
			Amount:    ledger.OpenProfitAt(outcomeDomain.direction, outcomeDomain.facts.LatestPrice),
		}
	}

	liquidation := ContractTradeLiquidationDto{UnavailableReason: outcomeUnavailableNotOpen}
	switch {
	case !isHeld:
	case !outcomeDomain.rulesRequested:
		liquidation = ContractTradeLiquidationDto{UnavailableReason: outcomeUnavailableNotComputed}
	case !outcomeDomain.hasTradingRules:
		liquidation = ContractTradeLiquidationDto{UnavailableReason: outcomeUnavailableNoTradingSpecification}
	default:
		// The replay's isolated-margin formula on what is still held, so the journal and the replay never disagree.
		averageEntryPrice := ledger.AverageEntryPrice()
		openQuantity := ledger.Position()
		openPosition := position.NewHeldContractPositionDomain(
			outcomeDomain.direction, averageEntryPrice, openQuantity, outcomeDomain.record.Leverage,
			outcomeDomain.tradingRules.TierFor(averageEntryPrice.Mul(openQuantity)))
		liquidationPrice := openPosition.LiquidationPrice()
		liquidation = ContractTradeLiquidationDto{Available: true, CannotBeLiquidated: true}
		if liquidationPrice.IsPositive() {
			liquidation = ContractTradeLiquidationDto{
				Available: true,
				Price:     outcomeDomain.tradingRules.RoundedToTick(liquidationPrice),
			}
		}
	}

	// Slippage is positive when the fill was worse than the bot's reference price: paying more on a long, receiving less on a short.
	entrySlippagePercentage := (*float64)(nil)
	referencePrice := outcomeDomain.record.SourceReferencePrice
	if referencePrice.Valid && referencePrice.Decimal.IsPositive() {
		difference := ledger.AverageEntryPrice().Sub(referencePrice.Decimal)
		if outcomeDomain.direction == position.PositionDirectionShort {
			difference = difference.Neg()
		}
		slippagePercentage := difference.Div(referencePrice.Decimal).Mul(tradeJournalHundredPercent).InexactFloat64()
		entrySlippagePercentage = &slippagePercentage
	}

	// A leverage that is not positive is one times, the same reading a trade gets when it is opened.
	leverage := outcomeDomain.record.Leverage
	if !leverage.IsPositive() {
		leverage = smallestTradeLeverage
	}
	entryNotional := ledger.EntryValue()
	entryMargin := entryNotional.DivRound(leverage, averagePriceScale)

	outcomeDto := ContractTradeOutcomeDto{
		GrossProfit:              grossProfit,
		TotalFee:                 totalFee,
		FeeRateMissing:           outcomeDomain.feeRateMissing,
		Funding:                  funding,
		NetProfit:                netProfit,
		NetProfitExcludesFunding: !funding.Available,
		PlannedRisk:              plannedRisk.Value(),
		RMultiple:                plannedRisk.RMultipleOf(netProfit),
		Excursion: NewTradeExcursionDomain(ledger, outcomeDomain.direction, plannedRisk).
			ExcursionFor(outcomeDomain.facts.ExtremesRequested, outcomeDomain.facts.PriceExtremes),
		FloatingProfit:          floatingProfit,
		LiquidationPrice:        liquidation,
		EntrySlippagePercentage: entrySlippagePercentage,
		EntryNotional:           entryNotional,
		EntryMargin:             entryMargin,
		ImplausibleFeeFillIDs:   ledger.ImplausibleFeeFillIDs(contractPlausibleFeeRateBand),
	}

	switch {
	case isHeld:
		outcomeDto.ReturnOnMarginUnavailableReason = outcomeUnavailableNotClosed
	case entryMargin.IsPositive():
		returnOnMarginPercentage := netProfit.Div(entryMargin).Mul(tradeJournalHundredPercent).InexactFloat64()
		outcomeDto.ReturnOnMarginPercentage = &returnOnMarginPercentage
	}

	if !plannedRisk.Value().Valid {
		outcomeDto.RMultipleUnavailableReason = rMultipleUnavailableNoStopLoss
	}

	// Only a finished trade has a share captured; while held, the realised part is not the trade's result.
	if !isHeld && outcomeDto.Excursion.Available && outcomeDto.Excursion.FavorableProfit.IsPositive() {
		profitCaptureRate := grossProfit.Div(outcomeDto.Excursion.FavorableProfit).InexactFloat64()
		outcomeDto.ProfitCaptureRate = &profitCaptureRate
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

// ContractTradeResultsDomain hands closed contract trades to the shared win tally.
type ContractTradeResultsDomain struct {
	trades []ContractTradeRecordDto
}

func NewContractTradeResultsDomain(trades []ContractTradeRecordDto) ContractTradeResultsDomain {
	return ContractTradeResultsDomain{trades: trades}
}

func (resultsDomain ContractTradeResultsDomain) Tally() TradeWinTallyDomain {
	results := make([]TradeResultVo, 0, len(resultsDomain.trades))
	for _, trade := range resultsDomain.trades {
		results = append(results, TradeResultVo{
			NetProfit:               trade.Outcome.NetProfit,
			RMultiple:               trade.Outcome.RMultiple,
			EntrySlippagePercentage: trade.Outcome.EntrySlippagePercentage,
			Direction:               position.PositionDirectionVo(trade.Direction),
			FollowsTradingStrategy:  trade.TradingStrategyID != nil,
		})
	}

	return NewTradeWinTallyDomain(results)
}

// contractTradeRBuckets are the R distribution's bars; the first and last are open-ended.
var contractTradeRBuckets = []struct {
	label      string
	lowerBound float64
	upperBound float64
}{
	{label: "≤-1", lowerBound: -1e18, upperBound: -1},
	{label: "-1~0", lowerBound: -1, upperBound: 0},
	{label: "0~1", lowerBound: 0, upperBound: 1},
	{label: "1~2", lowerBound: 1, upperBound: 2},
	{label: "2~3", lowerBound: 2, upperBound: 3},
	{label: ">3", lowerBound: 3, upperBound: 1e18},
}

// ContractTradeStatisticsDomain sums up closed trades that already carry their outcomes; it never reads anything itself.
type ContractTradeStatisticsDomain struct {
	period string
	trades []ContractTradeRecordDto
}

// NewContractTradeStatisticsDomain orders trades by when they closed, which is the order the cumulative R curve is drawn in.
func NewContractTradeStatisticsDomain(period string, closedTrades []ContractTradeRecordDto) ContractTradeStatisticsDomain {
	orderedTrades := slices.Clone(closedTrades)
	slices.SortStableFunc(orderedTrades, func(earlier, later ContractTradeRecordDto) int {
		return earlier.ClosedAt.Compare(*later.ClosedAt)
	})

	return ContractTradeStatisticsDomain{period: period, trades: orderedTrades}
}

func (statisticsDomain ContractTradeStatisticsDomain) Statistics() ContractTradeStatisticsDto {
	statisticsDto := ContractTradeStatisticsDto{
		Period:           statisticsDomain.period,
		ClosedTradeCount: len(statisticsDomain.trades),
		NetProfit:        decimal.Zero,
		CumulativeR:      []ContractTradeCumulativeRPointDto{},
		MistakeCosts:     []ContractTradeMistakeCostDto{},
	}

	winningProfit := decimal.Zero
	losingLoss := decimal.Zero
	winningGrossProfit := decimal.Zero
	costs := decimal.Zero
	cumulativeRMultiple := 0.0
	bucketCounts := make([]int, len(contractTradeRBuckets))
	mistakeCostIndexByTag := map[uint]int{}
	tally := NewContractTradeResultsDomain(statisticsDomain.trades).Tally()

	for _, trade := range statisticsDomain.trades {
		outcome := trade.Outcome
		statisticsDto.NetProfit = statisticsDto.NetProfit.Add(outcome.NetProfit)
		costs = costs.Add(outcome.TotalFee)
		if outcome.Funding.Available && outcome.Funding.Amount.IsNegative() {
			costs = costs.Add(outcome.Funding.Amount.Neg())
		}

		if tally.IsWin(TradeResultVo{NetProfit: outcome.NetProfit}) {
			winningProfit = winningProfit.Add(outcome.NetProfit)
			winningGrossProfit = winningGrossProfit.Add(outcome.GrossProfit)
		} else {
			losingLoss = losingLoss.Add(outcome.NetProfit.Neg())
		}

		if outcome.RMultiple == nil {
			statisticsDto.RExcludedCount++
			continue
		}

		rMultiple := *outcome.RMultiple
		cumulativeRMultiple += rMultiple
		statisticsDto.CumulativeR = append(statisticsDto.CumulativeR, ContractTradeCumulativeRPointDto{
			TradeID:             trade.ID,
			ClosedAt:            *trade.ClosedAt,
			RMultiple:           rMultiple,
			CumulativeRMultiple: cumulativeRMultiple,
		})

		for bucketIndex, bucket := range contractTradeRBuckets {
			if rMultiple > bucket.lowerBound && rMultiple <= bucket.upperBound {
				bucketCounts[bucketIndex]++
			}
		}

		for _, mistakeTag := range trade.MistakeTags {
			costIndex, isCounted := mistakeCostIndexByTag[mistakeTag.ID]
			if !isCounted {
				costIndex = len(statisticsDto.MistakeCosts)
				mistakeCostIndexByTag[mistakeTag.ID] = costIndex
				statisticsDto.MistakeCosts = append(statisticsDto.MistakeCosts, ContractTradeMistakeCostDto{
					TagID: mistakeTag.ID, Name: mistakeTag.Name,
				})
			}
			statisticsDto.MistakeCosts[costIndex].TradeCount++
			statisticsDto.MistakeCosts[costIndex].TotalRMultiple += rMultiple
		}
	}

	statisticsDto.WinCount = tally.WinCount()
	statisticsDto.WinRate = tally.WinRate()
	statisticsDto.AverageRMultiple = tally.AverageRMultiple()
	statisticsDto.RDistribution = make([]ContractTradeRBucketDto, 0, len(contractTradeRBuckets))
	for bucketIndex, bucket := range contractTradeRBuckets {
		statisticsDto.RDistribution = append(statisticsDto.RDistribution, ContractTradeRBucketDto{
			Label: bucket.label, Count: bucketCounts[bucketIndex],
		})
	}

	slices.SortStableFunc(statisticsDto.MistakeCosts, func(earlier, later ContractTradeMistakeCostDto) int {
		return cmp.Compare(earlier.TotalRMultiple, later.TotalRMultiple)
	})

	if losingLoss.IsPositive() {
		profitFactor := winningProfit.Div(losingLoss).InexactFloat64()
		statisticsDto.ProfitFactor = &profitFactor
	}

	if winningGrossProfit.IsPositive() {
		feeToGrossProfitRatio := costs.Div(winningGrossProfit).InexactFloat64()
		statisticsDto.FeeToGrossProfitRatio = &feeToGrossProfitRatio
	}

	statisticsDto.EntrySlippageTradeCount = tally.EntrySlippageTradeCount()
	statisticsDto.AverageEntrySlippagePercentage = tally.AverageEntrySlippagePercentage()

	statisticsDto.WithTradingStrategy = statisticsDomain.groupStatisticsOf(tally.FollowingATradingStrategy(true))
	statisticsDto.SelfJudged = statisticsDomain.groupStatisticsOf(tally.FollowingATradingStrategy(false))

	return statisticsDto
}

func (statisticsDomain ContractTradeStatisticsDomain) groupStatisticsOf(
	tally TradeWinTallyDomain,
) ContractTradeGroupStatisticsDto {
	return ContractTradeGroupStatisticsDto{
		TradeCount:       tally.TradeCount(),
		WinRate:          tally.WinRate(),
		AverageRMultiple: tally.AverageRMultiple(),
	}
}
