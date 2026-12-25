//go:build acceptance

package acceptance

// tradedMarket fills a database with two days of made-up candles: a daily wave made of straight lines, so that every
// figure is an exact decimal.
const tradedMarket = `
CREATE TEMPORARY TABLE waves AS
SELECT symbol, timestamptz '2026-01-01 00:00:00+00' + minute * interval '1 minute' AS open_time,
       round(100 + abs((minute + shift) % 720 - 360) / 36.0, 2) AS open,
       round(100 + abs((minute + shift + 1) % 720 - 360) / 36.0, 2) AS close,
       (100 + minute % 60)::numeric AS volume
FROM (VALUES ('BTCUSDT', 0), ('ETHUSDT', 180)) AS symbols (symbol, shift), generate_series(0, 2 * 1440 - 1) AS minute;

INSERT INTO "TradingSymbols" (symbol, market, is_watched, display_name, registered_at)
SELECT DISTINCT symbol, 'crypto', false, symbol, timestamptz '2026-01-01 00:00:00+00' FROM waves
ON CONFLICT DO NOTHING;

INSERT INTO "KCandles" (symbol, open_time, open, high, low, close, volume, quote_volume, taker_buy_base_volume, taker_buy_quote_volume)
SELECT symbol, open_time, open, greatest(open, close) + 0.05, least(open, close) - 0.05, close,
       volume, volume * open, volume / 2, volume * open / 2 FROM waves;

INSERT INTO "ContractTradingSymbols" (symbol, is_watched, tick_size, quantity_step, minimum_quantity, minimum_notional,
                                      maintenance_margin_rate, liquidation_fee_rate, funding_interval_hours, specification_updated_at)
VALUES ('BTCUSDT', true, 0.01, 0.001, 0.001, 5, 0.004, 0.0125, 8, timestamptz '2026-01-01 00:00:00+00')
ON CONFLICT DO NOTHING;

INSERT INTO "KCandleContracts" (symbol, open_time, open, high, low, close, volume, quote_volume, taker_buy_base_volume,
                                taker_buy_quote_volume, trade_count, mark_open, mark_high, mark_low, mark_close)
SELECT symbol, open_time, open, greatest(open, close) + 0.05, least(open, close) - 0.05, close,
       volume, volume * open, volume / 2, volume * open / 2, 25, open, greatest(open, close) + 0.04, least(open, close) - 0.04, close
FROM waves WHERE symbol = 'BTCUSDT';

INSERT INTO "ContractFundingRateSettlements" (symbol, settlement_time, funding_rate, mark_price)
SELECT 'BTCUSDT', settlement_time, 0.0001, 110
FROM generate_series(timestamptz '2026-01-01 00:00:00+00', timestamptz '2026-01-02 16:00:00+00', interval '8 hours') AS settlement_time;`

// belowAverageBody is a strategy script that buys below the average of n candles and sells above it.
func belowAverageBody(name string, marketDataKind string, candleType string) string {
	return `{"name":"` + name + `","description":"Buys below the average","resultType":"signal","usage":"calculation",` +
		`"marketDataKind":"` + marketDataKind + `","parameters":[{"name":"n","kind":"lookbackCount","defaultValue":5}],"script":"` +
		`package main\n\nimport \"indicator\"\n\nfunc Calculate(data []indicator.` + candleType + `) indicator.Signal {\n` +
		`\tif len(data) < indicator.LookbackCount(\"n\") {\n\t\treturn indicator.Hold\n\t}\n\ttotal := 0.0\n` +
		`\tfor _, candle := range data {\n\t\ttotal += candle.Close\n\t}\n\taverage := total / float64(len(data))\n` +
		`\tif data[len(data)-1].Close < average {\n\t\treturn indicator.Buy\n\t}\n\treturn indicator.Sell\n}\n"}`
}

const (
	belowAverageSource = `"label":"A","strategyScriptId":1,"aggregationInterval":"1h","parameterValues":[{"name":"n","value":5}]`
	belowAverageRules  = `"signalSources":[{` + belowAverageSource + `}],` +
		`"buyCondition":{"sourceLabel":"A","signal":"buy"},"sellCondition":{"sourceLabel":"A","signal":"sell"}`
	wholeMarket = `"startTime":"2026-01-01T00:00:00Z","endTime":"2026-01-02T23:59:00Z"`
	tradedMoney = `"initialCapital":"10000","positionSizingMode":"allIn","entryCostPercentage":"0.1","exitCostPercentage":"0.1"`
)
