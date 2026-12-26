package binancetradingkey

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

func TestBinanceTradingKeyVerificationDomainRefusesWithTheNamedReason(t *testing.T) {
	testCases := []struct {
		name            string
		verification    TradingKeyVerificationVo
		expectedReason  TradingKeyVerificationFailureVo
		expectedMessage string
	}{
		{
			name:            "the key is rejected",
			verification:    TradingKeyVerificationVo{FailureReason: TradingKeyVerificationFailureKeyRejected},
			expectedReason:  TradingKeyVerificationFailureKeyRejected,
			expectedMessage: "幣安不接受這組金鑰",
		},
		{
			name:            "Binance cannot be reached",
			verification:    TradingKeyVerificationVo{FailureReason: TradingKeyVerificationFailureUnreachable},
			expectedReason:  TradingKeyVerificationFailureUnreachable,
			expectedMessage: "連不上幣安，請稍後再試",
		},
		{
			name:            "Binance takes too long",
			verification:    TradingKeyVerificationVo{FailureReason: TradingKeyVerificationFailureTimedOut},
			expectedReason:  TradingKeyVerificationFailureTimedOut,
			expectedMessage: "等幣安回答等太久，這次沒有存成",
		},
		{
			name:            "an accepted key with neither trading permission",
			verification:    TradingKeyVerificationVo{},
			expectedReason:  TradingKeyVerificationFailureNoTradingPermission,
			expectedMessage: "這組幣安交易金鑰沒有任何交易權限",
		},
		{
			// A rejected key's permissions mean nothing.
			name: "a rejected key is refused even if permissions came along",
			verification: TradingKeyVerificationVo{
				FailureReason: TradingKeyVerificationFailureKeyRejected, SpotTradingEnabled: true,
			},
			expectedReason:  TradingKeyVerificationFailureKeyRejected,
			expectedMessage: "幣安不接受這組金鑰",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewBinanceTradingKeyVerificationDomain(testCase.verification).TradableMarkets()

			require.ErrorIs(t, err, ErrBinanceTradingKeyVerificationFailed)
			verificationError, isVerificationError := errors.AsType[BinanceTradingKeyVerificationError](err)
			require.True(t, isVerificationError)
			assert.Equal(t, testCase.expectedReason, verificationError.Reason)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestBinanceTradingKeyVerificationDomainRecordsTheGrantedMarkets(t *testing.T) {
	testCases := []struct {
		name             string
		verification     TradingKeyVerificationVo
		expectedSpot     bool
		expectedContract bool
	}{
		{name: "spot only", verification: TradingKeyVerificationVo{SpotTradingEnabled: true}, expectedSpot: true},
		{name: "contract only", verification: TradingKeyVerificationVo{ContractTradingEnabled: true}, expectedContract: true},
		{name: "both", verification: TradingKeyVerificationVo{SpotTradingEnabled: true, ContractTradingEnabled: true}, expectedSpot: true, expectedContract: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tradableMarkets, err := NewBinanceTradingKeyVerificationDomain(testCase.verification).TradableMarkets()

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedSpot, tradableMarkets.Covers(market.TradableMarketSpot))
			assert.Equal(t, testCase.expectedContract, tradableMarkets.Covers(market.TradableMarketContract))
		})
	}
}
