package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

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

// newTradingSymbolListAssistantQueryUnderTest mocks only storage, so the assistant gets what a person's own request would.
func newTradingSymbolListAssistantQueryUnderTest(t *testing.T) tradingSymbolListAssistantQueryUnderTest {
	controller := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)

	return tradingSymbolListAssistantQueryUnderTest{
		assistantQuery: NewTradingSymbolListAssistantQuery(
			tradingsymbol.NewTradingSymbolApplication(
				tradingsymbol.NewTradingSymbolService(
					tradingSymbolRepository, tradingsymbol.NewMockKCandleSymbolLister(controller),
					tradingsymbol.NewMockSymbolLookupProxy(controller), tradingSymbolNow,
					tradingSymbolMarketCatalog()))),
		tradingSymbolRepository: tradingSymbolRepository,
	}
}

func TestTradingSymbolListAssistantQueryHandsOverEveryMarketTheSystemKnows(t *testing.T) {
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.TradingSymbol{{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}}, nil)

	outcome, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.NoError(t, runError)
	assert.JSONEq(t, `{"symbols":["BTCUSDT","ETHUSDT"]}`, outcome)
}

func TestTradingSymbolListAssistantQueryAnswersKnowingNoneAsAnEmptyList(t *testing.T) {
	// An empty system is an answer to relay, not a refusal.
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.TradingSymbol{}, nil)

	outcome, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.NoError(t, runError)
	assert.JSONEq(t, `{"symbols":[]}`, outcome)
}

func TestTradingSymbolListAssistantQueryReportsAFailureToRead(t *testing.T) {
	fixture := newTradingSymbolListAssistantQueryUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		Return(nil, errors.New("storage unavailable"))

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, "{}")

	require.Error(t, runError)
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

// newKCandleAssistantQueriesUnderTest mocks only storage and the clock, so the assistant's requests go through every normal rule.
func newKCandleAssistantQueriesUnderTest(t *testing.T) kCandleAssistantQueriesUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	now := func() time.Time { return at(23, 55) }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	// 這一份測試裡的每一檔都是全天候交易的，所以一段時間裡每一分鐘都算數。
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()

	kCandleApplication := kcandle.NewKCandleApplication(
		kcandle.NewKCandleService(
			kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, tradingSymbolRepository, now, cryptoOnlyCatalog(), queryMaxResults, nil))

	return kCandleAssistantQueriesUnderTest{
		seriesAssistantQuery: NewKCandleSeriesAssistantQuery(
			kCandleApplication, assistantCandleLimit),
		rangeAssistantQuery: NewKCandleRangeAssistantQuery(
			kCandleApplication, assistantCandleLimit),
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

func TestKCandleSeriesAssistantQueryReadsTheStretchAtTheCoarsenessAsked(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(storedCandles(2), nil)

	outcome, runError := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, seriesArguments)

	require.NoError(t, runError)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, "BTCUSDT", payload.Symbol)
	assert.Equal(t, "1h", payload.Interval)
	// Two candles five minutes apart fall in one hour-long bucket.
	assert.Equal(t, 1, payload.Count)
	assert.Empty(t, payload.Note)
}

func TestKCandleSeriesAssistantQueryTellsTheAssistantWhenItIsSeeingLessThanTheStretchHolds(t *testing.T) {
	// A truncated slice must be reported, or the assistant will describe a trend that isn't there.
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(storedCandles(5), nil)

	outcome, runError := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z"}`)

	require.NoError(t, runError)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, assistantCandleLimit, payload.Count)
	assert.Contains(t, payload.Note, "已截斷")
	assert.Contains(t, payload.Note, "共有 5 根")
	// Truncation keeps the newest candles.
	assert.Equal(t, "104", payload.KCandles[len(payload.KCandles)-1].Close)
}

func TestKCandleSeriesAssistantQueryTreatsNamingNoCountAsTheCeiling(t *testing.T) {
	// Omitting the count is not asking for everything, so nothing is reported as withheld.
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(storedCandles(3), nil)

	outcome, runError := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z"}`)

	require.NoError(t, runError)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, 3, payload.Count)
	assert.Empty(t, payload.Note)
}

func TestKCandleSeriesAssistantQuerySaysWhenTheStretchHeldNothing(t *testing.T) {
	// An empty result is an answer, not a refusal.
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{}, nil)

	outcome, runError := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, seriesArguments)

	require.NoError(t, runError)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, 0, payload.Count)
	assert.Contains(t, payload.Note, "沒有任何 K 線資料")
}

func TestKCandleSeriesAssistantQueryObeysTheRulesTheUnderlyingQueryAlreadyHas(t *testing.T) {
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

			_, runError := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.Error(t, runError)
			assert.Contains(t, runError.Error(), testCase.expectedMessage)
		})
	}
}

func TestKCandleSeriesAssistantQueryRefusesArgumentsItCannotRead(t *testing.T) {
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

			_, runError := fixture.seriesAssistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, runError, ErrAssistantQueryArgument)
			assert.Contains(t, runError.Error(), testCase.expectedMessage)
		})
	}
}

func TestKCandleRangeAssistantQueryObeysTheSameCeiling(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(storedCandles(5), nil)

	outcome, runError := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z",`+
			`"candleCount":500}`)

	require.NoError(t, runError)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, assistantCandleLimit, payload.Count)
	assert.Contains(t, payload.Note, "已截斷")
	assert.Equal(t, "104", payload.KCandles[len(payload.KCandles)-1].Close)
}

