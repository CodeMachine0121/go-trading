package backtest

import (
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// BacktestSubmissionDto asks for a spot replay of one strategy script, a sweep over it when one is given, or a
// walk-forward validation of that sweep.
type BacktestSubmissionDto struct {
	RunSubject            strategyscript.RunSubjectDto
	Request               BacktestRequestDto
	ParameterSweep        *ParameterSweepDto
	WalkForwardValidation *WalkForwardValidationDto
	// Portfolio spreads the request over several symbols.
	Portfolio *BacktestPortfolioDto
}

// ToRunRequestDto is the request the run stores once the script it replays is known.
func (b BacktestSubmissionDto) ToRunRequestDto(
	runnableStrategyScriptDto strategyscript.RunnableStrategyScriptDto,
) BacktestRunRequestDto {
	requestDto := b.Request
	requestDto.Script, requestDto.Parameters = runnableStrategyScriptDto.Script, runnableStrategyScriptDto.Parameters

	return BacktestRunRequestDto{
		SpotScript:            &requestDto,
		ParameterSweep:        b.ParameterSweep,
		WalkForwardValidation: b.WalkForwardValidation,
		Portfolio:             b.Portfolio,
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
func (c ContractBacktestSubmissionDto) ToRunRequestDto(
	runnableStrategyScriptDto strategyscript.RunnableStrategyScriptDto,
) BacktestRunRequestDto {
	requestDto := c.Request
	requestDto.Script, requestDto.Parameters = runnableStrategyScriptDto.Script, runnableStrategyScriptDto.Parameters

	return BacktestRunRequestDto{
		ContractScript:        &requestDto,
		ParameterSweep:        c.ParameterSweep,
		WalkForwardValidation: c.WalkForwardValidation,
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
func (t TradingStrategyBacktestSubmissionDto) ToRunRequestDto(
	tradingStrategy ResolvedTradingStrategyDto,
) BacktestRunRequestDto {
	requestDto := tradingStrategy.ToSpotRequestDto(t.Request)

	return BacktestRunRequestDto{
		SpotTradingStrategy:   &requestDto,
		ParameterSweep:        t.ParameterSweep,
		WalkForwardValidation: t.WalkForwardValidation,
		Portfolio:             t.Portfolio,
	}
}

// ContractTradingStrategyBacktestSubmissionDto is a TradingStrategyBacktestSubmissionDto on a contract, which has no
// portfolio.
type ContractTradingStrategyBacktestSubmissionDto struct {
	TradingStrategyID     uint
	Request               ContractTradingStrategyBacktestRequestDto
	ParameterSweep        *ParameterSweepDto
	WalkForwardValidation *WalkForwardValidationDto
}

// ToRunRequestDto is the request the run stores once the trading strategy it replays is known.
func (c ContractTradingStrategyBacktestSubmissionDto) ToRunRequestDto(
	tradingStrategy ResolvedTradingStrategyDto,
) BacktestRunRequestDto {
	requestDto := tradingStrategy.ToContractRequestDto(c.Request)

	return BacktestRunRequestDto{
		ContractTradingStrategy: &requestDto,
		ParameterSweep:          c.ParameterSweep,
		WalkForwardValidation:   c.WalkForwardValidation,
	}
}

// ResolvedTradingStrategyDto is a trading strategy the viewer may read, with every signal source's script fetched.
type ResolvedTradingStrategyDto struct {
	Strategy      tradingstrategy.TradingStrategyDto
	SignalSources []ResolvedSignalSourceDto
}

func (r ResolvedTradingStrategyDto) ToSpotRequestDto(
	requestDto TradingStrategyBacktestRequestDto,
) TradingStrategyBacktestRequestDto {
	requestDto.SignalSources = r.SignalSources
	requestDto.BuyCondition = r.Strategy.BuyCondition
	requestDto.SellCondition = r.Strategy.SellCondition
	requestDto.TradingStrategyMarketDataKind = r.Strategy.MarketDataKind

	return requestDto
}

func (r ResolvedTradingStrategyDto) ToContractRequestDto(
	requestDto ContractTradingStrategyBacktestRequestDto,
) ContractTradingStrategyBacktestRequestDto {
	requestDto.SignalSources = r.SignalSources
	requestDto.BuyCondition = r.Strategy.BuyCondition
	requestDto.SellCondition = r.Strategy.SellCondition
	requestDto.TradingStrategyMarketDataKind = r.Strategy.MarketDataKind

	return requestDto
}
