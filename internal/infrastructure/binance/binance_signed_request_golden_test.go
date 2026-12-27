package binance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
)

// orderCall names one call of the order proxy.
func orderCall(
	name string, ask func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any,
) venueCall {
	return venueCall{name: name, ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
		answers := ask(executionContext, NewBinanceContractOrderProxy(address+"/", httpClient, aClockAt(verificationMoment)))
		described := make([]string, 0, len(answers))
		for _, answer := range answers {
			described = append(described, fmt.Sprintf("%+v", answer))
		}

		return strings.Join(described, " | ")
	}}
}

func signedCalls() []venueCall {
	credential := aTradingKeyCredential
	// The odd characters show how a parameter is escaped before it is signed.
	const oddSymbol, oddOrderID = "幣安 USDT&side=SELL", "gt-ao+41/open=1"
	closing := aMarketBuy
	closing.Side, closing.ReduceOnly = autoorder.ContractOrderSideSell, true
	protective := autoorder.ContractProtectiveOrderVo{
		Symbol: "BTCUSDT", Side: autoorder.ContractOrderSideSell, Kind: autoorder.ContractProtectiveOrderStopLoss,
		TriggerPrice: decimal.RequireFromString("83725.10"), Quantity: decimal.RequireFromString("0.002"),
		ClientOrderID: "gt-ao-41-sl",
	}
	takeProfit := protective
	takeProfit.Kind, takeProfit.ClientOrderID = autoorder.ContractProtectiveOrderTakeProfit, "gt-ao-41-tp"

	return []venueCall{
		orderCall("read position mode", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			isHedgeMode, call := proxy.ReadPositionMode(executionContext, credential)
			return []any{isHedgeMode, call}
		}),
		orderCall("read position", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			position, call := proxy.ReadPosition(executionContext, credential, "BTCUSDT")
			return []any{position, call}
		}),
		orderCall("prepare isolated leverage", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			return []any{proxy.PrepareIsolatedLeverage(executionContext, credential, "BTCUSDT", 3)}
		}),
		orderCall("place market order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			fill, call := proxy.PlaceMarketOrder(executionContext, credential, aMarketBuy)
			return []any{fill, call}
		}),
		orderCall("place reduce-only market order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			fill, call := proxy.PlaceMarketOrder(executionContext, credential, closing)
			return []any{fill, call}
		}),
		orderCall("find market order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			fill, call := proxy.FindMarketOrder(executionContext, credential, "BTCUSDT", "gt-ao-41-open")
			return []any{fill, call}
		}),
		orderCall("place limit order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			state, call := proxy.PlaceLimitOrder(executionContext, credential, aLimitBuy)
			return []any{state, call}
		}),
		orderCall("find order with odd characters", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			state, call := proxy.FindOrder(executionContext, credential, oddSymbol, oddOrderID)
			return []any{state, call}
		}),
		orderCall("cancel order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			state, call := proxy.CancelOrder(executionContext, credential, "BTCUSDT", "gt-ao-41-open")
			return []any{state, call}
		}),
		orderCall("place stop loss", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			return []any{proxy.PlaceProtectiveOrder(executionContext, credential, protective)}
		}),
		orderCall("place take profit", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			return []any{proxy.PlaceProtectiveOrder(executionContext, credential, takeProfit)}
		}),
		orderCall("find protective order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			return []any{proxy.FindProtectiveOrder(executionContext, credential, "BTCUSDT", "gt-ao-41-sl")}
		}),
		orderCall("cancel protective order", func(executionContext context.Context, proxy *BinanceContractOrderProxy) []any {
			return []any{proxy.CancelProtectiveOrder(executionContext, credential, "BTCUSDT", "gt-ao-41-sl")}
		}),
		{name: "verify trading key", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			verification, err := NewBinanceTradingKeyVerificationProxy(address+"/", httpClient, aClockAt(verificationMoment)).
				VerifyTradingKey(executionContext, binancetradingkey.TradingKeyCredentialVo{ApiKey: "another-key", SecretKey: "另一把 secret"})
			return fmt.Sprintf("%+v | %v", verification, err)
		}},
		{name: "fetch maintenance margin ladders", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			ladders, err := NewBinanceContractMaintenanceMarginTierProxy(address+"/fapi/v1/leverageBracket",
				testAccountKey, testAccountSecret, httpClient.Timeout, venuehttp.NewRequestPacer(0), aClockAt(signedAt)).
				FetchMaintenanceMarginLadders(executionContext)
			return fmt.Sprintf("%+v | %v", ladders, err)
		}},
	}
}

