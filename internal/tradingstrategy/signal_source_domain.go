package tradingstrategy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// strategyBotSignalSourceMaxCount bounds round cost, since every source is a full script run
// per trigger for every running bot.
const strategyBotSignalSourceMaxCount = 10

const strategyBotSignalSourceLabelMaxLength = 32

// TradingStrategySignalSourcesDomain validates the source set: distinct labels, bounded
// count, and only declared parameters.
type TradingStrategySignalSourcesDomain struct {
	sources []TradingStrategySignalSourceDomain
	labels  []string
}

func NewTradingStrategySignalSourcesDomain(
	sources []TradingStrategySignalSourceWriteDto,
) (TradingStrategySignalSourcesDomain, error) {
	if len(sources) == 0 {
		return TradingStrategySignalSourcesDomain{}, fmt.Errorf(
			"%w: 一份交易策略至少要有一個信號來源", ErrTradingStrategyValidation)
	}

	if len(sources) > strategyBotSignalSourceMaxCount {
		return TradingStrategySignalSourcesDomain{}, fmt.Errorf(
			"%w: 一份交易策略的信號來源上限是 %d 個",
			ErrTradingStrategyValidation, strategyBotSignalSourceMaxCount)
	}

	settledSources := make([]TradingStrategySignalSourceDomain, 0, len(sources))
	labels := make([]string, 0, len(sources))

	for _, source := range sources {
		settledSource, sourceError := NewTradingStrategySignalSourceDomain(source, labels)
		if sourceError != nil {
			return TradingStrategySignalSourcesDomain{}, sourceError
		}
		if scriptError := settledSource.CheckScript(); scriptError != nil {
			return TradingStrategySignalSourcesDomain{}, scriptError
		}
		settledSources = append(settledSources, settledSource)
		labels = append(labels, settledSource.Label())
	}

	return TradingStrategySignalSourcesDomain{sources: settledSources, labels: labels}, nil
}

// RequireMarketDataKind refuses, by name, a source whose script reads a different kind of
// market than the trading strategy.
func (tradingStrategySignalSourcesDomain TradingStrategySignalSourcesDomain) RequireMarketDataKind(
	marketDataKind market.MarketDataKindDomain,
) error {
	for _, signalSource := range tradingStrategySignalSourcesDomain.sources {
		source := signalSource.source
		sourceKind, kindError := market.NewMarketDataKindDomain(source.DeclaredMarketDataKind)
		if kindError != nil {
			return fmt.Errorf("%w: %w", ErrTradingStrategyValidation, kindError)
		}

		if sourceKind.Value() != marketDataKind.Value() {
			return fmt.Errorf(
				"%w: 信號來源 %q 指名的那支策略腳本吃的是%s，這份交易策略吃的是%s——"+
					"一份交易策略的每一個信號來源都要吃同一種行情",
				ErrTradingStrategyValidation, source.Label, sourceKind.Label(), marketDataKind.Label())
		}
	}

	return nil
}

func (tradingStrategySignalSourcesDomain TradingStrategySignalSourcesDomain) Labels() []string {
	return tradingStrategySignalSourcesDomain.labels
}

// ToEntities leaves IDs unset for the store to assign.
func (tradingStrategySignalSourcesDomain TradingStrategySignalSourcesDomain) ToEntities() []TradingStrategySignalSource {
	signalSources := make(
		[]TradingStrategySignalSource, 0, len(tradingStrategySignalSourcesDomain.sources))

	for _, source := range tradingStrategySignalSourcesDomain.sources {
		signalSources = append(signalSources, source.ToEntity())
	}

	return signalSources
}

// TradingStrategySignalSourceDomain is one source whose label, interval and script a trading strategy may use.
type TradingStrategySignalSourceDomain struct {
	source TradingStrategySignalSourceWriteDto
}

