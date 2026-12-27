package strategybot

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// strategyBotAllocationDecimalPlaces keeps shares readable and makes the equal split's rounding predictable.
const strategyBotAllocationDecimalPlaces = 2

// StrategyBotCapitalAllocationDomain is how a bot's total capital is shared among its watched symbols: fixed shares, never borrowed, summing to at most 100%.
type StrategyBotCapitalAllocationDomain struct {
	percentages map[string]decimal.Decimal
}

// NewStrategyBotCapitalAllocationDomain checks the owner's shares when any are given; given none, it keeps the retained shares if they still cover exactly these symbols validly, and otherwise splits equally, so it never refuses an owner who gave nothing.
// The symbols must already be normalized.
func NewStrategyBotCapitalAllocationDomain(
	symbols []string, requested []StrategyBotCapitalAllocationDto, retained []StrategyBotCapitalAllocationDto,
) (StrategyBotCapitalAllocationDomain, error) {
	if len(requested) > 0 {
		return NewStrategyBotCapitalAllocationDomainOf(symbols, requested)
	}

	if retainedAllocation, refusal := NewStrategyBotCapitalAllocationDomainOf(symbols, retained); refusal == nil {
		return retainedAllocation, nil
	}

	// Truncated, with the remainder left unallocated, so an equal split never sums past 100%.
	equalPercentages := map[string]decimal.Decimal{}
	for _, symbol := range symbols {
		equalPercentages[symbol] = strategyBotHundredPercent.Div(decimal.NewFromInt(int64(len(symbols)))).
			Truncate(strategyBotAllocationDecimalPlaces)
	}

	return StrategyBotCapitalAllocationDomain{percentages: equalPercentages}, nil
}

// NewStrategyBotCapitalAllocationDomainOf takes the given shares, which must cover exactly these symbols once each.
func NewStrategyBotCapitalAllocationDomainOf(
	symbols []string, given []StrategyBotCapitalAllocationDto,
) (StrategyBotCapitalAllocationDomain, error) {
	percentages := map[string]decimal.Decimal{}
	for _, allocation := range given {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(allocation.Symbol))
		if symbolError != nil {
			return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
				"%w: 資金分配裡的交易標的有誤：%w", ErrStrategyBotValidation, symbolError)
		}
		if !slices.Contains(symbols, tradingSymbol.Value()) {
			return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
				"%w: %s 不是這台機器人的監聽標的", ErrStrategyBotValidation, tradingSymbol.Value())
		}
		if _, alreadyGiven := percentages[tradingSymbol.Value()]; alreadyGiven {
			return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
				"%w: %s 的分配比例給了兩次", ErrStrategyBotValidation, tradingSymbol.Value())
		}
		percentages[tradingSymbol.Value()] = allocation.AllocationPercentage
	}

	for _, symbol := range symbols {
		if _, hasPercentage := percentages[symbol]; !hasPercentage {
			return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
				"%w: %s 沒有分配比例——要嘛每個監聽標的都給，要嘛都不給", ErrStrategyBotValidation, symbol)
		}
	}

	total := decimal.Zero
	for _, symbol := range symbols {
		percentage := percentages[symbol]
		if !percentage.IsPositive() || percentage.GreaterThan(strategyBotHundredPercent) {
			return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
				"%w: %s 的分配比例必須大於 0、不超過 100（單位：%%）", ErrStrategyBotValidation, symbol)
		}
		if !percentage.Equal(percentage.Truncate(strategyBotAllocationDecimalPlaces)) {
			return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
				"%w: %s 的分配比例最多到小數點後兩位", ErrStrategyBotValidation, symbol)
		}
		total = total.Add(percentage)
	}

	if total.GreaterThan(strategyBotHundredPercent) {
		return StrategyBotCapitalAllocationDomain{}, fmt.Errorf(
			"%w: 分配比例加起來是 %s%%，不得超過 100%%", ErrStrategyBotValidation, total.String())
	}

	return StrategyBotCapitalAllocationDomain{percentages: percentages}, nil
}

// PercentageOf is the symbol's share in percent; zero for a symbol the bot does not watch.
func (capitalAllocationDomain StrategyBotCapitalAllocationDomain) PercentageOf(symbol string) decimal.Decimal {
	return capitalAllocationDomain.percentages[symbol]
}
