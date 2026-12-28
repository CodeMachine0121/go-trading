package symbolscreening

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// SymbolScreeningProfileDto is what to screen with: a script, how to replay it and what a candidate must reach.
type SymbolScreeningProfileDto struct {
	ID                             uint                                             `json:"id"`
	Name                           string                                           `json:"name"`
	StrategyScriptID               uint                                             `json:"strategyScriptId"`
	ParameterValues                []strategyscript.StrategyScriptParameterValueDto `json:"parameterValues"`
	AggregationInterval            string                                           `json:"aggregationInterval"`
	TradingMode                    string                                           `json:"tradingMode"`
	Leverage                       decimal.Decimal                                  `json:"leverage"`
	EntryCostPercentage            decimal.Decimal                                  `json:"entryCostPercentage"`
	SlippagePercentage             decimal.Decimal                                  `json:"slippagePercentage"`
	HistoryDays                    int                                              `json:"historyDays"`
	SegmentCount                   int                                              `json:"segmentCount"`
	MinimumTradeCount              int                                              `json:"minimumTradeCount"`
	MinimumAverageDailyQuoteVolume decimal.Decimal                                  `json:"minimumAverageDailyQuoteVolume"`
	BaselineSymbols                []string                                         `json:"baselineSymbols"`
	CreatedAt                      time.Time                                        `json:"createdAt"`
	UpdatedAt                      time.Time                                        `json:"updatedAt"`
}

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
