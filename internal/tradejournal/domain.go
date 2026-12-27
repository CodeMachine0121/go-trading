package tradejournal

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// averagePriceScale keeps averages exact enough to multiply back into money without drifting a cent.
const averagePriceScale = 12

// TradeLedgerDomain is a trade's fills in the order they happened; it knows no market, so the contract and spot journals share it.
type TradeLedgerDomain struct {
	fills   []TradeLedgerFillVo
	wording TradeLedgerWordingVo
}

// NewTradeLedgerDomain orders entries before exits at the same instant so a same-second round trip never reads as selling what was not held.
func NewTradeLedgerDomain(fills []TradeLedgerFillVo, wording TradeLedgerWordingVo) TradeLedgerDomain {
	orderedFills := slices.Clone(fills)
	slices.SortStableFunc(orderedFills, func(earlier, later TradeLedgerFillVo) int {
		if byTime := earlier.FilledAt.Compare(later.FilledAt); byTime != 0 {
			return byTime
		}

		// "entry" sorts before "exit".
		return cmp.Compare(earlier.Kind, later.Kind)
	})

	return TradeLedgerDomain{fills: orderedFills, wording: wording}
}

func (ledgerDomain TradeLedgerDomain) EnteredQuantity() decimal.Decimal {
	return ledgerDomain.quantityOf(ContractTradeFillKindEntry)
}

func (ledgerDomain TradeLedgerDomain) ExitedQuantity() decimal.Decimal {
	return ledgerDomain.quantityOf(ContractTradeFillKindExit)
}

func (ledgerDomain TradeLedgerDomain) Position() decimal.Decimal {
	return ledgerDomain.EnteredQuantity().Sub(ledgerDomain.ExitedQuantity())
}

func (ledgerDomain TradeLedgerDomain) IsFlat() bool {
	return ledgerDomain.Position().IsZero()
}

func (ledgerDomain TradeLedgerDomain) AverageEntryPrice() decimal.Decimal {
	return ledgerDomain.averagePriceOf(ContractTradeFillKindEntry)
}

// AverageExitPrice is false until something has been sold back.
func (ledgerDomain TradeLedgerDomain) AverageExitPrice() (decimal.Decimal, bool) {
	if ledgerDomain.ExitedQuantity().IsZero() {
		return decimal.Zero, false
	}

	return ledgerDomain.averagePriceOf(ContractTradeFillKindExit), true
}

func (ledgerDomain TradeLedgerDomain) FirstEntryAt() time.Time {
	for _, fill := range ledgerDomain.fills {
		if fill.Kind == ContractTradeFillKindEntry {
			return fill.FilledAt
		}
	}

	return time.Time{}
}

func (ledgerDomain TradeLedgerDomain) FirstEntryPrice() decimal.Decimal {
	for _, fill := range ledgerDomain.fills {
		if fill.Kind == ContractTradeFillKindEntry {
			return fill.Price
		}
	}

	return decimal.Zero
}

func (ledgerDomain TradeLedgerDomain) LastFillAt() time.Time {
	if len(ledgerDomain.fills) == 0 {
		return time.Time{}
	}

	return ledgerDomain.fills[len(ledgerDomain.fills)-1].FilledAt
}

func (ledgerDomain TradeLedgerDomain) TotalFee() decimal.Decimal {
	totalFee := decimal.Zero
	for _, fill := range ledgerDomain.fills {
		totalFee = totalFee.Add(fill.Fee)
	}

	return totalFee
}

// ImplausibleFeeFillIDs are the fills whose fee falls outside the band; a zero fee is never one, since no rate or a free venue both write zero.
func (ledgerDomain TradeLedgerDomain) ImplausibleFeeFillIDs(band PlausibleFeeRateBandVo) []uint {
	fillIDs := []uint{}
	for _, fill := range ledgerDomain.fills {
		fillValue := fill.Price.Mul(fill.Quantity)
		if !fill.Fee.IsPositive() || !fillValue.IsPositive() {
			continue
		}

		feeRatePercentage := fill.Fee.Div(fillValue).Mul(tradeJournalHundredPercent)
		if feeRatePercentage.LessThan(band.LowestPercentage) || feeRatePercentage.GreaterThan(band.HighestPercentage) {
			fillIDs = append(fillIDs, fill.ID)
		}
	}

	return fillIDs
}

// EntryValue is what everything bought or opened cost before fees.
func (ledgerDomain TradeLedgerDomain) EntryValue() decimal.Decimal {
	return ledgerDomain.valueOf(ContractTradeFillKindEntry)
}

