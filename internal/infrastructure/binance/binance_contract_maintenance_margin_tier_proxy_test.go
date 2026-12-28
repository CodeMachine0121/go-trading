package binance

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
)

const (
	testAccountKey    = "test-account-key"
	testAccountSecret = "test-account-secret"
)

// leverageBracketAnswer uses bare JSON numbers, including a rate with more digits than float64 keeps exactly.
const leverageBracketAnswer = `[
 {"symbol":"BTCUSDT","notionalCoef":1.0,"brackets":[
   {"bracket":1,"initialLeverage":125,"notionalCap":50000,"notionalFloor":0,"maintMarginRatio":0.004,"cum":0.0},
   {"bracket":2,"initialLeverage":100,"notionalCap":250000,"notionalFloor":50000,"maintMarginRatio":0.005,"cum":50.0}]},
 {"symbol":"ETHUSDT","notionalCoef":1.0,"brackets":[
   {"bracket":1,"initialLeverage":100,"notionalCap":10000,"notionalFloor":0,"maintMarginRatio":0.00650000000000000011,"cum":0.0}]}
]`

var signedAt = time.Date(2026, 9, 23, 8, 0, 0, 0, time.UTC)

func clockAt(currentTime time.Time) func() time.Time {
	return func() time.Time { return currentTime }
}

func TestBinanceContractMaintenanceMarginTierProxy_MaintenanceMarginProxyReadsEveryContractsLadder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(leverageBracketAnswer))
	}))
	t.Cleanup(server.Close)
	tierProxy := NewBinanceContractMaintenanceMarginTierProxy(
		server.URL, testAccountKey, testAccountSecret, requestTimeout, unpaced(), clockAt(signedAt))

	ladders, err := tierProxy.FetchMaintenanceMarginLadders(t.Context())

	require.NoError(t, err)
	require.Len(t, ladders, 2)
	assert.Equal(t, "BTCUSDT", ladders[0].Symbol)
	require.Len(t, ladders[0].Tiers, 2)
	second := ladders[0].Tiers[1]
	assert.Equal(t, 2, second.Tier)
	assert.Equal(t, 100, second.MaximumLeverage)
	assert.True(t, decimal.RequireFromString("50000").Equal(second.NotionalFloor))
	assert.True(t, decimal.RequireFromString("250000").Equal(second.NotionalCap))
	assert.True(t, decimal.RequireFromString("0.005").Equal(second.MaintenanceMarginRate))
	assert.True(t, decimal.RequireFromString("50").Equal(second.MaintenanceAmount))
	assert.True(t, decimal.RequireFromString("0.00650000000000000011").Equal(ladders[1].Tiers[0].MaintenanceMarginRate),
		"數字不該經過浮點數")
}

func TestBinanceContractMaintenanceMarginTierProxy_MaintenanceMarginProxySignsTheQuestionAsTheAccount(t *testing.T) {
	var receivedKey, receivedQuery string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		receivedKey = request.Header.Get("X-MBX-APIKEY")
		receivedQuery = request.URL.RawQuery
		_, _ = writer.Write([]byte("[]"))
	}))
	t.Cleanup(server.Close)
	tierProxy := NewBinanceContractMaintenanceMarginTierProxy(
		server.URL, testAccountKey, testAccountSecret, requestTimeout, unpaced(), clockAt(signedAt))

	_, err := tierProxy.FetchMaintenanceMarginLadders(t.Context())

	require.NoError(t, err)
	assert.Equal(t, testAccountKey, receivedKey)
	unsigned, signature, hasSignature := strings.Cut(receivedQuery, "&signature=")
	require.True(t, hasSignature)
	assert.Contains(t, unsigned, "timestamp=1790150400000")
	assert.Contains(t, unsigned, "recvWindow=5000")
	signer := hmac.New(sha256.New, []byte(testAccountSecret))
	signer.Write([]byte(unsigned))
	assert.Equal(t, hex.EncodeToString(signer.Sum(nil)), signature)
	assert.NotContains(t, receivedQuery, testAccountSecret)
}

