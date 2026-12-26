package symbolscreening

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// SymbolScreeningProfileWriteDto leaves optional figures nil so the profile's defaults fill them.
type SymbolScreeningProfileWriteDto struct {
	Name                           string
	StrategyScriptID               uint
	ParameterValues                []strategyscript.StrategyScriptParameterValueDto
	AggregationInterval            string
	TradingMode                    string
	Leverage                       *decimal.Decimal
	EntryCostPercentage            *decimal.Decimal
	SlippagePercentage             *decimal.Decimal
	HistoryDays                    *int
	SegmentCount                   *int
	MinimumTradeCount              *int
	MinimumAverageDailyQuoteVolume *decimal.Decimal
	BaselineSymbols                []string
}
