package indicator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

const contractRouterSpotStrategyScriptID = uint(31)

type contractIndicatorRouterUnderTest struct {
	engine                              *gin.Engine
	contractKCandleRepository           *contractkcandle.MockContractKCandleRepository
	contractKCandleSummaryDayRepository *contractkcandle.MockContractKCandleSummaryDayRepository
	contractIndicatorScriptProxy        *MockContractIndicatorScriptProxy
	tradeHistoryProxy                   *contractorderflow.MockContractTradeHistoryProxy
}

func newContractIndicatorRouterUnderTest(t *testing.T) contractIndicatorRouterUnderTest {
	gin.SetMode(gin.TestMode)
	now := func() time.Time { return indicatorRouterNow }

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	strategyScriptRepository.EXPECT().FindByID(mock.Anything, contractRouterSpotStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: contractRouterSpotStrategyScriptID, OwnerID: testsupport.SignedInViewerID, Script: "the spot script",
			MarketDataKind: "kCandle",
		}, nil).Maybe()
	strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound).Maybe()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)

	contractKCandleRepository := contractkcandle.NewMockContractKCandleRepository(t)
	contractKCandleSummaryDayRepository := contractkcandle.NewMockContractKCandleSummaryDayRepository(t)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(t)
	contractFundingRateSettlementRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	contractFundingRateSettlementRepository.EXPECT().FindLatestBefore(mock.Anything, mock.Anything, mock.Anything).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Maybe()
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(t)
	contractPositionStatisticRepository.EXPECT().ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	contractPositionStatisticRepository.EXPECT().ListAtTimes(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	contractIndicatorScriptProxy := NewMockContractIndicatorScriptProxy(t)
	tradeHistoryProxy := contractorderflow.NewMockContractTradeHistoryProxy(t)

	indicatorCalculationHandler := NewIndicatorCalculationHandler(
		NewIndicatorCalculationUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			// Nothing here calculates over spot candles.
			nil,
			NewContractIndicatorCalculationUseCase(
				contractKCandleRepository, contractKCandleSummaryDayRepository, contractFundingRateSettlementRepository, contractPositionStatisticRepository,
				contractIndicatorScriptProxy,
				contractorderflow.NewContractOrderFlowUseCase(tradeHistoryProxy, now, contractorderflow.NewContractOrderFlowMemory(1<<20)),
				now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				queryMaxResults, nil)))

	engine := gin.New()
	engine.POST("/contract-indicator-calculations",
		testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), indicatorCalculationHandler.CalculateContract)

	return contractIndicatorRouterUnderTest{
		engine:                              engine,
		contractKCandleRepository:           contractKCandleRepository,
		contractKCandleSummaryDayRepository: contractKCandleSummaryDayRepository,
		contractIndicatorScriptProxy:        contractIndicatorScriptProxy,
		tradeHistoryProxy:                   tradeHistoryProxy,
	}
}

func (c contractIndicatorRouterUnderTest) post(body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/contract-indicator-calculations", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	c.engine.ServeHTTP(recorder, request)

	return recorder
}

func (c contractIndicatorRouterUnderTest) expectOneStoredContractCandle() {
	figure := decimal.RequireFromString("100")
	c.contractKCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		Return([]contractkcandle.ContractKCandle{{
			Symbol: "BTCUSDT", OpenTime: indicatorRouterNow.Add(-2 * time.Minute),
			Open: figure, High: figure, Low: figure, Close: figure,
			MarkOpen: figure, MarkHigh: figure, MarkLow: figure, MarkClose: figure,
		}}, nil).Once()
}

func aContractAlgorithmBody() string {
	return `{"symbol":"BTCUSDT","startTime":"` + indicatorRouterNow.Add(-5*time.Minute).Format(time.RFC3339) +
		`","script":"my own contract script","resultType":"float"}`
}

func TestIndicatorCalculationHandler_ContractIndicatorRouteAnswersWithTheCalculation(t *testing.T) {
	fixture := newContractIndicatorRouterUnderTest(t)
	fixture.expectOneStoredContractCandle()
	fixture.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "my own contract script", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]IndicatorValueVo{"funding": {Numbers: []float64{0.0001}}}, nil).Once()

	recorder := fixture.post(aContractAlgorithmBody())

	require.Equal(t, http.StatusOK, recorder.Code)
	responseBody := map[string]any{}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &responseBody))
	assert.Equal(t, 0.0001, responseBody["values"].(map[string]any)["funding"])
	assert.Equal(t, float64(1), responseBody["usedCandleCount"])
}

func TestIndicatorCalculationHandler_ContractIndicatorRouteRefusesASpotScriptAsTheCallersChoiceToChange(t *testing.T) {
	fixture := newContractIndicatorRouterUnderTest(t)

	recorder := fixture.post(`{"symbol":"BTCUSDT","startTime":"2026-09-02T00:00:00Z","strategyScriptId":31}`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "這支策略腳本吃的是 K 線")
}

