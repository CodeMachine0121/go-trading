package backtest

import "time"

// BacktestRunRequestDto is the request a run replays, kept whole so the run can be replayed later exactly as submitted; exactly one of the four is set.
type BacktestRunRequestDto struct {
	SpotScript              *BacktestRequestDto                        `json:"spotScript,omitempty"`
	ContractScript          *ContractBacktestRequestDto                `json:"contractScript,omitempty"`
	SpotTradingStrategy     *TradingStrategyBacktestRequestDto         `json:"spotTradingStrategy,omitempty"`
	ContractTradingStrategy *ContractTradingStrategyBacktestRequestDto `json:"contractTradingStrategy,omitempty"`
	// ParameterSweep makes the run a sweep over the request above; runs stored before sweeps existed read it as nil.
	ParameterSweep *ParameterSweepDto `json:"parameterSweep,omitempty"`
	// Portfolio spreads the spot request above over several symbols; runs stored before portfolios existed read it as nil.
	Portfolio *BacktestPortfolioDto `json:"portfolio,omitempty"`
	// WalkForwardValidation makes the sweep a walk-forward validation over rolling windows; runs stored before it existed read it as nil.
	WalkForwardValidation *WalkForwardValidationDto `json:"walkForwardValidation,omitempty"`
}

// SpotExecution is how the spot request spends its money; a contract request, which cannot say, reads as the undeclared default.
func (requestDto BacktestRunRequestDto) SpotExecution() BacktestExecutionDto {
	switch {
	case requestDto.SpotScript != nil:
		return requestDto.SpotScript.Execution
	case requestDto.SpotTradingStrategy != nil:
		return requestDto.SpotTradingStrategy.Execution
	}

	return BacktestExecutionDto{}
}

// WithinStretch is a copy whose request replays only startTime to endTime, unsplit, sharing nothing the caller could see change.
func (requestDto BacktestRunRequestDto) WithinStretch(startTime time.Time, endTime time.Time) BacktestRunRequestDto {
	stretched := requestDto
	switch {
	case requestDto.SpotScript != nil:
		spotRequest := *requestDto.SpotScript
		spotRequest.StartTime, spotRequest.EndTime, spotRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.SpotScript = &spotRequest
	case requestDto.ContractScript != nil:
		contractRequest := *requestDto.ContractScript
		contractRequest.StartTime, contractRequest.EndTime, contractRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.ContractScript = &contractRequest
	case requestDto.SpotTradingStrategy != nil:
		strategyRequest := *requestDto.SpotTradingStrategy
		strategyRequest.StartTime, strategyRequest.EndTime, strategyRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.SpotTradingStrategy = &strategyRequest
	case requestDto.ContractTradingStrategy != nil:
		strategyRequest := *requestDto.ContractTradingStrategy
		strategyRequest.StartTime, strategyRequest.EndTime, strategyRequest.ValidationStartTime = startTime, endTime, time.Time{}
		stretched.ContractTradingStrategy = &strategyRequest
	}

	return stretched
}
