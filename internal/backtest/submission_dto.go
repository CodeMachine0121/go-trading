package backtest

import (
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// BacktestSubmissionDto asks for a spot replay of one strategy script, a sweep over it when one is given, or a walk-forward validation of that sweep.
type BacktestSubmissionDto struct {
	RunSubject            strategyscript.RunSubjectDto
	Request               BacktestRequestDto
	ParameterSweep        *ParameterSweepDto
	WalkForwardValidation *WalkForwardValidationDto
	// Portfolio spreads the request over several symbols.
	Portfolio *BacktestPortfolioDto
}

// ToRunRequestDto is the request the run stores once the script it replays is known.
func (submissionDto BacktestSubmissionDto) ToRunRequestDto(
	runnableStrategyScriptDto strategyscript.RunnableStrategyScriptDto,
) BacktestRunRequestDto {
	requestDto := submissionDto.Request
	requestDto.Script, requestDto.Parameters = runnableStrategyScriptDto.Script, runnableStrategyScriptDto.Parameters

	return BacktestRunRequestDto{
		SpotScript:            &requestDto,
		ParameterSweep:        submissionDto.ParameterSweep,
		WalkForwardValidation: submissionDto.WalkForwardValidation,
		Portfolio:             submissionDto.Portfolio,
	}
}

// ContractBacktestSubmissionDto is a BacktestSubmissionDto on a contract, which has no portfolio.
type ContractBacktestSubmissionDto struct {
	RunSubject            strategyscript.RunSubjectDto
	Request               ContractBacktestRequestDto
	ParameterSweep        *ParameterSweepDto
	WalkForwardValidation *WalkForwardValidationDto
}

// ToRunRequestDto is the request the run stores once the script it replays is known.
func (submissionDto ContractBacktestSubmissionDto) ToRunRequestDto(
	runnableStrategyScriptDto strategyscript.RunnableStrategyScriptDto,
) BacktestRunRequestDto {
	requestDto := submissionDto.Request
	requestDto.Script, requestDto.Parameters = runnableStrategyScriptDto.Script, runnableStrategyScriptDto.Parameters

	return BacktestRunRequestDto{
		ContractScript:        &requestDto,
		ParameterSweep:        submissionDto.ParameterSweep,
		WalkForwardValidation: submissionDto.WalkForwardValidation,
	}
}

// TradingStrategyBacktestSubmissionDto is a BacktestSubmissionDto that names a trading strategy instead of a script.
type TradingStrategyBacktestSubmissionDto struct {
	TradingStrategyID     uint
	Request               TradingStrategyBacktestRequestDto
	ParameterSweep        *ParameterSweepDto
	WalkForwardValidation *WalkForwardValidationDto
	// Portfolio spreads the request over several symbols.
	Portfolio *BacktestPortfolioDto
}

// ToRunRequestDto is the request the run stores once the trading strategy it replays is known.
func (submissionDto TradingStrategyBacktestSubmissionDto) ToRunRequestDto(
	tradingStrategy ResolvedTradingStrategyDto,
) BacktestRunRequestDto {
	requestDto := tradingStrategy.ToSpotRequestDto(submissionDto.Request)

	return BacktestRunRequestDto{
		SpotTradingStrategy:   &requestDto,
		ParameterSweep:        submissionDto.ParameterSweep,
		WalkForwardValidation: submissionDto.WalkForwardValidation,
		Portfolio:             submissionDto.Portfolio,
	}
}

// ContractTradingStrategyBacktestSubmissionDto is a TradingStrategyBacktestSubmissionDto on a contract, which has no portfolio.
type ContractTradingStrategyBacktestSubmissionDto struct {
	TradingStrategyID     uint
	Request               ContractTradingStrategyBacktestRequestDto
	ParameterSweep        *ParameterSweepDto
	WalkForwardValidation *WalkForwardValidationDto
}

// ToRunRequestDto is the request the run stores once the trading strategy it replays is known.
func (submissionDto ContractTradingStrategyBacktestSubmissionDto) ToRunRequestDto(
	tradingStrategy ResolvedTradingStrategyDto,
) BacktestRunRequestDto {
	requestDto := tradingStrategy.ToContractRequestDto(submissionDto.Request)

	return BacktestRunRequestDto{
		ContractTradingStrategy: &requestDto,
		ParameterSweep:          submissionDto.ParameterSweep,
		WalkForwardValidation:   submissionDto.WalkForwardValidation,
	}
}

// ResolvedTradingStrategyDto is a trading strategy the viewer may read, with every signal source's script fetched.
type ResolvedTradingStrategyDto struct {
	Strategy      tradingstrategy.TradingStrategyDto
	SignalSources []ResolvedSignalSourceDto
}

func (strategyDto ResolvedTradingStrategyDto) ToSpotRequestDto(
	requestDto TradingStrategyBacktestRequestDto,
) TradingStrategyBacktestRequestDto {
	requestDto.SignalSources = strategyDto.SignalSources
	requestDto.BuyCondition = strategyDto.Strategy.BuyCondition
	requestDto.SellCondition = strategyDto.Strategy.SellCondition
	requestDto.TradingStrategyMarketDataKind = strategyDto.Strategy.MarketDataKind

	return requestDto
}

func (strategyDto ResolvedTradingStrategyDto) ToContractRequestDto(
	requestDto ContractTradingStrategyBacktestRequestDto,
) ContractTradingStrategyBacktestRequestDto {
	requestDto.SignalSources = strategyDto.SignalSources
	requestDto.BuyCondition = strategyDto.Strategy.BuyCondition
	requestDto.SellCondition = strategyDto.Strategy.SellCondition
	requestDto.TradingStrategyMarketDataKind = strategyDto.Strategy.MarketDataKind

	return requestDto
}
