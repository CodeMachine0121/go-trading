package backtest

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// ParameterSweepAxisDto gives its values either as From, To and Step or as a list, never both.
type ParameterSweepAxisDto struct {
	Field string `json:"field"`
	// StrategyScriptParameterName is read only when Field is strategyScriptParameter.
	StrategyScriptParameterName string `json:"strategyScriptParameterName,omitempty"`
	// SignalSourceLabel names the source whose parameter varies; a trading strategy needs it, a script does not.
	SignalSourceLabel string            `json:"signalSourceLabel,omitempty"`
	From              *decimal.Decimal  `json:"from,omitempty"`
	To                *decimal.Decimal  `json:"to,omitempty"`
	Step              *decimal.Decimal  `json:"step,omitempty"`
	Values            []decimal.Decimal `json:"values,omitempty"`
}

// ParameterSweepAxisResultDto is one axis as expanded, with the name a person reads it by.
type ParameterSweepAxisResultDto struct {
	Label                       string            `json:"label"`
	Field                       string            `json:"field"`
	StrategyScriptParameterName string            `json:"strategyScriptParameterName"`
	SignalSourceLabel           string            `json:"signalSourceLabel"`
	Values                      []decimal.Decimal `json:"values"`
}

// ParameterSweepCellDto holds one combination's summaries, never its trades or equity curve; a failed cell has a reason and no summary.
type ParameterSweepCellDto struct {
	// Values follow the axes' order.
	Values  []decimal.Decimal         `json:"values"`
	Summary *ParameterSweepSummaryDto `json:"summary"`
	// InSampleSummary and ValidationSummary are nil when the replay was not split.
	InSampleSummary   *ParameterSweepSummaryDto `json:"inSampleSummary"`
	ValidationSummary *ParameterSweepSummaryDto `json:"validationSummary"`
	FailureReason     string                    `json:"failureReason"`
}

// ParameterSweepDescriptionDto tells a listed run is a sweep, over which axes and how many cells.
type ParameterSweepDescriptionDto struct {
	Axes      []ParameterSweepAxisResultDto `json:"axes"`
	CellCount int                           `json:"cellCount"`
}

// ParameterSweepDto is the one or two axes a sweep varies; it travels inside the run's request so a stored sweep replays as submitted.
type ParameterSweepDto struct {
	Axes []ParameterSweepAxisDto `json:"axes"`
}

// ParameterSweepRequestDto is all a sweep needs, the stretch included in Request, so it can be run over any stretch without a backtest run around it.
type ParameterSweepRequestDto struct {
	Kind    string
	Request BacktestRunRequestDto
	Sweep   ParameterSweepDto
	// TimeAllowance bounds the whole sweep; each cell is bounded only by it.
	TimeAllowance time.Duration
}

// ParameterSweepResultDto is the matrix: cells run row by row, the first axis down and the second across.
type ParameterSweepResultDto struct {
	Axes  []ParameterSweepAxisResultDto `json:"axes"`
	Cells []ParameterSweepCellDto       `json:"cells"`
}

// ParameterSweepSummaryDto carries a replay's summary whole, so any figure later added to a summary shows up in every cell.
type ParameterSweepSummaryDto struct {
	Spot     *BacktestSummaryDto
	Contract *ContractBacktestSummaryDto
}

// MarshalJSON writes the one summary present as itself, exactly as a single replay reports it.
func (summaryDto ParameterSweepSummaryDto) MarshalJSON() ([]byte, error) {
	if summaryDto.Contract != nil {
		return json.Marshal(summaryDto.Contract)
	}
	if summaryDto.Spot != nil {
		return json.Marshal(summaryDto.Spot)
	}

	return []byte("null"), nil
}

// UnmarshalJSON reads a stored summary back; only a contract summary carries liquidationExitCount, so its presence tells the two apart, and null, as an empty summary is written, reads back as no summary at all.
func (summaryDto *ParameterSweepSummaryDto) UnmarshalJSON(data []byte) error {
	keys := map[string]json.RawMessage{}
	if decodeError := json.Unmarshal(data, &keys); decodeError != nil {
		return fmt.Errorf("read parameter sweep summary: %w", decodeError)
	}
	// Decoding null empties the map to nil.
	if keys == nil {
		summaryDto.Spot, summaryDto.Contract = nil, nil

		return nil
	}

	if _, isContract := keys["liquidationExitCount"]; isContract {
		contractSummary := ContractBacktestSummaryDto{}
		summaryDto.Contract, summaryDto.Spot = &contractSummary, nil

		return json.Unmarshal(data, &contractSummary)
	}

	spotSummary := BacktestSummaryDto{}
	summaryDto.Spot, summaryDto.Contract = &spotSummary, nil

	return json.Unmarshal(data, &spotSummary)
}