func signedAnswers() []venueAnswer {
	answers := []venueAnswer{
		{"filled order", 200, `{"orderId":283194212,"status":"FILLED","executedQty":"0.002","avgPrice":"85000.0"}`},
		{"working order", 200, `{"orderId":7,"status":"NEW","executedQty":"0","avgPrice":"0.00"}`},
		{"lapsed order", 200, `{"orderId":7,"status":"EXPIRED","executedQty":"0","avgPrice":"0"}`},
		{"order with unreadable figures", 200, `{"orderId":7,"status":"NEW","executedQty":"x","avgPrice":"0"}`},
		{"position rows", 200, `[{"positionAmt":"0.002","positionSide":"LONG"},{"positionAmt":"-0.003","positionSide":"BOTH"}]`},
		{"position row with unreadable figures", 200, `[{"positionAmt":"lots","positionSide":"BOTH"}]`},
		{"hedge mode", 200, `{"dualSidePosition":true}`},
		{"permissions", 200, `{"enableSpotAndMarginTrading":true,"enableFutures":true}`},
		{"ladder", 200, `[{"symbol":"BTCUSDT","brackets":[{"bracket":1,"initialLeverage":125,"notionalCap":50000,"notionalFloor":0,"maintMarginRatio":0.004,"cum":0.0}]}]`},
		{"ladder followed by more", 200, `[] trailing`},
		{"unreadable success", 200, `<html>`},
		{"empty success", 200, ``},
		{"another success status", 201, `{"orderId":7,"status":"FILLED","executedQty":"1","avgPrice":"1"}`},
		{"hangs up", 0, ``},
	}
	for _, statusCode := range []int{400, 401, 403, 404, 418, 429, 500, 503} {
		answers = append(answers,
			venueAnswer{"unreadable refusal", statusCode, `<html>nope</html>`},
			venueAnswer{"half readable refusal", statusCode, `{"code":"-2015","msg":"words"}`},
			venueAnswer{"empty object", statusCode, `{}`})
	}
	for _, code := range []int{
		-1001, -1003, -1007, -1013, -1021, -1022, -1111, -2008, -2011, -2013, -2014, -2015, -2018, -2019, -2020,
		-4003, -4005, -4028, -4046, -4047, -4048, -4061, -4131, -4161, -4164, -9999,
	} {
		for _, statusCode := range []int{400, 401} {
			answers = append(answers, venueAnswer{"refusal", statusCode, fmt.Sprintf(`{"code":%d,"msg":"the venue's words"}`, code)})
		}
	}

	return answers
}

// TestEverySignedRequestReachesTheVenueAsItAlwaysHas holds each signed request to the byte, and what every answer of the venue is taken for.
func TestEverySignedRequestReachesTheVenueAsItAlwaysHas(t *testing.T) {
	recorded := recordVenueCalls(t, signedCalls(), signedAnswers())

	assert.NotContains(t, recorded, "the-secret-key")
	assert.NotContains(t, recorded, testAccountSecret)
	assertMatchesGolden(t, "testdata/signed_requests.golden.txt", recorded)
}

// TestASignedRequestIsStampedOnceAndOnlyWhenItIsSent holds when the clock is read, which decides whether the venue still accepts the request.
func TestASignedRequestIsStampedOnceAndOnlyWhenItIsSent(t *testing.T) {
	clockReads := 0
	clock := func() time.Time {
		clockReads++
		return verificationMoment
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)
	orderProxy := NewBinanceContractOrderProxy(server.URL, server.Client(), clock)
	verificationProxy := NewBinanceTradingKeyVerificationProxy(server.URL, server.Client(), clock)
	require.Zero(t, clockReads)

	orderProxy.PrepareIsolatedLeverage(t.Context(), aTradingKeyCredential, "BTCUSDT", 3)
	assert.Equal(t, 2, clockReads, "one stamp for each of the two requests")

	_, verifyError := verificationProxy.VerifyTradingKey(t.Context(), aTradingKeyCredential)
	require.NoError(t, verifyError)
	assert.Equal(t, 3, clockReads)
}