func TestBinanceContractMaintenanceMarginTierProxy_MaintenanceMarginProxyAsksNothingWithoutAnAccount(t *testing.T) {
	asked := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
	}))
	t.Cleanup(server.Close)

	for _, credentials := range [][2]string{{"", ""}, {testAccountKey, ""}, {"", testAccountSecret}} {
		tierProxy := NewBinanceContractMaintenanceMarginTierProxy(
			server.URL, credentials[0], credentials[1], requestTimeout, unpaced(), clockAt(signedAt))

		ladders, err := tierProxy.FetchMaintenanceMarginLadders(t.Context())

		assert.ErrorIs(t, err, contractmarketdata.ErrContractAccountCredentialsMissing)
		assert.Nil(t, ladders)
	}
	assert.Equal(t, int32(0), asked.Load())
}

func TestBinanceContractMaintenanceMarginTierProxy_MaintenanceMarginProxyTellsARefusedAccountFromAnyOtherFailure(t *testing.T) {
	testCases := []struct {
		name             string
		statusCode       int
		body             string
		isRefusedAccount bool
	}{
		{name: "金鑰被拒 401", statusCode: http.StatusUnauthorized, body: `{"code":-2014,"msg":"API-key format invalid."}`, isRefusedAccount: true},
		{name: "權限不足 403", statusCode: http.StatusForbidden, isRefusedAccount: true},
		{name: "太多請求 429", statusCode: http.StatusTooManyRequests},
		{name: "讀不懂", statusCode: http.StatusOK, body: `{"not":"a list"}`},
		{name: "少了一個數字", statusCode: http.StatusOK,
			body: `[{"symbol":"BTCUSDT","brackets":[{"bracket":1,"initialLeverage":1,"notionalCap":50000,"notionalFloor":0,"maintMarginRatio":0.004}]}]`},
		{name: "數字讀不懂", statusCode: http.StatusOK,
			body: `[{"symbol":"BTCUSDT","brackets":[{"bracket":1,"initialLeverage":1,"notionalCap":"x","notionalFloor":0,"maintMarginRatio":0,"cum":0}]}]`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(testCase.statusCode)
				_, _ = writer.Write([]byte(testCase.body))
			}))
			t.Cleanup(server.Close)
			tierProxy := NewBinanceContractMaintenanceMarginTierProxy(
				server.URL, testAccountKey, testAccountSecret, requestTimeout, unpaced(), clockAt(signedAt))

			ladders, err := tierProxy.FetchMaintenanceMarginLadders(t.Context())

			require.Error(t, err)
			assert.Nil(t, ladders)
			assert.Equal(t, testCase.isRefusedAccount, errors.Is(err, contractmarketdata.ErrContractAccountCredentialsRefused))
			assert.NotContains(t, err.Error(), testAccountKey)
			assert.NotContains(t, err.Error(), testAccountSecret)
		})
	}
}

func TestBinanceContractMaintenanceMarginTierProxy_MaintenanceMarginProxySaysSoWhenTheVenueCannotBeReached(t *testing.T) {
	for _, address := range []string{"http://127.0.0.1:1", controlCharacterUrl} {
		tierProxy := NewBinanceContractMaintenanceMarginTierProxy(
			address, testAccountKey, testAccountSecret, requestTimeout, unpaced(), clockAt(signedAt))

		_, err := tierProxy.FetchMaintenanceMarginLadders(t.Context())

		assert.ErrorContains(t, err, "reach contract account source")
		assert.NotContains(t, err.Error(), testAccountKey)
	}
}

func TestBinanceContractMaintenanceMarginTierProxy_MaintenanceMarginProxyGivesUpWhenTheCallerHasGoneAway(t *testing.T) {
	tierProxy := NewBinanceContractMaintenanceMarginTierProxy(
		"http://127.0.0.1:1", testAccountKey, testAccountSecret, requestTimeout,
		venuehttp.NewRequestPacer(1), clockAt(signedAt))
	ctx, abandon := context.WithCancel(t.Context())
	abandon()

	_, err := tierProxy.FetchMaintenanceMarginLadders(ctx)

	assert.ErrorIs(t, err, context.Canceled)
}
