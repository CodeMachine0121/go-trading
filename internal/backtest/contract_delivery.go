package backtest

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// ContractBacktestRequest is a spot replay request plus leverage, contract trading mode and slippage; it names a strategy script or carries one, never both.
type ContractBacktestRequest struct {
	StrategyScriptID     uint                                                 `json:"strategyScriptId"`
	Script               string                                               `json:"script"`
	Parameters           []strategyscript.StrategyScriptParameterRequest      `json:"parameters"`
	Symbol               string                                               `json:"symbol"`
	AggregationInterval  string                                               `json:"aggregationInterval"`
	StartTime            time.Time                                            `json:"startTime"`
	EndTime              time.Time                                            `json:"endTime"`
	ParameterValues      []strategyscript.StrategyScriptParameterValueRequest `json:"parameterValues"`
	InitialCapital       submitteddecimal.SubmittedDecimalVo                  `json:"initialCapital"`
	PositionSizingMode   string                                               `json:"positionSizingMode"`
	PositionSizingValue  submitteddecimal.SubmittedDecimalVo                  `json:"positionSizingValue"`
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo                  `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo                  `json:"takeProfitPercentage"`
	EntryCostPercentage  submitteddecimal.SubmittedDecimalVo                  `json:"entryCostPercentage"`
	ExitCostPercentage   submitteddecimal.SubmittedDecimalVo                  `json:"exitCostPercentage"`
	// FillTiming is close (default, the signalling bar's close) or nextOpen (the next bar's open).
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the initial capital.
	ValidationStartTime time.Time `json:"validationStartTime"`
	// Leverage blank or zero is one.
	Leverage submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	// TradingMode is longShort (the default), longOnly or shortOnly.
	TradingMode string `json:"tradingMode"`
	// SlippagePercentage blank is none.
	SlippagePercentage submitteddecimal.SubmittedDecimalVo `json:"slippagePercentage"`
	// MaintenanceMarginRate is carried only to be refused — see the request DTO.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// ParameterSweep, when given, replays this request once per combination of its axes.
	ParameterSweep *ParameterSweepRequest `json:"parameterSweep"`
	// WalkForwardValidation, when given with a sweep, rolls that sweep through windows instead of running it once.
	WalkForwardValidation *WalkForwardValidationRequest `json:"walkForwardValidation"`
	BacktestExecutionRequest
}

func (request ContractBacktestRequest) ToParameterWriteDtos() []strategyscript.StrategyScriptParameterWriteDto {
	parameterWriteDtos := make([]strategyscript.StrategyScriptParameterWriteDto, 0, len(request.Parameters))
	for _, parameterRequest := range request.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return parameterWriteDtos
}

func (request ContractBacktestRequest) ToSubmissionDto() ContractBacktestSubmissionDto {
	return ContractBacktestSubmissionDto{
		RunSubject: strategyscript.RunSubjectDto{
			StrategyScriptID: request.StrategyScriptID,
			Script:           request.Script,
			Parameters:       request.ToParameterWriteDtos(),
		},
		Request:               request.ToRequestDto(),
		ParameterSweep:        request.ParameterSweep.ToDto(),
		WalkForwardValidation: request.WalkForwardValidation.ToDto(),
	}
}

func (request ContractBacktestRequest) ToRequestDto() ContractBacktestRequestDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(request.ParameterValues))
	for _, valueRequest := range request.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return ContractBacktestRequestDto{
		Symbol:                request.Symbol,
		AggregationInterval:   request.AggregationInterval,
		StartTime:             request.StartTime,
		EndTime:               request.EndTime,
		ParameterValues:       parameterValueDtos,
		InitialCapital:        request.InitialCapital.ToDecimal(),
		PositionSizingMode:    request.PositionSizingMode,
		PositionSizingValue:   request.PositionSizingValue.ToDecimal(),
		StopLossPercentage:    request.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage:  request.TakeProfitPercentage.ToDecimal(),
		EntryCostPercentage:   request.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:    request.ExitCostPercentage.ToDecimal(),
		FillTiming:            request.FillTiming,
		ValidationStartTime:   request.ValidationStartTime,
		Leverage:              request.Leverage.ToDecimal(),
		TradingMode:           request.TradingMode,
		SlippagePercentage:    request.SlippagePercentage.ToDecimal(),
		MaintenanceMarginRate: request.MaintenanceMarginRate.ToDecimal(),
		Execution:             request.ToExecutionDto(),
		Portfolio:             request.Portfolio.ToDto(),
	}
}