func TestIndicatorCalculationHandler_ContractIndicatorRouteAnswersLikeTheSpotRouteWhenSomethingGoesWrong(t *testing.T) {
	t.Run("a strategy script that is not there", func(t *testing.T) {
		fixture := newContractIndicatorRouterUnderTest(t)

		recorder := fixture.post(`{"symbol":"BTCUSDT","startTime":"2026-09-02T00:00:00Z","strategyScriptId":99}`)

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("a body naming a strategy script and carrying an algorithm", func(t *testing.T) {
		fixture := newContractIndicatorRouterUnderTest(t)

		recorder := fixture.post(
			`{"symbol":"BTCUSDT","startTime":"2026-09-02T00:00:00Z","strategyScriptId":31,"script":"mine"}`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("a body that cannot be read", func(t *testing.T) {
		fixture := newContractIndicatorRouterUnderTest(t)

		recorder := fixture.post(`{`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("a stretch too thin to yield a value, with both counts", func(t *testing.T) {
		fixture := newContractIndicatorRouterUnderTest(t)
		fixture.contractKCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()

		recorder := fixture.post(aContractAlgorithmBody())

		require.Equal(t, http.StatusBadRequest, recorder.Code)
		responseBody := map[string]any{}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &responseBody))
		assert.Equal(t, float64(0), responseBody["availableCandleCount"])
		assert.Equal(t, float64(1), responseBody["minimumCandleCount"])
	})

	t.Run("a script that fails", func(t *testing.T) {
		fixture := newContractIndicatorRouterUnderTest(t)
		fixture.expectOneStoredContractCandle()
		fixture.contractIndicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, strategyscript.ErrIndicatorScriptFailed).Once()

		recorder := fixture.post(aContractAlgorithmBody())

		assert.Equal(t, http.StatusUnprocessableEntity, recorder.Code)
	})
}

func TestIndicatorCalculationHandler_ContractIndicatorRouteTurnsAwayARequestCarryingNoProofOfIdentity(t *testing.T) {
	// Nothing is stubbed on storage or the script runner: nothing may reach either.
	fixture := newContractIndicatorRouterUnderTest(t)
	request := httptest.NewRequest(http.MethodPost, "/contract-indicator-calculations",
		strings.NewReader(aContractAlgorithmBody()))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}

// orderFlowAlgorithmBody is a daily contract algorithm declaring an order flow price step, reaching back that many
// days.
func orderFlowAlgorithmBody(daysBack int) string {
	return `{"symbol":"BTCUSDT","aggregationInterval":"1d","startTime":"` +
		indicatorRouterNow.Truncate(24*time.Hour).AddDate(0, 0, -daysBack).Format(time.RFC3339) +
		`","script":"my own contract script","resultType":"float",` +
		`"parameters":[{"name":"寬","kind":"orderFlowPriceStep","defaultValue":10}]}`
}

func (c contractIndicatorRouterUnderTest) expectDailyContractCandles(dayCount int) {
	figure := decimal.RequireFromString("100")
	newestFirst := []contractkcandle.ContractKCandle{}
	for daysBack := 1; daysBack <= dayCount; daysBack++ {
		newestFirst = append(newestFirst, contractkcandle.ContractKCandle{
			Symbol: "BTCUSDT", OpenTime: indicatorRouterNow.Truncate(24*time.Hour).AddDate(0, 0, -daysBack),
			Open: figure, High: figure, Low: figure, Close: figure,
			MarkOpen: figure, MarkHigh: figure, MarkLow: figure, MarkClose: figure,
		})
	}
	c.contractKCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	c.contractKCandleSummaryDayRepository.EXPECT().SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Maybe()
	c.contractKCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.ContractKCandle, error) {
			earliestFirst := []contractkcandle.ContractKCandle{}
			for index := len(newestFirst) - 1; index >= 0; index-- {
				openTime := newestFirst[index].OpenTime
				if !openTime.Before(query.StartTime()) && !openTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, newestFirst[index])
				}
			}
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).Maybe()
}

func TestIndicatorCalculationHandler_ContractIndicatorRouteRefusesOrderFlowPastWhatOneRunMayHoldAsTheCallersToChange(t *testing.T) {
	fixture := newContractIndicatorRouterUnderTest(t)
	fixture.expectDailyContractCandles(40)

	recorder := fixture.post(orderFlowAlgorithmBody(40))

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "訂單流一次至多涵蓋 31 天")
}

func TestIndicatorCalculationHandler_ContractIndicatorRouteBlamesTheVenueForOrderFlowItCannotRead(t *testing.T) {
	fixture := newContractIndicatorRouterUnderTest(t)
	fixture.expectDailyContractCandles(1)
	fixture.tradeHistoryProxy.EXPECT().VisitDailyTrades(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, errors.New("archive answered 503")).Once()

	recorder := fixture.post(orderFlowAlgorithmBody(1))

	assert.Equal(t, http.StatusBadGateway, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "讀不到訂單流")
}
