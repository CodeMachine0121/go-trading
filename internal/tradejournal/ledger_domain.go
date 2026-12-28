package tradejournal

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// averagePriceScale keeps averages exact enough to multiply back into money without drifting a cent.
const averagePriceScale = 12

// TradeLedgerDomain is a trade's fills in the order they happened; it knows no market, so the contract and spot
// journals share it.
type TradeLedgerDomain struct {
	fills   []TradeLedgerFillVo
	wording TradeLedgerWordingVo
}

// NewTradeLedgerDomain orders entries before exits at the same instant so a same-second round trip never reads as
// selling what was not held.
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

func (t TradeLedgerDomain) EnteredQuantity() decimal.Decimal {
	return t.quantityOf(ContractTradeFillKindEntry)
}

func (t TradeLedgerDomain) ExitedQuantity() decimal.Decimal {
	return t.quantityOf(ContractTradeFillKindExit)
}

func (t TradeLedgerDomain) Position() decimal.Decimal {
	return t.EnteredQuantity().Sub(t.ExitedQuantity())
}

func (t TradeLedgerDomain) IsFlat() bool {
	return t.Position().IsZero()
}

func (t TradeLedgerDomain) AverageEntryPrice() decimal.Decimal {
	return t.averagePriceOf(ContractTradeFillKindEntry)
}

// AverageExitPrice is false until something has been sold back.
func (t TradeLedgerDomain) AverageExitPrice() (decimal.Decimal, bool) {
	if t.ExitedQuantity().IsZero() {
		return decimal.Zero, false
	}

	return t.averagePriceOf(ContractTradeFillKindExit), true
}

func (t TradeLedgerDomain) FirstEntryAt() time.Time {
	for _, fill := range t.fills {
		if fill.Kind == ContractTradeFillKindEntry {
			return fill.FilledAt
		}
	}

	return time.Time{}
}

func (t TradeLedgerDomain) FirstEntryPrice() decimal.Decimal {
	for _, fill := range t.fills {
		if fill.Kind == ContractTradeFillKindEntry {
			return fill.Price
		}
	}

	return decimal.Zero
}

func (t TradeLedgerDomain) LastFillAt() time.Time {
	if len(t.fills) == 0 {
		return time.Time{}
	}

	return t.fills[len(t.fills)-1].FilledAt
}

func (t TradeLedgerDomain) TotalFee() decimal.Decimal {
	totalFee := decimal.Zero
	for _, fill := range t.fills {
		totalFee = totalFee.Add(fill.Fee)
	}

	return totalFee
}

