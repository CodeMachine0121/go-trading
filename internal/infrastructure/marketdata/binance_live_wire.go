package marketdata

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
)

// binanceLiveStreamMessage is every frame the live stream sends, decoded once: a kline event carries "e" and "k", a reply to a control request carries "id" and either "result" or a refusal.
type binanceLiveStreamMessage struct {
	EventType string           `json:"e"`
	KLine     binanceLiveKLine `json:"k"`
	Id        *int64           `json:"id"`
	Result    json.RawMessage  `json:"result"`

	// The spot and futures documents show a refusal both nested under "error" and flat as "code"/"msg", so both are read.
	Error   *binanceStreamControlError `json:"error"`
	Code    *int                       `json:"code"`
	Message string                     `json:"msg"`

	// Declared but unread so the number in "E" is not matched case-insensitively into the string "e", which would fail every kline decode.
	EventTimeMilliseconds int64 `json:"E"`
}

// refusal is nil for a yes; the venue's code and message are kept so a refused follow says why.
func (message binanceLiveStreamMessage) refusal() error {
	if message.Error != nil {
		return fmt.Errorf("binance live stream refused the request: code %d: %s",
			message.Error.Code, message.Error.Message)
	}

	if message.Code != nil {
		return fmt.Errorf("binance live stream refused the request: code %d: %s",
			*message.Code, message.Message)
	}

	return nil
}

// streamName is the stream this kline event belongs to, spelled the way it was subscribed.
func (message binanceLiveStreamMessage) streamName() string {
	return strings.ToLower(message.KLine.Symbol) + "@kline_" + kCandleInterval
}

// binanceStreamControlError is a refusal nested under "error" in a control reply.
type binanceStreamControlError struct {
	Code    int    `json:"code"`
	Message string `json:"msg"`
}

// binanceStreamControlRequest asks the venue to add or drop streams on an open connection; the id comes back on the reply.
type binanceStreamControlRequest struct {
	Method string   `json:"method"`
	Params []string `json:"params"`
	Id     int64    `json:"id"`
}

type binanceLiveKLine struct {
	OpenTimeMilliseconds int64  `json:"t"`
	Symbol               string `json:"s"`
	Open                 string `json:"o"`
	Close                string `json:"c"`
	High                 string `json:"h"`
	Low                  string `json:"l"`
	Volume               string `json:"v"`
	QuoteVolume          string `json:"q"`
	TakerBuyBaseVolume   string `json:"V"`
	TakerBuyQuoteVolume  string `json:"Q"`
	Closed               bool   `json:"x"`

	// Declared but unread so "L" and "T" are not matched case-insensitively into "l" (low) and "t" (open time); the "T" case would silently stamp every candle one interval late.
	CloseTimeMilliseconds int64 `json:"T"`
	LastTradeNumber       int64 `json:"L"`
}

// toLiveKCandleVo converts without validation; K candle rules are applied later to closed candles only.
func (kLine binanceLiveKLine) toLiveKCandleVo() (livefollow.LiveKCandleVo, error) {
	figures, figureError := kLine.figures()
	if figureError != nil {
		return livefollow.LiveKCandleVo{}, figureError
	}

	return livefollow.LiveKCandleVo{
		Symbol:              kLine.Symbol,
		OpenTime:            time.UnixMilli(kLine.OpenTimeMilliseconds).UTC(),
		Open:                figures[0],
		High:                figures[1],
		Low:                 figures[2],
		Close:               figures[3],
		Volume:              figures[4],
		QuoteVolume:         decimal.NewNullDecimal(figures[5]),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(figures[6]),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(figures[7]),
		Closed:              kLine.Closed,
	}, nil
}

// figures parses every decimal in one pass so bad input fails the whole message rather than leaving a hole.
func (kLine binanceLiveKLine) figures() ([8]decimal.Decimal, error) {
	quoted := [8]string{
		kLine.Open, kLine.High, kLine.Low, kLine.Close,
		kLine.Volume, kLine.QuoteVolume, kLine.TakerBuyBaseVolume, kLine.TakerBuyQuoteVolume,
	}

	figures := [8]decimal.Decimal{}
	for index, text := range quoted {
		figure, parseError := decimal.NewFromString(text)
		if parseError != nil {
			return [8]decimal.Decimal{}, fmt.Errorf(
				"k candle figure from market source is not a number: %q", text)
		}
		figures[index] = figure
	}

	return figures, nil
}
