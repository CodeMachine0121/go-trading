package tradejournal

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

// spotTradeLedgerWording names a spot trade's entries and exits as buys and sells.
var spotTradeLedgerWording = TradeLedgerWordingVo{
	Entry:           "買進",
	Exit:            "賣出",
	Holding:         "持有",
	Price:           "價格",
	ValidationError: ErrSpotTradeValidation,
}

// SpotTradeRecordDomain is the only way a spot trade changes: bought first, sold later, never leveraged.
type SpotTradeRecordDomain struct {
	record SpotTradeRecord
}

func NewSpotTradeRecordDomain(record SpotTradeRecord) SpotTradeRecordDomain {
	return SpotTradeRecordDomain{record: record}
}

// NewOpeningSpotTradeRecordDomain opens a trade from its first buy; the symbol and its market arrive already confirmed.
func NewOpeningSpotTradeRecordDomain(
	ownerID uint, symbol string, market string, writeDto SpotTradeRecordWriteDto,
	firstBuyFill SpotTradeFill, setupTags []TradeTag, now time.Time,
) (SpotTradeRecordDomain, error) {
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
			OwnerID:           ownerID,
			Symbol:            symbol,
			Market:            string(NewSpotTradeMarketDomain(market).Market()),
			Status:            string(SpotTradeStatusOpen),
			TradingStrategyID: writeDto.TradingStrategyID,
		},
	}
	if fillError := recordDomain.settle([]SpotTradeFill{firstBuyFill}, now); fillError != nil {
		return SpotTradeRecordDomain{}, fillError
	}

	if planError := recordDomain.AmendPlan(writeDto.Plan); planError != nil {
		return SpotTradeRecordDomain{}, planError
	}

	if tagError := recordDomain.AssignSetupTags(setupTags); tagError != nil {
		return SpotTradeRecordDomain{}, tagError
	}

	return recordDomain, nil
}

func (recordDomain SpotTradeRecordDomain) Ledger() TradeLedgerDomain {
	return recordDomain.ledgerOf(recordDomain.record.Fills)
}

func (recordDomain SpotTradeRecordDomain) MarketDomain() SpotTradeMarketDomain {
	return NewSpotTradeMarketDomain(recordDomain.record.Market)
}

func (recordDomain SpotTradeRecordDomain) IsOpen() bool {
	return recordDomain.record.Status == string(SpotTradeStatusOpen)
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
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 這筆交易已經平倉，不能再加買進或賣出", ErrSpotTradeLocked)
	}

	return recordDomain.settle(append(slices.Clone(recordDomain.record.Fills), fill), now)
}

// AddFills adds every fill in order or none of them: the first rejection leaves the trade exactly as it was.
func (recordDomain *SpotTradeRecordDomain) AddFills(fills []SpotTradeFill, now time.Time) error {
	if len(fills) == 0 || len(fills) > maximumFillsPerSubmission {
		return fmt.Errorf("%w: 一次要加 1 到 %d 筆買賣", ErrSpotTradeValidation, maximumFillsPerSubmission)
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
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後買賣已鎖定，可以加附註或刪除整筆重記", ErrSpotTradeLocked)
	}

	index, findError := recordDomain.indexOfFill(fillID)
	if findError != nil {
		return findError
	}

	amendedFills := slices.Clone(recordDomain.record.Fills)
	fill.ID = fillID
	fill.SpotTradeRecordID = recordDomain.record.ID
	amendedFills[index] = fill

	return recordDomain.settle(amendedFills, now)
}

func (recordDomain *SpotTradeRecordDomain) RemoveFill(fillID uint, now time.Time) error {
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後買賣已鎖定，可以加附註或刪除整筆重記", ErrSpotTradeLocked)
	}

	index, findError := recordDomain.indexOfFill(fillID)
	if findError != nil {
		return findError
	}

	return recordDomain.settle(slices.Delete(slices.Clone(recordDomain.record.Fills), index, index+1), now)
}

func (recordDomain SpotTradeRecordDomain) indexOfFill(fillID uint) (int, error) {
	index := slices.IndexFunc(recordDomain.record.Fills, func(fill SpotTradeFill) bool {
		return fill.ID == fillID
	})
	if index < 0 {
		return -1, fmt.Errorf("%w: 這筆交易沒有識別碼為 %d 的買賣", ErrSpotTradeValidation, fillID)
	}

	return index, nil
}

