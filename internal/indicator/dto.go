package indicator

import (
	"encoding/json"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type IndicatorCalculationRequestDto struct {
	Symbol string
	// StartTime begins the stretch; the value count depends on the symbol's open trading
	// hours, not just span divided by interval.
	StartTime time.Time
	Script    string
	// AggregationInterval is raw caller input; the domain parses it, including the empty case.
	AggregationInterval string
	// ResultType is raw caller input; the domain parses it, including the empty case.
	ResultType string
	// EndTime is also the moment computed up to; zero means now.
	EndTime time.Time
	// Parameters travel with the run because the script may never have been saved.
	Parameters []strategyscript.StrategyScriptParameterWriteDto
	// ParameterValues override declared defaults; omitted ones keep their declared value.
	ParameterValues []strategyscript.StrategyScriptParameterValueDto
	// OrderFlowPreparationAllowance bounds gathering order flow for a contract script; zero means no bound. Only bot rounds set it, since they would rather skip a round than run late.
	OrderFlowPreparationAllowance time.Duration
}

// IndicatorCalculationResultDto reports the stretch it read so callers can map values onto
// candles without re-deriving the grid.
type IndicatorCalculationResultDto struct {
	Symbol string `json:"symbol"`
	// Interval is the one actually used, even when the caller named none.
	Interval string `json:"interval"`
	// RequiredCandleCount and UsedCandleCount differ only when the stretch is partly stored;
	// RequiredCandleCount includes the look-back, so it is not the request's candleCount.
	RequiredCandleCount int `json:"requiredCandleCount"`
	UsedCandleCount     int `json:"usedCandleCount"`
	// OpenTimes lists each candle's open time, earliest first; the nth list value belongs to
	// the nth open time.
	OpenTimes  []time.Time `json:"openTimes"`
	ResultType string      `json:"resultType"`
	// Values is keyed by indicator name and is empty under the signal kind.
	Values map[string]IndicatorValueDto `json:"values"`
	// Signal is buy, sell or hold under the signal kind and empty otherwise.
	Signal string `json:"signal,omitempty"`
}

// IndicatorValueDto holds content in exactly one of Numbers or Booleans; a lone value
// occupies the first slot.
type IndicatorValueDto struct {
	IsList   bool
	Numbers  []float64
	Booleans []bool
}

// MarshalJSON writes a series as an array and a lone value as a scalar, reporting zero for
// an unfilled lone value.
func (indicatorValueDto IndicatorValueDto) MarshalJSON() ([]byte, error) {
	if indicatorValueDto.IsList {
		if indicatorValueDto.Numbers != nil {
			return json.Marshal(indicatorValueDto.Numbers)
		}

		return json.Marshal(indicatorValueDto.Booleans)
	}

	if indicatorValueDto.Numbers != nil {
		loneNumber := 0.0
		if len(indicatorValueDto.Numbers) > 0 {
			loneNumber = indicatorValueDto.Numbers[0]
		}

		return json.Marshal(loneNumber)
	}

	loneAnswer := false
	if len(indicatorValueDto.Booleans) > 0 {
		loneAnswer = indicatorValueDto.Booleans[0]
	}

	return json.Marshal(loneAnswer)
}