// GrossProfit is realised on what has been sold back, each exit measured from the average cost held at that moment.
func (ledgerDomain TradeLedgerDomain) GrossProfit(direction position.PositionDirectionVo) decimal.Decimal {
	realisedLongProfit, _ := ledgerDomain.averageCostWalk()
	if direction == position.PositionDirectionShort {
		return realisedLongProfit.Neg()
	}

	return realisedLongProfit
}

// ProfitAt is what the whole entered quantity would make at a price, which is how excursions are measured.
func (ledgerDomain TradeLedgerDomain) ProfitAt(
	direction position.PositionDirectionVo, price decimal.Decimal,
) decimal.Decimal {
	valueAtPrice := price.Mul(ledgerDomain.EnteredQuantity())
	if direction == position.PositionDirectionShort {
		return ledgerDomain.EntryValue().Sub(valueAtPrice)
	}

	return valueAtPrice.Sub(ledgerDomain.EntryValue())
}

// OpenProfitAt is what the quantity still held would make at a price, against the cost still held.
func (ledgerDomain TradeLedgerDomain) OpenProfitAt(
	direction position.PositionDirectionVo, price decimal.Decimal,
) decimal.Decimal {
	_, heldCost := ledgerDomain.averageCostWalk()
	openLongProfit := price.Mul(ledgerDomain.Position()).Sub(heldCost)
	if direction == position.PositionDirectionShort {
		return openLongProfit.Neg()
	}

	return openLongProfit
}

// PositionAt counts fills at the moment itself, as the venue does when funding settles.
func (ledgerDomain TradeLedgerDomain) PositionAt(moment time.Time) decimal.Decimal {
	position := decimal.Zero
	for _, fill := range ledgerDomain.fills {
		if fill.FilledAt.After(moment) {
			break
		}
		position = position.Add(ledgerDomain.signedQuantityOf(fill))
	}

	return position
}

// Validate checks the fills as a whole, because a fill that is fine alone can still sell back more than was held.
func (ledgerDomain TradeLedgerDomain) Validate(now time.Time) error {
	wording := ledgerDomain.wording

	for _, fill := range ledgerDomain.fills {
		if fill.Kind != ContractTradeFillKindEntry && fill.Kind != ContractTradeFillKindExit {
			return fmt.Errorf("%w: 只有%s與%s", wording.ValidationError, wording.Entry, wording.Exit)
		}
		if !fill.Price.IsPositive() || !fill.Quantity.IsPositive() {
			return fmt.Errorf("%w: %s與數量必須大於零", wording.ValidationError, wording.Price)
		}
		if fill.Fee.IsNegative() {
			return fmt.Errorf("%w: 手續費不得為負", wording.ValidationError)
		}
		if fill.FilledAt.After(now) {
			return fmt.Errorf("%w: 時間不能在未來", wording.ValidationError)
		}
	}

	if ledgerDomain.EnteredQuantity().IsZero() {
		return fmt.Errorf("%w: 一筆交易至少要有一筆%s；要整筆放棄請刪除交易", wording.ValidationError, wording.Entry)
	}

	firstEntryAt := ledgerDomain.FirstEntryAt()
	lastFillIndex := len(ledgerDomain.fills) - 1
	position := decimal.Zero
	for fillIndex, fill := range ledgerDomain.fills {
		if fill.Kind == ContractTradeFillKindExit && fill.FilledAt.Before(firstEntryAt) {
			return fmt.Errorf("%w: %s不能早於第一筆%s", wording.ValidationError, wording.Exit, wording.Entry)
		}

		if fill.Kind == ContractTradeFillKindExit && fill.Quantity.GreaterThan(position) {
			return fmt.Errorf("%w: %s數量超過目前%s %s%s",
				wording.ValidationError, wording.Exit, wording.Holding, position.String(), wording.OverExitAdvice)
		}

		position = position.Add(ledgerDomain.signedQuantityOf(fill))

		// A holding that empties before the last fill is two trades, and counting it as one skews every statistic.
		if position.IsZero() && fillIndex < lastFillIndex {
			return fmt.Errorf("%w: %s在最後一筆之前就已歸零，之後的紀錄請另開一筆交易",
				wording.ValidationError, wording.Holding)
		}
	}

	return nil
}

