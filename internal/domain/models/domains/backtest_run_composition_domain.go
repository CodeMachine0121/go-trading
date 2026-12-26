package domains

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// BacktestRunCompositionDomain is one submission whose parts can be replayed together; it is judged before any part is, so a clash is named as a clash.
type BacktestRunCompositionDomain struct{}

func NewBacktestRunCompositionDomain(request backtest.BacktestRunRequestDto) (BacktestRunCompositionDomain, error) {
	plan, planError := NewDcaPlanDomain(request.SpotExecution())
	if planError != nil {
		return BacktestRunCompositionDomain{}, planError
	}
	if request.Portfolio != nil {
		if _, portfolioError := NewBacktestPortfolioDomain(request); portfolioError != nil {
			return BacktestRunCompositionDomain{}, portfolioError
		}
	}
	if !plan.Accumulates() && request.Portfolio == nil {
		return BacktestRunCompositionDomain{}, nil
	}

	switch {
	case request.ParameterSweep != nil:
		return BacktestRunCompositionDomain{}, BacktestValidationFailure(
			BacktestParameterSweepField, "定期定額累積與投資組合都不能做參數掃描")
	case request.WalkForwardValidation != nil:
		return BacktestRunCompositionDomain{}, BacktestValidationFailure(
			BacktestWalkForwardValidationField, "定期定額累積與投資組合都不能做滾動驗證")
	}

	return BacktestRunCompositionDomain{}, nil
}
