package backtest

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

func NewSubmittedBacktestRunDomain(
	ownerID uint, submission BacktestRunSubmissionDto, submittedAt time.Time,
) (BacktestRunDomain, error) {
	backtestRun := BacktestRun{
		OwnerID:           ownerID,
		Kind:              submission.Kind,
		StrategyScriptID:  submission.StrategyScriptID,
		TradingStrategyID: submission.TradingStrategyID,
		SubjectName:       submission.SubjectName,
		Request:           submission.Request,
		Status:            string(BacktestRunQueued),
		SubmittedAt:       submittedAt.UTC(),
	}

	switch NewBacktestRunKindVo(submission.Kind) {
	case BacktestRunSpotScript:
		request := submission.Request.SpotScript
		if request == nil {
			return BacktestRunDomain{}, fmt.Errorf("%w: 現貨腳本回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, backtestRun.Interval = request.Symbol, request.AggregationInterval
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
	case BacktestRunContractScript:
		request := submission.Request.ContractScript
		if request == nil {
			return BacktestRunDomain{}, fmt.Errorf("%w: 合約腳本回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol, backtestRun.Interval = request.Symbol, request.AggregationInterval
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
		terms, termsError := NewContractRunTermsDomain(request.Leverage, request.TradingMode)
		if termsError != nil {
			return BacktestRunDomain{}, termsError
		}
		backtestRun.Leverage, backtestRun.TradingMode = terms.Leverage(), terms.TradingMode()
	case BacktestRunSpotTradingStrategy:
		request := submission.Request.SpotTradingStrategy
		if request == nil || len(request.SignalSources) == 0 {
			return BacktestRunDomain{}, fmt.Errorf("%w: 現貨交易策略回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol = request.Symbol
		backtestRun.Interval = NewSignalSourceIntervalsDomain(request.SignalSources).Finest()
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
	case BacktestRunContractTradingStrategy:
		request := submission.Request.ContractTradingStrategy
		if request == nil || len(request.SignalSources) == 0 {
			return BacktestRunDomain{}, fmt.Errorf("%w: 合約交易策略回測沒有帶請求", ErrBacktestValidation)
		}
		backtestRun.Symbol = request.Symbol
		backtestRun.Interval = NewSignalSourceIntervalsDomain(request.SignalSources).Finest()
		backtestRun.StartTime, backtestRun.EndTime = request.StartTime.UTC(), request.EndTime.UTC()
		terms, termsError := NewContractRunTermsDomain(request.Leverage, request.TradingMode)
		if termsError != nil {
			return BacktestRunDomain{}, termsError
		}
		backtestRun.Leverage, backtestRun.TradingMode = terms.Leverage(), terms.TradingMode()
	default:
		return BacktestRunDomain{}, fmt.Errorf("%w: 認不得的回測種類 %q", ErrBacktestValidation, submission.Kind)
	}

	if submission.Request.Portfolio != nil {
		portfolio, portfolioError := NewBacktestPortfolioDomain(submission.Request)
		if portfolioError != nil {
			return BacktestRunDomain{}, portfolioError
		}
		backtestRun.Symbol = portfolio.JoinedSymbol()
	}

	return NewBacktestRunDomain(backtestRun), nil
}

// ContractRunTermsDomain is what a contract run was submitted with, the undeclared settled to what the replay will use.
type ContractRunTermsDomain struct {
	leverage    decimal.Decimal
	tradingMode position.ContractTradingModeDomain
}

func NewContractRunTermsDomain(
	declaredLeverage decimal.Decimal, declaredTradingMode string,
) (ContractRunTermsDomain, error) {
	tradingMode, tradingModeError := position.NewContractTradingModeDomain(declaredTradingMode)
	if tradingModeError != nil {
		return ContractRunTermsDomain{}, BacktestValidationFailure(BacktestTradingModeField, tradingModeError.Error())
	}
	if declaredLeverage.IsZero() {
		declaredLeverage = smallestBacktestLeverage
	}

	return ContractRunTermsDomain{leverage: declaredLeverage, tradingMode: tradingMode}, nil
}

func (termsDomain ContractRunTermsDomain) Leverage() decimal.NullDecimal {
	return decimal.NewNullDecimal(termsDomain.leverage)
}

func (termsDomain ContractRunTermsDomain) TradingMode() string {
	return string(termsDomain.tradingMode.Value())
}

// SignalSourceIntervalsDomain is the intervals a trading strategy's sources declare; it expects at least one source.
type SignalSourceIntervalsDomain struct {
	readable []market.AggregationIntervalDomain
	// firstDeclared stands in when none is readable, which is refused when the replay starts.
	firstDeclared string
}

func NewSignalSourceIntervalsDomain(signalSources []ResolvedSignalSourceDto) SignalSourceIntervalsDomain {
	readable := make([]market.AggregationIntervalDomain, 0, len(signalSources))
	for _, source := range signalSources {
		if sourceInterval, intervalError := market.NewAggregationIntervalDomain(source.AggregationInterval); intervalError == nil {
			readable = append(readable, sourceInterval)
		}
	}

	return SignalSourceIntervalsDomain{readable: readable, firstDeclared: signalSources[0].AggregationInterval}
}

// Finest is the interval the trading strategy replays at.
func (intervalsDomain SignalSourceIntervalsDomain) Finest() string {
	if len(intervalsDomain.readable) == 0 {
		return intervalsDomain.firstDeclared
	}

	return string(NewReplayPaceDomain(
		intervalsDomain.readable, make([]int, len(intervalsDomain.readable))).Interval().Value())
}

// BacktestRunAdmissionDomain is the per-owner cap on runs queued or running at once: the queue is shared, so one person cannot fill it.
type BacktestRunAdmissionDomain struct {
	ownerActiveLimit int
}

const defaultBacktestRunOwnerActiveLimit = 3

func NewBacktestRunAdmissionDomain(ownerActiveLimit int) BacktestRunAdmissionDomain {
	if ownerActiveLimit <= 0 {
		ownerActiveLimit = defaultBacktestRunOwnerActiveLimit
	}

	return BacktestRunAdmissionDomain{ownerActiveLimit: ownerActiveLimit}
}

func (admissionDomain BacktestRunAdmissionDomain) CheckActiveCount(ownerActiveCount int) error {
	if ownerActiveCount >= admissionDomain.ownerActiveLimit {
		return &backtestRunOwnerLimitError{limit: admissionDomain.ownerActiveLimit}
	}

	return nil
}

// BacktestRunCompositionDomain is one submission whose parts can be replayed together; it is judged before any part is, so a clash is named as a clash.
type BacktestRunCompositionDomain struct{}

func NewBacktestRunCompositionDomain(request BacktestRunRequestDto) (BacktestRunCompositionDomain, error) {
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

var ErrBacktestRunOwnerLimitReached = errors.New("backtest run owner limit reached")

type backtestRunOwnerLimitError struct {
	limit int
}

func (ownerLimitError *backtestRunOwnerLimitError) Error() string {
	return fmt.Sprintf("你同時最多 %d 筆回測在排隊或進行中，等其中一筆結束再送", ownerLimitError.limit)
}

func (ownerLimitError *backtestRunOwnerLimitError) Unwrap() error {
	return ErrBacktestRunOwnerLimitReached
}

func BacktestRunOwnerLimit(err error) (int, bool) {
	var ownerLimitError *backtestRunOwnerLimitError
	if !errors.As(err, &ownerLimitError) {
		return 0, false
	}

	return ownerLimitError.limit, true
}
