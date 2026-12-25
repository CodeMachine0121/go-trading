package assistantqueries

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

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
	kCandleApplication *application.KCandleApplication
	candleLimit        int
}

func NewKCandleSeriesAssistantQuery(
	kCandleApplication *application.KCandleApplication, candleLimit int,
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
	executionContext context.Context, _ vo.AssistantQueryOriginVo, arguments string,
) (string, error) {
	seriesArguments := kCandleSeriesAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &seriesArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", domains.ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	candleLimit, limitError := domains.NewAssistantCandleLimitDomain(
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
		executionContext, dto.KCandleSeriesQueryDto{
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
		Symbol   string           `json:"symbol"`
		Interval string           `json:"interval"`
		Count    int              `json:"count"`
		KCandles []dto.KCandleDto `json:"kCandles"`
		Note     string           `json:"note,omitempty"`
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
