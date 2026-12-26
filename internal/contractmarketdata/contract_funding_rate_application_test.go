package contractmarketdata

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestContractFundingRateApplicationCatchesContractsUpThroughToStorage(t *testing.T) {
	roundTime := time.Date(2026, 9, 23, 9, 30, 0, 0, time.UTC)
	settlement := ContractFundingRateSettlementVo{
		Symbol:         "BTCUSDT",
		SettlementTime: time.Date(2026, 9, 23, 8, 0, 0, 0, time.UTC),
		FundingRate:    decimal.RequireFromString("0.0001"),
		MarkPrice:      decimal.NewNullDecimal(decimal.RequireFromString("87000")),
	}
	testCases := []struct {
		name string
		act  func(fundingRateApplication *ContractFundingRateApplication) (int, error)
	}{
		{name: "名單上每一檔", act: func(fundingRateApplication *ContractFundingRateApplication) (int, error) {
			report, roundError := fundingRateApplication.RunRound(t.Context())
			if roundError != nil {
				return 0, roundError
			}
			require.Len(t, report.SymbolReports, 1)

			return report.SymbolReports[0].StoredCount, nil
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			settlementRepository := NewMockContractFundingRateSettlementRepository(mockController)
			symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
			fundingRateProxy := NewMockContractFundingRateProxy(mockController)
			now := func() time.Time { return roundTime }
			watched := tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}
			symbolRepository.EXPECT().FindWatched(gomock.Any()).Return([]tradingsymbol.ContractTradingSymbol{watched}, nil).AnyTimes()
			symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(watched, true, nil).AnyTimes()
			settlementRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
				Return(ContractFundingRateSettlement{}, false, nil)
			fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", time.Time{}).
				Return([]ContractFundingRateSettlementVo{settlement}, nil)
			settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Len(1)).Return(1, nil)
			fundingRateApplication := NewContractFundingRateApplication(
				NewContractFundingRateService(
					settlementRepository, symbolRepository, fundingRateProxy, now, 1000))

			storedCount, actError := testCase.act(fundingRateApplication)

			require.NoError(t, actError)
			assert.Equal(t, 1, storedCount)
		})
	}
}
