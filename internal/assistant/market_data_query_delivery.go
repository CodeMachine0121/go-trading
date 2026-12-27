package assistant

import (
	"context"
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// TradingSymbolListAssistantQuery lists known markets so the assistant need not guess names, since
// a guessed name comes back empty just like a market with no data.
type TradingSymbolListAssistantQuery struct {
	tradingSymbolUseCase *tradingsymbol.TradingSymbolUseCase
}

func NewTradingSymbolListAssistantQuery(
	tradingSymbolUseCase *tradingsymbol.TradingSymbolUseCase,
) *TradingSymbolListAssistantQuery {
	return &TradingSymbolListAssistantQuery{tradingSymbolUseCase: tradingSymbolUseCase}
}

func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) Name() string {
	return "list_trading_symbols"
}

func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) Description() string {
	return "列出系統認得的每一個交易標的（市場代號，例如 BTCUSDT）。" +
		"任何要查行情或算指標的問題都先用這個確認代號存在，不要自己猜代號。"
}

func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{},"additionalProperties":false}`
}

// Run lists every known market; holding none is an answer, since a fresh system knows of none.
func (tradingSymbolListAssistantQuery *TradingSymbolListAssistantQuery) Run(
	executionContext context.Context, _ AssistantQueryOriginVo, _ string,
) (string, error) {
	tradingSymbolDtos, listError := tradingSymbolListAssistantQuery.tradingSymbolUseCase.ListTradingSymbols(
		executionContext)
	if listError != nil {
		return "", listError
	}

	symbols := make([]string, 0, len(tradingSymbolDtos))
	for _, tradingSymbolDto := range tradingSymbolDtos {
		symbols = append(symbols, tradingSymbolDto.Symbol)
	}

	return renderedOutcome("trading symbols", struct {
		Symbols []string `json:"symbols"`
	}{Symbols: symbols})
}

type kCandleSeriesAssistantArguments struct {
	Symbol      string `json:"symbol"`
	StartTime   string `json:"startTime"`
	EndTime     string `json:"endTime"`
	Interval    string `json:"interval"`
	CandleCount int    `json:"candleCount"`
}

// KCandleSeriesAssistantQuery lets the assistant read a stretch of market at a chosen coarseness,
// capped at the most recent candles and with a note whenever it is shown less than it asked for.
type KCandleSeriesAssistantQuery struct {
	kCandleUseCase *kcandle.KCandleUseCase
	candleLimit    int
}

func NewKCandleSeriesAssistantQuery(
	kCandleUseCase *kcandle.KCandleUseCase, candleLimit int,
) *KCandleSeriesAssistantQuery {
	return &KCandleSeriesAssistantQuery{
		kCandleUseCase: kCandleUseCase,
		candleLimit:    candleLimit,
	}
}

func (kCandleSeriesAssistantQuery *KCandleSeriesAssistantQuery) Name() string {
	return "get_k_candle_series"
}

func (kCandleSeriesAssistantQuery *KCandleSeriesAssistantQuery) Description() string {
	return "查一段時間內的彙總 K 線序列。彙總刻度只接受 1m、5m、15m、1h、4h、1d；" +
		"**未給則由系統挑一種答得出來的**（那一段越長就越粗），回傳的 interval 會說出實際用的是哪一種——" +
		"想要細的就自己指定，但區間一長指定細的會被拒絕。" +
		"時間一律用 RFC3339（例如 2026-09-04T00:00:00Z）。" +
		fmt.Sprintf("candleCount 是你想看幾根，上限 %d 根，未給即視為上限；", kCandleSeriesAssistantQuery.candleLimit) +
		"回傳的是那一段裡最新的幾根。問「最近走勢」時優先用這個，不要逐根拉原始 K 線。"
}

func (kCandleSeriesAssistantQuery *KCandleSeriesAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"symbol":{"type":"string","description":"交易標的代號，例如 BTCUSDT"},` +
		`"startTime":{"type":"string","description":"起始時間，RFC3339"},` +
		`"endTime":{"type":"string","description":"結束時間，RFC3339"},` +
		`"interval":{"type":"string","enum":["1m","5m","15m","1h","4h","1d"],"description":"彙總刻度"},` +
		`"candleCount":{"type":"integer","description":"想看幾根，未給即視為上限"}` +
		`},"required":["symbol","startTime","endTime"],"additionalProperties":false}`
}

