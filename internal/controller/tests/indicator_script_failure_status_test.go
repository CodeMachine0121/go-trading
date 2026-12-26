package controller_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// The failure is the real one of a compartment whose program is missing, so what it carries inside is real too.
func TestCalculateIndicatorAnswersAScriptThatCouldNotRunAsUnprocessable(t *testing.T) {
	missingWorker := filepath.Join(t.TempDir(), "missing-worker")
	mockController := gomock.NewController(t)
	askedAt := time.Date(2026, 8, 29, 9, 15, 0, 0, time.UTC)
	price := decimal.RequireFromString("100")
	kCandleRepository := kcandle.NewMockKCandleRepository(mockController)
	kCandleRepository.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", askedAt, 3).Return([]kcandle.KCandle{
		{Symbol: "BTCUSDT", OpenTime: askedAt.Add(-5 * time.Minute), Open: price, High: price, Low: price, Close: price},
		{Symbol: "BTCUSDT", OpenTime: askedAt.Add(-10 * time.Minute), Open: price, High: price, Low: price, Close: price},
	}, nil)
	tradingSymbolReader := mocks.NewMockITradingSymbolReader(mockController)
	tradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil)
	indicatorCalculationController := controller.NewIndicatorCalculationController(
		application.NewIndicatorCalculationApplication(
			strategyscript.NewStrategyScriptService(strategyscript.NewMockStrategyScriptRepository(mockController),
				strategyscript.NewMockPublishedStrategyScriptRepository(mockController)),
			service.NewIndicatorCalculationService(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(mockController), tradingSymbolReader,
				script.NewYaegiIndicatorScriptProxy(script.IndicatorScriptIsolation{
					WorkerCommand:    []string{missingWorker},
					ExecutionTimeout: time.Second,
					CompartmentSlots: script.NewIndicatorScriptCompartmentSlots(1, 0),
				}),
				func() time.Time { return askedAt }, testsupport.CryptoOnlyMarketCatalog(), 1000, nil),
			nil))
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/indicator-calculations",
		testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), indicatorCalculationController.CalculateIndicator)
	request := httptest.NewRequest(http.MethodPost, "/indicator-calculations", strings.NewReader(
		`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","script":"the script","resultType":"float"}`))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()

	engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusUnprocessableEntity, recorder.Code)
	assert.JSONEq(t, `{"message":"indicator script failed: 算式執行失敗：算式隔間無法啟動：fork/exec `+missingWorker+
		`: no such file or directory"}`, recorder.Body.String())
}
