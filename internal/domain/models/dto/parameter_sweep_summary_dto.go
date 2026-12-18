package dto

import (
	"encoding/json"
	"fmt"
)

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

// UnmarshalJSON reads a stored summary back; only a contract summary carries liquidationExitCount, so its presence tells the two apart.
func (summaryDto *ParameterSweepSummaryDto) UnmarshalJSON(data []byte) error {
	keys := map[string]json.RawMessage{}
	if decodeError := json.Unmarshal(data, &keys); decodeError != nil {
		return fmt.Errorf("read parameter sweep summary: %w", decodeError)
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
