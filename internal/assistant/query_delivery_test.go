package assistant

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
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// queryMaxResults is large enough never to interfere with what a case checks.
const queryMaxResults = 1000

// at is a moment on 2026-08-29.
func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func kCandleAt(openTime time.Time, closePrice string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:              "BTCUSDT",
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}
}

// indicatorNow sits on a five-minute edge, so the 09:10 candle's bucket has finished.
var indicatorNow = at(9, 15)

// assistantViewerID owns every strategy script these tests save or read, so they test capabilities rather than visibility.
const assistantViewerID = uint(1)

// assistantOrigin is a lookup asked by the viewer from one answer of one conversation.
var assistantOrigin = AssistantQueryOriginVo{ViewerID: assistantViewerID, ConversationID: 5, TurnID: 50}

// ranByAssistant asks a query the way the assistant does, from assistantOrigin.
func ranByAssistant(
	run func(context.Context, AssistantQueryOriginVo, string) (string, error),
) func(context.Context, string) (string, error) {
	return func(executionContext context.Context, arguments string) (string, error) {
		return run(executionContext, assistantOrigin, arguments)
	}
}

// appliedByOwner applies a proposed revision as the viewer who owns what it rewrites.
func appliedByOwner(
	apply func(context.Context, uint, string) (string, error),
) func(context.Context, string) (string, error) {
	return func(executionContext context.Context, content string) (string, error) {
		return apply(executionContext, assistantViewerID, content)
	}
}

// revisionProposedAt is when every proposal in these tests is made.
var revisionProposedAt = time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC)

// assistantRevisionUnderTest mocks only the storage of proposals and of what the assistant created, so the
// proposal rules and the ordinary rewrite rules run for real.
type assistantRevisionUnderTest struct {
	application               *AssistantRevisionApplication
	pendingRevisionRepository *MockAssistantPendingRevisionRepository
	createdSubjectRepository  *MockAssistantCreatedSubjectRepository
	// createdInConversation is what every "did the assistant create it here" lookup answers; false unless set.
	createdInConversation *bool
	// askedAboutConversations and createdSubjects record what reached the created-subject storage.
	askedAboutConversations *[]uint
	createdSubjects         *[]AssistantCreatedSubject
	// createdSubjectFailure is what remembering a creation fails with; nothing unless a test says otherwise.
	createdSubjectFailure *error
}