// averageCostWalk replays the fills in order at average cost, so an add after a partial exit never reprices what was already sold back.
func (ledgerDomain TradeLedgerDomain) averageCostWalk() (decimal.Decimal, decimal.Decimal) {
	realisedLongProfit := decimal.Zero
	heldCost := decimal.Zero
	heldQuantity := decimal.Zero
	for _, fill := range ledgerDomain.fills {
		fillValue := fill.Price.Mul(fill.Quantity)
		if fill.Kind == ContractTradeFillKindEntry {
			heldCost = heldCost.Add(fillValue)
			heldQuantity = heldQuantity.Add(fill.Quantity)
			continue
		}

		// The exit that empties the holding takes all remaining cost, so a closed trade's profit stays exact.
		soldCost := heldCost
		if fill.Quantity.LessThan(heldQuantity) {
			soldCost = heldCost.Mul(fill.Quantity).Div(heldQuantity)
		}
		realisedLongProfit = realisedLongProfit.Add(fillValue.Sub(soldCost))
		heldCost = heldCost.Sub(soldCost)
		heldQuantity = heldQuantity.Sub(fill.Quantity)
	}

	return realisedLongProfit, heldCost
}

func (ledgerDomain TradeLedgerDomain) quantityOf(kind ContractTradeFillKindVo) decimal.Decimal {
	quantity := decimal.Zero
	for _, fill := range ledgerDomain.fills {
		if fill.Kind == kind {
			quantity = quantity.Add(fill.Quantity)
		}
	}

	return quantity
}

func (ledgerDomain TradeLedgerDomain) valueOf(kind ContractTradeFillKindVo) decimal.Decimal {
	value := decimal.Zero
	for _, fill := range ledgerDomain.fills {
		if fill.Kind == kind {
			value = value.Add(fill.Price.Mul(fill.Quantity))
		}
	}

	return value
}

func (ledgerDomain TradeLedgerDomain) averagePriceOf(kind ContractTradeFillKindVo) decimal.Decimal {
	quantity := ledgerDomain.quantityOf(kind)
	if quantity.IsZero() {
		return decimal.Zero
	}

	return ledgerDomain.valueOf(kind).DivRound(quantity, averagePriceScale)
}

func (ledgerDomain TradeLedgerDomain) signedQuantityOf(fill TradeLedgerFillVo) decimal.Decimal {
	if fill.Kind == ContractTradeFillKindExit {
		return fill.Quantity.Neg()
	}

	return fill.Quantity
}

// PlannedRiskDomain is what the trade stood to lose at its planned stop, the unit every R multiple is measured in.
type PlannedRiskDomain struct {
	risk decimal.NullDecimal
}

// NewPlannedRiskDomain has no risk without a planned stop.
func NewPlannedRiskDomain(
	averageEntryPrice decimal.Decimal, enteredQuantity decimal.Decimal, plannedStopLossPrice decimal.NullDecimal,
) PlannedRiskDomain {
	if !plannedStopLossPrice.Valid {
		return PlannedRiskDomain{}
	}

	distance := averageEntryPrice.Sub(plannedStopLossPrice.Decimal).Abs()

	return PlannedRiskDomain{risk: decimal.NullDecimal{Decimal: distance.Mul(enteredQuantity), Valid: true}}
}

func (plannedRiskDomain PlannedRiskDomain) Value() decimal.NullDecimal {
	return plannedRiskDomain.risk
}

// RMultipleOf is nil without a positive risk, since there is then no unit to measure in.
func (plannedRiskDomain PlannedRiskDomain) RMultipleOf(profit decimal.Decimal) *float64 {
	if !plannedRiskDomain.risk.Valid || !plannedRiskDomain.risk.Decimal.IsPositive() {
		return nil
	}

	rMultiple := profit.Div(plannedRiskDomain.risk.Decimal).InexactFloat64()

	return &rMultiple
}

const (
	excursionUnavailableNoMarketData = "noMarketData"
	excursionUnavailableNotComputed  = "notComputed"
)

// TradeExcursionDomain measures how far the market ran against and for the trade while it was held, on the whole entered quantity.
type TradeExcursionDomain struct {
	ledger      TradeLedgerDomain
	direction   position.PositionDirectionVo
	plannedRisk PlannedRiskDomain
}

func NewTradeExcursionDomain(
	ledger TradeLedgerDomain, direction position.PositionDirectionVo, plannedRisk PlannedRiskDomain,
) TradeExcursionDomain {
	return TradeExcursionDomain{ledger: ledger, direction: direction, plannedRisk: plannedRisk}
}

