package models

import (
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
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

func (request SymbolScreeningProfileRequest) ToWriteDto() symbolscreening.SymbolScreeningProfileWriteDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(request.ParameterValues))
	for _, valueRequest := range request.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return symbolscreening.SymbolScreeningProfileWriteDto{
		Name:                           request.Name,
		StrategyScriptID:               request.StrategyScriptID,
		ParameterValues:                parameterValueDtos,
		AggregationInterval:            request.AggregationInterval,
		TradingMode:                    request.TradingMode,
		Leverage:                       request.Leverage.ToDecimalPointer(),
		EntryCostPercentage:            request.EntryCostPercentage.ToDecimalPointer(),
		SlippagePercentage:             request.SlippagePercentage.ToDecimalPointer(),
		HistoryDays:                    request.HistoryDays,
		SegmentCount:                   request.SegmentCount,
		MinimumTradeCount:              request.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: request.MinimumAverageDailyQuoteVolume.ToDecimalPointer(),
		BaselineSymbols:                request.BaselineSymbols,
	}
}