// settle takes the fills only when they still make one trade, and closes it the moment nothing is held, dated by the last sell.
func (recordDomain *SpotTradeRecordDomain) settle(fills []SpotTradeFill, now time.Time) error {
	marketDomain := recordDomain.MarketDomain()
	for _, fill := range fills {
		if quantityError := marketDomain.RequireQuantity(fill.Quantity); quantityError != nil {
			return quantityError
		}
	}

	ledger := recordDomain.ledgerOf(fills)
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
		recordDomain.record.Status = string(SpotTradeStatusClosed)
		recordDomain.record.ClosedAt = &closedAt
	}

	return nil
}

func (recordDomain *SpotTradeRecordDomain) AmendPlan(planDto SpotTradePlanWriteDto) error {
	if !recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後計畫已鎖定，可以加附註", ErrSpotTradeLocked)
	}

	if planDto.Confidence != nil && (*planDto.Confidence < 1 || *planDto.Confidence > 5) {
		return fmt.Errorf("%w: 信心只能是 1 到 5", ErrSpotTradeValidation)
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
	trimmedContent := strings.TrimSpace(content)
	if trimmedContent == "" {
		return fmt.Errorf("%w: 附註不得為空白", ErrSpotTradeValidation)
	}

	recordDomain.record.Notes = append(recordDomain.record.Notes, SpotTradeNote{
		SpotTradeRecordID: recordDomain.record.ID,
		Content:           trimmedContent,
		CreatedAt:         now.UTC(),
	})

	return nil
}

func (recordDomain *SpotTradeRecordDomain) WriteReview(
	reviewDto SpotTradeReviewWriteDto, mistakeTags []TradeTag, now time.Time,
) error {
	if recordDomain.IsOpen() {
		return fmt.Errorf("%w: 平倉後才能檢討", ErrSpotTradeValidation)
	}

	if reviewDto.ExecutionScore < 1 || reviewDto.ExecutionScore > 5 {
		return fmt.Errorf("%w: 執行評分只能是 1 到 5", ErrSpotTradeValidation)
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
	recordDomain.record.Status = string(SpotTradeStatusReviewed)

	return nil
}

func (recordDomain *SpotTradeRecordDomain) AssignSetupTags(setupTags []TradeTag) error {
	return recordDomain.replaceTagsOfKind(TradeTagKindSetup, setupTags)
}

// replaceTagsOfKind leaves the other kind of tag alone, since setup tags and mistake tags are written at different moments.
func (recordDomain *SpotTradeRecordDomain) replaceTagsOfKind(kind TradeTagKindVo, tags []TradeTag) error {
	for _, tag := range tags {
		if tag.Kind != string(kind) {
			return fmt.Errorf("%w: 標籤「%s」不能用在這裡", ErrSpotTradeValidation, tag.Name)
		}
	}

	keptTags := slices.DeleteFunc(slices.Clone(recordDomain.record.Tags), func(tag TradeTag) bool {
		return tag.Kind == string(kind)
	})
	recordDomain.record.Tags = slices.Concat(keptTags, tags)

	return nil
}

func (recordDomain SpotTradeRecordDomain) ToEntity() SpotTradeRecord {
	return recordDomain.record
}

func (recordDomain SpotTradeRecordDomain) ledgerOf(fills []SpotTradeFill) TradeLedgerDomain {
	ledgerFills := make([]TradeLedgerFillVo, 0, len(fills))
	for _, fill := range fills {
		ledgerFills = append(ledgerFills, fill.ToTradeLedgerFillVo())
	}

	return NewTradeLedgerDomain(ledgerFills, spotTradeLedgerWording)
}

// ErrSpotTradeValidation is the single sentinel for every spot trade rule violation; the wrapped message names the rule.
var ErrSpotTradeValidation = errors.New("spot trade validation failed")

// ErrSpotTradeNotFound also covers trades owned by someone else so identifiers can't be probed for existence.
var ErrSpotTradeNotFound = errors.New("spot trade not found")

func SpotTradeNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到這筆交易（識別碼 %d）", ErrSpotTradeNotFound, id)
}

// ErrSpotTradeOpenHoldingExists keeps one holding per symbol, so buying more is added to it.
var ErrSpotTradeOpenHoldingExists = errors.New("spot trade open holding exists")

// SpotTradeOpenHoldingExistsError carries the open trade so a caller can send the person straight to it.
type SpotTradeOpenHoldingExistsError struct {
	OpenTradeID uint
	message     string
}

func (openHoldingError SpotTradeOpenHoldingExistsError) Error() string {
	return openHoldingError.message
}