// ExcursionFor is not computed where only a summary was asked for, and unavailable when the market left no candles for the holding.
func (excursionDomain TradeExcursionDomain) ExcursionFor(
	extremesRequested bool, priceExtremes kcandle.PriceExtremesVo,
) TradeExcursionDto {
	if !extremesRequested {
		return TradeExcursionDto{UnavailableReason: excursionUnavailableNotComputed}
	}
	if !priceExtremes.Has {
		return TradeExcursionDto{UnavailableReason: excursionUnavailableNoMarketData}
	}

	adversePrice := priceExtremes.LowestPrice
	favorablePrice := priceExtremes.HighestPrice
	if excursionDomain.direction == position.PositionDirectionShort {
		adversePrice, favorablePrice = favorablePrice, adversePrice
	}

	adverseProfit := excursionDomain.ledger.ProfitAt(excursionDomain.direction, adversePrice)
	favorableProfit := excursionDomain.ledger.ProfitAt(excursionDomain.direction, favorablePrice)

	return TradeExcursionDto{
		Available:          true,
		AdversePrice:       adversePrice,
		FavorablePrice:     favorablePrice,
		AdverseProfit:      adverseProfit,
		FavorableProfit:    favorableProfit,
		AdverseRMultiple:   excursionDomain.plannedRisk.RMultipleOf(adverseProfit),
		FavorableRMultiple: excursionDomain.plannedRisk.RMultipleOf(favorableProfit),
	}
}

const tradeStatisticsDefaultPeriod = "30d"

var tradeStatisticsPeriodDays = map[string]int{"7d": 7, "30d": 30, "90d": 90, "all": 0}

// TradeStatisticsPeriodDomain is how far back to look; all means no limit.
type TradeStatisticsPeriodDomain struct {
	value string
}

// NewTradeStatisticsPeriodDomain takes a blank period as the last thirty days and refuses an unknown one with the journal's own validation error.
func NewTradeStatisticsPeriodDomain(period string, validationError error) (TradeStatisticsPeriodDomain, error) {
	value := strings.TrimSpace(period)
	if value == "" {
		value = tradeStatisticsDefaultPeriod
	}

	if _, isKnown := tradeStatisticsPeriodDays[value]; !isKnown {
		return TradeStatisticsPeriodDomain{}, fmt.Errorf(
			"%w: 期間只有 7d、30d、90d 與 all", validationError)
	}

	return TradeStatisticsPeriodDomain{value: value}, nil
}

func (periodDomain TradeStatisticsPeriodDomain) Value() string {
	return periodDomain.value
}

// Since is nil for all.
func (periodDomain TradeStatisticsPeriodDomain) Since(now time.Time) *time.Time {
	days := tradeStatisticsPeriodDays[periodDomain.value]
	if days == 0 {
		return nil
	}

	since := now.UTC().AddDate(0, 0, -days)

	return &since
}

// TradeWinTallyDomain sums up closed trades of either journal, in the order given.
type TradeWinTallyDomain struct {
	results []TradeResultVo
}

func NewTradeWinTallyDomain(results []TradeResultVo) TradeWinTallyDomain {
	return TradeWinTallyDomain{results: results}
}

func (tallyDomain TradeWinTallyDomain) TradeCount() int {
	return len(tallyDomain.results)
}

func (tallyDomain TradeWinTallyDomain) WinCount() int {
	winCount := 0
	for _, result := range tallyDomain.results {
		if result.IsWin() {
			winCount++
		}
	}

	return winCount
}

// WinRate is nil for no trades, since no trades is not the same as no wins.
func (tallyDomain TradeWinTallyDomain) WinRate() *float64 {
	if len(tallyDomain.results) == 0 {
		return nil
	}

	winRate := float64(tallyDomain.WinCount()) / float64(len(tallyDomain.results))

	return &winRate
}

func (tallyDomain TradeWinTallyDomain) NetProfit() decimal.Decimal {
	netProfit := decimal.Zero
	for _, result := range tallyDomain.results {
		netProfit = netProfit.Add(result.NetProfit)
	}

	return netProfit
}