func newAssistantRevisionUnderTest(
	controller *gomock.Controller,
	strategyScriptApplication *strategyscript.StrategyScriptApplication,
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication,
) assistantRevisionUnderTest {
	pendingRevisionRepository := NewMockAssistantPendingRevisionRepository(controller)
	createdSubjectRepository := NewMockAssistantCreatedSubjectRepository(controller)
	createdInConversation := new(bool)
	askedAboutConversations := &[]uint{}
	createdSubjects := &[]AssistantCreatedSubject{}
	createdSubjectFailure := new(error)
	createdSubjectRepository.EXPECT().Exists(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, conversationID uint, _ string, _ uint) (bool, error) {
			*askedAboutConversations = append(*askedAboutConversations, conversationID)

			return *createdInConversation, nil
		}).AnyTimes()
	createdSubjectRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, createdSubject AssistantCreatedSubject) error {
			*createdSubjects = append(*createdSubjects, createdSubject)

			return *createdSubjectFailure
		}).AnyTimes()
	now := func() time.Time { return revisionProposedAt }

	return assistantRevisionUnderTest{
		application: NewAssistantRevisionApplication(
			NewAssistantRevisionService(
				pendingRevisionRepository, createdSubjectRepository,
				[]IAssistantRevisionApplier{
					NewStrategyScriptRevisionApplier(strategyScriptApplication),
					NewTradingStrategyRevisionApplier(tradingStrategyApplication),
				},
				now)),
		pendingRevisionRepository: pendingRevisionRepository,
		createdSubjectRepository:  createdSubjectRepository,
		createdInConversation:     createdInConversation,
		askedAboutConversations:   askedAboutConversations,
		createdSubjects:           createdSubjects,
		createdSubjectFailure:     createdSubjectFailure,
	}
}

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
		{"chart drawing create", ranByAssistant(NewChartDrawingCreateAssistantQuery(nil, chartdrawing.ChartDrawingLimitsVo{}).Run), []malformedArgument{
			whole("chartDrawingCreateAssistantArguments"),
			{`{"market":{}}`, "cannot unmarshal object into Go struct field chartDrawingCreateAssistantArguments.market of type string"},
			{`{"drawings":1}`, "cannot unmarshal number into Go struct field chartDrawingCreateAssistantArguments.drawings of type []assistantqueries.chartDrawingAssistantArgument"},
			{`{"drawings":[1]}`, "cannot unmarshal number into chartDrawingCreateAssistantArguments.drawings.0 of type assistantqueries.chartDrawingAssistantArgument"},
			{`{"drawings":[{"anchors":1}]}`, "cannot unmarshal number into Go struct field chartDrawingCreateAssistantArguments.drawings.0.anchors of type []assistantqueries.chartDrawingAnchorAssistantArgument"},
			{`{"drawings":[{"anchors":[1]}]}`, "cannot unmarshal number into chartDrawingCreateAssistantArguments.drawings.0.anchors.0 of type assistantqueries.chartDrawingAnchorAssistantArgument"},
		}},
		{"chart drawing list", ranByAssistant(NewChartDrawingListAssistantQuery(nil).Run), []malformedArgument{
			whole("chartDrawingPlaceAssistantArguments"), {`{"market":{}}`, "cannot unmarshal object into Go struct field chartDrawingPlaceAssistantArguments.market of type string"},
		}},
		{"chart drawing remove", ranByAssistant(NewChartDrawingRemoveAssistantQuery(nil).Run), []malformedArgument{
			whole("chartDrawingRemoveAssistantArguments"), {`{"drawingIds":1}`, "cannot unmarshal number into Go struct field chartDrawingRemoveAssistantArguments.drawingIds of type []uint"},
		}},
		{"indicator calculation", ranByAssistant(NewIndicatorCalculationAssistantQuery(nil).Run), []malformedArgument{
			whole("indicatorCalculationAssistantArguments"),
			{`{"symbol":{}}`, "cannot unmarshal object into Go struct field indicatorCalculationAssistantArguments.symbol of type string"},
			{`{"parameterValues":1}`, "cannot unmarshal number into Go struct field indicatorCalculationAssistantArguments.parameterValues of type []assistantqueries.strategyScriptParameterValueAssistantArgument"},
			{`{"parameterValues":[1]}`, "cannot unmarshal number into indicatorCalculationAssistantArguments.parameterValues.0 of type assistantqueries.strategyScriptParameterValueAssistantArgument"},
		}},
		{"k candle range", ranByAssistant(NewKCandleRangeAssistantQuery(nil, queryMaxResults).Run), []malformedArgument{
			whole("kCandleRangeAssistantArguments"), {`{"symbol":{}}`, "cannot unmarshal object into Go struct field kCandleRangeAssistantArguments.symbol of type string"},
		}},
		{"k candle series", ranByAssistant(NewKCandleSeriesAssistantQuery(nil, queryMaxResults).Run), []malformedArgument{
			whole("kCandleSeriesAssistantArguments"), {`{"symbol":{}}`, "cannot unmarshal object into Go struct field kCandleSeriesAssistantArguments.symbol of type string"},
		}},
		{"strategy script create", ranByAssistant(NewStrategyScriptCreateAssistantQuery(nil, nil).Run), strategyScriptWrite},
		{"strategy script get", ranByAssistant(NewStrategyScriptGetAssistantQuery(nil).Run), []malformedArgument{
			whole("strategyScriptGetAssistantArguments"), {`{"strategyScriptId":{}}`, "cannot unmarshal object into Go struct field strategyScriptGetAssistantArguments.strategyScriptId of type uint"},
		}},
		{"trading strategy backtest", ranByAssistant(NewTradingStrategyBacktestAssistantQuery(nil).Run), []malformedArgument{
			whole("tradingStrategyBacktestAssistantArguments"), {`{"symbol":{}}`, "cannot unmarshal object into Go struct field tradingStrategyBacktestAssistantArguments.symbol of type string"},
		}},
		{"trading strategy create", ranByAssistant(NewTradingStrategyCreateAssistantQuery(nil, nil).Run), tradingStrategyWrite},
		{"trading strategy get", ranByAssistant(NewTradingStrategyGetAssistantQuery(nil).Run), []malformedArgument{
			whole("tradingStrategyGetAssistantArguments"), {`{"tradingStrategyId":{}}`, "cannot unmarshal object into Go struct field tradingStrategyGetAssistantArguments.tradingStrategyId of type uint"},
		}},
		// Both update tools hand their arguments to these.
		{"strategy script revision", appliedByOwner(NewStrategyScriptRevisionApplier(nil).Apply), strategyScriptWrite},
		{"trading strategy revision", appliedByOwner(NewTradingStrategyRevisionApplier(nil).Apply), tradingStrategyWrite},
	}

	pinnedSentences := ""
	for _, reader := range readers {
		for _, malformed := range reader.malformed {
			expected := "assistant query argument rejected: 參數不是合法的 JSON: json: " + malformed.expected
			pinnedSentences += expected + "\n"
			t.Run(reader.name+": "+malformed.arguments, func(t *testing.T) {
				_, refusalError := reader.read(t.Context(), malformed.arguments)

				require.ErrorIs(t, refusalError, ErrAssistantQueryArgument)
				assert.Equal(t, expected, refusalError.Error())
				assert.Equal(t, expected, AssistantReadableReason(refusalError))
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
	internalFolder := filepath.Join("..", "..", "internal")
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