func (openHoldingError SpotTradeOpenHoldingExistsError) Unwrap() error {
	return ErrSpotTradeOpenHoldingExists
}

// SpotTradeOpenHoldingExists leaves OpenTradeID zero when the database refused a racing second trade before its identifier was known.
func SpotTradeOpenHoldingExists(symbol string, openTradeID uint) error {
	if openTradeID == 0 {
		return SpotTradeOpenHoldingExistsError{message: fmt.Sprintf("%s: %s 已有一筆持有中的交易，請在那一筆加買進",
			ErrSpotTradeOpenHoldingExists, symbol)}
	}

	return SpotTradeOpenHoldingExistsError{OpenTradeID: openTradeID, message: fmt.Sprintf(
		"%s: %s 已有持有中的 #%d，請在那一筆加買進", ErrSpotTradeOpenHoldingExists, symbol, openTradeID)}
}

// ErrSpotTradeLocked refuses changes to a closed trade's plan and fills so it keeps showing what the person meant then.
var ErrSpotTradeLocked = errors.New("spot trade locked")

// cryptoPrefillQuantityDecimals is how finely a prefilled crypto quantity is floored; the person corrects it to the venue's step.
const cryptoPrefillQuantityDecimals = 8

// SpotTradeMarketDomain is what a spot trade's market decides: the money it counts in and how its quantities are written.
type SpotTradeMarketDomain struct {
	market market.MarketVo
}

// NewSpotTradeMarketDomain reads an absent or unknown market as crypto, as the symbol registry does.
func NewSpotTradeMarketDomain(storedMarket string) SpotTradeMarketDomain {
	if market.MarketVo(storedMarket) == market.MarketTaiwanStock {
		return SpotTradeMarketDomain{market: market.MarketTaiwanStock}
	}

	return SpotTradeMarketDomain{market: market.MarketCrypto}
}

func (marketDomain SpotTradeMarketDomain) Market() market.MarketVo {
	return marketDomain.market
}

func (marketDomain SpotTradeMarketDomain) Currency() string {
	if marketDomain.market == market.MarketTaiwanStock {
		return "TWD"
	}

	return "USDT"
}

// RequireQuantity refuses part of a share, since Taiwan stock is counted in whole shares.
func (marketDomain SpotTradeMarketDomain) RequireQuantity(quantity decimal.Decimal) error {
	if marketDomain.market == market.MarketTaiwanStock && !quantity.Equal(quantity.Truncate(0)) {
		return fmt.Errorf("%w: 台股數量以股計，必須是整數", ErrSpotTradeValidation)
	}

	return nil
}

// PrefillQuantityOf floors what a stake buys at a price: whole shares for Taiwan stock, eight decimals for crypto.
func (marketDomain SpotTradeMarketDomain) PrefillQuantityOf(stake decimal.Decimal, price decimal.Decimal) decimal.Decimal {
	decimals := int32(cryptoPrefillQuantityDecimals)
	if marketDomain.market == market.MarketTaiwanStock {
		decimals = 0
	}

	return stake.DivRound(price, decimals+4).Truncate(decimals)
}

// SpotTradeOutcomeDomain puts a spot trade's buys, sells, plan and market facts together into what it came to; spot is only ever long.
type SpotTradeOutcomeDomain struct {
	record SpotTradeRecord
	ledger TradeLedgerDomain
	facts  SpotTradeMarketFactsVo
}

func NewSpotTradeOutcomeDomain(recordDomain SpotTradeRecordDomain, facts SpotTradeMarketFactsVo) SpotTradeOutcomeDomain {
	return SpotTradeOutcomeDomain{record: recordDomain.record, ledger: recordDomain.Ledger(), facts: facts}
}

