package assistant

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
)

// Malformed arguments are refused before anything is read, so no application stands behind these queries. The assistant
// corrects itself from the sentence, which is why every word of it is held.
func TestAssistantQueriesNameWhatIsWrongWithMalformedArguments(t *testing.T) {
	const (
		refusal = "assistant query argument rejected: 參數不是合法的 JSON: "
		// A query reads its arguments whole, while an applier reads them as a stream, so they end differently.
		cutShortWhole  = "unexpected end of JSON input"
		cutShortStream = "unexpected EOF"
	)
	readers := []struct {
		name     string
		read     func(context.Context, string) (string, error)
		empty    string
		cutShort string
	}{
		{"chart drawing create", ranByAssistant(NewChartDrawingCreateAssistantQuery(nil, chartdrawing.ChartDrawingLimitsVo{}).Run), cutShortWhole, cutShortWhole},
		{"chart drawing list", ranByAssistant(NewChartDrawingListAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"chart drawing remove", ranByAssistant(NewChartDrawingRemoveAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"indicator calculation", ranByAssistant(NewIndicatorCalculationAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"k candle range", ranByAssistant(NewKCandleRangeAssistantQuery(nil, queryMaxResults).Run), cutShortWhole, cutShortWhole},
		{"k candle series", ranByAssistant(NewKCandleSeriesAssistantQuery(nil, queryMaxResults).Run), cutShortWhole, cutShortWhole},
		{"strategy script create", ranByAssistant(NewStrategyScriptCreateAssistantQuery(nil, nil).Run), cutShortWhole, cutShortWhole},
		{"strategy script get", ranByAssistant(NewStrategyScriptGetAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"trading strategy backtest", ranByAssistant(NewTradingStrategyBacktestAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"trading strategy create", ranByAssistant(NewTradingStrategyCreateAssistantQuery(nil, nil).Run), cutShortWhole, cutShortWhole},
		{"trading strategy get", ranByAssistant(NewTradingStrategyGetAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"strategy script revision", appliedByOwner(NewStrategyScriptRevisionApplier(nil).Apply), "EOF", cutShortStream},
		{"trading strategy revision", appliedByOwner(NewTradingStrategyRevisionApplier(nil).Apply), "EOF", cutShortStream},
	}

	for _, reader := range readers {
		for _, malformed := range []struct{ name, arguments, expected string }{
			{"not JSON", `nope`, "invalid character 'o' in literal null (expecting 'u')"},
			{"nothing", ``, reader.empty},
			{"cut short", `{"id":`, reader.cutShort},
		} {
			t.Run(reader.name+": "+malformed.name, func(t *testing.T) {
				answer, refusalError := reader.read(t.Context(), malformed.arguments)

				require.ErrorIs(t, refusalError, ErrAssistantQueryArgument)
				assert.Equal(t, refusal+malformed.expected, refusalError.Error())
				assert.Equal(t, refusal+malformed.expected, AssistantReadableReason(refusalError))
				assert.Empty(t, answer)
			})
		}
	}
}