func TestKCandleRangeAssistantQueryHandsOverWhatFitsWithinTheCeiling(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)
	fixture.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(storedCandles(2), nil)

	outcome, runError := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z",`+
			`"candleCount":2}`)

	require.NoError(t, runError)
	payload := readAssistantCandlePayload(t, outcome)
	assert.Equal(t, 2, payload.Count)
	assert.Empty(t, payload.Note)
}

func TestKCandleRangeAssistantQueryRefusesArgumentsItCannotRead(t *testing.T) {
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

			_, runError := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, runError, ErrAssistantQueryArgument)
			assert.Contains(t, runError.Error(), testCase.expectedMessage)
		})
	}
}

func TestKCandleRangeAssistantQueryObeysTheRulesTheUnderlyingQueryAlreadyHas(t *testing.T) {
	fixture := newKCandleAssistantQueriesUnderTest(t)

	_, runError := fixture.rangeAssistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"","startTime":"2026-08-29T09:00:00Z","endTime":"2026-08-29T23:00:00Z"}`)

	require.Error(t, runError)
	assert.Contains(t, runError.Error(), "交易標的")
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
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()
	now := func() time.Time { return indicatorNow }

	return indicatorCalculationAssistantQueryUnderTest{
		assistantQuery: NewIndicatorCalculationAssistantQuery(
			indicator.NewIndicatorCalculationApplication(
				strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
				indicator.NewIndicatorCalculationService(
					kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(controller), tradingSymbolRepository, indicatorScriptProxy, now,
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

// expectMarketRead returns candles newest first, as an as-of read does; the default is generous to cover a script's declared lookback.
func (fixture indicatorCalculationAssistantQueryUnderTest) expectMarketRead(candleCount int) {
	kCandles := make([]kcandle.KCandle, 0, candleCount)
	for candleNumber := range candleCount {
		kCandles = append(kCandles, kCandleAt(at(9, 10-candleNumber*5), "100"))
	}

	fixture.kCandleRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
		Return(kCandles, nil)
}

func TestIndicatorCalculationAssistantQueryRunsAnAlgorithmTheAssistantBrought(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.expectMarketRead(40)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "func Calculate() {}", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]indicator.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

	outcome, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","script":"func Calculate() {}"}`)

	require.NoError(t, runError)
	assert.Contains(t, outcome, `"ma":110`)
	assert.Contains(t, outcome, `"usedCandleCount":2`)
}

func TestIndicatorCalculationAssistantQueryRunsTheStrategyScriptItNames(t *testing.T) {
	// Naming a script spares the assistant reading it and sending the algorithm back through the conversation.
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(1)).
		Return(aStoredStrategyScriptWithKnobs(1, "二十根均線"), nil)
	fixture.expectMarketRead(40)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), aStoredStrategyScriptWithKnobs(1, "二十根均線").Script, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]indicator.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

	outcome, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":1,`+
			`"parameterValues":[{"name":"lookback","value":30}]}`)

	require.NoError(t, runError)
	assert.Contains(t, outcome, `"ma"`)
	// The value kind that runs is the strategy script's own, whatever arrived alongside it.
	assert.Contains(t, outcome, `"resultType":"floatList"`)
}

func TestIndicatorCalculationAssistantQueryRefusesNamingAStrategyScriptAndSendingAnAlgorithm(t *testing.T) {
	// Sending both a named script and an algorithm is refused rather than silently picking one; the refusal lands before anything is read.
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":1,"script":"func Other() {}"}`)

	require.ErrorIs(t, runError, strategyscript.ErrRunSubjectAmbiguous)
}

func TestIndicatorCalculationAssistantQueryRefusesNeitherAStrategyScriptNorAnAlgorithm(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z"}`)

	require.ErrorIs(t, runError, strategyscript.ErrRunSubjectAmbiguous)
}

func TestIndicatorCalculationAssistantQueryReadsUpToTheMomentItWasGiven(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", at(9, 0), gomock.Any()).
		Return([]kcandle.KCandle{
			kCandleAt(at(8, 55), "100"), kCandleAt(at(8, 50), "100"), kCandleAt(at(8, 45), "100"),
		}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]indicator.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T08:58:00Z","script":"func Calculate() {}",`+
			`"endTime":"2026-08-29T09:00:00Z"}`)

	require.NoError(t, runError)
}

func TestIndicatorCalculationAssistantQueryReportsAStrategyScriptThatIsNotThere(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(99)).
		Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(99))

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":99}`)

	require.ErrorIs(t, runError, strategyscript.ErrStrategyScriptNotFound)
}

func TestIndicatorCalculationAssistantQueryIsBoundByTheRulesTheCalculationAlreadyHas(t *testing.T) {
	fixture := newIndicatorCalculationAssistantQueryUnderTest(t)

	_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin,
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:15:00Z","script":"func Calculate() {}"}`)

	require.ErrorIs(t, runError, indicator.ErrIndicatorCalculationValidation)
	assert.Contains(t, runError.Error(), "起點必須早於終點")
}

func TestIndicatorCalculationAssistantQueryRefusesArgumentsItCannotRead(t *testing.T) {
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

			_, runError := fixture.assistantQuery.Run(t.Context(), assistantOrigin, testCase.arguments)

			require.ErrorIs(t, runError, ErrAssistantQueryArgument)
			assert.Contains(t, runError.Error(), testCase.expectedMessage)
		})
	}
}
