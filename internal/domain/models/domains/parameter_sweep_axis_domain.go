package domains

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// parameterSweepFields lists the sweepable fields in the order a refusal names them.
var parameterSweepFields = []backtest.ParameterSweepFieldVo{
	backtest.ParameterSweepStrategyScriptParameter,
	backtest.ParameterSweepStopLossPercentage,
	backtest.ParameterSweepTakeProfitPercentage,
	backtest.ParameterSweepEntryCostPercentage,
	backtest.ParameterSweepExitCostPercentage,
	backtest.ParameterSweepLeverage,
	backtest.ParameterSweepSlippagePercentage,
}

// parameterSweepFieldLabels are the names a person reads the fixed fields by.
var parameterSweepFieldLabels = map[backtest.ParameterSweepFieldVo]string{
	backtest.ParameterSweepStrategyScriptParameter: "策略腳本參數",
	backtest.ParameterSweepStopLossPercentage:      "回測止損距離",
	backtest.ParameterSweepTakeProfitPercentage:    "回測止盈距離",
	backtest.ParameterSweepEntryCostPercentage:     "進場成本率",
	backtest.ParameterSweepExitCostPercentage:      "出場成本率",
	backtest.ParameterSweepLeverage:                "槓桿",
	backtest.ParameterSweepSlippagePercentage:      "滑價",
}

// ParameterSweepAxisDomain is one validated axis: which number varies and the values it takes. Its field table is the only place that knows how a field lands on each kind of request.
type ParameterSweepAxisDomain struct {
	field                       backtest.ParameterSweepFieldVo
	strategyScriptParameterName string
	signalSourceLabel           string
	from                        decimal.Decimal
	step                        decimal.Decimal
	// valueCount is counted rather than listed, so a refused oversized axis is never expanded.
	valueCount decimal.Decimal
	listed     []decimal.Decimal
}

func NewParameterSweepAxisDomain(
	kind backtest.BacktestRunKindVo, request backtest.BacktestRunRequestDto, axisDto backtest.ParameterSweepAxisDto,
) (ParameterSweepAxisDomain, error) {
	field := backtest.ParameterSweepFieldVo(strings.TrimSpace(axisDto.Field))
	if !slices.Contains(parameterSweepFields, field) {
		sweepable := make([]string, 0, len(parameterSweepFields))
		for _, sweepableField := range parameterSweepFields {
			sweepable = append(sweepable, fmt.Sprintf("%s（%s）", sweepableField, parameterSweepFieldLabels[sweepableField]))
		}

		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %q 不能掃，可掃的參數有 %s",
			ErrParameterSweepInvalid, axisDto.Field, strings.Join(sweepable, "、"))
	}

	isContract := kind == backtest.BacktestRunContractScript || kind == backtest.BacktestRunContractTradingStrategy
	isTradingStrategy := kind == backtest.BacktestRunSpotTradingStrategy || kind == backtest.BacktestRunContractTradingStrategy
	if kind != backtest.BacktestRunSpotScript && !isContract && !isTradingStrategy {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 認不得的回測種類 %q", ErrParameterSweepInvalid, kind)
	}
	if (kind == backtest.BacktestRunSpotScript && request.SpotScript == nil) ||
		(kind == backtest.BacktestRunContractScript && request.ContractScript == nil) ||
		(kind == backtest.BacktestRunSpotTradingStrategy && request.SpotTradingStrategy == nil) ||
		(kind == backtest.BacktestRunContractTradingStrategy && request.ContractTradingStrategy == nil) {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 參數掃描沒有帶要掃的回測要求", ErrParameterSweepInvalid)
	}
	if !isContract && (field == backtest.ParameterSweepLeverage || field == backtest.ParameterSweepSlippagePercentage) {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 現貨回測不能掃%s",
			ErrParameterSweepInvalid, parameterSweepFieldLabels[field])
	}

	axisDomain := ParameterSweepAxisDomain{field: field}
	if field == backtest.ParameterSweepStrategyScriptParameter {
		axisDomain.strategyScriptParameterName = strings.TrimSpace(axisDto.StrategyScriptParameterName)
		if axisDomain.strategyScriptParameterName == "" {
			return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 掃策略腳本參數要寫出參數的名字", ErrParameterSweepInvalid)
		}

		var declaredParameters []strategyscript.StrategyScriptParameterWriteDto
		switch kind {
		case backtest.BacktestRunSpotScript:
			declaredParameters = request.SpotScript.Parameters
		case backtest.BacktestRunContractScript:
			declaredParameters = request.ContractScript.Parameters
		default:
			axisDomain.signalSourceLabel = strings.TrimSpace(axisDto.SignalSourceLabel)
			if axisDomain.signalSourceLabel == "" {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 交易策略掃 %q 要指明是哪一個信號來源",
					ErrParameterSweepInvalid, axisDomain.strategyScriptParameterName)
			}

			var signalSources []backtest.ResolvedSignalSourceDto
			if kind == backtest.BacktestRunSpotTradingStrategy {
				signalSources = request.SpotTradingStrategy.SignalSources
			} else {
				signalSources = request.ContractTradingStrategy.SignalSources
			}
			sourceIndex := slices.IndexFunc(signalSources, func(source backtest.ResolvedSignalSourceDto) bool {
				return strings.TrimSpace(source.Label) == axisDomain.signalSourceLabel
			})
			if sourceIndex < 0 {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 這個交易策略沒有叫 %q 的信號來源",
					ErrParameterSweepInvalid, axisDomain.signalSourceLabel)
			}
			declaredParameters = signalSources[sourceIndex].Parameters
		}

		if !slices.ContainsFunc(declaredParameters, func(parameter strategyscript.StrategyScriptParameterWriteDto) bool {
			return strings.TrimSpace(parameter.Name) == axisDomain.strategyScriptParameterName
		}) {
			return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 策略腳本沒有宣告 %q 這個參數",
				ErrParameterSweepInvalid, axisDomain.strategyScriptParameterName)
		}
	}

	isRange := axisDto.From != nil || axisDto.To != nil || axisDto.Step != nil
	isListed := len(axisDto.Values) > 0
	switch {
	case isRange && isListed:
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的取值只能擇一寫法：起點終點間距，或直接列出",
			ErrParameterSweepInvalid, axisDomain.Label())
	case isListed:
		seen := make(map[string]struct{}, len(axisDto.Values))
		for _, value := range axisDto.Values {
			if _, isSeen := seen[value.String()]; isSeen {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的取值重複了：%s",
					ErrParameterSweepInvalid, axisDomain.Label(), value.String())
			}
			seen[value.String()] = struct{}{}
		}
		axisDomain.listed = slices.Clone(axisDto.Values)
		axisDomain.valueCount = decimal.NewFromInt(int64(len(axisDto.Values)))
	case axisDto.From == nil || axisDto.To == nil || axisDto.Step == nil:
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 要給起點、終點與間距，或直接列出取值",
			ErrParameterSweepInvalid, axisDomain.Label())
	case axisDto.From.GreaterThan(*axisDto.To):
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的起點不能大於終點",
			ErrParameterSweepInvalid, axisDomain.Label())
	case !axisDto.Step.IsPositive():
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的間距要大於零",
			ErrParameterSweepInvalid, axisDomain.Label())
	default:
		axisDomain.from, axisDomain.step = *axisDto.From, *axisDto.Step
		// The whole quotient is exact, so an end that sits on a step is taken and one between steps is not.
		stepsToEnd, _ := axisDto.To.Sub(*axisDto.From).QuoRem(*axisDto.Step, 0)
		axisDomain.valueCount = stepsToEnd.Add(decimal.NewFromInt(1))
	}

	return axisDomain, nil
}

