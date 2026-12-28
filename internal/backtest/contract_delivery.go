package backtest

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// ContractBacktestRequest is a spot replay request plus leverage, contract trading mode and slippage; it names a
// strategy script or carries one, never both.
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
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the
	// initial capital.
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

func (c ContractBacktestRequest) ToParameterWriteDtos() []strategyscript.StrategyScriptParameterWriteDto {
	parameterWriteDtos := make([]strategyscript.StrategyScriptParameterWriteDto, 0, len(c.Parameters))
	for _, parameterRequest := range c.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return parameterWriteDtos
}

func (c ContractBacktestRequest) ToSubmissionDto() ContractBacktestSubmissionDto {
	return ContractBacktestSubmissionDto{
		RunSubject: strategyscript.RunSubjectDto{
			StrategyScriptID: c.StrategyScriptID,
			Script:           c.Script,
			Parameters:       c.ToParameterWriteDtos(),
		},
		Request:               c.ToRequestDto(),
		ParameterSweep:        c.ParameterSweep.ToDto(),
		WalkForwardValidation: c.WalkForwardValidation.ToDto(),
	}
}

func (c ContractBacktestRequest) ToRequestDto() ContractBacktestRequestDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(c.ParameterValues))
	for _, valueRequest := range c.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return ContractBacktestRequestDto{
		Symbol:                c.Symbol,
		AggregationInterval:   c.AggregationInterval,
		StartTime:             c.StartTime,
		EndTime:               c.EndTime,
		ParameterValues:       parameterValueDtos,
		InitialCapital:        c.InitialCapital.ToDecimal(),
		PositionSizingMode:    c.PositionSizingMode,
		PositionSizingValue:   c.PositionSizingValue.ToDecimal(),
		StopLossPercentage:    c.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage:  c.TakeProfitPercentage.ToDecimal(),
		EntryCostPercentage:   c.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:    c.ExitCostPercentage.ToDecimal(),
		FillTiming:            c.FillTiming,
		ValidationStartTime:   c.ValidationStartTime,
		Leverage:              c.Leverage.ToDecimal(),
		TradingMode:           c.TradingMode,
		SlippagePercentage:    c.SlippagePercentage.ToDecimal(),
		MaintenanceMarginRate: c.MaintenanceMarginRate.ToDecimal(),
		Execution:             c.ToExecutionDto(),
		Portfolio:             c.Portfolio.ToDto(),
	}
}
