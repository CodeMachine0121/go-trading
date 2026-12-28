package tradejournal

import (
	"fmt"
	"slices"
)

// TradeFillsDomain is the fills of one trade in the order they were written down; every change answers a new list, so the
// trade keeps its own until the changed one is accepted.
type TradeFillsDomain[Fill ITradeFill] struct {
	fills   []Fill
	wording TradeRulesWordingVo
}

func NewTradeFillsDomain[Fill ITradeFill](fills []Fill, wording TradeRulesWordingVo) TradeFillsDomain[Fill] {
	return TradeFillsDomain[Fill]{fills: fills, wording: wording}
}

func (t TradeFillsDomain[Fill]) Ledger() TradeLedgerDomain {
	ledgerFills := make([]TradeLedgerFillVo, 0, len(t.fills))
	for _, fill := range t.fills {
		ledgerFills = append(ledgerFills, fill.ToTradeLedgerFillVo())
	}

	return NewTradeLedgerDomain(ledgerFills, t.wording.Ledger)
}

func (t TradeFillsDomain[Fill]) With(fill Fill) []Fill {
	return append(slices.Clone(t.fills), fill)
}

// Amended puts the fill in the place of the one with that identifier.
func (t TradeFillsDomain[Fill]) Amended(fillID uint, fill Fill) ([]Fill, error) {
	index, findError := t.indexOf(fillID)
	if findError != nil {
		return nil, findError
	}

	amendedFills := slices.Clone(t.fills)
	amendedFills[index] = fill

	return amendedFills, nil
}

func (t TradeFillsDomain[Fill]) Without(fillID uint) ([]Fill, error) {
	index, findError := t.indexOf(fillID)
	if findError != nil {
		return nil, findError
	}

	return slices.Delete(slices.Clone(t.fills), index, index+1), nil
}

func (t TradeFillsDomain[Fill]) indexOf(fillID uint) (int, error) {
	index := slices.IndexFunc(t.fills, func(fill Fill) bool {
		return fill.ToTradeLedgerFillVo().ID == fillID
	})
	if index < 0 {
		return -1, fmt.Errorf("%w: 這筆交易沒有識別碼為 %d 的%s",
			t.wording.ValidationError, fillID, t.wording.RecordedFills)
	}

	return index, nil
}
