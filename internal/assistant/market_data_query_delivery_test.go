package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type tradingSymbolListAssistantQueryUnderTest struct {
	assistantQuery          *TradingSymbolListAssistantQuery
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
}

// newTradingSymbolListAssistantQueryUnderTest mocks only storage, so the assistant gets what a person's own request
// would.
func newTradingSymbolListAssistantQueryUnderTest(t *testing.T) tradingSymbolListAssistantQueryUnderTest {
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)

	return tradingSymbolListAssistantQueryUnderTest{
		assistantQuery: NewTradingSymbolListAssistantQuery(
			tradingsymbol.NewTradingSymbolUseCase(
				tradingSymbolRepository, tradingsymbol.NewMockKCandleSymbolLister(t),
				tradingsymbol.NewMockSymbolLookupProxy(t), tradingSymbolNow,
				tradingSymbolMarketCatalog())),
		tradingSymbolRepository: tradingSymbolRepository,
	}
}

func TestTradingSymbolListAssistantQuery_HandsOverEveryMarketTheSystemKnows(t *testing.T) {
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().List(mock.Anything).
		Return([]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}}, nil).Once()

	outcome, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.NoError(t, err)
	assert.JSONEq(t, `{"symbols":["BTCUSDT","ETHUSDT"]}`, outcome)
}

func TestTradingSymbolListAssistantQuery_AnswersKnowingNoneAsAnEmptyList(t *testing.T) {
	// An empty system is an answer to relay, not a refusal.
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().List(mock.Anything).
		Return([]tradingsymbol.TradingSymbol{}, nil).Once()

	outcome, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.NoError(t, err)
	assert.JSONEq(t, `{"symbols":[]}`, outcome)
}

func TestTradingSymbolListAssistantQuery_ReportsAFailureToRead(t *testing.T) {
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().List(mock.Anything).
		Return(nil, errors.New("storage unavailable")).Once()

	_, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.Error(t, err)
}

// tradingSymbolNow is a fixed moment, so registration times are stated rather than read from the wall clock.
func tradingSymbolNow() time.Time {
	return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)
}

func tradingSymbolMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
	})
}

// assistantCandleLimit is small so a test can cross it cheaply.
const assistantCandleLimit = 3

type kCandleAssistantQueriesUnderTest struct {
	seriesAssistantQuery *KCandleSeriesAssistantQuery
	rangeAssistantQuery  *KCandleRangeAssistantQuery
	kCandleRepository    *kcandle.MockKCandleRepository
}

// newKCandleAssistantQueriesUnderTest mocks only storage and the clock, so the assistant's requests go through every
// normal rule.
func newKCandleAssistantQueriesUnderTest(t *testing.T) kCandleAssistantQueriesUnderTest {
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	now := func() time.Time { return at(23, 55) }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	// Every symbol in these tests trades around the clock, so every minute of a stretch counts.
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()

	kCandleUseCase := kcandle.NewKCandleUseCase(
		kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolRepository, tradingSymbolRepository, now, cryptoOnlyCatalog(), queryMaxResults, nil)

	return kCandleAssistantQueriesUnderTest{
		seriesAssistantQuery: NewKCandleSeriesAssistantQuery(
			kCandleUseCase, assistantCandleLimit),
		rangeAssistantQuery: NewKCandleRangeAssistantQuery(
			kCandleUseCase, assistantCandleLimit),
		kCandleRepository: kCandleRepository,
	}
}

// storedCandles are five minutes apart, so each lands in its own five-minute bucket.
func storedCandles(count int) []kcandle.KCandle {
	kCandles := make([]kcandle.KCandle, 0, count)
	for candleNumber := range count {
		kCandles = append(kCandles,
			kCandleAt(at(9, candleNumber*5), fmt.Sprintf("%d", 100+candleNumber)))
	}

	return kCandles
}

type assistantCandlePayload struct {
	Symbol   string `json:"symbol"`
	Interval string `json:"interval"`
	Count    int    `json:"count"`
	Note     string `json:"note"`
	KCandles []struct {
		Close string `json:"close"`
	} `json:"kCandles"`
}

func readAssistantCandlePayload(t *testing.T, outcome string) assistantCandlePayload {
	payload := assistantCandlePayload{}
	require.NoError(t, json.Unmarshal([]byte(outcome), &payload))

	return payload
}

const seriesArguments = `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z",` +
	`"endTime":"2026-08-29T23:00:00Z","interval":"1h"}`

func TestKCandleSeriesAssistantQuery_ReadsTheStretchAtTheCoarsenessAsked(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(storedCandles(2), nil).Once()

	outcome, err := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, seriesArguments)

	require.NoError(t, err)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, "BTCUSDT", payload.Symbol)
	assert.Equal(t, "1h", payload.Interval)
	// Two candles five minutes apart fall in one hour-long bucket.
	assert.Equal(t, 1, payload.Count)
	assert.Empty(t, payload.Note)
}

