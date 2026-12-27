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

func (fillsDomain TradeFillsDomain[Fill]) Ledger() TradeLedgerDomain {
	ledgerFills := make([]TradeLedgerFillVo, 0, len(fillsDomain.fills))
	for _, fill := range fillsDomain.fills {
		ledgerFills = append(ledgerFills, fill.ToTradeLedgerFillVo())
	}

	return NewTradeLedgerDomain(ledgerFills, fillsDomain.wording.Ledger)
}

func (fillsDomain TradeFillsDomain[Fill]) With(fill Fill) []Fill {
	return append(slices.Clone(fillsDomain.fills), fill)
}

// Amended puts the fill in the place of the one with that identifier.
func (fillsDomain TradeFillsDomain[Fill]) Amended(fillID uint, fill Fill) ([]Fill, error) {
	index, findError := fillsDomain.indexOf(fillID)
	if findError != nil {
		return nil, findError
	}

	amendedFills := slices.Clone(fillsDomain.fills)
	amendedFills[index] = fill

	return amendedFills, nil
}

func (fillsDomain TradeFillsDomain[Fill]) Without(fillID uint) ([]Fill, error) {
	index, findError := fillsDomain.indexOf(fillID)
	if findError != nil {
		return nil, findError
	}

	return slices.Delete(slices.Clone(fillsDomain.fills), index, index+1), nil
}

func (fillsDomain TradeFillsDomain[Fill]) indexOf(fillID uint) (int, error) {
	index := slices.IndexFunc(fillsDomain.fills, func(fill Fill) bool {
		return fill.ToTradeLedgerFillVo().ID == fillID
	})
	if index < 0 {
		return -1, fmt.Errorf("%w: 這筆交易沒有識別碼為 %d 的%s",
			fillsDomain.wording.ValidationError, fillID, fillsDomain.wording.RecordedFills)
	}

	return index, nil
}
