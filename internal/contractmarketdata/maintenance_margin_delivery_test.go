package contractmarketdata

import (
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func marginTierRouterUnderTest(t *testing.T) (*gin.Engine, *MockContractMaintenanceMarginTierRepository) {
	gin.SetMode(gin.TestMode)
	tierRepository := NewMockContractMaintenanceMarginTierRepository(t)
	tierHandler := NewContractMaintenanceMarginTierHandler(
		NewContractMaintenanceMarginTierUseCase(
			tierRepository, tradingsymbol.NewMockContractTradingSymbolRepository(t),
			NewMockContractMaintenanceMarginTierProxy(t), testsupport.NeverReadsTime(t)))

	engine := gin.New()
	engine.GET("/contract-maintenance-margin-tiers", tierHandler.List)

	return engine, tierRepository
}

func TestContractMaintenanceMarginTierHandler_Responses(t *testing.T) {
	t.Run("reads a ladder first tier first", func(t *testing.T) {
		engine, tierRepository := marginTierRouterUnderTest(t)
		tierRepository.EXPECT().ListBySymbol(mock.Anything, "BTCUSDT").Return(
			[]ContractMaintenanceMarginTier{{
				Symbol: "BTCUSDT", Tier: 1, NotionalFloor: decimal.Zero, NotionalCap: decimal.RequireFromString("50000"),
				MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaintenanceAmount: decimal.Zero,
				MaximumLeverage: 125, ConfirmedAt: at(8, 0),
			}}, nil).Once()

		recorder := askFor(engine, "/contract-maintenance-margin-tiers?symbol=BTCUSDT")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.JSONEq(t, `[{"symbol":"BTCUSDT","tier":1,"notionalFloor":"0","notionalCap":"50000",
			"maintenanceMarginRate":"0.004","maintenanceAmount":"0","maximumLeverage":125,
			"confirmedAt":"2026-08-29T08:00:00Z"}]`, recorder.Body.String())
	})

	t.Run("answers a contract never fetched with an empty list", func(t *testing.T) {
		engine, tierRepository := marginTierRouterUnderTest(t)
		tierRepository.EXPECT().ListBySymbol(mock.Anything, "ETHUSDT").Return([]ContractMaintenanceMarginTier{}, nil).Once()

		recorder := askFor(engine, "/contract-maintenance-margin-tiers?symbol=ETHUSDT")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.JSONEq(t, `[]`, recorder.Body.String())
	})

	t.Run("refuses a query without a contract", func(t *testing.T) {
		engine, _ := marginTierRouterUnderTest(t)

		recorder := askFor(engine, "/contract-maintenance-margin-tiers")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "必須指定交易標的")
	})

	t.Run("reports storage failing as a bad gateway", func(t *testing.T) {
		engine, tierRepository := marginTierRouterUnderTest(t)
		tierRepository.EXPECT().ListBySymbol(mock.Anything, "BTCUSDT").Return(nil, errors.New("storage unreachable")).Once()

		recorder := askFor(engine, "/contract-maintenance-margin-tiers?symbol=BTCUSDT")

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}