func TestKCandleSeriesAssistantQuery_TellsTheAssistantWhenItIsSeeingLessThanTheStretchHolds(t *testing.T) {
	// A truncated slice must be reported, or the assistant will describe a trend that isn't there.
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(storedCandles(5), nil).Once()

	outcome, err := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z"}`)

	require.NoError(t, err)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, assistantCandleLimit, payload.Count)
	assert.Contains(t, payload.Note, "已截斷")
	assert.Contains(t, payload.Note, "共有 5 根")
	// Truncation keeps the newest candles.
	assert.Equal(t, "104", payload.KCandles[len(payload.KCandles)-1].Close)
}

func TestKCandleSeriesAssistantQuery_TreatsNamingNoCountAsTheCeiling(t *testing.T) {
	// Omitting the count is not asking for everything, so nothing is reported as withheld.
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(storedCandles(3), nil).Once()

	outcome, err := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z"}`)

	require.NoError(t, err)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, 3, payload.Count)
	assert.Empty(t, payload.Note)
}

func TestKCandleSeriesAssistantQuery_SaysWhenTheStretchHeldNothing(t *testing.T) {
	// An empty result is an answer, not a refusal.
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return([]kcandle.KCandle{}, nil).Once()

	outcome, err := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, seriesArguments)

	require.NoError(t, err)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, 0, payload.Count)
	assert.Contains(t, payload.Note, "沒有任何 K 線資料")
}

func TestKCandleSeriesAssistantQuery_ObeysTheRulesTheUnderlyingQueryAlreadyHas(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       string
		expectedMessage string
	}{
		{
			// No rule is relaxed for the assistant, and it reads the refusal reason so it can retry correctly.
			name: "a coarseness the system does not recognise",
			arguments: `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z",` +
				`"endTime":"2026-08-29T23:00:00Z","interval":"7m"}`,
			expectedMessage: "彙總刻度",
		},
		{
			name: "a stretch that ends before it starts",
			arguments: `{"symbol":"BTCUSDT","startTime":"2026-08-29T23:00:00Z",` +
				`"endTime":"2026-08-29T09:00:00Z"}`,
			expectedMessage: "結束時間",
		},
		{
			name: "no market named",
			arguments: `{"symbol":"","startTime":"2026-08-29T09:00:00Z",` +
				`"endTime":"2026-08-29T23:00:00Z"}`,
			expectedMessage: "交易標的",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newKCandleAssistantQueriesUnderTest(t)

			_, err := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.Error(t, err)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestKCandleSeriesAssistantQuery_RefusesArgumentsItCannotRead(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       string
		expectedMessage string
	}{
		{name: "not JSON at all", arguments: `not json`, expectedMessage: "不是合法的 JSON"},
		{
			name: "a count below zero",
			arguments: `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z",` +
				`"endTime":"2026-08-29T23:00:00Z","candleCount":-1}`,
			expectedMessage: "必須大於零",
		},
		{
			name:            "a moment that is not a moment",
			arguments:       `{"symbol":"BTCUSDT","startTime":"昨天","endTime":"2026-08-29T23:00:00Z"}`,
			expectedMessage: "RFC3339",
		},
		{
			name:            "an end that is not a moment",
			arguments:       `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"明天"}`,
			expectedMessage: "RFC3339",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newKCandleAssistantQueriesUnderTest(t)

			_, err := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, err, ErrAssistantQueryArgument)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestKCandleRangeAssistantQuery_ObeysTheSameCeiling(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(storedCandles(5), nil).Once()

	outcome, err := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z",`+
			`"candleCount":500}`)

	require.NoError(t, err)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, assistantCandleLimit, payload.Count)
	assert.Contains(t, payload.Note, "已截斷")
	assert.Equal(t, "104", payload.KCandles[len(payload.KCandles)-1].Close)
}

func TestKCandleRangeAssistantQuery_HandsOverWhatFitsWithinTheCeiling(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(storedCandles(2), nil).Once()

	outcome, err := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z",`+
			`"candleCount":2}`)

	require.NoError(t, err)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, 2, payload.Count)
	assert.Empty(t, payload.Note)
}

func TestKCandleRangeAssistantQuery_RefusesArgumentsItCannotRead(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       string
		expectedMessage string
	}{
		{name: "not JSON at all", arguments: `nope`, expectedMessage: "不是合法的 JSON"},
		{
			name: "a count below zero",
			arguments: `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z",` +
				`"endTime":"2026-08-29T23:00:00Z","candleCount":-5}`,
			expectedMessage: "必須大於零",
		},
		{
			name:            "a start that is not a moment",
			arguments:       `{"symbol":"BTCUSDT","startTime":"昨天","endTime":"2026-08-29T23:00:00Z"}`,
			expectedMessage: "RFC3339",
		},
		{
			name:            "an end that is not a moment",
			arguments:       `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"明天"}`,
			expectedMessage: "RFC3339",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newKCandleAssistantQueriesUnderTest(t)

			_, err := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, err, ErrAssistantQueryArgument)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestKCandleRangeAssistantQuery_ObeysTheRulesTheUnderlyingQueryAlreadyHas(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)

	_, err := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z"}`)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "交易標的")
}

// cryptoOnlyCatalog trades round the clock, keeping market-hours effects out of these tests.
func cryptoOnlyCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
}

