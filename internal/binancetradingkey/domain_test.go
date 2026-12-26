package binancetradingkey

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

func TestNewBinanceTradingKeyDomainTrimsBothStrings(t *testing.T) {
	tradingKey, err := NewBinanceTradingKeyDomain(BinanceTradingKeyWriteDto{
		ApiKey: "  the-api-key-a1b2\n", SecretKey: "\tthe-secret-key ",
	})

	require.NoError(t, err)
	credential := tradingKey.ToCredentialVo()
	assert.Equal(t, "the-api-key-a1b2", credential.ApiKey)
	assert.Equal(t, "the-secret-key", credential.SecretKey)
	assert.Equal(t, "a1b2", tradingKey.ToEntity(
		1, "sealed-api", "sealed-secret", NewTradableMarketsDomain(true, false)).ApiKeyTail)
}

func TestNewBinanceTradingKeyDomainRefusesBlankStrings(t *testing.T) {
	testCases := []struct {
		name            string
		apiKey          string
		secretKey       string
		expectedMessage string
	}{
		{name: "a blank API key", apiKey: "   ", secretKey: "the-secret-key", expectedMessage: "必須給 API Key"},
		{name: "a blank secret key", apiKey: "the-api-key", secretKey: " \t", expectedMessage: "必須給 Secret Key"},
		{name: "both blank names the API key first", apiKey: "", secretKey: "", expectedMessage: "必須給 API Key"},
		{name: "an API key pasted across two lines", apiKey: "the-api\nkey", secretKey: "the-secret-key", expectedMessage: "API Key 中間不能有空白或換行"},
		{name: "an API key with a tab inside", apiKey: "the-api\tkey", secretKey: "the-secret-key", expectedMessage: "API Key 中間不能有空白或換行"},
		{name: "a secret key with a space inside", apiKey: "the-api-key", secretKey: "the secret", expectedMessage: "Secret Key 中間不能有空白或換行"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewBinanceTradingKeyDomain(BinanceTradingKeyWriteDto{
				ApiKey: testCase.apiKey, SecretKey: testCase.secretKey,
			})

			require.ErrorIs(t, err, ErrBinanceTradingKeyValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestBinanceTradingKeyDomainToEntityKeepsNoPlainStringAndRecordsMarkets(t *testing.T) {
	testCases := []struct {
		name             string
		apiKey           string
		tradableMarkets  TradableMarketsDomain
		expectedTail     string
		expectedSpot     bool
		expectedContract bool
	}{
		{
			name: "spot only", apiKey: "the-api-key-a1b2",
			tradableMarkets: NewTradableMarketsDomain(true, false),
			expectedTail:    "a1b2", expectedSpot: true, expectedContract: false,
		},
		{
			name: "both markets", apiKey: "the-api-key-c3d4",
			tradableMarkets: NewTradableMarketsDomain(true, true),
			expectedTail:    "c3d4", expectedSpot: true, expectedContract: true,
		},
		{
			// A key no longer than the tail would be shown whole, so nothing is shown.
			name: "a four-character key shows no tail", apiKey: "a1b2",
			tradableMarkets: NewTradableMarketsDomain(false, true),
			expectedTail:    "", expectedSpot: false, expectedContract: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tradingKey, err := NewBinanceTradingKeyDomain(BinanceTradingKeyWriteDto{
				ApiKey: testCase.apiKey, SecretKey: "the-secret-key",
			})
			require.NoError(t, err)

			binanceTradingKey := tradingKey.ToEntity(7, "sealed-api", "sealed-secret", testCase.tradableMarkets)

			assert.Equal(t, uint(7), binanceTradingKey.UserID)
			assert.Equal(t, "sealed-api", binanceTradingKey.SealedApiKey)
			assert.Equal(t, "sealed-secret", binanceTradingKey.SealedSecretKey)
			assert.Equal(t, testCase.expectedTail, binanceTradingKey.ApiKeyTail)
			assert.Equal(t, testCase.expectedSpot, binanceTradingKey.SpotTradingEnabled)
			assert.Equal(t, testCase.expectedContract, binanceTradingKey.ContractTradingEnabled)
		})
	}
}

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

func TestTradableMarketsDomainCovers(t *testing.T) {
	testCases := []struct {
		name             string
		tradableMarkets  TradableMarketsDomain
		expectedSpot     bool
		expectedContract bool
		expectedEmpty    bool
	}{
		{name: "spot only", tradableMarkets: NewTradableMarketsDomain(true, false), expectedSpot: true},
		{name: "contract only", tradableMarkets: NewTradableMarketsDomain(false, true), expectedContract: true},
		{name: "both", tradableMarkets: NewTradableMarketsDomain(true, true), expectedSpot: true, expectedContract: true},
		{name: "neither", tradableMarkets: NewTradableMarketsDomain(false, false), expectedEmpty: true},
		{name: "read back from stored spellings", tradableMarkets: NewTradableMarketsDomainOf([]string{"contract", "spot"}), expectedSpot: true, expectedContract: true},
		{name: "an unknown spelling grants nothing", tradableMarkets: NewTradableMarketsDomainOf([]string{"margin"}), expectedEmpty: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedSpot, testCase.tradableMarkets.Covers(market.TradableMarketSpot))
			assert.Equal(t, testCase.expectedContract, testCase.tradableMarkets.Covers(market.TradableMarketContract))
			assert.Equal(t, testCase.expectedEmpty, testCase.tradableMarkets.IsEmpty())
			assert.False(t, testCase.tradableMarkets.Covers(market.TradableMarketVo("margin")))
		})
	}
}

func TestTradableMarketsDomainNamesTheBotKindsToSwitchOff(t *testing.T) {
	testCases := []struct {
		name            string
		tradableMarkets TradableMarketsDomain
		expectedKinds   []string
	}{
		{name: "both covered switches nothing off", tradableMarkets: NewTradableMarketsDomain(true, true), expectedKinds: []string{}},
		{name: "spot only switches contract bots off", tradableMarkets: NewTradableMarketsDomain(true, false), expectedKinds: []string{"contractKCandle"}},
		// Bots stored before kinds existed have a blank kind and are spot bots.
		{name: "contract only switches spot bots off, old blank ones included", tradableMarkets: NewTradableMarketsDomain(false, true), expectedKinds: []string{"kCandle", ""}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.ElementsMatch(t, testCase.expectedKinds, testCase.tradableMarkets.UncoveredBotMarketDataKinds())
		})
	}
}

func TestTradableMarketsDomainRefusesAMarketWithoutNamingTheBot(t *testing.T) {
	noMarkets := NewTradableMarketsDomain(false, false)

	assert.Equal(t, ErrBinanceTradingKeyWithoutSpotTrading, noMarkets.RequireCovering("kCandle"))
	assert.Equal(t, ErrBinanceTradingKeyWithoutContractTrading, noMarkets.RequireCovering("contractKCandle"))
}