// ImplausibleFeeFillIDs are the fills whose fee falls outside the band; a zero fee is never one, since no rate or a
// free venue both write zero.
func (t TradeLedgerDomain) ImplausibleFeeFillIDs(band PlausibleFeeRateBandVo) []uint {
	fillIDs := []uint{}
	for _, fill := range t.fills {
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
func (t TradeLedgerDomain) EntryValue() decimal.Decimal {
	return t.valueOf(ContractTradeFillKindEntry)
}

// GrossProfit is realised on what has been sold back, each exit measured from the average cost held at that moment.
func (t TradeLedgerDomain) GrossProfit(direction position.PositionDirectionVo) decimal.Decimal {
	realisedLongProfit, _ := t.averageCostWalk()
	if direction == position.PositionDirectionShort {
		return realisedLongProfit.Neg()
	}

	return realisedLongProfit
}

// ProfitAt is what the whole entered quantity would make at a price, which is how excursions are measured.
func (t TradeLedgerDomain) ProfitAt(
	direction position.PositionDirectionVo, price decimal.Decimal,
) decimal.Decimal {
	valueAtPrice := price.Mul(t.EnteredQuantity())
	if direction == position.PositionDirectionShort {
		return t.EntryValue().Sub(valueAtPrice)
	}

	return valueAtPrice.Sub(t.EntryValue())
}

// OpenProfitAt is what the quantity still held would make at a price, against the cost still held.
func (t TradeLedgerDomain) OpenProfitAt(
	direction position.PositionDirectionVo, price decimal.Decimal,
) decimal.Decimal {
	_, heldCost := t.averageCostWalk()
	openLongProfit := price.Mul(t.Position()).Sub(heldCost)
	if direction == position.PositionDirectionShort {
		return openLongProfit.Neg()
	}

	return openLongProfit
}

// PositionAt counts fills at the moment itself, as the venue does when funding settles.
func (t TradeLedgerDomain) PositionAt(moment time.Time) decimal.Decimal {
	position := decimal.Zero
	for _, fill := range t.fills {
		if fill.FilledAt.After(moment) {
			break
		}
		position = position.Add(t.signedQuantityOf(fill))
	}

	return position
}

// Validate checks the fills as a whole, because a fill that is fine alone can still sell back more than was held.
func (t TradeLedgerDomain) Validate(now time.Time) error {
	wording := t.wording

	for _, fill := range t.fills {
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

	if t.EnteredQuantity().IsZero() {
		return fmt.Errorf("%w: 一筆交易至少要有一筆%s；要整筆放棄請刪除交易", wording.ValidationError, wording.Entry)
	}

	firstEntryAt := t.FirstEntryAt()
	lastFillIndex := len(t.fills) - 1
	position := decimal.Zero
	for fillIndex, fill := range t.fills {
		if fill.Kind == ContractTradeFillKindExit && fill.FilledAt.Before(firstEntryAt) {
			return fmt.Errorf("%w: %s不能早於第一筆%s", wording.ValidationError, wording.Exit, wording.Entry)
		}

		if fill.Kind == ContractTradeFillKindExit && fill.Quantity.GreaterThan(position) {
			return fmt.Errorf("%w: %s數量超過目前%s %s%s",
				wording.ValidationError, wording.Exit, wording.Holding, position.String(), wording.OverExitAdvice)
		}

		position = position.Add(t.signedQuantityOf(fill))

		// A holding that empties before the last fill is two trades, and counting it as one skews every statistic.
		if position.IsZero() && fillIndex < lastFillIndex {
			return fmt.Errorf("%w: %s在最後一筆之前就已歸零，之後的紀錄請另開一筆交易",
				wording.ValidationError, wording.Holding)
		}
	}

	return nil
}

// averageCostWalk replays the fills in order at average cost, so an add after a partial exit never reprices what was
// already sold back.
func (t TradeLedgerDomain) averageCostWalk() (decimal.Decimal, decimal.Decimal) {
	realisedLongProfit := decimal.Zero
	heldCost := decimal.Zero
	heldQuantity := decimal.Zero
	for _, fill := range t.fills {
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

func (t TradeLedgerDomain) quantityOf(kind ContractTradeFillKindVo) decimal.Decimal {
	quantity := decimal.Zero
	for _, fill := range t.fills {
		if fill.Kind == kind {
			quantity = quantity.Add(fill.Quantity)
		}
	}

	return quantity
}

func (t TradeLedgerDomain) valueOf(kind ContractTradeFillKindVo) decimal.Decimal {
	value := decimal.Zero
	for _, fill := range t.fills {
		if fill.Kind == kind {
			value = value.Add(fill.Price.Mul(fill.Quantity))
		}
	}

	return value
}

func (t TradeLedgerDomain) averagePriceOf(kind ContractTradeFillKindVo) decimal.Decimal {
	quantity := t.quantityOf(kind)
	if quantity.IsZero() {
		return decimal.Zero
	}

	return t.valueOf(kind).DivRound(quantity, averagePriceScale)
}

func (t TradeLedgerDomain) signedQuantityOf(fill TradeLedgerFillVo) decimal.Decimal {
	if fill.Kind == ContractTradeFillKindExit {
		return fill.Quantity.Neg()
	}

	return fill.Quantity
}