// NewTradingStrategySignalSourceDomain reports the first rule the source breaks; the labels are those of the sources before
// it, which it may not repeat.
func NewTradingStrategySignalSourceDomain(
	source TradingStrategySignalSourceWriteDto, takenLabels []string,
) (TradingStrategySignalSourceDomain, error) {
	label := strings.TrimSpace(source.Label)
	if label == "" {
		return TradingStrategySignalSourceDomain{}, fmt.Errorf(
			"%w: 每一個信號來源都要有一個代號", ErrTradingStrategyValidation)
	}

	if len([]rune(label)) > strategyBotSignalSourceLabelMaxLength {
		return TradingStrategySignalSourceDomain{}, fmt.Errorf(
			"%w: 信號來源代號長度上限為 %d 個字",
			ErrTradingStrategyValidation, strategyBotSignalSourceLabelMaxLength)
	}

	if slices.Contains(takenLabels, label) {
		return TradingStrategySignalSourceDomain{}, fmt.Errorf(
			"%w: 信號來源代號 %q 重複了，同一份交易策略內的代號必須各不相同",
			ErrTradingStrategyValidation, label)
	}

	if source.StrategyScriptID == 0 {
		return TradingStrategySignalSourceDomain{}, fmt.Errorf(
			"%w: 信號來源 %q 必須指名一支策略腳本", ErrTradingStrategyValidation, label)
	}

	aggregationInterval, intervalError := market.NewAggregationIntervalDomain(source.AggregationInterval)
	if intervalError != nil {
		return TradingStrategySignalSourceDomain{}, fmt.Errorf(
			"%w: 信號來源 %q 的彙總刻度不對：%w", ErrTradingStrategyValidation, label, intervalError)
	}

	source.Label = label
	source.AggregationInterval = string(aggregationInterval.Value())

	return TradingStrategySignalSourceDomain{source: source}, nil
}

// CheckScript refuses a script that says no signal of its own, or does not declare a parameter it is given.
func (sourceDomain TradingStrategySignalSourceDomain) CheckScript() error {
	label := sourceDomain.source.Label

	// A source must produce signals to be compared in conditions; this is refused here
	// because sources can be named by the screen, the assistant or raw requests.
	declaredResultType, resultTypeError := strategyscript.NewIndicatorResultTypeDomain(sourceDomain.source.DeclaredResultType)
	if resultTypeError != nil {
		return fmt.Errorf(
			"%w: 信號來源 %q 指名的那支策略腳本的指標值種類不對：%w",
			ErrTradingStrategyValidation, label, resultTypeError)
	}

	if !declaredResultType.IsSignal() {
		return fmt.Errorf(
			"%w: 信號來源 %q 指名的那支策略腳本不吐訊號——它的指標值種類是 %q，"+
				"而條件比對的是買入／賣出／持有，只有 %q 這一種說得出那三個值",
			ErrTradingStrategyValidation, label,
			string(declaredResultType.Value()), string(strategyscript.IndicatorResultTypeSignal))
	}

	declaredUsage, usageError := strategyscript.NewStrategyScriptUsageDomain(sourceDomain.source.DeclaredUsage)
	if usageError != nil {
		return fmt.Errorf(
			"%w: 信號來源 %q 指名的那支策略腳本的用途不對：%w", ErrTradingStrategyValidation, label, usageError)
	}

	if calculationError := declaredUsage.RequireCalculation("當信號來源"); calculationError != nil {
		return fmt.Errorf(
			"%w: 信號來源 %q：%w", ErrTradingStrategyValidation, label, calculationError)
	}

	// Undeclared parameters are refused now rather than failing the bot at run time.
	for _, parameterValue := range sourceDomain.source.ParameterValues {
		parameterName := strings.TrimSpace(parameterValue.Name)
		declaresIt := slices.ContainsFunc(
			sourceDomain.source.DeclaredParameters,
			func(declaredParameter strategyscript.StrategyScriptParameterWriteDto) bool {
				return strings.TrimSpace(declaredParameter.Name) == parameterName
			})
		if !declaresIt {
			return fmt.Errorf(
				"%w: 信號來源 %q 給了參數 %q 的值，但它指名的那支策略腳本沒有宣告這個名字",
				ErrTradingStrategyValidation, label, parameterValue.Name)
		}
	}

	return nil
}

func (sourceDomain TradingStrategySignalSourceDomain) Label() string {
	return sourceDomain.source.Label
}

// ToEntity leaves the ID unset for the store to assign.
func (sourceDomain TradingStrategySignalSourceDomain) ToEntity() TradingStrategySignalSource {
	source := sourceDomain.source
	parameterValues := make(
		[]TradingStrategySignalSourceParameterValue, 0, len(source.ParameterValues))
	for _, parameterValue := range source.ParameterValues {
		parameterValues = append(parameterValues, TradingStrategySignalSourceParameterValue{
			Name:  strings.TrimSpace(parameterValue.Name),
			Value: parameterValue.Value,
		})
	}

	return TradingStrategySignalSource{
		Label:               source.Label,
		StrategyScriptID:    source.StrategyScriptID,
		AggregationInterval: source.AggregationInterval,
		ParameterValues:     parameterValues,
	}
}
