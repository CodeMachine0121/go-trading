package tradingsymbol

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestContractTradingSymbolApplicationRefreshesSpecificationsThroughToStorage(t *testing.T) {
	mockController := gomock.NewController(t)
	symbolRepository := NewMockContractTradingSymbolRepository(mockController)
	lookupProxy := NewMockContractSymbolLookupProxy(mockController)
	now := func() time.Time { return time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC) }
	symbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil)
	lookupProxy.EXPECT().FetchTradingSpecifications(gomock.Any()).Return([]ContractTradingSpecificationVo{{
		Symbol: "BTCUSDT", TickSize: decimal.RequireFromString("0.1"), QuantityStep: decimal.RequireFromString("0.001"),
		MinimumQuantity: decimal.RequireFromString("0.001"), MinimumNotional: decimal.RequireFromString("50"),
		MaintenanceMarginRate: decimal.RequireFromString("0.025"), LiquidationFeeRate: decimal.RequireFromString("0.0125"),
	}}, nil)
	symbolRepository.EXPECT().SaveTradingSpecifications(gomock.Any(), gomock.Len(1)).Return(nil)
	symbolApplication := NewContractTradingSymbolApplication(
		NewContractTradingSymbolService(
			symbolRepository, NewMockContractKCandleSymbolLister(mockController), lookupProxy, now))

	refreshedCount, refreshError := symbolApplication.RefreshTradingSpecifications(t.Context())

	require.NoError(t, refreshError)
	assert.Equal(t, 1, refreshedCount)
}
