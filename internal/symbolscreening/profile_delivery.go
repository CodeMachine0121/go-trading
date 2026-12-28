package symbolscreening

import (
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// SymbolScreeningProfileRequest leaves optional figures out to take the defaults.
type SymbolScreeningProfileRequest struct {
	Name                           string                                               `json:"name"`
	StrategyScriptID               uint                                                 `json:"strategyScriptId"`
	ParameterValues                []strategyscript.StrategyScriptParameterValueRequest `json:"parameterValues"`
	AggregationInterval            string                                               `json:"aggregationInterval"`
	TradingMode                    string                                               `json:"tradingMode"`
	Leverage                       submitteddecimal.OptionalSubmittedDecimalVo          `json:"leverage"`
	EntryCostPercentage            submitteddecimal.OptionalSubmittedDecimalVo          `json:"entryCostPercentage"`
	SlippagePercentage             submitteddecimal.OptionalSubmittedDecimalVo          `json:"slippagePercentage"`
	HistoryDays                    *int                                                 `json:"historyDays"`
	SegmentCount                   *int                                                 `json:"segmentCount"`
	MinimumTradeCount              *int                                                 `json:"minimumTradeCount"`
	MinimumAverageDailyQuoteVolume submitteddecimal.OptionalSubmittedDecimalVo          `json:"minimumAverageDailyQuoteVolume"`
	BaselineSymbols                []string                                             `json:"baselineSymbols"`
}

func (s SymbolScreeningProfileRequest) ToWriteDto() SymbolScreeningProfileWriteDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(s.ParameterValues))
	for _, valueRequest := range s.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return SymbolScreeningProfileWriteDto{
		Name:                           s.Name,
		StrategyScriptID:               s.StrategyScriptID,
		ParameterValues:                parameterValueDtos,
		AggregationInterval:            s.AggregationInterval,
		TradingMode:                    s.TradingMode,
		Leverage:                       s.Leverage.ToDecimalPointer(),
		EntryCostPercentage:            s.EntryCostPercentage.ToDecimalPointer(),
		SlippagePercentage:             s.SlippagePercentage.ToDecimalPointer(),
		HistoryDays:                    s.HistoryDays,
		SegmentCount:                   s.SegmentCount,
		MinimumTradeCount:              s.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: s.MinimumAverageDailyQuoteVolume.ToDecimalPointer(),
		BaselineSymbols:                s.BaselineSymbols,
	}
}