// ProfitFactor is what the wins made over what the other trades lost; it is nil when nothing lost.
func (tallyDomain TradeWinTallyDomain) ProfitFactor() *float64 {
	winningProfit, losingLoss := decimal.Zero, decimal.Zero
	for _, result := range tallyDomain.results {
		if result.IsWin() {
			winningProfit = winningProfit.Add(result.NetProfit)

			continue
		}
		losingLoss = losingLoss.Add(result.NetProfit.Neg())
	}

	if !losingLoss.IsPositive() {
		return nil
	}
	profitFactor := winningProfit.Div(losingLoss).InexactFloat64()

	return &profitFactor
}

// RMultiples leaves out trades without a planned stop.
func (tallyDomain TradeWinTallyDomain) RMultiples() TradeFiguresDomain {
	return tallyDomain.figuresOf(func(result TradeResultVo) *float64 { return result.RMultiple })
}

// AverageRMultiple is nil when no trade had a planned stop.
func (tallyDomain TradeWinTallyDomain) AverageRMultiple() *float64 {
	return tallyDomain.RMultiples().Average()
}

// RMultipleTradeCount is how many trades the average R stands on.
func (tallyDomain TradeWinTallyDomain) RMultipleTradeCount() int {
	return len(tallyDomain.RMultiples())
}

func (tallyDomain TradeWinTallyDomain) ReturnRates() TradeFiguresDomain {
	return tallyDomain.figuresOf(func(result TradeResultVo) *float64 { return result.ReturnRate })
}

func (tallyDomain TradeWinTallyDomain) AverageReturnRate() *float64 {
	return tallyDomain.ReturnRates().Average()
}

// EntrySlippagePercentages come only from trades started from a bot round, the only ones with a reference price to slip from.
func (tallyDomain TradeWinTallyDomain) EntrySlippagePercentages() TradeFiguresDomain {
	return tallyDomain.figuresOf(func(result TradeResultVo) *float64 { return result.EntrySlippagePercentage })
}

func (tallyDomain TradeWinTallyDomain) EntrySlippageTradeCount() int {
	return len(tallyDomain.EntrySlippagePercentages())
}

// AverageEntrySlippagePercentage is nil when no trade started from a bot round.
func (tallyDomain TradeWinTallyDomain) AverageEntrySlippagePercentage() *float64 {
	return tallyDomain.EntrySlippagePercentages().Average()
}

func (tallyDomain TradeWinTallyDomain) OfDirection(direction position.PositionDirectionVo) TradeWinTallyDomain {
	return tallyDomain.where(func(result TradeResultVo) bool {
		return result.Direction == direction
	})
}

func (tallyDomain TradeWinTallyDomain) FollowingATradingStrategy(following bool) TradeWinTallyDomain {
	return tallyDomain.where(func(result TradeResultVo) bool {
		return result.FollowsTradingStrategy == following
	})
}

func (tallyDomain TradeWinTallyDomain) ToSpotGroupDto() SpotTradeGroupStatisticsDto {
	return SpotTradeGroupStatisticsDto{
		TradeCount:        tallyDomain.TradeCount(),
		WinRate:           tallyDomain.WinRate(),
		AverageReturnRate: tallyDomain.AverageReturnRate(),
	}
}

func (tallyDomain TradeWinTallyDomain) ToContractGroupDto() ContractTradeGroupStatisticsDto {
	return ContractTradeGroupStatisticsDto{
		TradeCount:       tallyDomain.TradeCount(),
		WinRate:          tallyDomain.WinRate(),
		AverageRMultiple: tallyDomain.AverageRMultiple(),
	}
}

func (tallyDomain TradeWinTallyDomain) where(keeps func(result TradeResultVo) bool) TradeWinTallyDomain {
	return TradeWinTallyDomain{results: slices.DeleteFunc(slices.Clone(tallyDomain.results),
		func(result TradeResultVo) bool { return !keeps(result) })}
}

// figuresOf leaves out the trades that have none.
func (tallyDomain TradeWinTallyDomain) figuresOf(figureOf func(result TradeResultVo) *float64) TradeFiguresDomain {
	figures := make(TradeFiguresDomain, 0, len(tallyDomain.results))
	for _, result := range tallyDomain.results {
		if figure := figureOf(result); figure != nil {
			figures = append(figures, *figure)
		}
	}

	return figures
}

// TradeFiguresDomain is one figure of several trades, in the order of the trades.
type TradeFiguresDomain []float64

// Average is nil for no figures, since no figures is not the same as zero.
func (figures TradeFiguresDomain) Average() *float64 {
	if len(figures) == 0 {
		return nil
	}

	total := 0.0
	for _, figure := range figures {
		total += figure
	}
	average := total / float64(len(figures))

	return &average
}
