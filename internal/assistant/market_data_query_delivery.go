package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// TradingSymbolListAssistantQuery lists known markets so the assistant need not guess names, since
// a guessed name comes back empty just like a market with no data.
type TradingSymbolListAssistantQuery struct {
	tradingSymbolApplication *tradingsymbol.TradingSymbolApplication
}

func NewTradingSymbolListAssistantQuery(
	tradingSymbolApplication *tradingsymbol.TradingSymbolApplication,
) *TradingSymbolListAssistantQuery {
	return &TradingSymbolListAssistantQuery{tradingSymbolApplication: tradingSymbolApplication}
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
	tradingSymbolDtos, listError := tradingSymbolListAssistantQuery.tradingSymbolApplication.ListTradingSymbols(
		executionContext)
	if listError != nil {
		return "", listError
	}

	symbols := make([]string, 0, len(tradingSymbolDtos))
	for _, tradingSymbolDto := range tradingSymbolDtos {
		symbols = append(symbols, tradingSymbolDto.Symbol)
	}

	payload, marshalError := json.Marshal(struct {
		Symbols []string `json:"symbols"`
	}{Symbols: symbols})
	if marshalError != nil {
		return "", fmt.Errorf("render trading symbols: %w", marshalError)
	}

	return string(payload), nil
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
	kCandleApplication *kcandle.KCandleApplication
	candleLimit        int
}

