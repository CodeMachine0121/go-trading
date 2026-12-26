package marketdata_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// A venue's answer in an unexpected shape is refused in a sentence that names our own type for it, and that sentence
// reaches the caller of the API. The sentences are frozen: moving one of these types must not reach them.
func TestAnUnreadableVenueAnswerIsReportedWithTheSameTypeNames(t *testing.T) {
	window := market.NewKCandleFetchWindowVo("BTCUSDT", market.MarketCrypto, at(1, 0), at(1, 5))
	readSpot := func(address string) error {
		_, err := marketdata.NewBinanceMarketDataProxy(address, time.Second, unpaced()).
			FetchKCandles(context.Background(), window)
		return err
	}
	readContract := func(address string) error {
		_, err := marketdata.NewBinanceContractMarketDataProxy(address, address, address, address, time.Second, unpaced()).
			FetchKCandles(context.Background(), window)
		return err
	}
	lookUpSpot := func(address string) error {
		_, err := marketdata.NewBinanceSymbolLookupProxy(address, time.Second, unpaced()).
			LookUpSymbol(context.Background(), market.MarketCrypto, "BTCUSDT")
		return err
	}
	lookUpContract := func(address string) error {
		_, err := marketdata.NewBinanceContractSymbolLookupProxy(address, address, time.Second, unpaced(), 0, nil).
			LookUpSymbol(context.Background(), "BTCUSDT")
		return err
	}
	readFundingIntervals := func(address string) error {
		_, err := marketdata.NewBinanceContractSymbolLookupProxy(
			servedBy(t, `{"symbols":[]}`), address, time.Second, unpaced(), 0, nil).
			FetchTradingSpecifications(context.Background())
		return err
	}
	readFundingRates := func(address string) error {
		_, err := marketdata.NewBinanceContractFundingRateProxy(address, time.Second, unpaced()).
			FetchFundingRateSettlements(context.Background(), "BTCUSDT", at(1, 0))
		return err
	}
	readStatistics := func(address string) error {
		_, err := marketdata.NewBinanceContractPositionStatisticProxy(address, time.Second, unpaced()).
			FetchPositionStatistics(context.Background(), "BTCUSDT", at(1, 0), at(1, 5))
		return err
	}
	readSplits := func(splits string) error {
		venue := servedByStatisticsVenue(t, map[string]string{
			"/openInterestHist":            "[" + openInterestJson(at(1, 0), "1") + "]",
			"/globalLongShortAccountRatio": splits,
		})
		_, err := venue.proxy().FetchPositionStatistics(context.Background(), "BTCUSDT", at(1, 0), at(1, 5))
		return err
	}
	readTrades := func(address string) error {
		return marketdata.NewBinanceContractTradeHistoryProxy(
			address, address, time.Second, time.Second, unpaced(), unpaced(), 1).
			VisitTradesBetween(context.Background(), "BTCUSDT", at(1, 0), at(1, 5), func(contractorderflow.ContractAggregatedTradeVo) {})
	}
	readTiers := func(address string) error {
		_, err := marketdata.NewBinanceContractMaintenanceMarginTierProxy(
			address, "key", "secret", time.Second, unpaced(), clockAt(t, at(1, 0))).
			FetchMaintenanceMarginLadders(context.Background())
		return err
	}
	readTaiwanStock := func(address string) error {
		_, err := marketdata.NewFugleMarketDataProxy(
			address, address, "key", taipeiMarket(), clockAt(t, taipeiAt(t, "2026-07-01T13:00:00+08:00")), time.Second, unpaced()).
			FetchKCandles(context.Background(), fugleWindow(t, "2026-07-01T09:00:00+08:00", "2026-07-01T09:05:00+08:00"))
		return err
	}
	served := func(read func(string) error) func(string) error {
		return func(answer string) error { return read(servedBy(t, answer)) }
	}

	tests := []struct {
		name     string
		read     func(answer string) error
		answer   string
		expected string
	}{
		{"spot candles: not a list", served(readSpot), `{}`,
			"read market source answer for BTCUSDT: json: cannot unmarshal object into Go value of type []marketdata.binanceKLine"},
		{"spot candles: a row that is no list", served(readSpot), `[1]`,
			"read market source answer for BTCUSDT: json: cannot unmarshal number into .0 of type marketdata.binanceKLine"},
		{"contract candles: not a list", served(readContract), `{}`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal object into Go value of type []marketdata.binanceKLine"},
		{"contract candles: a row that is no list", served(readContract), `[1]`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal number into .0 of type marketdata.binanceKLine"},
		{"spot symbols: not an object", served(lookUpSpot), `[]`,
			"read market source answer for BTCUSDT: json: cannot unmarshal array into Go value of type marketdata.binanceExchangeInfo"},
		{"spot symbols: no list of them", served(lookUpSpot), `{"symbols":1}`,
			`read market source answer for BTCUSDT: json: cannot unmarshal number into Go struct field binanceExchangeInfo.symbols of type []struct { Symbol string "json:\"symbol\"" }`},
		{"spot symbols: a row that is no object", served(lookUpSpot), `{"symbols":[1]}`,
			`read market source answer for BTCUSDT: json: cannot unmarshal number into binanceExchangeInfo.symbols.0 of type struct { Symbol string "json:\"symbol\"" }`},
		{"spot symbols: a field", served(lookUpSpot), `{"symbols":[{"symbol":1}]}`,
			"read market source answer for BTCUSDT: json: cannot unmarshal number into Go struct field binanceExchangeInfo.symbols.0.symbol of type string"},
		{"contract symbols: not an object", served(lookUpContract), `[]`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal array into Go value of type marketdata.binanceContractExchangeInfo"},
		{"contract symbols: no list of them", served(lookUpContract), `{"symbols":1}`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal number into Go struct field binanceContractExchangeInfo.symbols of type []marketdata.binanceContractListing"},
		{"contract symbols: a row that is no object", served(lookUpContract), `{"symbols":[1]}`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal number into binanceContractExchangeInfo.symbols.0 of type marketdata.binanceContractListing"},
		{"contract symbols: a field", served(lookUpContract), `{"symbols":[{"symbol":1}]}`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal number into Go struct field binanceContractExchangeInfo.symbols.0.symbol of type string"},
		{"contract symbols: no list of filters", served(lookUpContract), `{"symbols":[{"filters":1}]}`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal number into Go struct field binanceContractExchangeInfo.symbols.0.filters of type []marketdata.binanceContractFilter"},
		{"contract symbols: a filter that is no object", served(lookUpContract), `{"symbols":[{"filters":[1]}]}`,
			"read contract market source answer for BTCUSDT: json: cannot unmarshal number into binanceContractExchangeInfo.symbols.0.filters.0 of type marketdata.binanceContractFilter"},
		{"funding intervals: not a list", served(readFundingIntervals), `{}`,
			"read contract funding interval answer for every contract: json: cannot unmarshal object into Go value of type []marketdata.binanceFundingInterval"},
		{"funding intervals: a row that is no object", served(readFundingIntervals), `[1]`,
			"read contract funding interval answer for every contract: json: cannot unmarshal number into .0 of type marketdata.binanceFundingInterval"},
		{"funding intervals: a field", served(readFundingIntervals), `[{"symbol":1}]`,
			"read contract funding interval answer for every contract: json: cannot unmarshal number into Go struct field .0.symbol of type string"},
		{"funding rates: not a list", served(readFundingRates), `{}`,
			"read contract funding rate answer for BTCUSDT: json: cannot unmarshal object into Go value of type []marketdata.binanceFundingRateSettlement"},
		{"funding rates: a row that is no object", served(readFundingRates), `[1]`,
			"read contract funding rate answer for BTCUSDT: json: cannot unmarshal number into .0 of type marketdata.binanceFundingRateSettlement"},
		{"funding rates: a field", served(readFundingRates), `[{"fundingRate":1}]`,
			"read contract funding rate answer for BTCUSDT: json: cannot unmarshal number into Go struct field .0.fundingRate of type string"},
		{"open interest: not a list", served(readStatistics), `{}`,
			"read contract position statistic answer for BTCUSDT: json: cannot unmarshal object into Go value of type []marketdata.binanceOpenInterest"},
		{"open interest: a row that is no object", served(readStatistics), `[1]`,
			"read contract position statistic answer for BTCUSDT: json: cannot unmarshal number into .0 of type marketdata.binanceOpenInterest"},
		{"open interest: a field", served(readStatistics), `[{"sumOpenInterest":1}]`,
			"read contract position statistic answer for BTCUSDT: json: cannot unmarshal number into Go struct field .0.sumOpenInterest of type string"},
		{"long and short shares: not a list", readSplits, `{}`,
			"read contract position statistic answer for BTCUSDT: json: cannot unmarshal object into Go value of type []marketdata.binanceLongShortSplit"},
		{"long and short shares: a row that is no object", readSplits, `[1]`,
			"read contract position statistic answer for BTCUSDT: json: cannot unmarshal number into .0 of type marketdata.binanceLongShortSplit"},
		{"long and short shares: a field", readSplits, `[{"longAccount":1}]`,
			"read contract position statistic answer for BTCUSDT: json: cannot unmarshal number into Go struct field .0.longAccount of type string"},
		{"trades: not a list", served(readTrades), `{}`,
			"read live trades for BTCUSDT: json: cannot unmarshal object into Go value of type []marketdata.liveAggregatedTrade"},
		{"trades: a row that is no object", served(readTrades), `[1]`,
			"read live trades for BTCUSDT: json: cannot unmarshal number into .0 of type marketdata.liveAggregatedTrade"},
		{"trades: a field", served(readTrades), `[{"p":1}]`,
			"read live trades for BTCUSDT: json: cannot unmarshal number into Go struct field .0.p of type string"},
		{"margin tiers: not a list", served(readTiers), `{}`,
			"read contract account source answer: json: cannot unmarshal object into Go value of type []marketdata.binanceLeverageBracket"},
		{"margin tiers: a row that is no object", served(readTiers), `[1]`,
			"read contract account source answer: json: cannot unmarshal number into .0 of type marketdata.binanceLeverageBracket"},
		{"margin tiers: no list of tiers", served(readTiers), `[{"brackets":1}]`,
			`read contract account source answer: json: cannot unmarshal number into Go struct field .0.brackets of type []struct { Bracket int "json:\"bracket\""; InitialLeverage int "json:\"initialLeverage\""; NotionalCap json.Number "json:\"notionalCap\""; NotionalFloor json.Number "json:\"notionalFloor\""; MaintMarginRatio json.Number "json:\"maintMarginRatio\""; Cum json.Number "json:\"cum\"" }`},
		{"margin tiers: a tier that is no object", served(readTiers), `[{"brackets":[1]}]`,
			`read contract account source answer: json: cannot unmarshal number into .0.brackets.0 of type struct { Bracket int "json:\"bracket\""; InitialLeverage int "json:\"initialLeverage\""; NotionalCap json.Number "json:\"notionalCap\""; NotionalFloor json.Number "json:\"notionalFloor\""; MaintMarginRatio json.Number "json:\"maintMarginRatio\""; Cum json.Number "json:\"cum\"" }`},
		{"Taiwan stock candles: not an object", served(readTaiwanStock), `[]`,
			"read market source answer for 2330: json: cannot unmarshal array into Go value of type marketdata.fugleCandlesAnswer"},
		{"Taiwan stock candles: no list of them", served(readTaiwanStock), `{"data":1}`,
			"read market source answer for 2330: json: cannot unmarshal number into Go struct field fugleCandlesAnswer.data of type []marketdata.fugleCandle"},
		{"Taiwan stock candles: a row that is no object", served(readTaiwanStock), `{"data":[1]}`,
			"read market source answer for 2330: json: cannot unmarshal number into fugleCandlesAnswer.data.0 of type marketdata.fugleCandle"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.EqualError(t, tt.read(tt.answer), tt.expected)
		})
	}
}