// Label is the name a person reads the axis by: the parameter's own name, with its signal source when there is one.
func (axisDomain ParameterSweepAxisDomain) Label() string {
	switch {
	case axisDomain.signalSourceLabel != "":
		return axisDomain.signalSourceLabel + "／" + axisDomain.strategyScriptParameterName
	case axisDomain.strategyScriptParameterName != "":
		return axisDomain.strategyScriptParameterName
	default:
		return parameterSweepFieldLabels[axisDomain.field]
	}
}

// ValueCount is the number of values without listing them.
func (axisDomain ParameterSweepAxisDomain) ValueCount() decimal.Decimal {
	return axisDomain.valueCount
}

// Values are the listed values in their order, or From, From+Step, … up to To, in exact decimals.
func (axisDomain ParameterSweepAxisDomain) Values() []decimal.Decimal {
	if axisDomain.listed != nil {
		return slices.Clone(axisDomain.listed)
	}

	valueCount := axisDomain.valueCount.IntPart()
	values := make([]decimal.Decimal, 0, valueCount)
	for valueIndex := range valueCount {
		values = append(values, axisDomain.from.Add(axisDomain.step.Mul(decimal.NewFromInt(valueIndex))))
	}

	return values
}

// IsSameParameterAs is true when two axes would vary the same number.
func (axisDomain ParameterSweepAxisDomain) IsSameParameterAs(other ParameterSweepAxisDomain) bool {
	return axisDomain.field == other.field &&
		axisDomain.strategyScriptParameterName == other.strategyScriptParameterName &&
		axisDomain.signalSourceLabel == other.signalSourceLabel
}

