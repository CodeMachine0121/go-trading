package assistantqueries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/application/assistantqueries"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// Malformed arguments are refused before anything is read, so no application stands behind these queries. The assistant
// corrects itself from the sentence, which is why every word of it is held.
func TestAssistantQueriesNameWhatIsWrongWithMalformedArguments(t *testing.T) {
	ranBy := func(
		run func(context.Context, vo.AssistantQueryOriginVo, string) (string, error),
	) func(context.Context, string) (string, error) {
		return func(executionContext context.Context, arguments string) (string, error) {
			return run(executionContext, assistantOrigin, arguments)
		}
	}
	appliedBy := func(
		apply func(context.Context, uint, string) (string, error),
	) func(context.Context, string) (string, error) {
		return func(executionContext context.Context, content string) (string, error) {
			return apply(executionContext, assistantViewerID, content)
		}
	}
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
		{"chart drawing create", ranBy(assistantqueries.NewChartDrawingCreateAssistantQuery(nil, vo.ChartDrawingLimitsVo{}).Run), cutShortWhole, cutShortWhole},
		{"chart drawing list", ranBy(assistantqueries.NewChartDrawingListAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"chart drawing remove", ranBy(assistantqueries.NewChartDrawingRemoveAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"indicator calculation", ranBy(assistantqueries.NewIndicatorCalculationAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"k candle range", ranBy(assistantqueries.NewKCandleRangeAssistantQuery(nil, queryMaxResults).Run), cutShortWhole, cutShortWhole},
		{"k candle series", ranBy(assistantqueries.NewKCandleSeriesAssistantQuery(nil, queryMaxResults).Run), cutShortWhole, cutShortWhole},
		{"strategy script create", ranBy(assistantqueries.NewStrategyScriptCreateAssistantQuery(nil, nil).Run), cutShortWhole, cutShortWhole},
		{"strategy script get", ranBy(assistantqueries.NewStrategyScriptGetAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"trading strategy backtest", ranBy(assistantqueries.NewTradingStrategyBacktestAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"trading strategy create", ranBy(assistantqueries.NewTradingStrategyCreateAssistantQuery(nil, nil).Run), cutShortWhole, cutShortWhole},
		{"trading strategy get", ranBy(assistantqueries.NewTradingStrategyGetAssistantQuery(nil).Run), cutShortWhole, cutShortWhole},
		{"strategy script revision", appliedBy(assistantqueries.NewStrategyScriptRevisionApplier(nil).Apply), "EOF", cutShortStream},
		{"trading strategy revision", appliedBy(assistantqueries.NewTradingStrategyRevisionApplier(nil).Apply), "EOF", cutShortStream},
	}

	for _, reader := range readers {
		for _, malformed := range []struct{ name, arguments, expected string }{
			{"not JSON", `nope`, "invalid character 'o' in literal null (expecting 'u')"},
			{"nothing", ``, reader.empty},
			{"cut short", `{"id":`, reader.cutShort},
		} {
			t.Run(reader.name+": "+malformed.name, func(t *testing.T) {
				answer, refusalError := reader.read(t.Context(), malformed.arguments)

				require.ErrorIs(t, refusalError, domains.ErrAssistantQueryArgument)
				assert.Equal(t, refusal+malformed.expected, refusalError.Error())
				assert.Equal(t, refusal+malformed.expected, domains.AssistantReadableReason(refusalError))
				assert.Empty(t, answer)
			})
		}
	}
}