// Run hands over at most the ceiling's worth of the stretch, most recent last, returning every
// refusal of the underlying query as a reason the assistant can act on.
func (kCandleSeriesAssistantQuery *KCandleSeriesAssistantQuery) Run(
	executionContext context.Context, _ AssistantQueryOriginVo, arguments string,
) (string, error) {
	seriesArguments, argumentsError := decodedArguments[kCandleSeriesAssistantArguments](arguments)
	if argumentsError != nil {
		return "", argumentsError
	}

	candleLimit, limitError := NewAssistantCandleLimitDomain(
		kCandleSeriesAssistantQuery.candleLimit, seriesArguments.CandleCount)
	if limitError != nil {
		return "", limitError
	}

	stretch, stretchError := NewAssistantCandleStretchDomain(candleLimit, seriesArguments.StartTime, seriesArguments.EndTime)
	if stretchError != nil {
		return "", stretchError
	}

	seriesDto, seriesError := kCandleSeriesAssistantQuery.kCandleUseCase.GetKCandleSeries(
		executionContext, kcandle.KCandleSeriesQueryDto{
			Symbol:    seriesArguments.Symbol,
			StartTime: stretch.StartTime(),
			EndTime:   stretch.EndTime(),
			Interval:  seriesArguments.Interval,
		})
	if seriesError != nil {
		return "", seriesError
	}

	shownCandles, note := stretch.Shown(seriesDto.KCandles)

	return renderedOutcome("k candle series", struct {
		Symbol   string               `json:"symbol"`
		Interval string               `json:"interval"`
		Count    int                  `json:"count"`
		KCandles []kcandle.KCandleDto `json:"kCandles"`
		Note     string               `json:"note,omitempty"`
	}{
		Symbol:   seriesDto.Symbol,
		Interval: seriesDto.Interval,
		Count:    len(shownCandles),
		KCandles: shownCandles,
		Note:     note,
	})
}

type kCandleRangeAssistantArguments struct {
	Symbol      string `json:"symbol"`
	StartTime   string `json:"startTime"`
	EndTime     string `json:"endTime"`
	CandleCount int    `json:"candleCount"`
}

// KCandleRangeAssistantQuery lets the assistant read raw one-minute candles for questions that
// need minute detail; it obeys the same ceiling and the aggregated series is the cheaper default.
type KCandleRangeAssistantQuery struct {
	kCandleUseCase *kcandle.KCandleUseCase
	candleLimit    int
}

func NewKCandleRangeAssistantQuery(
	kCandleUseCase *kcandle.KCandleUseCase, candleLimit int,
) *KCandleRangeAssistantQuery {
	return &KCandleRangeAssistantQuery{
		kCandleUseCase: kCandleUseCase,
		candleLimit:    candleLimit,
	}
}

func (kCandleRangeAssistantQuery *KCandleRangeAssistantQuery) Name() string {
	return "get_k_candles"
}

func (kCandleRangeAssistantQuery *KCandleRangeAssistantQuery) Description() string {
	return "查一段時間內的原始一分鐘 K 線。時間一律用 RFC3339。" +
		fmt.Sprintf("candleCount 上限 %d 根，未給即視為上限，回傳那一段裡最新的幾根。", kCandleRangeAssistantQuery.candleLimit) +
		"只有真的需要分鐘級細節時才用；問走勢或形狀請改用 get_k_candle_series。"
}

func (kCandleRangeAssistantQuery *KCandleRangeAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"symbol":{"type":"string","description":"交易標的代號，例如 BTCUSDT"},` +
		`"startTime":{"type":"string","description":"起始時間，RFC3339"},` +
		`"endTime":{"type":"string","description":"結束時間，RFC3339"},` +
		`"candleCount":{"type":"integer","description":"想看幾根，未給即視為上限"}` +
		`},"required":["symbol","startTime","endTime"],"additionalProperties":false}`
}

// Run hands over at most the ceiling's worth of the stretch, most recent last.
func (kCandleRangeAssistantQuery *KCandleRangeAssistantQuery) Run(
	executionContext context.Context, _ AssistantQueryOriginVo, arguments string,
) (string, error) {
	rangeArguments, argumentsError := decodedArguments[kCandleRangeAssistantArguments](arguments)
	if argumentsError != nil {
		return "", argumentsError
	}

	candleLimit, limitError := NewAssistantCandleLimitDomain(
		kCandleRangeAssistantQuery.candleLimit, rangeArguments.CandleCount)
	if limitError != nil {
		return "", limitError
	}

	stretch, stretchError := NewAssistantCandleStretchDomain(candleLimit, rangeArguments.StartTime, rangeArguments.EndTime)
	if stretchError != nil {
		return "", stretchError
	}

	kCandleDtos, findError := kCandleRangeAssistantQuery.kCandleUseCase.GetKCandlesInRange(
		executionContext, kcandle.KCandleQueryDto{
			Symbol:    rangeArguments.Symbol,
			StartTime: stretch.StartTime(),
			EndTime:   stretch.EndTime(),
		})
	if findError != nil {
		return "", findError
	}

	shownCandles, note := stretch.Shown(kCandleDtos)

	return renderedOutcome("k candles", struct {
		Symbol   string               `json:"symbol"`
		Count    int                  `json:"count"`
		KCandles []kcandle.KCandleDto `json:"kCandles"`
		Note     string               `json:"note,omitempty"`
	}{
		Symbol:   rangeArguments.Symbol,
		Count:    len(shownCandles),
		KCandles: shownCandles,
		Note:     note,
	})
}