// AppliedTo is the field table: a copy of the request with this axis' number set to the value, sharing nothing the caller could see change.
func (axisDomain ParameterSweepAxisDomain) AppliedTo(
	kind backtest.BacktestRunKindVo, request backtest.BacktestRunRequestDto, value decimal.Decimal,
) backtest.BacktestRunRequestDto {
	// parameterValuesWith overrides the parameter's value in a copy, adding it when the request left it at its default.
	parameterValuesWith := func(parameterValues []strategyscript.StrategyScriptParameterValueDto) []strategyscript.StrategyScriptParameterValueDto {
		varied := slices.Clone(parameterValues)
		for valueIndex, parameterValue := range varied {
			if strings.TrimSpace(parameterValue.Name) == axisDomain.strategyScriptParameterName {
				varied[valueIndex].Value = value.InexactFloat64()

				return varied
			}
		}

		return append(varied, strategyscript.StrategyScriptParameterValueDto{
			Name: axisDomain.strategyScriptParameterName, Value: value.InexactFloat64(),
		})
	}
	// signalSourcesWith copies the sources and varies only the named one's parameter.
	signalSourcesWith := func(signalSources []backtest.ResolvedSignalSourceDto) []backtest.ResolvedSignalSourceDto {
		varied := slices.Clone(signalSources)
		for sourceIndex, source := range varied {
			if strings.TrimSpace(source.Label) == axisDomain.signalSourceLabel {
				varied[sourceIndex].ParameterValues = parameterValuesWith(source.ParameterValues)
			}
		}

		return varied
	}

	applied := backtest.BacktestRunRequestDto{}
	switch kind {
	case backtest.BacktestRunSpotScript:
		spotRequest := *request.SpotScript
		switch axisDomain.field {
		case backtest.ParameterSweepStopLossPercentage:
			spotRequest.StopLossPercentage = value
		case backtest.ParameterSweepTakeProfitPercentage:
			spotRequest.TakeProfitPercentage = value
		case backtest.ParameterSweepEntryCostPercentage:
			spotRequest.EntryCostPercentage = value
		case backtest.ParameterSweepExitCostPercentage:
			spotRequest.ExitCostPercentage = value
		case backtest.ParameterSweepStrategyScriptParameter:
			spotRequest.ParameterValues = parameterValuesWith(spotRequest.ParameterValues)
		}
		applied.SpotScript = &spotRequest
	case backtest.BacktestRunContractScript:
		contractRequest := *request.ContractScript
		switch axisDomain.field {
		case backtest.ParameterSweepStopLossPercentage:
			contractRequest.StopLossPercentage = value
		case backtest.ParameterSweepTakeProfitPercentage:
			contractRequest.TakeProfitPercentage = value
		case backtest.ParameterSweepEntryCostPercentage:
			contractRequest.EntryCostPercentage = value
		case backtest.ParameterSweepExitCostPercentage:
			contractRequest.ExitCostPercentage = value
		case backtest.ParameterSweepLeverage:
			contractRequest.Leverage = value
		case backtest.ParameterSweepSlippagePercentage:
			contractRequest.SlippagePercentage = value
		case backtest.ParameterSweepStrategyScriptParameter:
			contractRequest.ParameterValues = parameterValuesWith(contractRequest.ParameterValues)
		}
		applied.ContractScript = &contractRequest
	case backtest.BacktestRunSpotTradingStrategy:
		strategyRequest := *request.SpotTradingStrategy
		switch axisDomain.field {
		case backtest.ParameterSweepStopLossPercentage:
			strategyRequest.StopLossPercentage = value
		case backtest.ParameterSweepTakeProfitPercentage:
			strategyRequest.TakeProfitPercentage = value
		case backtest.ParameterSweepEntryCostPercentage:
			strategyRequest.EntryCostPercentage = value
		case backtest.ParameterSweepExitCostPercentage:
			strategyRequest.ExitCostPercentage = value
		case backtest.ParameterSweepStrategyScriptParameter:
			strategyRequest.SignalSources = signalSourcesWith(strategyRequest.SignalSources)
		}
		applied.SpotTradingStrategy = &strategyRequest
	case backtest.BacktestRunContractTradingStrategy:
		strategyRequest := *request.ContractTradingStrategy
		switch axisDomain.field {
		case backtest.ParameterSweepStopLossPercentage:
			strategyRequest.StopLossPercentage = value
		case backtest.ParameterSweepTakeProfitPercentage:
			strategyRequest.TakeProfitPercentage = value
		case backtest.ParameterSweepEntryCostPercentage:
			strategyRequest.EntryCostPercentage = value
		case backtest.ParameterSweepExitCostPercentage:
			strategyRequest.ExitCostPercentage = value
		case backtest.ParameterSweepLeverage:
			strategyRequest.Leverage = value
		case backtest.ParameterSweepSlippagePercentage:
			strategyRequest.SlippagePercentage = value
		case backtest.ParameterSweepStrategyScriptParameter:
			strategyRequest.SignalSources = signalSourcesWith(strategyRequest.SignalSources)
		}
		applied.ContractTradingStrategy = &strategyRequest
	}

	return applied
}

func (axisDomain ParameterSweepAxisDomain) ToAxisResultDto() backtest.ParameterSweepAxisResultDto {
	return backtest.ParameterSweepAxisResultDto{
		Label:                       axisDomain.Label(),
		Field:                       string(axisDomain.field),
		StrategyScriptParameterName: axisDomain.strategyScriptParameterName,
		SignalSourceLabel:           axisDomain.signalSourceLabel,
		Values:                      axisDomain.Values(),
	}
}