func (outcomeDomain SpotTradeOutcomeDomain) Outcome() SpotTradeOutcomeDto {
	ledger := outcomeDomain.ledger
	grossProfit := ledger.GrossProfit(position.PositionDirectionLong)
	totalFee := ledger.TotalFee()
	netProfit := grossProfit.Sub(totalFee)
	buyCost := ledger.EntryValue()
	plannedRisk := NewPlannedRiskDomain(
		ledger.AverageEntryPrice(), ledger.EnteredQuantity(), outcomeDomain.record.PlannedStopLossPrice)
	isHeld := outcomeDomain.record.Status == string(SpotTradeStatusOpen)

	floatingProfit := TradeFloatingDto{UnavailableReason: outcomeUnavailableNotOpen}
	if isHeld && !outcomeDomain.facts.HasLatestPrice {
		floatingProfit = TradeFloatingDto{UnavailableReason: outcomeUnavailableNoLatestPrice}
	}
	if isHeld && outcomeDomain.facts.HasLatestPrice {
		floatingProfit = TradeFloatingDto{
			Available: true,
			Price:     outcomeDomain.facts.LatestPrice,
			Amount:    ledger.OpenProfitAt(position.PositionDirectionLong, outcomeDomain.facts.LatestPrice),
		}
	}

	// Slippage is positive when the buy was dearer than the bot's reference price.
	entrySlippagePercentage := (*float64)(nil)
	referencePrice := outcomeDomain.record.SourceReferencePrice
	if referencePrice.Valid && referencePrice.Decimal.IsPositive() {
		slippagePercentage := ledger.AverageEntryPrice().Sub(referencePrice.Decimal).
			Div(referencePrice.Decimal).Mul(tradeJournalHundredPercent).InexactFloat64()
		entrySlippagePercentage = &slippagePercentage
	}

	outcomeDto := SpotTradeOutcomeDto{
		GrossProfit: grossProfit,
		TotalFee:    totalFee,
		NetProfit:   netProfit,
		BuyCost:     buyCost,
		PlannedRisk: plannedRisk.Value(),
		RMultiple:   plannedRisk.RMultipleOf(netProfit),
		Excursion: NewTradeExcursionDomain(ledger, position.PositionDirectionLong, plannedRisk).
			ExcursionFor(outcomeDomain.facts.ExtremesRequested, outcomeDomain.facts.PriceExtremes),
		FloatingProfit:          floatingProfit,
		EntrySlippagePercentage: entrySlippagePercentage,
	}

	if buyCost.IsPositive() {
		returnRate := netProfit.Div(buyCost).InexactFloat64()
		outcomeDto.ReturnRate = &returnRate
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
	spotTradePrefillModeNewTrade      = "newTrade"
	spotTradePrefillModeAddBuyFill    = "addBuyFill"
	spotTradePrefillModeAddSellFill   = "addSellFill"
	spotTradePrefillModeNoOpenHolding = "noOpenHolding"
)

// SpotTradePrefillDomain turns one remembered spot bot round into a form to confirm; it reads the round as it was, never the bot's settings today.
type SpotTradePrefillDomain struct {
	round        JournalLinkRoundDto
	marketDomain SpotTradeMarketDomain
}

func NewSpotTradePrefillDomain(round JournalLinkRoundDto, market string) SpotTradePrefillDomain {
	return SpotTradePrefillDomain{round: round, marketDomain: NewSpotTradeMarketDomain(market)}
}

// Prefill adds to the trade already held when there is one; an exit with nothing held says so instead of inventing a sale.
func (prefillDomain SpotTradePrefillDomain) Prefill(openTrade SpotTradeRecord, hasOpenTrade bool) SpotTradePrefillDto {
	round := prefillDomain.round
	tradingStrategyID := round.TradingStrategyID
	isExit := round.Result == string(strategybot.StrategyBotRoundResultSell)

	prefillDto := SpotTradePrefillDto{
		Mode:                   spotTradePrefillModeNewTrade,
		StrategyBotID:          round.StrategyBotID,
		StrategyBotName:        round.StrategyBotName,
		RunNumber:              round.RunNumber,
		RanAt:                  round.RanAt,
		Signal:                 string(strategybot.StrategyBotRoundResultBuy),
		Symbol:                 round.Symbol,
		Market:                 string(prefillDomain.marketDomain.Market()),
		Price:                  round.ReferencePrice,
		TradingStrategyID:      &tradingStrategyID,
		PriceNeedsConfirmation: true,
	}

	if !round.ReferencePrice.Valid {
		prefillDto.MissingReferenceReason = missingReferenceRoundPredatesReferencePrices
	}

	if isExit {
		prefillDto.Signal = string(strategybot.StrategyBotRoundResultSell)
		if !hasOpenTrade {
			prefillDto.Mode = spotTradePrefillModeNoOpenHolding

			return prefillDto
		}

		openTradeID := openTrade.ID
		prefillDto.Mode = spotTradePrefillModeAddSellFill
		prefillDto.TargetTradeID = &openTradeID
		prefillDto.Quantity = decimal.NewNullDecimal(NewSpotTradeRecordDomain(openTrade).Ledger().Position())

		return prefillDto
	}

	prefillDto.PlannedStopLossPrice = round.SuggestedStopLossPrice
	prefillDto.PlannedTakeProfitPrice = round.SuggestedTakeProfitPrice
	if round.SuggestedStake.Valid && round.ReferencePrice.Valid && round.ReferencePrice.Decimal.IsPositive() {
		prefillDto.Quantity = decimal.NewNullDecimal(
			prefillDomain.marketDomain.PrefillQuantityOf(round.SuggestedStake.Decimal, round.ReferencePrice.Decimal))
	}

	if hasOpenTrade {
		openTradeID := openTrade.ID
		prefillDto.Mode = spotTradePrefillModeAddBuyFill
		prefillDto.TargetTradeID = &openTradeID
	}

	return prefillDto
}

// SpotTradeResultsDomain hands closed spot trades to the shared win tally.
type SpotTradeResultsDomain struct {
	trades []SpotTradeRecordDto
}

func NewSpotTradeResultsDomain(trades []SpotTradeRecordDto) SpotTradeResultsDomain {
	return SpotTradeResultsDomain{trades: trades}
}

func (resultsDomain SpotTradeResultsDomain) Tally() TradeWinTallyDomain {
	results := make([]TradeResultVo, 0, len(resultsDomain.trades))
	for _, trade := range resultsDomain.trades {
		results = append(results, TradeResultVo{
			NetProfit:               trade.Outcome.NetProfit,
			RMultiple:               trade.Outcome.RMultiple,
			ReturnRate:              trade.Outcome.ReturnRate,
			EntrySlippagePercentage: trade.Outcome.EntrySlippagePercentage,
			Direction:               position.PositionDirectionLong,
			FollowsTradingStrategy:  trade.TradingStrategyID != nil,
		})
	}

	return NewTradeWinTallyDomain(results)
}

// spotTradeReturnBuckets are the return distribution's bars; the first and last are open-ended.
var spotTradeReturnBuckets = []struct {
	label      string
	lowerBound float64
	upperBound float64
}{
	{label: "≤-10%", lowerBound: -1e18, upperBound: -0.10},
	{label: "-10%~-5%", lowerBound: -0.10, upperBound: -0.05},
	{label: "-5%~0%", lowerBound: -0.05, upperBound: 0},
	{label: "0%~5%", lowerBound: 0, upperBound: 0.05},
	{label: "5%~10%", lowerBound: 0.05, upperBound: 0.10},
	{label: ">10%", lowerBound: 0.10, upperBound: 1e18},
}

// spotTradeStatisticsMarkets fixes the groups and their order, so a market with nothing closed still shows as such.
var spotTradeStatisticsMarkets = []market.MarketVo{market.MarketTaiwanStock, market.MarketCrypto}

// SpotTradeStatisticsDomain sums up closed spot trades that already carry their outcomes, one group per market.
type SpotTradeStatisticsDomain struct {
	period string
	trades []SpotTradeRecordDto
}

// NewSpotTradeStatisticsDomain orders trades by when they closed, which is the order the cumulative profit is drawn in.
func NewSpotTradeStatisticsDomain(period string, closedTrades []SpotTradeRecordDto) SpotTradeStatisticsDomain {
	orderedTrades := slices.Clone(closedTrades)
	slices.SortStableFunc(orderedTrades, func(earlier, later SpotTradeRecordDto) int {
		return earlier.ClosedAt.Compare(*later.ClosedAt)
	})

	return SpotTradeStatisticsDomain{period: period, trades: orderedTrades}
}

func (statisticsDomain SpotTradeStatisticsDomain) Statistics() SpotTradeStatisticsDto {
	statisticsDto := SpotTradeStatisticsDto{
		Period:  statisticsDomain.period,
		Markets: make([]SpotTradeMarketStatisticsDto, 0, len(spotTradeStatisticsMarkets)),
	}

	for _, market := range spotTradeStatisticsMarkets {
		marketTrades := slices.DeleteFunc(slices.Clone(statisticsDomain.trades), func(trade SpotTradeRecordDto) bool {
			return trade.Market != string(market)
		})
		tally := NewSpotTradeResultsDomain(marketTrades).Tally()
		marketStatistics := SpotTradeMarketStatisticsDto{
			Market:                         string(market),
			Currency:                       NewSpotTradeMarketDomain(string(market)).Currency(),
			ClosedTradeCount:               tally.TradeCount(),
			WinCount:                       tally.WinCount(),
			WinRate:                        tally.WinRate(),
			NetProfit:                      decimal.Zero,
			AverageReturnRate:              tally.AverageReturnRate(),
			AverageRMultiple:               tally.AverageRMultiple(),
			RTradeCount:                    tally.RMultipleTradeCount(),
			CumulativeProfit:               []SpotTradeCumulativeProfitPointDto{},
			MistakeCosts:                   []SpotTradeMistakeCostDto{},
			AverageEntrySlippagePercentage: tally.AverageEntrySlippagePercentage(),
			EntrySlippageTradeCount:        tally.EntrySlippageTradeCount(),
			WithTradingStrategy:            statisticsDomain.groupStatisticsOf(tally.FollowingATradingStrategy(true)),
			SelfJudged:                     statisticsDomain.groupStatisticsOf(tally.FollowingATradingStrategy(false)),
		}

		winningProfit := decimal.Zero
		losingLoss := decimal.Zero
		bucketCounts := make([]int, len(spotTradeReturnBuckets))
		mistakeTradesByTag := map[uint][]SpotTradeRecordDto{}

		for _, trade := range marketTrades {
			outcome := trade.Outcome
			marketStatistics.NetProfit = marketStatistics.NetProfit.Add(outcome.NetProfit)
			marketStatistics.CumulativeProfit = append(marketStatistics.CumulativeProfit, SpotTradeCumulativeProfitPointDto{
				TradeID:             trade.ID,
				ClosedAt:            *trade.ClosedAt,
				NetProfit:           outcome.NetProfit,
				CumulativeNetProfit: marketStatistics.NetProfit,
			})

			if tally.IsWin(TradeResultVo{NetProfit: outcome.NetProfit}) {
				winningProfit = winningProfit.Add(outcome.NetProfit)
			} else {
				losingLoss = losingLoss.Add(outcome.NetProfit.Neg())
			}

			if outcome.ReturnRate != nil {
				for bucketIndex, bucket := range spotTradeReturnBuckets {
					if *outcome.ReturnRate > bucket.lowerBound && *outcome.ReturnRate <= bucket.upperBound {
						bucketCounts[bucketIndex]++
					}
				}
			}

			for _, mistakeTag := range trade.MistakeTags {
				if _, isCounted := mistakeTradesByTag[mistakeTag.ID]; !isCounted {
					marketStatistics.MistakeCosts = append(marketStatistics.MistakeCosts, SpotTradeMistakeCostDto{
						TagID: mistakeTag.ID, Name: mistakeTag.Name, TotalNetProfit: decimal.Zero,
					})
				}
				mistakeTradesByTag[mistakeTag.ID] = append(mistakeTradesByTag[mistakeTag.ID], trade)
			}
		}

		for costIndex, mistakeCost := range marketStatistics.MistakeCosts {
			taggedTrades := mistakeTradesByTag[mistakeCost.TagID]
			for _, trade := range taggedTrades {
				marketStatistics.MistakeCosts[costIndex].TotalNetProfit =
					marketStatistics.MistakeCosts[costIndex].TotalNetProfit.Add(trade.Outcome.NetProfit)
			}
			marketStatistics.MistakeCosts[costIndex].TradeCount = len(taggedTrades)
			marketStatistics.MistakeCosts[costIndex].AverageReturnRate = NewSpotTradeResultsDomain(taggedTrades).Tally().AverageReturnRate()
		}
		slices.SortStableFunc(marketStatistics.MistakeCosts, func(earlier, later SpotTradeMistakeCostDto) int {
			return earlier.TotalNetProfit.Cmp(later.TotalNetProfit)
		})

		marketStatistics.ReturnDistribution = make([]SpotTradeReturnBucketDto, 0, len(spotTradeReturnBuckets))
		for bucketIndex, bucket := range spotTradeReturnBuckets {
			marketStatistics.ReturnDistribution = append(marketStatistics.ReturnDistribution, SpotTradeReturnBucketDto{
				Label: bucket.label, Count: bucketCounts[bucketIndex],
			})
		}

		if losingLoss.IsPositive() {
			profitFactor := winningProfit.Div(losingLoss).InexactFloat64()
			marketStatistics.ProfitFactor = &profitFactor
		}

		statisticsDto.Markets = append(statisticsDto.Markets, marketStatistics)
	}

	return statisticsDto
}

func (statisticsDomain SpotTradeStatisticsDomain) groupStatisticsOf(tally TradeWinTallyDomain) SpotTradeGroupStatisticsDto {
	return SpotTradeGroupStatisticsDto{
		TradeCount:        tally.TradeCount(),
		WinRate:           tally.WinRate(),
		AverageReturnRate: tally.AverageReturnRate(),
	}
}
