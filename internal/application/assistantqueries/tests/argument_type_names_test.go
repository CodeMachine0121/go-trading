package assistantqueries_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/application/assistantqueries"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
)

// Go puts the package and the name of a type into the text a malformed argument is refused with, and the assistant reads
// that text. The sentences are frozen: moving or renaming an argument type must not reach them.
func TestAMalformedArgumentIsAnsweredWithTheSameTypeNames(t *testing.T) {
	type malformedArgument struct{ arguments, expected string }
	whole := func(typeName string) malformedArgument {
		return malformedArgument{`[]`, "cannot unmarshal array into Go value of type assistantqueries." + typeName}
	}
	strategyScriptWrite := []malformedArgument{
		whole("strategyScriptWriteAssistantArguments"),
		{`{"name":{}}`, "cannot unmarshal object into Go struct field strategyScriptWriteAssistantArguments.name of type string"},
		{`{"parameters":1}`, "cannot unmarshal number into Go struct field strategyScriptWriteAssistantArguments.parameters of type []assistantqueries.strategyScriptParameterAssistantArgument"},
		{`{"parameters":[1]}`, "cannot unmarshal number into strategyScriptWriteAssistantArguments.parameters.0 of type assistantqueries.strategyScriptParameterAssistantArgument"},
	}
	tradingStrategyWrite := []malformedArgument{
		whole("tradingStrategyWriteAssistantArguments"),
		{`{"name":{}}`, "cannot unmarshal object into Go struct field tradingStrategyWriteAssistantArguments.name of type string"},
		{`{"signalSources":1}`, "cannot unmarshal number into Go struct field tradingStrategyWriteAssistantArguments.signalSources of type []assistantqueries.tradingStrategySignalSourceAssistantArgument"},
		{`{"signalSources":[1]}`, "cannot unmarshal number into tradingStrategyWriteAssistantArguments.signalSources.0 of type assistantqueries.tradingStrategySignalSourceAssistantArgument"},
		{`{"signalSources":[{"parameterValues":1}]}`, "cannot unmarshal number into Go struct field tradingStrategyWriteAssistantArguments.signalSources.0.parameterValues of type []assistantqueries.tradingStrategyParameterValueAssistantArgument"},
		{`{"signalSources":[{"parameterValues":[1]}]}`, "cannot unmarshal number into tradingStrategyWriteAssistantArguments.signalSources.0.parameterValues.0 of type assistantqueries.tradingStrategyParameterValueAssistantArgument"},
		{`{"buyCondition":1}`, "cannot unmarshal number into Go struct field tradingStrategyWriteAssistantArguments.buyCondition of type assistantqueries.tradingStrategyConditionAssistantArgument"},
		{`{"buyCondition":{"conditions":1}}`, "cannot unmarshal number into Go struct field tradingStrategyWriteAssistantArguments.buyCondition.conditions of type []assistantqueries.tradingStrategyConditionAssistantArgument"},
		{`{"buyCondition":{"conditions":[1]}}`, "cannot unmarshal number into tradingStrategyWriteAssistantArguments.buyCondition.conditions.0 of type assistantqueries.tradingStrategyConditionAssistantArgument"},
		{`{"sellCondition":1}`, "cannot unmarshal number into Go struct field tradingStrategyWriteAssistantArguments.sellCondition of type assistantqueries.tradingStrategyConditionAssistantArgument"},
	}
	readers := []struct {
		name      string
		read      func(ctx context.Context, arguments string) (string, error)
		malformed []malformedArgument
	}{
		{"chart drawing create", ranByAssistant(assistantqueries.NewChartDrawingCreateAssistantQuery(nil, chartdrawing.ChartDrawingLimitsVo{}).Run), []malformedArgument{
			whole("chartDrawingCreateAssistantArguments"),
			{`{"market":{}}`, "cannot unmarshal object into Go struct field chartDrawingCreateAssistantArguments.market of type string"},
			{`{"drawings":1}`, "cannot unmarshal number into Go struct field chartDrawingCreateAssistantArguments.drawings of type []assistantqueries.chartDrawingAssistantArgument"},
			{`{"drawings":[1]}`, "cannot unmarshal number into chartDrawingCreateAssistantArguments.drawings.0 of type assistantqueries.chartDrawingAssistantArgument"},
			{`{"drawings":[{"anchors":1}]}`, "cannot unmarshal number into Go struct field chartDrawingCreateAssistantArguments.drawings.0.anchors of type []assistantqueries.chartDrawingAnchorAssistantArgument"},
			{`{"drawings":[{"anchors":[1]}]}`, "cannot unmarshal number into chartDrawingCreateAssistantArguments.drawings.0.anchors.0 of type assistantqueries.chartDrawingAnchorAssistantArgument"},
		}},
		{"chart drawing list", ranByAssistant(assistantqueries.NewChartDrawingListAssistantQuery(nil).Run), []malformedArgument{
			whole("chartDrawingPlaceAssistantArguments"), {`{"market":{}}`, "cannot unmarshal object into Go struct field chartDrawingPlaceAssistantArguments.market of type string"},
		}},
		{"chart drawing remove", ranByAssistant(assistantqueries.NewChartDrawingRemoveAssistantQuery(nil).Run), []malformedArgument{
			whole("chartDrawingRemoveAssistantArguments"), {`{"drawingIds":1}`, "cannot unmarshal number into Go struct field chartDrawingRemoveAssistantArguments.drawingIds of type []uint"},
		}},
		{"indicator calculation", ranByAssistant(assistantqueries.NewIndicatorCalculationAssistantQuery(nil).Run), []malformedArgument{
			whole("indicatorCalculationAssistantArguments"),
			{`{"symbol":{}}`, "cannot unmarshal object into Go struct field indicatorCalculationAssistantArguments.symbol of type string"},
			{`{"parameterValues":1}`, "cannot unmarshal number into Go struct field indicatorCalculationAssistantArguments.parameterValues of type []assistantqueries.strategyScriptParameterValueAssistantArgument"},
			{`{"parameterValues":[1]}`, "cannot unmarshal number into indicatorCalculationAssistantArguments.parameterValues.0 of type assistantqueries.strategyScriptParameterValueAssistantArgument"},
		}},
		{"k candle range", ranByAssistant(assistantqueries.NewKCandleRangeAssistantQuery(nil, queryMaxResults).Run), []malformedArgument{
			whole("kCandleRangeAssistantArguments"), {`{"symbol":{}}`, "cannot unmarshal object into Go struct field kCandleRangeAssistantArguments.symbol of type string"},
		}},
		{"k candle series", ranByAssistant(assistantqueries.NewKCandleSeriesAssistantQuery(nil, queryMaxResults).Run), []malformedArgument{
			whole("kCandleSeriesAssistantArguments"), {`{"symbol":{}}`, "cannot unmarshal object into Go struct field kCandleSeriesAssistantArguments.symbol of type string"},
		}},
		{"strategy script create", ranByAssistant(assistantqueries.NewStrategyScriptCreateAssistantQuery(nil, nil).Run), strategyScriptWrite},
		{"strategy script get", ranByAssistant(assistantqueries.NewStrategyScriptGetAssistantQuery(nil).Run), []malformedArgument{
			whole("strategyScriptGetAssistantArguments"), {`{"strategyScriptId":{}}`, "cannot unmarshal object into Go struct field strategyScriptGetAssistantArguments.strategyScriptId of type uint"},
		}},
		{"trading strategy backtest", ranByAssistant(assistantqueries.NewTradingStrategyBacktestAssistantQuery(nil).Run), []malformedArgument{
			whole("tradingStrategyBacktestAssistantArguments"), {`{"symbol":{}}`, "cannot unmarshal object into Go struct field tradingStrategyBacktestAssistantArguments.symbol of type string"},
		}},
		{"trading strategy create", ranByAssistant(assistantqueries.NewTradingStrategyCreateAssistantQuery(nil, nil).Run), tradingStrategyWrite},
		{"trading strategy get", ranByAssistant(assistantqueries.NewTradingStrategyGetAssistantQuery(nil).Run), []malformedArgument{
			whole("tradingStrategyGetAssistantArguments"), {`{"tradingStrategyId":{}}`, "cannot unmarshal object into Go struct field tradingStrategyGetAssistantArguments.tradingStrategyId of type uint"},
		}},
		// Both update tools hand their arguments to these.
		{"strategy script revision", appliedByOwner(assistantqueries.NewStrategyScriptRevisionApplier(nil).Apply), strategyScriptWrite},
		{"trading strategy revision", appliedByOwner(assistantqueries.NewTradingStrategyRevisionApplier(nil).Apply), tradingStrategyWrite},
	}

	pinnedSentences := ""
	for _, reader := range readers {
		for _, malformed := range reader.malformed {
			expected := "assistant query argument rejected: 參數不是合法的 JSON: json: " + malformed.expected
			pinnedSentences += expected + "\n"
			t.Run(reader.name+": "+malformed.arguments, func(t *testing.T) {
				_, refusalError := reader.read(t.Context(), malformed.arguments)

				require.ErrorIs(t, refusalError, domains.ErrAssistantQueryArgument)
				assert.Equal(t, expected, refusalError.Error())
				assert.Equal(t, expected, domains.AssistantReadableReason(refusalError))
			})
		}
	}

	declared := declaredArgumentTypes(t)
	assert.Len(t, declared, 18)
	for _, name := range declared {
		assert.Regexp(t, `\.`+regexp.QuoteMeta(name)+`\n`, pinnedSentences, "no sentence above names %s", name)
	}
}

// declaredArgumentTypes reads the sources, because reflection cannot list the types of a program.
func declaredArgumentTypes(t *testing.T) []string {
	t.Helper()
	names := []string{}
	internalFolder := filepath.Join("..", "..", "..", "..", "internal")
	require.NoError(t, filepath.WalkDir(internalFolder, func(path string, _ fs.DirEntry, walkError error) error {
		if walkError != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return walkError
		}
		source, parseError := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if parseError != nil {
			return parseError
		}
		ast.Inspect(source, func(node ast.Node) bool {
			declared, isType := node.(*ast.TypeSpec)
			if isType && (strings.HasSuffix(declared.Name.Name, "AssistantArguments") || strings.HasSuffix(declared.Name.Name, "AssistantArgument")) {
				names = append(names, declared.Name.Name)
			}
			return true
		})

		return nil
	}))

	return names
}