type indicatorCalculationAssistantQueryUnderTest struct {
	assistantQuery           *IndicatorCalculationAssistantQuery
	kCandleRepository        *kcandle.MockKCandleRepository
	indicatorScriptProxy     *indicator.MockIndicatorScriptProxy
	strategyScriptRepository *strategyscript.MockStrategyScriptRepository
}

// newIndicatorCalculationAssistantQueryUnderTest mocks only storage, the clock and script execution.
func newIndicatorCalculationAssistantQueryUnderTest(t *testing.T) indicatorCalculationAssistantQueryUnderTest {
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindByStrategyScript(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()
	now := func() time.Time { return indicatorNow }

	return indicatorCalculationAssistantQueryUnderTest{
		assistantQuery: NewIndicatorCalculationAssistantQuery(
			indicator.NewIndicatorCalculationUseCase(
				strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
				indicator.NewSpotIndicatorCalculationUseCase(
					kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolRepository, indicatorScriptProxy, now,
					market.NewMarketCatalogDomain(
						map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
					queryMaxResults, nil),
				// Nothing here calculates over contract bars.
				nil),
		),
		kCandleRepository:        kCandleRepository,
		indicatorScriptProxy:     indicatorScriptProxy,
		strategyScriptRepository: strategyScriptRepository,
	}
}

// expectMarketRead returns candles newest first, as an as-of read does; the default is generous to cover a script's
// declared lookback.
func (i indicatorCalculationAssistantQueryUnderTest) expectMarketRead(candleCount int) {
	kCandles := make([]kcandle.KCandle, 0, candleCount)
	for candleNumber := range candleCount {
		kCandles = append(kCandles, kCandleAt(at(9, 10-candleNumber*5), "100"))
	}

	i.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		Return(kCandles, nil).Once()
}

func TestIndicatorCalculationAssistantQuery_RunsAnAlgorithmTheAssistantBrought(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.expectMarketRead(40)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "func Calculate() {}", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]indicator.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

	outcome, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","script":"func Calculate() {}"}`)

	require.NoError(t, err)
	assert.Contains(t, outcome, `"ma":110`)
	assert.Contains(t, outcome, `"usedCandleCount":2`)
}

func TestIndicatorCalculationAssistantQuery_RunsTheStrategyScriptItNames(t *testing.T) {
	// Naming a script spares the assistant reading it and sending the algorithm back through the conversation.
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(1)).
		Return(aStoredStrategyScriptWithKnobs(1, "二十根均線"), nil).Once()
	fixture.expectMarketRead(40)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, aStoredStrategyScriptWithKnobs(1, "二十根均線").Script, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]indicator.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

	outcome, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":1,`+
			`"parameterValues":[{"name":"lookback","value":30}]}`)

	require.NoError(t, err)
	assert.Contains(t, outcome, `"ma"`)
	// The value kind that runs is the strategy script's own, whatever arrived alongside it.
	assert.Contains(t, outcome, `"resultType":"floatList"`)
}

func TestIndicatorCalculationAssistantQuery_RefusesAnythingButOneScriptOrOneAlgorithm(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
	}{
		{
			// Sending both is refused rather than silently picking one; the refusal lands before anything is read.
			name:      "both a strategy script and an algorithm",
			arguments: `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":1,"script":"func Other() {}"}`,
		},
		{
			name:      "neither a strategy script nor an algorithm",
			arguments: `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z"}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newIndicatorCalculationAssistantQueryUnderTest(t)

			_, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, err, strategyscript.ErrRunSubjectAmbiguous)
		})
	}
}

func TestIndicatorCalculationAssistantQuery_ReadsUpToTheMomentItWasGiven(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", at(9, 0), mock.Anything).
		Return([]kcandle.KCandle{
			kCandleAt(at(8, 55), "100"), kCandleAt(at(8, 50), "100"), kCandleAt(at(8, 45), "100"),
		}, nil).Once()
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]indicator.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

	_, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T08:58:00Z","script":"func Calculate() {}",`+
			`"endTime":"2026-08-29T09:00:00Z"}`)

	require.NoError(t, err)
}

func TestIndicatorCalculationAssistantQuery_ReportsAStrategyScriptThatIsNotThere(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(99)).
		Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(99)).Once()

	_, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":99}`)

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
}

func TestIndicatorCalculationAssistantQuery_IsBoundByTheRulesTheCalculationAlreadyHas(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)

	_, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:15:00Z","script":"func Calculate() {}"}`)

	require.ErrorIs(t, err, indicator.ErrIndicatorCalculationValidation)
	assert.Contains(t, err.Error(), "起點必須早於終點")
}

func TestIndicatorCalculationAssistantQuery_RefusesArgumentsItCannotRead(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       string
		expectedMessage string
	}{
		{name: "not JSON at all", arguments: `nope`, expectedMessage: "不是合法的 JSON"},
		{
			name:            "a moment that is not a moment",
			arguments:       `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","endTime":"昨天"}`,
			expectedMessage: "RFC3339",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newIndicatorCalculationAssistantQueryUnderTest(t)

			_, err := fixture.assistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, err, ErrAssistantQueryArgument)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}