func NewKCandleSeriesAssistantQuery(
	kCandleApplication *kcandle.KCandleApplication, candleLimit int,
) *KCandleSeriesAssistantQuery {
	return &KCandleSeriesAssistantQuery{
		kCandleApplication: kCandleApplication,
		candleLimit:        candleLimit,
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
	seriesArguments := kCandleSeriesAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &seriesArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	candleLimit, limitError := NewAssistantCandleLimitDomain(
		kCandleSeriesAssistantQuery.candleLimit, seriesArguments.CandleCount)
	if limitError != nil {
		return "", limitError
	}

	startTime, startTimeError := assistantMomentOf(seriesArguments.StartTime, "startTime")
	if startTimeError != nil {
		return "", startTimeError
	}

	endTime, endTimeError := assistantMomentOf(seriesArguments.EndTime, "endTime")
	if endTimeError != nil {
		return "", endTimeError
	}

	seriesDto, seriesError := kCandleSeriesAssistantQuery.kCandleApplication.GetKCandleSeries(
		executionContext, kcandle.KCandleSeriesQueryDto{
			Symbol:    seriesArguments.Symbol,
			StartTime: startTime,
			EndTime:   endTime,
			Interval:  seriesArguments.Interval,
		})
	if seriesError != nil {
		return "", seriesError
	}

	shownCandles, truncated := mostRecentCandles(seriesDto.KCandles, candleLimit)

	payload, marshalError := json.Marshal(struct {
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
		Note:     assistantCandleNoteFor(len(seriesDto.KCandles), len(shownCandles), truncated),
	})
	if marshalError != nil {
		return "", fmt.Errorf("render k candle series: %w", marshalError)
	}

	return string(payload), nil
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
	kCandleApplication *kcandle.KCandleApplication
	candleLimit        int
}

func NewKCandleRangeAssistantQuery(
	kCandleApplication *kcandle.KCandleApplication, candleLimit int,
) *KCandleRangeAssistantQuery {
	return &KCandleRangeAssistantQuery{
		kCandleApplication: kCandleApplication,
		candleLimit:        candleLimit,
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
	rangeArguments := kCandleRangeAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &rangeArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	candleLimit, limitError := NewAssistantCandleLimitDomain(
		kCandleRangeAssistantQuery.candleLimit, rangeArguments.CandleCount)
	if limitError != nil {
		return "", limitError
	}

	startTime, startTimeError := assistantMomentOf(rangeArguments.StartTime, "startTime")
	if startTimeError != nil {
		return "", startTimeError
	}

	endTime, endTimeError := assistantMomentOf(rangeArguments.EndTime, "endTime")
	if endTimeError != nil {
		return "", endTimeError
	}

	kCandleDtos, findError := kCandleRangeAssistantQuery.kCandleApplication.GetKCandlesInRange(
		executionContext, kcandle.KCandleQueryDto{
			Symbol:    rangeArguments.Symbol,
			StartTime: startTime,
			EndTime:   endTime,
		})
	if findError != nil {
		return "", findError
	}

	shownCandles, truncated := mostRecentCandles(kCandleDtos, candleLimit)

	payload, marshalError := json.Marshal(struct {
		Symbol   string               `json:"symbol"`
		Count    int                  `json:"count"`
		KCandles []kcandle.KCandleDto `json:"kCandles"`
		Note     string               `json:"note,omitempty"`
	}{
		Symbol:   rangeArguments.Symbol,
		Count:    len(shownCandles),
		KCandles: shownCandles,
		Note:     assistantCandleNoteFor(len(kCandleDtos), len(shownCandles), truncated),
	})
	if marshalError != nil {
		return "", fmt.Errorf("render k candles: %w", marshalError)
	}

	return string(payload), nil
}

// indicatorCalculationAssistantArguments names a saved strategy script or brings its own
// algorithm, never both.
type indicatorCalculationAssistantArguments struct {
	Symbol           string `json:"symbol"`
	Interval         string `json:"interval"`
	StrategyScriptID uint   `json:"strategyScriptId"`
	Script           string `json:"script"`
	ResultType       string `json:"resultType"`
	// StartTime and EndTime are RFC3339; only market-open time yields values, so a stretch over a
	// Taiwan night holds nothing.
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
	// ParameterValues left out keep their declared values.
	ParameterValues []strategyScriptParameterValueAssistantArgument `json:"parameterValues"`
}

type strategyScriptParameterValueAssistantArgument struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// IndicatorCalculationAssistantQuery runs one indicator calculation from a saved strategy script
// (which wins over a sent algorithm) or from an algorithm the assistant wrote; fetching the script
// is left to the application so this never holds a script it did not write.
type IndicatorCalculationAssistantQuery struct {
	indicatorCalculationApplication *indicator.IndicatorCalculationApplication
}

func NewIndicatorCalculationAssistantQuery(
	indicatorCalculationApplication *indicator.IndicatorCalculationApplication,
) *IndicatorCalculationAssistantQuery {
	return &IndicatorCalculationAssistantQuery{
		indicatorCalculationApplication: indicatorCalculationApplication,
	}
}

func (indicatorCalculationAssistantQuery *IndicatorCalculationAssistantQuery) Name() string {
	return "calculate_indicator"
}

func (indicatorCalculationAssistantQuery *IndicatorCalculationAssistantQuery) Description() string {
	return "算一次指標。可以指名一支既有策略腳本（strategyScriptId），或自己帶一段算式（script）；" +
		"兩者都給時以 strategyScriptId 為準。彙總刻度只接受 1m、5m、15m、1h、4h、1d，未給視為 1m。" +
		"startTime 與 endTime 是要看哪一段行情；會收盤的市場只數有交易的那些時間，" +
		"所以整段落在台股收盤時間裡的區間會被拒絕。回傳的是指標值，不是 K 線。" +
		"存下來的行情不夠長時不會被拒絕，而是用手上有的算：回傳的 requiredCandleCount 是填滿要幾根、" +
		"usedCandleCount 是實際用了幾根，兩者不同就表示這個讀數是以較少的行情算出來的，說結論時要講出來。" +
		"requiredCandleCount 已經含了回看根數，也已經扣掉收盤的時間，不要自己拿區間長度去推算它。"
}

func (indicatorCalculationAssistantQuery *IndicatorCalculationAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"symbol":{"type":"string","description":"交易標的代號，例如 BTCUSDT"},` +
		`"interval":{"type":"string","enum":["1m","5m","15m","1h","4h","1d"],"description":"彙總刻度"},` +
		`"startTime":{"type":"string","description":"要看哪一段行情的起點，RFC3339"},` +
		`"strategyScriptId":{"type":"integer","description":"要用哪一支既有策略腳本"},` +
		`"script":{"type":"string","description":"自帶的指標算式，未指名策略腳本時使用"},` +
		`"resultType":{"type":"string","enum":["float","floatList","bool","boolList","signal"],"description":"自帶算式的指標值種類"},` +
		`"endTime":{"type":"string","description":"算到哪個時間為止，RFC3339，未給視為現在"},` +
		`"parameterValues":{"type":"array","description":"這次每個參數是多少","items":{"type":"object","properties":{` +
		`"name":{"type":"string"},"value":{"type":"number"}},"required":["name","value"],"additionalProperties":false}}` +
		`},"required":["symbol","startTime"],"additionalProperties":false}`
}

// Run surfaces every refusal of the calculation as a readable reason; a stretch merely shorter
// than asked is answered, with required and used candle counts so the assistant can say so.
func (indicatorCalculationAssistantQuery *IndicatorCalculationAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	calculationArguments := indicatorCalculationAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &calculationArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	startTime, startTimeError := assistantMomentOf(calculationArguments.StartTime, "startTime")
	if startTimeError != nil {
		return "", startTimeError
	}

	endTime := time.Time{}
	if calculationArguments.EndTime != "" {
		namedEndTime, endTimeError := assistantMomentOf(calculationArguments.EndTime, "endTime")
		if endTimeError != nil {
			return "", endTimeError
		}

		endTime = namedEndTime
	}

	resultDto, calculateError := indicatorCalculationAssistantQuery.calculate(
		executionContext, origin.ViewerID, calculationArguments,
		indicatorCalculationAssistantQuery.requestFor(calculationArguments, startTime, endTime))
	if calculateError != nil {
		return "", calculateError
	}

	payload, marshalError := json.Marshal(resultDto)
	if marshalError != nil {
		return "", fmt.Errorf("render indicator calculation: %w", marshalError)
	}

	return string(payload), nil
}

func (indicatorCalculationAssistantQuery *IndicatorCalculationAssistantQuery) requestFor(
	calculationArguments indicatorCalculationAssistantArguments,
	startTime time.Time,
	endTime time.Time,
) indicator.IndicatorCalculationRequestDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(calculationArguments.ParameterValues))
	for _, parameterValue := range calculationArguments.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, strategyscript.StrategyScriptParameterValueDto{
			Name:  parameterValue.Name,
			Value: parameterValue.Value,
		})
	}

	return indicator.IndicatorCalculationRequestDto{
		Symbol:              calculationArguments.Symbol,
		StartTime:           startTime,
		AggregationInterval: calculationArguments.Interval,
		EndTime:             endTime,
		Parameters:          make([]strategyscript.StrategyScriptParameterWriteDto, 0),
		ParameterValues:     parameterValueDtos,
	}
}

// calculate lets the shared run-subject model decide between the named script and the inline
// algorithm, so the assistant cannot interpret "one or the other" differently.
func (indicatorCalculationAssistantQuery *IndicatorCalculationAssistantQuery) calculate(
	executionContext context.Context,
	viewerID uint,
	calculationArguments indicatorCalculationAssistantArguments,
	requestDto indicator.IndicatorCalculationRequestDto,
) (indicator.IndicatorCalculationResultDto, error) {
	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
		calculationArguments.StrategyScriptID, calculationArguments.Script,
		calculationArguments.ResultType, nil)
	if subjectError != nil {
		return indicator.IndicatorCalculationResultDto{}, subjectError
	}

	return indicatorCalculationAssistantQuery.indicatorCalculationApplication.CalculateIndicator(
		executionContext, viewerID, runSubjectDomain, requestDto)
}

// assistantMomentOf parses an RFC3339 moment the assistant named, refusing it as an argument
// error so the assistant can correct it.
func assistantMomentOf(namedMoment string, argumentName string) (time.Time, error) {
	moment, parseError := time.Parse(time.RFC3339, namedMoment)
	if parseError != nil {
		return time.Time{}, fmt.Errorf(
			"%w: %s 必須是 RFC3339 時間（例如 2026-09-04T00:00:00Z），收到的是「%s」",
			ErrAssistantQueryArgument, argumentName, namedMoment)
	}

	return moment.UTC(), nil
}

// mostRecentCandles keeps the newest candles up to the ceiling, because the assistant is asked
// about where the market is now, and reports whether any were dropped.
func mostRecentCandles(
	kCandleDtos []kcandle.KCandleDto, candleLimit AssistantCandleLimitDomain,
) ([]kcandle.KCandleDto, bool) {
	if len(kCandleDtos) <= candleLimit.Count() {
		return kCandleDtos, false
	}

	return kCandleDtos[len(kCandleDtos)-candleLimit.Count():], true
}

// assistantCandleNoteFor tells the assistant when a stretch was empty or truncated, so it never
// reads a slice as the whole.
func assistantCandleNoteFor(readCount int, shownCount int, truncated bool) string {
	if readCount == 0 {
		return "這段時間內沒有任何 K 線資料。"
	}

	if truncated {
		return fmt.Sprintf(
			"注意：這段時間共有 %d 根，已截斷，只給你最新的 %d 根。"+
				"下結論時不要把它當成整段的全貌；需要更早的部分請改用更長的彙總刻度或縮小時間區間。",
			readCount, shownCount)
	}

	return ""
}
