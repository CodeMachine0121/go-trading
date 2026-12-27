package binance

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

func publicCalls() []venueCall {
	const symbol = "BTC USDT&x"
	start := time.UnixMilli(1_790_000_040_000).UTC()
	window := market.KCandleFetchWindowVo{Symbol: symbol, StartTime: start, EndTime: start.Add(2 * time.Minute)}
	pacer := venuehttp.NewRequestPacer(0)
	contractMarket := func(address string, timeout time.Duration) *BinanceContractMarketDataProxy {
		return NewBinanceContractMarketDataProxy(
			address+"/klines", address+"/mark", address+"/index", address+"/premium", timeout, pacer)
	}

	return []venueCall{
		{name: "spot k candles", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			kCandles, err := NewBinanceMarketDataProxy(address+"/klines", httpClient.Timeout, pacer).
				FetchKCandles(executionContext, window)
			return fmt.Sprintf("%+v | %v", kCandles, err)
		}},
		{name: "contract k candles", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			kCandles, err := contractMarket(address, httpClient.Timeout).FetchKCandles(executionContext, window)
			return fmt.Sprintf("%+v | %v", kCandles, err)
		}},
		{name: "aggregated contract k candles", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			kCandles, err := contractMarket(address, httpClient.Timeout).FetchAggregatedKCandles(executionContext,
				kcandle.AggregatedKCandleFetchWindowVo{
					Symbol: symbol, Interval: "1h", Step: time.Hour, StartTime: start, EndTime: start.Add(3 * time.Hour),
				})
			return fmt.Sprintf("%+v | %v", kCandles, err)
		}},
		{name: "funding rate settlements from the start", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			settlements, err := NewBinanceContractFundingRateProxy(address+"/funding", httpClient.Timeout, pacer).
				FetchFundingRateSettlements(executionContext, symbol, time.Time{})
			return fmt.Sprintf("%+v | %v", settlements, err)
		}},
		{name: "funding rate settlements after a moment", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			settlements, err := NewBinanceContractFundingRateProxy(address+"/funding", httpClient.Timeout, pacer).
				FetchFundingRateSettlements(executionContext, symbol, start)
			return fmt.Sprintf("%+v | %v", settlements, err)
		}},
		{name: "look up a contract", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			listing, err := NewBinanceContractSymbolLookupProxy(
				address+"/info", address+"/funding-info", httpClient.Timeout, pacer, 0, nil).
				LookUpSymbol(executionContext, "BTCUSDT")
			return fmt.Sprintf("%t %t %s | %v", listing.IsListed, listing.IsKnownToVenue, listing.Specification.Symbol, err)
		}},
		{name: "trading specifications", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			specifications, err := NewBinanceContractSymbolLookupProxy(
				address+"/info", address+"/funding-info", httpClient.Timeout, pacer, time.Minute, time.Now).
				FetchTradingSpecifications(executionContext)
			return fmt.Sprintf("%+v | %v", specifications, err)
		}},
		{name: "live trades", ask: func(executionContext context.Context, address string, httpClient *http.Client) string {
			trades := []contractorderflow.ContractAggregatedTradeVo{}
			err := NewBinanceContractTradeHistoryProxy(
				address, address+"/trades", httpClient.Timeout, httpClient.Timeout, pacer, pacer, 1).
				VisitTradesBetween(executionContext, symbol, start, start.Add(90*time.Minute),
					func(trade contractorderflow.ContractAggregatedTradeVo) { trades = append(trades, trade) })
			return fmt.Sprintf("%+v | %v", trades, err)
		}},
	}
}

func publicAnswers() []venueAnswer {
	const (
		firstRow   = `[1790000040000,"1","2","0.5","1.5","10",1790000099999,"15",7,"4","6","0"]`
		secondRow  = `[1790000100000,"1.5","2","0.5","1.7","11",1790000159999,"16",8,"5","7","0"]`
		earlierRow = `[1789999980000,"1","1","1","1","1",0,"1",1,"1","1","0"]`
		laterRow   = `[1890000100000,"1","1","1","1","1",0,"1",1,"1","1","0"]`
		settlement = `{"symbol":"BTCUSDT","fundingTime":1790000100000,"fundingRate":"0.0001","markPrice":""}`
	)

	return []venueAnswer{
		{"nothing", 200, `[]`},
		{"nothing, null", 200, `null`},
		{"two rows, one before and one after the window", 200, `[` + earlierRow + `,` + firstRow + `,` + secondRow + `,` + laterRow + `]`},
		{"rows outside the window", 200, `[` + earlierRow + `,` + laterRow + `]`},
		{"a row outside the window that is too short", 200, `[` + firstRow + `,[1789999980000,"1"]]`},
		{"a row without a trade count", 200, `[[1790000040000,"1","2","0.5","1.5","10",0,"15","x","4","6","0"]]`},
		{"a row with an unreadable open time", 200, `[["x","1","2","0.5","1.5","10",0,"15",7,"4","6","0"]]`},
		{"a row with an unreadable price", 200, `[[1790000040000,"1","2","0.5","cheap","10",0,"15",7,"4","6","0"]]`},
		{"rows followed by more", 200, `[` + firstRow + `] {"code":-1}`},
		{"rows cut short", 200, `[` + firstRow + `]`},
		{"half a row cut short", 200, `[[1790000040000,"1"`},
		{"settlements", 200, `[` + settlement + `]`},
		{"settlements followed by more", 200, `[` + settlement + `] more`},
		{"settlements cut short", 200, `[` + settlement + `]`},
		{"settlement with an unreadable rate", 200, `[{"symbol":"BTCUSDT","fundingTime":1,"fundingRate":"x"}]`},
		{"settlement with an unreadable mark price", 200, `[{"symbol":"BTCUSDT","fundingTime":1,"fundingRate":"1","markPrice":"x"}]`},
		{"catalogue", 200, `{"symbols":[{"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL"}]}`},
		{"catalogue followed by more", 200, `{"symbols":[]} more`},
		{"catalogue cut short", 200, `{"symbols":[]}`},
		{"trades", 200, `[{"a":1,"p":"10.5","q":"2","f":3,"l":5,"T":1790000100000,"m":true}]`},
		{"trades followed by more", 200, `[{"a":1,"p":"10.5","q":"2","f":3,"l":5,"T":1790000100000,"m":true}] more`},
		{"trades cut short", 200, `[{"a":1,"p":"10.5","q":"2","f":3,"l":5,"T":1790000100000,"m":true}]`},
		{"trade with an unreadable price", 200, `[{"a":1,"p":"x","q":"2","f":3,"l":5,"T":1790000100000}]`},
		{"not json", 200, `<html>`},
		{"empty", 200, ``},
		{"a list of the wrong things", 200, `[1]`},
		{"created", 201, `[]`},
		{"refused", 400, `{"code":-1121,"msg":"Invalid symbol."}`},
		{"not found", 404, ``},
		{"too many requests", 429, `[]`},
		{"broken", 500, `oops`},
		{"hangs up", 0, ``},
	}
}

// TestEveryPublicRequestReachesTheVenueAsItAlwaysHas holds the requests that need no account, and what is made of each answer.
func TestEveryPublicRequestReachesTheVenueAsItAlwaysHas(t *testing.T) {
	assertMatchesGolden(t, "testdata/public_requests.golden.txt", recordVenueCalls(t, publicCalls(), publicAnswers()))
}
